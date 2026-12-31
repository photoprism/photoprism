package config

import (
	"errors"
	"fmt"
	urlpkg "net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/service/cluster"
	"github.com/photoprism/photoprism/internal/service/cluster/theme"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/dns"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/http/proxy"
	"github.com/photoprism/photoprism/pkg/http/scheme"
	"github.com/photoprism/photoprism/pkg/list"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// DefaultPortalUrl specifies the default portal URL with variable cluster domain.
var DefaultPortalUrl = "https://portal.${PHOTOPRISM_CLUSTER_DOMAIN}"

// DefaultNodeRole is the default node role assigned when none is configured.
var DefaultNodeRole = cluster.RoleInstance

// DefaultJWTAllowedScopes lists default OAuth scopes for cluster-issued JWTs.
// Includes "users" so the Portal-side user-management proxy
// (POST/PUT/DELETE /api/v1/cluster/nodes/{uuid}/users[/{uid}]) and the
// lifecycle sync push are accepted by the instance JWT scope allowlist.
var DefaultJWTAllowedScopes = "config cluster vision metrics mcp users"

// SaveClusterOptionsUpdate persists a cluster options update to options.yml,
// reloads in-memory options, and returns true when values changed.
func (c *Config) SaveClusterOptionsUpdate(update cluster.OptionsUpdate) (bool, error) {
	if c == nil || c.options == nil || update.IsZero() {
		return false, nil
	}

	if err := validateClusterOptionsUpdate(update); err != nil {
		return false, err
	}

	// Database settings are saved as a whole or not at all, and refused ones do not prevent saving the rest.
	if err := ValidateClusterDatabaseUpdate(update); err != nil {
		event.SystemWarn([]string{"config", "cluster", "ignored database settings (%s)"}, clean.Error(err))
		update.ClearDatabase()

		if update.IsZero() {
			return false, nil
		}
	}

	// Store a DSN rebuilt from its validated parts and accepted parameters.
	if update.DatabaseDSN != nil {
		dsnValue, dropped, err := clusterDatabaseDSN(*update.DatabaseDSN, c.DatabaseTimeout())

		if err != nil {
			return false, err
		} else if names := dsn.LoggableParamNames(dropped); len(names) > 0 {
			event.SystemWarn([]string{"config", "cluster", "ignored %d unsupported database dsn parameters %s"}, len(dropped), clean.LogNames(names))
		} else if len(dropped) > 0 {
			event.SystemWarn([]string{"config", "cluster", "ignored %d unsupported database dsn parameters"}, len(dropped))
		}

		update.DatabaseDSN = &dsnValue
	}

	patch := Values{}
	setOptionString(patch, "ClusterUUID", update.ClusterUUID)
	setOptionString(patch, "ClusterCIDR", update.ClusterCIDR)
	setOptionString(patch, "NodeClientID", update.NodeClientID)
	setOptionString(patch, "JWKSUrl", update.JWKSUrl)
	setOptionString(patch, "PortalLoginUrl", update.PortalLoginUrl)
	setOptionString(patch, "ClusterOIDCIssuer", update.ClusterOIDCIssuer)
	setOptionString(patch, "NodeUUID", update.NodeUUID)
	setOptionString(patch, "DatabaseDriver", update.DatabaseDriver)
	setOptionString(patch, "DatabaseDSN", update.DatabaseDSN)
	setOptionString(patch, "DatabaseServer", update.DatabaseServer)
	setOptionString(patch, "DatabaseName", update.DatabaseName)
	setOptionString(patch, "DatabaseUser", update.DatabaseUser)
	setOptionString(patch, "DatabasePassword", update.DatabasePassword)

	// Separate database settings replace a stored DSN, which would otherwise take precedence over them.
	if update.DatabaseDSN != nil || update.DatabaseName == nil && update.DatabaseUser == nil && update.DatabasePassword == nil {
		changed, _, err := c.saveOptionsPatch(patch)
		return changed, err
	}

	changed, removed, err := c.saveOptionsPatch(patch, "DatabaseDSN", "DatabaseDsn")

	if err != nil {
		return changed, err
	} else if len(removed) > 0 {
		c.options.DatabaseDSN = ""
		c.options.Deprecated.DatabaseDsn = ""
	}

	// A DSN set by an environment variable or flag applies again on the next start.
	if c.databaseDsnFromCli() || len(removed) == 0 && (c.options.DatabaseDSN != "" || c.options.Deprecated.DatabaseDsn != "") {
		event.SystemWarn([]string{"config", "cluster", "database dsn from an environment variable or flag takes precedence over the saved database settings"})
	}

	return changed, nil
}

// databaseDsnFromCli reports whether an environment variable or flag sets the database DSN.
func (c *Config) databaseDsnFromCli() bool {
	if c.cliCtx == nil {
		return false
	}

	ctx := flagContext(c.cliCtx, "database-dsn")

	return ctx.IsSet("database-dsn") && ctx.String("database-dsn") != ""
}

// DatabaseDSNOverride returns the environment variable or flag that sets a database DSN, which takes precedence
// over database settings saved separately in the options file, or an empty string if neither does.
func (c *Config) DatabaseDSNOverride() string {
	if !c.databaseDsnFromCli() {
		return ""
	} else if envVar := EnvVar("DATABASE_DSN"); os.Getenv(envVar) != "" && !databaseDsnInArgs(os.Args) {
		return envVar
	}

	return "--database-dsn"
}

// databaseDsnInArgs reports whether command-line arguments set the database DSN flag or its alias.
func databaseDsnInArgs(args []string) bool {
	for _, arg := range args {
		name, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "=")

		if strings.HasPrefix(arg, "-") && (name == "database-dsn" || name == "dsn") {
			return true
		}
	}

	return false
}

// validateClusterOptionsUpdate validates the cluster-managed options of an update other than the database settings.
func validateClusterOptionsUpdate(update cluster.OptionsUpdate) error {
	if update.ClusterUUID != nil && !rnd.IsUUID(*update.ClusterUUID) {
		return fmt.Errorf("invalid cluster UUID")
	}

	if update.NodeUUID != nil && !rnd.IsUUID(*update.NodeUUID) {
		return fmt.Errorf("invalid node UUID")
	}

	return nil
}

// ValidateClusterDatabaseUpdate validates the database settings of a cluster options update.
func ValidateClusterDatabaseUpdate(update cluster.OptionsUpdate) error {
	if update.DatabaseDriver != nil && dsn.ParseDriver(*update.DatabaseDriver) != dsn.DriverMySQL {
		return fmt.Errorf("invalid database driver")
	}

	if err := validateClusterDatabase(update.DatabaseName, update.DatabaseUser, update.DatabaseServer); err != nil {
		return err
	}

	if update.DatabaseDSN != nil {
		if _, _, err := clusterDatabaseDSN(*update.DatabaseDSN, 0); err != nil {
			return err
		}
	}

	return nil
}

// validateClusterDatabase checks the database name, user, and server of a cluster options update.
// Empty values are accepted, since they select the defaults.
func validateClusterDatabase(name, user, server *string) error {
	if name != nil && *name != "" && !dsn.ValidIdent(*name) {
		return fmt.Errorf("invalid database name")
	}

	if user != nil && *user != "" && !dsn.ValidIdent(*user) {
		return fmt.Errorf("invalid database user")
	}

	if server != nil && *server != "" && (!dsn.ValidServer(*server) || (&dsn.DSN{Server: *server}).Host() == "") {
		return fmt.Errorf("invalid database server")
	}

	return nil
}

// clusterDatabaseParamRules lists the DSN parameters a cluster instance accepts from the Portal and
// checks their values. The character set is limited to UTF-8.
var clusterDatabaseParamRules = dsn.ParamRules{
	"charset":           dsn.ValidCharset,
	"collation":         dsn.ValidCollation,
	"parseTime":         dsn.IsTrue,
	"interpolateParams": dsn.ValidBool,
	"rejectReadOnly":    dsn.ValidBool,
	"timeout":           dsn.ValidDuration,
	"readTimeout":       dsn.ValidDuration,
	"writeTimeout":      dsn.ValidDuration,
	"maxAllowedPacket":  dsn.ValidPacketSize,
	"tls":               dsn.ValidTLS,
}

// clusterDatabaseDSN validates a MariaDB DSN received from the Portal and returns it rebuilt from its
// user, password, server, name, and accepted parameters, adding missing defaults and the dial timeout
// in seconds. It also returns the names of the parameters it dropped. An empty DSN is returned as is.
func clusterDatabaseDSN(s string, timeout int) (result string, dropped []string, err error) {
	if s == "" {
		return "", nil, nil
	}

	d := dsn.Parse(s)

	if d.Driver != dsn.DriverMySQL || d.Net != "tcp" || d.Name == "" || d.User == "" || d.Host() == "" {
		return "", nil, fmt.Errorf("invalid database dsn")
	}

	if err = validateClusterDatabase(&d.Name, &d.User, &d.Server); err != nil {
		return "", nil, err
	}

	if d.Params, dropped, err = dsn.FilterParams(d.Params, clusterDatabaseParamRules); err != nil {
		return "", nil, fmt.Errorf("invalid database dsn")
	}

	// A character set and collation must match, so neither default is added if the Portal sets one.
	defaults := fmt.Sprint(dsn.Params[dsn.DriverMySQL])

	if dsn.HasParam(d.Params, "charset") || dsn.HasParam(d.Params, "collation") {
		defaults = "parseTime=true"
	}

	d.Params = dsn.MergeParams(d.Params, fmt.Sprintf("%s&timeout=%ds", defaults, timeout))

	return d.MySQL(), dropped, nil
}

// ClusterDomain returns the cluster DOMAIN (lowercase DNS name; 1–63 chars).
func (c *Config) ClusterDomain() string {
	if c.options.ClusterDomain != "" {
		return strings.ToLower(c.options.ClusterDomain)
	}

	if _, d, found := c.deriveNodeNameAndDomainFromHttpHost(); found && d != "" {
		return d
	}

	// Attempt to derive from system configuration when not explicitly set.
	if d := dns.GetSystemDomain(); d != "" {
		return d
	}

	return ""
}

// ClusterCIDR returns the configured cluster CIDR used for IP-based allowances.
func (c *Config) ClusterCIDR() string {
	return strings.TrimSpace(c.options.ClusterCIDR)
}

// ClusterUUID returns a stable UUIDv4 that uniquely identifies the Portal.
// Precedence: env PHOTOPRISM_CLUSTER_UUID -> options.yml (ClusterUUID) -> auto-generate and persist.
func (c *Config) ClusterUUID() string {
	// Return if the configured cluster UUID is not in the expected format.
	if !rnd.IsUUID(c.options.ClusterUUID) {
		return ""
	}

	// Respect explicit CLI value if provided.
	if c.cliCtx != nil && c.cliCtx.IsSet("cluster-uuid") {
		return c.options.ClusterUUID
	}

	return c.options.ClusterUUID
}

// Portal returns true if the configured node type is "portal".
func (c *Config) Portal() bool {
	return c.NodeRole() == cluster.RolePortal
}

// ClusterAllowGroups returns the normalized group identifiers admitted to this
// instance for Portal cluster admission, including the keys of
// ClusterAllowGroupRoles so a role mapping alone admits its groups.
func (c *Config) ClusterAllowGroups() []string {
	seen := make(map[string]struct{})
	result := make([]string, 0, len(c.options.ClusterAllowGroups))

	add := func(id string) {
		if n := normalizeGroupID(id); n != "" {
			if _, dup := seen[n]; !dup {
				seen[n] = struct{}{}
				result = append(result, n)
			}
		}
	}

	for _, entry := range c.options.ClusterAllowGroups {
		for _, id := range splitGroupList(entry) {
			add(id)
		}
	}

	// Role-map keys join the admitted set in sorted order for stable output.
	roles := c.ClusterAllowGroupRoles()
	keys := make([]string, 0, len(roles))

	for group := range roles {
		keys = append(keys, group)
	}

	sort.Strings(keys)

	for _, group := range keys {
		add(group)
	}

	if len(result) == 0 {
		return nil
	}

	return result
}

// ClusterAllowGroupRoles maps normalized group identifiers to the role granted on Portal admission,
// from comma- or whitespace-separated GROUP=ROLE pairs. The last role of a group applies, except for
// default, which never replaces a specific one. The validation does not depend on the edition role
// table, so it also works during early bootstrap.
func (c *Config) ClusterAllowGroupRoles() map[string]string {
	if len(c.options.ClusterAllowGroupRoles) == 0 {
		return nil
	}

	result := make(map[string]string, len(c.options.ClusterAllowGroupRoles))

	for _, entry := range c.options.ClusterAllowGroupRoles {
		for _, pair := range splitGroupList(entry) {
			group, roleName, ok := parseGroupRolePair(pair)

			if !ok {
				continue
			}

			role, valid := acl.DeclaredGroupRole(roleName)

			if !valid {
				continue
			} else if result[group] != "" && role == acl.RoleDefault {
				continue
			}

			result[group] = role.String()
		}
	}

	if len(result) == 0 {
		return nil
	}

	return result
}

// ClusterGroupConfig returns the group admission config that the instance declares to the Portal.
// Groups with the role default are only returned in defaults, also if they are listed as allowed
// groups, as a Portal that does not know the role ignores that field.
func (c *Config) ClusterGroupConfig() (groups []string, roles map[string]string, defaults []string) {
	declared := c.ClusterAllowGroupRoles()

	for _, group := range c.ClusterAllowGroups() {
		role := declared[group]

		if role == acl.RoleDefault.String() {
			defaults = append(defaults, group)
			continue
		}

		groups = append(groups, group)

		if role == "" {
			continue
		} else if roles == nil {
			roles = make(map[string]string, len(declared))
		}

		roles[group] = role
	}

	return groups, roles, defaults
}

// ClusterGroupsFullView reports whether the Portal should send the user's full
// group set to this instance instead of only the contributing groups.
func (c *Config) ClusterGroupsFullView() bool {
	return c.options.ClusterGroupsFullView
}

// splitGroupList splits a raw option entry into group identifiers, accepting
// comma- and whitespace-separated lists.
func splitGroupList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})
}

// parseGroupRolePair splits a single GROUP=ROLE (or GROUP:ROLE) pair, returning
// the normalized group id and the raw role string. ok is false for a malformed
// pair (missing separator, empty group, or empty role).
func parseGroupRolePair(pair string) (group, role string, ok bool) {
	sep := strings.IndexAny(pair, "=:")
	if sep < 1 || sep >= len(pair)-1 {
		return "", "", false
	}
	group = normalizeGroupID(pair[:sep])
	role = strings.TrimSpace(pair[sep+1:])
	return group, role, group != "" && role != ""
}

// PortalOIDCIssuer returns the issuer URL advertised by the Portal's OIDC OP
// (discovery doc, ID tokens, userinfo). Falls back to SiteUrl when the
// `PHOTOPRISM_PORTAL_OIDC_ISSUER` override is unset.
func (c *Config) PortalOIDCIssuer() string {
	if iss := strings.TrimSpace(c.options.PortalOIDCIssuer); iss != "" {
		return iss
	}
	return c.SiteUrl()
}

// portalOIDCIssuerProblem returns why the issuer is not an https URL with a host and without user info,
// query and fragment, as OIDC requires, or an empty string if it is one.
func portalOIDCIssuerProblem(iss string) string {
	u, err := urlpkg.Parse(iss)

	switch {
	case err != nil:
		return "cannot be parsed"
	case u.Scheme != "https" || u.Hostname() == "":
		return "is not an https URL"
	case u.User != nil:
		return "has user info"
	case u.RawQuery != "" || u.ForceQuery:
		return "has a query"
	case strings.Contains(iss, "#"):
		return "has a fragment"
	}

	return ""
}

// ValidOIDCIssuer returns the trimmed issuer, and true if it is an https URL with a host and without user info,
// query and fragment. A trailing slash is neither added nor removed, since issuers are compared exactly.
func ValidOIDCIssuer(iss string) (string, bool) {
	trimmed := strings.TrimSpace(iss)

	return trimmed, portalOIDCIssuerProblem(trimmed) == ""
}

// ClusterOIDCIssuer returns the issuer the Portal reported when this node registered, or an empty string if none
// that can be used is saved. PortalOIDCIssuer is the one a Portal advertises itself.
func (c *Config) ClusterOIDCIssuer() string {
	if iss, ok := ValidOIDCIssuer(c.options.ClusterOIDCIssuer); ok {
		return iss
	}

	return ""
}

// SetClusterOIDCIssuer updates the issuer reported by the Portal and reports whether it was accepted. An issuer
// that cannot be used is ignored with a warning, and an empty one clears it.
func (c *Config) SetClusterOIDCIssuer(iss string) bool {
	if c == nil || c.options == nil {
		return false
	}

	trimmed := strings.TrimSpace(iss)

	if problem := portalOIDCIssuerProblem(trimmed); problem != "" && trimmed != "" {
		event.SystemWarn([]string{"config", "cluster", "ignored OIDC issuer %s, which %s, check the site URL and OIDC issuer of the portal"}, clean.LogUri(cluster.RedactedConfiguredUrl(trimmed)), problem)
		return false
	}

	c.options.ClusterOIDCIssuer = trimmed

	return true
}

// reportPortalOIDCIssuer warns a Portal at startup if its issuer override is not OIDC compliant; the
// value is still used as written.
func (c *Config) reportPortalOIDCIssuer() {
	if !c.Portal() {
		return
	}

	iss := strings.TrimSpace(c.options.PortalOIDCIssuer)

	if iss == "" {
		return
	}

	if problem := portalOIDCIssuerProblem(iss); problem != "" {
		event.SystemWarn([]string{"config", "portal-oidc-issuer", "%s %s, so instances may refuse it"}, clean.LogUri(cluster.RedactedUserinfo(iss)), problem)
	}
}

// portalOIDCTTLBounds are the configurable lower / upper bounds for the
// Portal OIDC OP token and code TTLs. Going below the floor would push
// past the recommended single-request window for an interactive login;
// going above the ceiling weakens the security posture of the OP.
const (
	portalOIDCTTLMin     = 60
	portalOIDCTTLMax     = 900
	portalOIDCCodeTTLMin = 30
	portalOIDCCodeTTLMax = 300
)

// PortalOIDCTTL returns the configured access-token / ID-token lifetime for
// the Portal OIDC OP, clamped to a safe range. Defaults to 300 seconds and
// caps at 900.
func (c *Config) PortalOIDCTTL() time.Duration {
	return clampDurationSeconds(c.options.PortalOIDCTTL, portalOIDCTTLMin, portalOIDCTTLMax, 300)
}

// PortalOIDCCodeTTL returns the authorization-code lifetime for the Portal
// OIDC OP. Defaults to 60 seconds and caps at 300.
func (c *Config) PortalOIDCCodeTTL() time.Duration {
	return clampDurationSeconds(c.options.PortalOIDCCodeTTL, portalOIDCCodeTTLMin, portalOIDCCodeTTLMax, 60)
}

// PortalOIDCDefaultPolicyChooser reports whether the Portal OIDC OP should
// route multi-instance logins through the chooser (default), as opposed to
// `direct` which always honors the requested client_id without prompting.
func (c *Config) PortalOIDCDefaultPolicyChooser() bool {
	switch strings.ToLower(strings.TrimSpace(c.options.PortalOIDCDefaultPolicy)) {
	case "direct":
		return false
	default:
		return true
	}
}

// clampDurationSeconds returns the configured value clamped to [min, max].
// A zero or negative configured value falls back to `def`.
func clampDurationSeconds(value, minSec, maxSec, defSec int) time.Duration {
	v := value
	if v <= 0 {
		v = defSec
	}
	if v < minSec {
		v = minSec
	}
	if v > maxSec {
		v = maxSec
	}
	return time.Duration(v) * time.Second
}

// PortalUrl returns the URL of the cluster management portal server, if configured. Variables are
// expanded on each call without changing the configured value, so the result follows the cluster domain.
func (c *Config) PortalUrl() string {
	if c.options.PortalUrl == "" {
		return ""
	}

	d := c.ClusterDomain()

	// Return empty string if default and there's no cluster domain configured.
	if d == "" && c.options.PortalUrl == DefaultPortalUrl {
		return ""
	}

	// Replace variables with the configured cluster domain.
	return ExpandVars(c.options.PortalUrl, map[string]string{
		"cluster-domain":            d,
		"CLUSTER_DOMAIN":            d,
		"PHOTOPRISM_CLUSTER_DOMAIN": d,
	})
}

// PortalProxy reports whether portal proxy routing is enabled on this node.
func (c *Config) PortalProxy() bool {
	return c.Portal() && c.options.PortalProxy
}

// PortalProxyUri returns the configured URI value for portal proxy routing.
func (c *Config) PortalProxyUri() string {
	if uri := strings.TrimSpace(c.options.PortalProxyUri); uri != "" {
		return uri
	}

	return proxy.DefaultPathPrefix
}

// PortalConfigPath returns the path to the default configuration for cluster portals.
func (c *Config) PortalConfigPath() string {
	return filepath.Join(c.ConfigPath(), fs.PortalDir)
}

// PortalThemePath returns the path to the theme files for cluster portals to use.
func (c *Config) PortalThemePath() string {
	themeDir := filepath.Join(c.PortalConfigPath(), fs.ThemeDir)

	if fs.PathExists(themeDir) && fs.FileExists(filepath.Join(themeDir, fs.AppJsFile)) {
		return themeDir
	}

	// Fallback to the default theme directory in the main config path.
	return c.ThemePath()
}

// NodeConfigPath returns the path to the default configuration for cluster nodes.
func (c *Config) NodeConfigPath() string {
	return filepath.Join(c.ConfigPath(), fs.NodeDir)
}

// NodeThemePath returns the path to the theme files for cluster nodes to use.
func (c *Config) NodeThemePath() string {
	return filepath.Join(c.NodeConfigPath(), fs.ThemeDir)
}

// NodeThemeVersion returns the version to the theme files of the cluster node.
func (c *Config) NodeThemeVersion() string {
	if version, err := theme.DetectVersion(c.NodeThemePath()); err == nil {
		return version
	}

	return ""
}

// JoinToken returns the portal join token used when registering nodes. It
// lazily loads the token from disk (or generates a new one) and caches it in
// memory. Example format: k9sEFe6-A7gt6zqm-gY9gFh0.
func (c *Config) JoinToken() string {
	// Read token from config options (memory).
	if rnd.IsJoinToken(c.options.JoinToken, false) {
		return c.options.JoinToken
	}

	// Read token from file if possible. Uses a cache to reduce I/O.
	if fileName := c.JoinTokenFile(); fileName != "" {
		if c.cache == nil {
			// Skip cache lookup.
		} else if s, hit := c.cache.Get(fileName); hit && s != nil {
			return s.(string)
		}

		if fs.FileExistsNotEmpty(fileName) {
			if b, err := os.ReadFile(fileName); err != nil || len(b) == 0 { //nolint:gosec // path derived from config directory
				event.SystemWarn([]string{"config", "cluster join token", "read %s", "%s"}, clean.Log(fileName), clean.ErrorFull(err))
			} else if s := strings.TrimSpace(string(b)); rnd.IsJoinToken(s, false) {
				if c.cache != nil {
					c.cache.SetDefault(fileName, s)
				}
				return s
			} else {
				// IsJoinToken checks the format, not only the length, so do not claim the value is too short.
				event.SystemWarn([]string{"config", "cluster join token", "read %s", "invalid value"}, clean.Log(fileName))
			}
		}
	}

	// Do not proceed with generating a token on nodes.
	if !c.Portal() {
		return ""
	} else if token, _, err := c.SaveJoinToken(""); err != nil {
		event.SystemError([]string{"config", "cluster join token", "%s"}, clean.ErrorFull(err))
		return ""
	} else {
		return token
	}
}

// SaveJoinToken writes a fresh portal join token to disk and updates the
// in-memory value. When customToken is provided it must already be valid.
func (c *Config) SaveJoinToken(customToken string) (token string, fileName string, err error) {
	fileName = c.JoinTokenFile()

	if fileName == "" {
		return "", "", fmt.Errorf("invalid cluster join token path")
	}

	dir := filepath.Dir(fileName)
	if dir == "" {
		return "", "", fmt.Errorf("invalid cluster secrets directory")
	}

	if customToken != "" {
		if !rnd.IsJoinToken(customToken, false) {
			return "", "", fmt.Errorf("insecure custom cluster join token specified")
		}
		token = customToken
	} else {
		token = rnd.JoinToken()
		if !rnd.IsJoinToken(token, true) {
			return "", "", fmt.Errorf("invalid cluster join token generated")
		}
	}

	// Create secret directory.
	if err = fs.MkdirAll(dir); err != nil {
		// Use memory to store join token if directory is not writable.
		c.options.JoinToken = token
		return "", "", fmt.Errorf("could not create cluster secrets path (%w)", err)
	}

	// Write secret to file.
	if err = fs.WriteFile(fileName, []byte(token), fs.ModeSecretFile); err != nil {
		// Use memory to store join token if file is not writable.
		c.options.JoinToken = token
		return "", "", fmt.Errorf("could not write cluster join token (%w)", err)
	}

	// Use an in-memory cache with a
	// short TTL to cache the token.
	if c.cache != nil {
		c.cache.SetDefault(fileName, token)
		c.options.JoinToken = ""
	} else {
		// Store token in Options
		// if cache is unavailable.
		c.options.JoinToken = token
	}

	return token, fileName, nil
}

// clearJoinTokenFileCache invalidates the cached join token file cache.
func (c *Config) clearJoinTokenFileCache() {
	if c.cache != nil {
		c.cache.Delete(c.JoinTokenFile())
	}
}

// JoinTokenFile returns the path where the portal join token is stored for the
// active configuration (portal nodes use config/portal/secrets/join_token,
// regular nodes use config/node/secrets/join_token).
func (c *Config) JoinTokenFile() string {
	if c.Portal() {
		return c.PortalJoinTokenFile()
	}

	return c.NodeJoinTokenFile()
}

// PortalJoinTokenFile returns the filepath where the portal cluster join token is stored.
func (c *Config) PortalJoinTokenFile() string {
	if filePath := FlagFilePath("JOIN_TOKEN"); filePath != "" {
		return filePath
	}

	return filepath.Join(c.PortalConfigPath(), fs.SecretsDir, fs.JoinTokenFile)

}

// NodeJoinTokenFile returns the filepath where the node cluster join token is stored.
func (c *Config) NodeJoinTokenFile() string {
	if filePath := FlagFilePath("JOIN_TOKEN"); filePath != "" {
		return filePath
	}

	return filepath.Join(c.NodeConfigPath(), fs.SecretsDir, fs.JoinTokenFile)
}

// deriveNodeNameAndDomainFromHttpHost attempts to derive cluster host and
// domain name from the site URL without overriding explicit node-name values.
func (c *Config) deriveNodeNameAndDomainFromHttpHost() (hostName, domainName string, found bool) {
	if fqdn := c.SiteDomain(); fqdn != "" && !header.IsIP(fqdn) {
		hostName, domainName, found = strings.Cut(fqdn, ".")
		if hostName = clean.DNSLabel(hostName); found && dns.IsLabel(hostName) && dns.IsDomain(domainName) {
			if clean.DNSLabel(c.options.NodeName) == "" {
				c.options.NodeName = hostName
			}
			if c.options.ClusterDomain == "" {
				c.options.ClusterDomain = strings.ToLower(domainName)
			}
			return hostName, strings.ToLower(domainName), found
		}
	}

	return "", "", false
}

// NodeName returns the cluster node NAME (unique in cluster domain; [a-z0-9-]{1,32}).
func (c *Config) NodeName() string {
	if n := clean.DNSLabel(c.options.NodeName); n != "" {
		return n
	}

	if h, _, found := c.deriveNodeNameAndDomainFromHttpHost(); found && h != "" {
		return h
	}

	// Default: portal nodes → "portal".
	if c.Portal() {
		return "portal"
	}

	// Instances/services: derive from hostname via DNSLabel normalization.
	if hn, _ := dns.GetHostname(); hn != "" {
		if cand := clean.DNSLabel(hn); cand != "" {
			return cand
		}
	}

	// Fallback to a stable short identifier
	s := c.SerialChecksum()
	return "node-" + s
}

// NodeRole returns the cluster node role (portal, instance, or service).
func (c *Config) NodeRole() string {
	if c.Edition() == Portal {
		c.options.NodeRole = cluster.RolePortal
		return c.options.NodeRole
	}

	switch role := cluster.NormalizeNodeRole(c.options.NodeRole); role {
	case cluster.RoleInstance, cluster.RoleService:
		return role
	default:
		return DefaultNodeRole
	}
}

// NodeUUID returns the UUID (v7) that identifies this node.
func (c *Config) NodeUUID() string {
	if c.options.NodeUUID != "" {
		return c.options.NodeUUID
	}

	// Generate, persist, and cache a UUIDv7 if still empty.
	uuid := rnd.UUIDv7()
	c.options.NodeUUID = uuid

	if err := c.SaveNodeUUID(uuid); err != nil {
		event.SystemWarn([]string{"config", "cluster", "could not save node UUID", "%s"}, clean.ErrorFull(err))
	}

	return uuid
}

// NodeClientID returns the OAuth client ID registered with the portal (auto-assigned via join token).
func (c *Config) NodeClientID() string {
	return clean.ID(c.options.NodeClientID)
}

// NodeClientSecret returns the node OAuth client secret. It prefers the
// dedicated secret file to avoid stale inline values from options.yml, and
// falls back to inline/env/flag values when no file is available.
func (c *Config) NodeClientSecret() string {
	fileName := c.NodeClientSecretFile()

	if fileName != "" {
		if b, err := os.ReadFile(fileName); err == nil && len(b) > 0 { //nolint:gosec // path derived from config directory
			// Do not cache the value. Always read from the disk to ensure
			// that updates from other processes are observed.
			return string(b)
		}

		if _, err := os.Stat(fileName); os.IsNotExist(err) {
			event.SystemDebug([]string{"config", "node client secret", "%s", "not found"}, clean.Log(fileName))
		} else if err != nil {
			event.SystemWarn([]string{"config", "node client secret", "read %s", "%s"}, clean.Log(fileName), clean.ErrorFull(err))
		}
	}

	if c.options.NodeClientSecret != "" {
		// Keep support for manual troubleshooting/failover via flags/env/options.
		return c.options.NodeClientSecret
	}

	return ""
}

// SaveNodeClientSecret stores a new node client secret on disk and updates the
// in-memory value. The secret must already pass rnd.IsClientSecret.
func (c *Config) SaveNodeClientSecret(clientSecret string) (fileName string, err error) {
	fileName = c.NodeClientSecretFile()

	if !rnd.IsClientSecret(clientSecret) {
		return fileName, errors.New("invalid node client secret")
	}

	dir := filepath.Dir(fileName)
	if fileName == "" || dir == "" {
		return fileName, fmt.Errorf("invalid node client secret filename %s", clean.Log(fileName))
	}

	// Create secret directory.
	if err = fs.MkdirAll(dir); err != nil {
		// Use memory to store client secret if directory is not writable.
		c.options.NodeClientSecret = clientSecret
		return fileName, fmt.Errorf("could not create node secrets path (%w)", err)
	}

	// Write secret to file.
	if err = fs.WriteFile(fileName, []byte(clientSecret), fs.ModeSecretFile); err != nil {
		// Use memory to store client secret if file is not writable.
		c.options.NodeClientSecret = clientSecret
		return "", fmt.Errorf("could not write node client secret (%w)", err)
	}

	c.options.NodeClientSecret = ""

	return fileName, nil
}

// NodeClientSecretFile returns the path holding the node client secret (defaults
// to config/node/secrets/client_secret unless overridden via *_FILE).
func (c *Config) NodeClientSecretFile() string {
	if filePath := FlagFilePath("NODE_CLIENT_SECRET"); filePath != "" {
		return filePath
	}

	return filepath.Join(c.NodeConfigPath(), fs.SecretsDir, fs.ClientSecretFile)
}

// JWKSUrl returns the JWKS endpoint for portal-issued JWTs, or an empty string if it is not set or cannot be
// used. Nodes save the URL of the portal's register response, which replaces one set by flag or environment.
func (c *Config) JWKSUrl() string {
	if v, ok := validJWKSUrl(c.options.JWKSUrl); ok {
		return v
	}

	return ""
}

// validJWKSUrl returns the trimmed URL, and true if it has an http or https scheme and a host.
func validJWKSUrl(url string) (string, bool) {
	trimmed := strings.TrimSpace(url)
	u, err := urlpkg.Parse(trimmed)

	return trimmed, err == nil && (u.Scheme == scheme.Http || u.Scheme == scheme.Https) && u.Hostname() != ""
}

// validClusterURL returns the trimmed URL and true when it is an absolute
// HTTPS URL, or an HTTP URL on a loopback host; an empty input is valid and
// returns the empty string.
func validClusterURL(url string) (string, bool) {
	trimmed := strings.TrimSpace(url)
	if trimmed == "" {
		return "", true
	}

	parsed, err := urlpkg.Parse(trimmed)
	if err != nil || parsed == nil || parsed.Scheme == "" || parsed.Host == "" {
		return trimmed, false
	}

	switch strings.ToLower(parsed.Scheme) {
	case "https":
		return trimmed, true
	case "http":
		return trimmed, dns.IsLoopbackHost(parsed.Hostname())
	default:
		return trimmed, false
	}
}

// SetJWKSUrl updates the JWKS endpoint for portal-issued JWTs and reports whether it was accepted. A URL that
// cannot be used is ignored with a warning, and an empty one clears the endpoint.
func (c *Config) SetJWKSUrl(url string) bool {
	if c == nil || c.options == nil {
		return false
	}

	trimmed, ok := validJWKSUrl(url)

	if !ok && trimmed != "" {
		event.SystemWarn([]string{"config", "cluster", "ignored JWKS URL %s, which is not a valid http(s) URL with a host, check the site URL of the portal"}, clean.LogUri(cluster.RedactedConfiguredUrl(trimmed)))
		return false
	}

	c.options.JWKSUrl = trimmed

	return true
}

// PortalLoginUrl returns the browser-facing Portal login page URL. Nodes
// persist it from the Portal's register response, which derives it from the
// Portal's SiteUrl and login route; the frontend uses it to land cluster
// sign-outs on the Portal login instead of re-initiating the instance OIDC
// roundtrip with a pinned return_to. Stored values are re-validated on read,
// so an invalid or stale URL (e.g. from a hand-edited options.yml or env)
// never becomes a browser redirect target.
func (c *Config) PortalLoginUrl() string {
	if v, ok := validClusterURL(c.options.PortalLoginUrl); ok {
		return v
	}

	return ""
}

// SetPortalLoginUrl updates the browser-facing Portal login page URL
// (HTTPS, or HTTP for loopback hosts only).
func (c *Config) SetPortalLoginUrl(url string) {
	if c == nil || c.options == nil {
		return
	}

	trimmed, ok := validClusterURL(url)
	if !ok {
		event.SystemWarn([]string{"config", "cluster", "rejecting portal login URL %s (must be https, or http on loopback)"}, clean.LogUri(cluster.RedactedConfiguredUrl(trimmed)))
		return
	}

	c.options.PortalLoginUrl = trimmed
}

// JWKSCacheTTL returns the JWKS cache lifetime in seconds (default 300, max 3600).
func (c *Config) JWKSCacheTTL() int {
	if c.options.JWKSCacheTTL <= 0 {
		return 300
	}
	if c.options.JWKSCacheTTL > 3600 {
		return 3600
	}
	return c.options.JWKSCacheTTL
}

// JWTLeeway returns the permitted clock skew in seconds (default 60, max 300).
func (c *Config) JWTLeeway() int {
	if c.options.JWTLeeway <= 0 {
		return 60
	}
	if c.options.JWTLeeway > 300 {
		return 300
	}
	return c.options.JWTLeeway
}

// JWTRotateDays returns the portal signing key lifetime in days, 0 when scheduled rotation
// is off. Use a negative value to disable it everywhere: ApplyCliContext reads a zero from
// defaults.yml as unset, so 0 only disables from a flag, an env var, or options.yml.
func (c *Config) JWTRotateDays() int {
	if c.options.JWTRotateDays < 0 {
		return 0
	}

	return c.options.JWTRotateDays
}

// JWTAllowedScopes returns an optional allow-list of accepted JWT scopes.
func (c *Config) JWTAllowedScopes() list.Attr {
	if s := strings.TrimSpace(c.options.JWTScope); s != "" {
		parsed := list.ParseAttr(strings.ToLower(s))
		if len(parsed) > 0 {
			return parsed
		}
	}

	return list.ParseAttr(DefaultJWTAllowedScopes)
}

// AdvertiseUrl returns the advertised node URL for intra-cluster calls (scheme://host[:port]).
// Portal validation permits HTTP and HTTPS to support internal cluster traffic.
func (c *Config) AdvertiseUrl() string {
	if c.options.AdvertiseUrl != "" {
		return strings.TrimRight(c.options.AdvertiseUrl, "/") + "/"
	}
	// Derive from cluster domain and node name if available; otherwise fall back to SiteUrl().
	if d := c.ClusterDomain(); d != "" {
		if n := c.NodeName(); n != "" && dns.IsLabel(n) {
			return "https://" + n + "." + d + "/"
		}
	}
	return c.SiteUrl()
}

// SaveClusterUUID writes or updates the ClusterUUID key in options.yml without
// touching unrelated keys. Creates the file and directories if needed.
func (c *Config) SaveClusterUUID(uuid string) error {
	if !rnd.IsUUID(uuid) {
		return errors.New("invalid cluster UUID")
	}

	update := cluster.OptionsUpdate{}
	update.SetClusterUUID(uuid)

	_, err := c.SaveClusterOptionsUpdate(update)
	return err
}

// SaveNodeUUID writes or updates the NodeUUID key in options.yml without touching unrelated keys.
func (c *Config) SaveNodeUUID(uuid string) error {
	if !rnd.IsUUID(uuid) {
		return errors.New("invalid node UUID")
	}

	update := cluster.OptionsUpdate{}
	update.SetNodeUUID(uuid)

	_, err := c.SaveClusterOptionsUpdate(update)
	return err
}
