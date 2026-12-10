package node

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tidwall/gjson"

	clusterjwt "github.com/photoprism/photoprism/internal/auth/jwt"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/service/cluster"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/dns"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/http/scheme"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// log writes to the console only, since bootstrap runs before the database connection and the hub
// has no subscriber that early. An operator reads these lines, so they keep the locations they name.
var log = event.SystemLog

// OAuthScope is the scope a node requests when exchanging its client credentials.
const OAuthScope = "cluster"

// init registers the cluster node bootstrap extension so it runs before the
// database connection is established.
func init() {
	// Register early so this can adjust DB settings before connectDb().
	config.Register(config.StageBoot, "cluster-node", InitConfig, nil)
}

// InitConfig performs node bootstrap during config.Init(): when the server starts, optional registration
// with the Portal and theme installation; for other commands and the start command's config report,
// a warning if the node has not joined yet.
func InitConfig(c *config.Config) error {
	role := c.NodeRole()

	// Skip on portal nodes and unknown node types.
	if c.Portal() || (role != cluster.RoleInstance && role != cluster.RoleService) {
		log.Debugf("config: skipping cluster bootstrap for %s", clean.Log(role))
		return nil
	}

	// Auto-join the cluster and sync the theme when the server starts, if enabled and configured.
	if !c.Starting() || c.StartReport() {
		warnNotJoined(c)
	} else if cluster.BootstrapAutoJoinEnabled || cluster.BootstrapAutoThemeEnabled {
		bootstrapClusterNode(c)
	}

	// Derive the OIDC RP credentials from the node client (PHOTOPRISM_CLUSTER_OIDC),
	// independent of the auto-join/theme toggles, so a registered instance re-wires
	// the OIDC RP on every restart.
	resolveNodeOIDCClient(c)

	// Log cluster UUID.
	if uuid := c.ClusterUUID(); uuid != "" {
		log.Infof("cluster: UUID %s", clean.Log(uuid))
	}

	return nil
}

// warnNotJoined warns that a command runs without the cluster settings when the node is configured to
// join a cluster but has not joined yet, since only the start command joins it.
func warnNotJoined(c *config.Config) {
	if !cluster.BootstrapAutoJoinEnabled || strings.TrimSpace(c.PortalUrl()) == "" || strings.TrimSpace(c.JoinToken()) == "" {
		return
	} else if strings.TrimSpace(c.NodeClientID()) != "" && strings.TrimSpace(c.NodeClientSecret()) != "" {
		return
	}

	log.Warnf("cluster: this node has not joined the cluster yet, start the server first")
}

// bootstrapClusterNode registers the node with the configured Portal and installs
// its theme, honoring the auto-join/theme toggles. All failures are non-fatal so
// the node still boots; it is a no-op without a Portal URL, or without a join token and node credentials.
func bootstrapClusterNode(c *config.Config) {
	portalURL := strings.TrimSpace(c.PortalUrl())
	joinToken := strings.TrimSpace(c.JoinToken())

	// Proceed with either a join token (first join) or the node's own OAuth
	// credentials (already joined). The credential-only case lets a plain restart
	// re-send the idempotent registration so a changed declarative config reaches
	// the Portal after the join token has been removed from the environment.
	hasNodeCreds := strings.TrimSpace(c.NodeClientID()) != "" && strings.TrimSpace(c.NodeClientSecret()) != ""

	if portalURL == "" || (joinToken == "" && !hasNodeCreds) {
		log.Debugf("cluster: no bootstrap configuration found")
		return
	}

	log.Debugf("config: attempting to join the configured cluster")

	u, err := url.Parse(portalURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		log.Warnf("cluster: invalid portal URL %s", clean.Log(redactedPortalUrl(portalURL)))
		return
	}

	// Register with retry policy.
	var registerResp *cluster.RegisterResponse
	if cluster.BootstrapAutoJoinEnabled {
		if registerResp, err = registerWithPortal(c, u, joinToken); err != nil {
			log.Warnf("config: failed to join the configured cluster (%s)", clean.ErrorFull(err))
		}
	}

	// Pull theme if missing or outdated, and activate it when present.
	if cluster.BootstrapAutoThemeEnabled {
		if err = syncNodeTheme(c, u, registerResp); err != nil {
			logThemeSyncError(err)
		}
		activateNodeThemeIfPresent(c)
	}
}

// themeInstallError reports a theme download the Portal refused, or an archive that could not be saved or extracted.
type themeInstallError struct {
	Version string
	Err     error
}

// Error returns the cause of the failed install.
func (e *themeInstallError) Error() string { return e.Err.Error() }

// Unwrap returns the cause of the failed install.
func (e *themeInstallError) Unwrap() error { return e.Err }

// logThemeSyncError logs a failed theme install as a system warning, and other theme sync errors,
// such as an unreachable Portal, at debug level.
func logThemeSyncError(err error) {
	var installErr *themeInstallError

	switch {
	case err == nil:
		return
	case !errors.As(err, &installErr):
		log.Debugf("cluster: theme download skipped (%s)", clean.ErrorFull(err))
	case installErr.Version == "":
		event.SystemWarn([]string{"cluster", "theme install failed", "%s"}, clean.ErrorFull(installErr.Err))
	default:
		event.SystemWarn([]string{"cluster", "theme %s install failed", "%s"}, clean.Log(installErr.Version), clean.ErrorFull(installErr.Err))
	}
}

// redactedPortalUrl renders a portal URL without the credentials it carries, keeping the rest
// readable because a malformed value is what an operator has to fix. UriRedacted covers a query
// parameter and yields nothing for a value url.Parse rejects, so the userinfo is removed textually.
func redactedPortalUrl(s string) string {
	// Only consulted for a value carrying a query, since it renders what url.Parse produced and
	// a normalized spelling of a value this reports as invalid would mislead.
	if strings.Contains(s, "?") {
		if redacted := clean.UriRedacted(s); redacted != "" {
			s = redacted
		}
	}

	return redactedUserinfo(s)
}

// redactedUserinfo replaces the userinfo of a URL that no parser accepts. Everything before the
// last "@" of the authority is treated as userinfo, since a value reported here as malformed is
// one that url.Parse cannot split.
func redactedUserinfo(s string) string {
	scheme, rest := "", s

	if i := strings.Index(s, "://"); i >= 0 {
		scheme, rest = s[:i+3], s[i+3:]
	} else if strings.HasPrefix(s, "//") {
		// Protocol-relative, which url.Parse accepts while leaving the scheme empty.
		scheme, rest = s[:2], s[2:]
	}

	authority := rest

	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		authority = rest[:i]
	}

	i := strings.LastIndex(authority, "@")

	if i < 0 {
		return s
	}

	if user, _, hasPassword := strings.Cut(authority[:i], ":"); hasPassword {
		return scheme + user + ":" + clean.UriRedactedValue + rest[i:]
	}

	return scheme + clean.UriRedactedValue + rest[i:]
}

// resolveNodeOIDCClient derives the instance's OIDC RP credentials from the node
// client credentials when PHOTOPRISM_CLUSTER_OIDC is enabled, so a Portal-fronted
// instance logs in on first boot without injecting PHOTOPRISM_OIDC_*. An explicit
// OIDC client id wins; the issuer defaults to the instance's own origin when unset;
// the secret is read file-first so a rotation propagates on the next start.
func resolveNodeOIDCClient(c *config.Config) {
	if c == nil || !c.ClusterOIDC() {
		return
	}

	// Explicit OIDC client credentials (a different IdP, or a hand-issued client)
	// win unchanged.
	if strings.TrimSpace(c.OIDCClient()) != "" {
		return
	}

	if c.NodeRole() != cluster.RoleInstance {
		log.Warnf("cluster: ignoring cluster OIDC because this node is not an instance")
		return
	}

	id := strings.TrimSpace(c.NodeClientID())
	secret := strings.TrimSpace(c.NodeClientSecret())

	if id == "" || secret == "" {
		log.Warnf("cluster: cannot derive the OIDC client from node credentials yet (node not registered)")
		return
	}

	// Default the OIDC issuer to the instance's own origin root (the shared-domain
	// Portal OP) when unset, so enabling cluster OIDC is the only configuration an
	// instance needs. An explicit PHOTOPRISM_OIDC_URI (e.g. a subdomain-isolated
	// Portal) is respected.
	if c.OIDCUri().Host == "" {
		if issuer := scheme.OriginURL(c.SiteUrl()); issuer != "" {
			c.SetOIDCUri(issuer)
		}
	}

	c.SetOIDCClient(id)
	c.SetOIDCSecret(secret)
	log.Infof("cluster: OIDC login configured via the Portal using node client %s", clean.Log(id))
}

// registerWithPortal attempts to register the node with the Portal, retrying on
// transient errors up to the configured limits. Successful registrations update
// local configuration and prime JWKS credentials.
func registerWithPortal(c *config.Config, portal *url.URL, joinToken string) (*cluster.RegisterResponse, error) {
	maxAttempts := cluster.BootstrapRegisterMaxAttempts
	delay := cluster.BootstrapRegisterRetryDelay
	timeout := cluster.BootstrapRegisterTimeout

	// The query of the configured Portal URL is dropped, since none of the endpoints takes one.
	endpoint := *portal
	endpoint.RawQuery = ""
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/api/v1/cluster/nodes/register"

	// Let the configuration decide if credentials are missing (MySQL with no effective name/user/password).
	wantRotateDatabase := c.ShouldAutoRotateDatabase()

	payload := buildRegisterPayload(c)

	if wantRotateDatabase {
		// Align with API: request database rotation/creation on (re)register.
		payload.RotateDatabase = true
	}

	bodyBytes, _ := json.Marshal(payload)
	authToken := ""

	// The credentials are read once, so every attempt uses the same auth mode.
	clientID, clientSecret := strings.TrimSpace(c.NodeClientID()), strings.TrimSpace(c.NodeClientSecret())

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		// The token request shares the attempt budget with the register request.
		if authToken == "" {
			token, retry, err := registerAuthToken(portal, clientID, clientSecret, joinToken)

			switch {
			case err == nil:
				authToken = token
			case retry && attempt < maxAttempts:
				log.Debugf("cluster: join attempt %d/%d failed with %s", attempt, maxAttempts, clean.ErrorFull(err))
				time.Sleep(delay)
				continue
			default:
				return nil, err
			}
		}

		req, _ := http.NewRequest(http.MethodPost, endpoint.String(), strings.NewReader(string(bodyBytes)))
		header.SetAuthorization(req, authToken)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")

		// Endpoint is derived from the configured Portal URL.
		resp, err := cluster.NewPortalClient(timeout).Do(req) //nolint:gosec
		if err != nil {
			if attempt < maxAttempts {
				log.Debugf("cluster: join attempt %d/%d failed with %s", attempt, maxAttempts, clean.ErrorFull(err))
				time.Sleep(delay)
				continue
			}
			return nil, err
		}

		retry, registerResp, err := func() (bool, *cluster.RegisterResponse, error) {
			defer func() {
				if closeErr := resp.Body.Close(); closeErr != nil {
					log.Debugf("cluster: %s (close registration response body)", clean.ErrorFull(closeErr))
				}
			}()

			// A redirect is terminal, since waiting does not change the URL the Portal serves.
			if redirectErr := cluster.PortalRedirect(portal.String(), resp); redirectErr != nil {
				return false, nil, redirectErr
			}

			switch resp.StatusCode {
			case http.StatusOK, http.StatusCreated:
				var r cluster.RegisterResponse
				dec := json.NewDecoder(resp.Body)
				if err = dec.Decode(&r); err != nil {
					return false, nil, err
				}
				if err = persistRegistration(c, &r, wantRotateDatabase); err != nil {
					return false, nil, err
				}
				primeJWKS(c, r.JWKSUrl)
				if resp.StatusCode == http.StatusCreated {
					log.Infof("config: successfully joined cluster as instance %s (%d)", clean.LogQuote(r.Node.Name), resp.StatusCode)
				} else {
					log.Infof("cluster: membership confirmed")
				}
				return false, &r, nil
			case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusMisdirectedRequest:
				// Terminal errors (no retry). 404 likely indicates a Portal without cluster endpoints, and 421 a Portal
				// that does not answer for the host in the Portal URL.
				return false, nil, errors.New(resp.Status)
			case http.StatusTooManyRequests:
				if attempt < maxAttempts {
					log.Debugf("cluster: join attempt %d/%d rate limited by portal", attempt, maxAttempts)
					return true, nil, nil
				}
				return false, nil, errors.New(resp.Status)
			case http.StatusConflict, http.StatusBadRequest:
				// Do not retry on 400/409 per spec intent. The Portal explains which
				// identifier it refused and what to do about it, and the status alone
				// does not, so the reason is reported rather than dropped.
				return false, nil, registerError(resp)
			default:
				if attempt < maxAttempts {
					log.Debugf("cluster: join attempt %d/%d failed with status %s", attempt, maxAttempts, clean.Log(resp.Status))
					// TODO: Consider exponential backoff with jitter instead of constant delay.
					return true, nil, nil
				}
				return false, nil, registerError(resp)
			}
		}()

		switch {
		case err != nil:
			return nil, err
		case registerResp != nil:
			return registerResp, nil
		case retry:
			time.Sleep(delay)
			continue
		}
	}
	return nil, nil
}

// registerError reports a refused registration with the reason the Portal gave, falling back
// to the status when the body carries none. The body names the identifier that was refused,
// which is what an operator needs, and the status alone reads the same for every cause.
func registerError(resp *http.Response) error {
	if resp == nil {
		return errors.New("registration failed")
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))

	if err != nil || len(body) == 0 {
		return errors.New(resp.Status)
	}

	if reason := strings.TrimSpace(gjson.GetBytes(body, "error").String()); reason != "" {
		return fmt.Errorf("%s (%s)", reason, resp.Status)
	}

	return errors.New(resp.Status)
}

// registerAuthToken returns the bearer token used for register requests, and whether a failed
// token request may be retried. Existing-node mutations use an OAuth access token, while
// first-time joins use the configured join token when no node credentials exist yet.
func registerAuthToken(portal *url.URL, clientID, clientSecret, joinToken string) (token string, retry bool, err error) {
	if portal == nil {
		return "", false, fmt.Errorf("invalid cluster bootstrap config")
	}

	if clientID != "" && clientSecret != "" {
		if token, retry, err = requestAccessToken(portal, clientID, clientSecret, OAuthScope); err != nil {
			return "", retry, fmt.Errorf("portal access token request failed: %w", err)
		}

		return token, false, nil
	}

	if token = strings.TrimSpace(joinToken); token != "" {
		return token, false, nil
	}

	return "", false, fmt.Errorf("missing join token and node client credentials")
}

// defaultClusterDomain returns the configured cluster domain or, if absent,
// attempts to derive it from the Portal URL by stripping common prefixes.
func defaultClusterDomain(c *config.Config) string {
	if c == nil {
		return ""
	}

	domain := strings.TrimSpace(c.ClusterDomain())

	if domain != "" {
		return strings.Trim(domain, ".")
	}

	portalURL := strings.TrimSpace(c.PortalUrl())

	if portalURL == "" {
		return ""
	}

	u, err := url.Parse(portalURL)

	if err != nil {
		return ""
	}

	host := strings.Trim(u.Hostname(), ".")

	if host == "" {
		return ""
	}

	// Strip common prefixes like portal.<domain>.
	if dns.IsLoopbackHost(host) {
		return ""
	}

	if ip := net.ParseIP(host); ip != nil {
		// Prefer DNS domains over raw IP addresses; leave empty so caller can decide.
		return ""
	}

	if strings.HasPrefix(host, "portal.") && len(host) > len("portal.") {
		return strings.TrimPrefix(host, "portal.")
	}

	return host
}

// defaultNodeURL builds https://<name>.<domain> using sanitized labels.
func defaultNodeURL(name, domain string) string {
	name = clean.TypeLowerDash(strings.TrimSpace(name))
	domain = strings.Trim(strings.ToLower(domain), ".")

	if name == "" || domain == "" {
		return ""
	}

	return fmt.Sprintf("https://%s.%s", name, domain)
}

// buildRegisterPayload builds a registration payload with stable defaults so
// all registration code paths report consistent node metadata.
func buildRegisterPayload(c *config.Config) cluster.RegisterRequest {
	payload := cluster.RegisterRequest{
		NodeName:     c.NodeName(),
		NodeUUID:     c.NodeUUID(),
		NodeRole:     c.NodeRole(),
		AdvertiseUrl: c.AdvertiseUrl(),
		AppName:      clean.TypeUnicode(c.About()),
		AppVersion:   clean.TypeUnicode(c.Version()),
		Theme:        clean.TypeUnicode(c.NodeThemeVersion()),
	}

	// Report a human-friendly DisplayName from the operator's configured branding via
	// Config.SiteName (SITE_NAME, then the raw AppName, then SiteTitle). It is empty
	// for an unbranded instance, so the Portal falls back to the node Name slug, and
	// it ignores the product Name default so an unbranded Pro node does not look
	// configured. SiteCaption is intentionally excluded: Plus/Pro default it to the
	// shared marketing description, so it is not a per-instance label.
	payload.DisplayName = c.SiteName()

	// Auto-derive Advertise/Site URLs from node name and cluster domain when not configured.
	if domain := strings.TrimSpace(defaultClusterDomain(c)); domain != "" {
		if payload.NodeName == "" {
			payload.NodeName = c.NodeName()
		}

		if payload.AdvertiseUrl == "" {
			if u := defaultNodeURL(payload.NodeName, domain); u != "" {
				payload.AdvertiseUrl = u
			}
		}

		if payload.SiteUrl == "" && payload.AdvertiseUrl != "" {
			payload.SiteUrl = payload.AdvertiseUrl
		}
	}

	// Include SiteUrl whenever configured; the server normalizes duplicates if needed.
	if su := c.SiteUrl(); su != "" {
		payload.SiteUrl = su
	}

	// Declare the instance's group-based admission config so it takes effect on
	// first boot and every re-registration; an admin override on the Portal
	// still wins (see the registry's group-config source precedence).
	payload.AllowGroups = c.ClusterAllowGroups()
	payload.AllowGroupRoles = c.ClusterAllowGroupRoles()
	payload.GroupsFullView = c.ClusterGroupsFullView()

	return payload
}

// persistRegistration stores registration responses through the config package
// so cluster option writes and secret-file persistence stay in one place.
func persistRegistration(c *config.Config, r *cluster.RegisterResponse, wantRotateDatabase bool) error {
	updates := cluster.OptionsUpdate{}

	// Persist ClusterUUID from portal response if provided.
	if rnd.IsUUID(r.UUID) {
		updates.SetClusterUUID(r.UUID)
	}

	if cidr := strings.TrimSpace(r.ClusterCIDR); cidr != "" {
		updates.SetClusterCIDR(cidr)
	}

	// Always persist NodeClientID (client UID) from response for future OAuth token requests.
	if r.Node.ClientID != "" {
		updates.SetNodeClientID(r.Node.ClientID)
	}

	// Persist node client secret only if missing locally and provided by server.
	if r.Secrets != nil && r.Secrets.ClientSecret != "" && c.NodeClientSecret() == "" {
		if _, err := c.SaveNodeClientSecret(r.Secrets.ClientSecret); err != nil {
			return fmt.Errorf("failed to persist node client secret: %w", err)
		}
	}

	if jwksUrl := strings.TrimSpace(r.JWKSUrl); jwksUrl != "" {
		updates.SetJWKSUrl(jwksUrl)
		c.SetJWKSUrl(jwksUrl)
	}

	// Apply the validating setter first and persist only what it accepted, so
	// a malformed URL from a misbehaving Portal is never written to options.yml.
	if loginUrl := strings.TrimSpace(r.PortalLoginUrl); loginUrl != "" {
		c.SetPortalLoginUrl(loginUrl)
		if v := c.PortalLoginUrl(); v != "" {
			updates.SetPortalLoginUrl(v)
		}
	}

	// Persist NodeUUID from portal response if provided and not set locally.
	if r.Node.UUID != "" && c.NodeUUID() == "" {
		updates.SetNodeUUID(r.Node.UUID)
	}

	// Persist DB settings only if rotation was requested and driver is MySQL/MariaDB
	// and local DB not configured (as checked before calling).
	if wantRotateDatabase {
		if r.Database.Incomplete {
			log.Warnf("cluster: the portal could not complete database provisioning, retrying on the next start")
		}

		if server, ok := updates.SetDatabase(r.Database); !ok {
			log.Warnf("cluster: ignored database settings with unusable server address %s", clean.Log(server))
		} else if !updates.HasDatabaseUpdate() && r.Database.DSN != "" && !r.Database.Incomplete {
			// A response without separate settings may still carry a DSN.
			driver := strings.TrimSpace(r.Database.Driver)
			if driver == "" {
				driver = dsn.DriverMySQL
			}
			updates.SetDatabaseDriver(driver)
			updates.SetDatabaseDSN(r.Database.DSN)
		}

		// Database settings the config refuses are skipped as a whole, and the rest is saved.
		if err := config.ValidateClusterDatabaseUpdate(updates); err != nil {
			log.Warnf("cluster: ignored database settings (%s)", clean.Error(err))
			updates.ClearDatabase()
		}
	}

	if updates.IsZero() {
		return nil
	}

	wrote, err := c.SaveClusterOptionsUpdate(updates)

	if err != nil {
		return err
	}

	if wrote && updates.HasDatabaseUpdate() {
		log.Infof("config: applied portal database settings; restart required to connect with new credentials")
	}

	return nil
}

// primeJWKS eagerly fetches the Portal JWKS so that subsequent token
// verification does not incur network latency during critical operations.
// It uses its own verifier and reaches the request-serving one only through
// the shared cache file, so it does not spend that verifier's forced refresh
// interval.
func primeJWKS(c *config.Config, url string) {
	if c == nil {
		return
	}

	url = strings.TrimSpace(url)

	if url == "" {
		return
	}

	verifier := clusterjwt.NewVerifier(c)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := verifier.Prime(ctx, url); err != nil {
		log.Debugf("auth: jwks prime skipped (%s)", clean.ErrorFull(err))
	}
}

// syncNodeTheme downloads or refreshes the Portal-provided theme in the instance-specific
// theme directory (NodeThemePath) when the local version is missing or differs from the portal version.
func syncNodeTheme(c *config.Config, portal *url.URL, registerResp *cluster.RegisterResponse) error {
	themeDir := c.NodeThemePath()
	localVersion := strings.TrimSpace(c.NodeThemeVersion())
	hasAppJS := fs.FileExists(filepath.Join(themeDir, fs.AppJsFile))

	portalVersion := ""
	if registerResp != nil {
		portalVersion = clean.TypeUnicode(registerResp.Theme)
	}

	shouldProbe := registerResp == nil

	needsDownload := false
	requiresOverwrite := false

	switch {
	case portalVersion != "":
		switch {
		case !hasAppJS:
			log.Infof("theme: %s not installed yet; scheduling download", clean.Log(portalVersion))
			needsDownload = true
		case localVersion != portalVersion:
			log.Infof("theme: update detected (local %s, portal %s); scheduling download", clean.Log(localVersion), clean.Log(portalVersion))
			needsDownload = true
			requiresOverwrite = true
		default:
			log.Infof("theme: version %s already installed", clean.Log(localVersion))
		}
	case shouldProbe:
		// Registration failed or was skipped; attempt to obtain the theme when missing.
		needsDownload = !hasAppJS || localVersion == ""
		if needsDownload {
			log.Infof("theme: probing portal because local bundle is missing")
		}
	default:
		// Portal responded but has no theme configured; keep existing node theme.
		log.Infof("cluster: portal did not advertise a theme; skipping download")
		return nil
	}

	if !needsDownload {
		return nil
	}

	// Acquire OAuth bearer via client credentials; skip when credentials are unavailable.
	bearer := ""
	var tokenErr error
	if id, secret := strings.TrimSpace(c.NodeClientID()), strings.TrimSpace(c.NodeClientSecret()); id != "" && secret != "" {
		if t, err := OAuthAccessToken(portal, id, secret, OAuthScope); err != nil {
			tokenErr = err
			log.Infof("config: portal access token request failed (%s)", clean.ErrorFull(err))
		} else {
			bearer = t
		}
	}

	if bearer == "" {
		if tokenErr != nil {
			log.Infof("theme: sync skipped because portal access token request failed (%s)", clean.ErrorFull(tokenErr))
		}
	}

	if bearer == "" {
		log.Infof("theme: sync skipped because no portal credentials are available yet")
		return nil
	}

	endpoint := *portal
	endpoint.RawQuery = ""
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/api/v1/cluster/theme"

	req, _ := http.NewRequest(http.MethodGet, endpoint.String(), nil)
	header.SetAuthorization(req, bearer)
	req.Header.Set("Accept", "application/zip")

	// Endpoint is derived from the configured Portal URL.
	resp, err := cluster.NewPortalClient(cluster.BootstrapRegisterTimeout).Do(req) //nolint:gosec

	if err != nil {
		return err
	}

	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			log.Debugf("theme: %s (close theme response body)", clean.ErrorFull(closeErr))
		}
	}()

	if redirectErr := cluster.PortalRedirect(portal.String(), resp); redirectErr != nil {
		return &themeInstallError{Version: portalVersion, Err: redirectErr}
	}

	switch resp.StatusCode {
	case http.StatusOK:
		if err = installNodeTheme(c, resp.Body, themeDir, requiresOverwrite); err != nil {
			return &themeInstallError{Version: portalVersion, Err: err}
		}

		return nil
	case http.StatusNotFound:
		return nil
	default:
		return &themeInstallError{Version: portalVersion, Err: errors.New(resp.Status)}
	}
}

// installNodeTheme saves a theme archive downloaded from the Portal and extracts it into themeDir,
// replacing an installed theme if requiresOverwrite is set.
func installNodeTheme(c *config.Config, body io.Reader, themeDir string, requiresOverwrite bool) error {
	if err := fs.MkdirAll(c.TempPath()); err != nil {
		return err
	}

	zipName := filepath.Join(c.TempPath(), "cluster-theme.zip")
	out, err := os.Create(zipName) //nolint:gosec

	if err != nil {
		return err
	}

	if _, err = io.Copy(out, body); err != nil {
		_ = out.Close()
		return err
	}

	_ = out.Close()

	if requiresOverwrite && fs.PathExists(themeDir) {
		if err = os.RemoveAll(themeDir); err != nil {
			return err
		}
	}

	if err = fs.MkdirAll(themeDir); err != nil {
		return err
	}

	return cluster.ExtractTheme(zipName, themeDir)
}

// activateNodeThemeIfPresent switches the active theme path to the instance-specific
// NodeThemePath directory when a valid cluster-managed theme bundle is available.
func activateNodeThemeIfPresent(c *config.Config) {
	if c == nil {
		return
	}

	// If NodeThemePath() does not exist or does not contain an app.js file,
	// NodeThemeVersion() returns an empty string. No additional checks required.
	if c.NodeThemeVersion() == "" {
		return
	}

	// nodeDir is already clean, because filepath.Join() returns it that way.
	nodeDir := c.NodeThemePath()

	// Return is theme is already activated.
	if filepath.Clean(c.ThemePath()) == nodeDir {
		return
	}

	// Activate cluster theme.
	c.SetThemePath(nodeDir)

	// Report activation.
	log.Debugf("config: activated portal theme from %s", clean.Log(nodeDir))
}

// OAuthAccessToken requests an OAuth access token via client_credentials using Basic auth.
func OAuthAccessToken(portal *url.URL, clientID, clientSecret, scope string) (string, error) {
	token, _, err := requestAccessToken(portal, clientID, clientSecret, scope)
	return token, err
}

// requestAccessToken requests an OAuth access token via client_credentials and reports whether
// a failed request may be retried: after a network error, 429 or a 5xx status, never after a redirect.
func requestAccessToken(portal *url.URL, clientID, clientSecret, scope string) (token string, retry bool, err error) {
	if portal == nil {
		return "", false, fmt.Errorf("invalid portal url")
	}

	tokenURL := *portal
	tokenURL.RawQuery = ""
	tokenURL.Path = strings.TrimRight(tokenURL.Path, "/") + "/api/v1/oauth/token"

	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("scope", clean.Scope(scope))

	req, err := http.NewRequest(http.MethodPost, tokenURL.String(), strings.NewReader(form.Encode()))

	if err != nil {
		return "", false, err
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	// Basic auth for client credentials
	basic := base64.StdEncoding.EncodeToString([]byte(clientID + ":" + clientSecret))
	req.Header.Set("Authorization", "Basic "+basic)

	// Endpoint is derived from the configured Portal URL.
	resp, err := cluster.NewPortalClient(cluster.BootstrapRegisterTimeout).Do(req) //nolint:gosec

	if err != nil {
		return "", true, err
	}

	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			log.Debugf("cluster: %s (close token response body)", clean.ErrorFull(closeErr))
		}
	}()

	if err = cluster.PortalRedirect(portal.String(), resp); err != nil {
		return "", false, err
	} else if resp.StatusCode != http.StatusOK {
		return "", resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError, errors.New(resp.Status)
	}

	var tok map[string]any

	dec := json.NewDecoder(resp.Body)

	if err = dec.Decode(&tok); err != nil {
		return "", false, err
	}

	accessToken, _ := tok["access_token"].(string)

	if accessToken == "" {
		return "", false, fmt.Errorf("empty access_token")
	}

	return accessToken, false, nil
}
