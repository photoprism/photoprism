package config

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/service/cluster"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

const (
	// OidcDefaultProviderName is the default display name for the built-in OIDC provider.
	OidcDefaultProviderName = "OpenID"
	// OidcDefaultProviderIcon is the default icon path for the built-in OIDC provider.
	OidcDefaultProviderIcon = "img/oidc.svg"
	// OidcLoginUri is the login endpoint path for OIDC.
	OidcLoginUri = ApiUri + "/oidc/login"
	// OidcRedirectUri is the callback endpoint path for OIDC.
	OidcRedirectUri = ApiUri + "/oidc/redirect"
)

// ClusterOIDC reports whether a cluster instance should use the Portal as its OIDC
// login provider, deriving the OIDC RP credentials from the node client
// (PHOTOPRISM_CLUSTER_OIDC). Explicit PHOTOPRISM_OIDC_CLIENT / _SECRET win.
func (c *Config) ClusterOIDC() bool {
	return c.options.ClusterOIDC
}

// OIDCPortal reports whether the OIDC RP client is the node client of a cluster instance, so that
// its issuer is the Portal that issued it.
func (c *Config) OIDCPortal() bool {
	if c == nil || c.options == nil {
		return false
	}

	id := strings.TrimSpace(c.OIDCClient())

	return id != "" && id == c.NodeClientID()
}

// OIDCEnabled checks if sign-on via OpenID Connect (OIDC) is fully configured and enabled.
func (c *Config) OIDCEnabled() bool {
	switch {
	case c.options.DisableOIDC:
		return false
	case !c.SiteHttps():
		// Site URL must start with "https://".
		return false
	case !strings.HasPrefix(c.options.OIDCUri, "https://"):
		// OIDC provider URI must start with "https://".
		return false
	}

	return c.options.OIDCClient != "" && c.options.OIDCSecret != ""
}

// OIDCUri returns the OpenID Connect provider URI as *url.URL for single sign-on via OIDC.
func (c *Config) OIDCUri() *url.URL {
	if uri := c.options.OIDCUri; uri == "" {
		return &url.URL{}
	} else if result, err := url.Parse(uri); err != nil {
		event.SystemWarn([]string{"oidc", "provider uri", "%s", "cannot be parsed"}, clean.LogUri(cluster.RedactedUserinfo(uri)))
		return &url.URL{}
	} else if result.Scheme == "https" {
		return result
	} else {
		event.SystemWarn([]string{"oidc", "provider uri", "%s", "insecure or unsupported"}, clean.LogUri(cluster.RedactedUserinfo(uri)))
		return &url.URL{}
	}
}

// OIDCClient returns the Client ID for single sign-on via OIDC.
func (c *Config) OIDCClient() string {
	return c.options.OIDCClient
}

// OIDCSecret returns the Client Secret for single sign-on via OIDC.
func (c *Config) OIDCSecret() string {
	// Try to read secret from file if c.options.OIDCSecret is not set.
	if c.options.OIDCSecret != "" {
		return clean.Password(c.options.OIDCSecret)
	} else if fileName := FlagFilePath("OIDC_SECRET"); fileName == "" {
		// No secret set, this is not an error.
		return ""
	} else if b, err := os.ReadFile(fileName); err != nil || len(b) == 0 { //nolint:gosec // path derived from config directory
		event.SystemWarn([]string{"oidc", "client secret", "read %s", "%s"}, clean.Log(fileName), clean.ErrorFull(err))
		return ""
	} else {
		return clean.Password(string(b))
	}
}

// SetOIDCUri sets the OIDC provider URI in memory, e.g. when a cluster instance
// defaults it to the Portal issuer during bootstrap.
func (c *Config) SetOIDCUri(value string) {
	if c == nil || c.options == nil {
		return
	}
	c.options.OIDCUri = strings.TrimSpace(value)
}

// SetOIDCClient sets the OIDC RP Client ID in memory, e.g. when a cluster
// instance derives it from the node client credentials during bootstrap.
func (c *Config) SetOIDCClient(value string) {
	if c == nil || c.options == nil {
		return
	}
	c.options.OIDCClient = strings.TrimSpace(value)
}

// SetOIDCSecret sets the OIDC RP Client Secret in memory, e.g. when a cluster
// instance derives it from the node client credentials during bootstrap.
func (c *Config) SetOIDCSecret(value string) {
	if c == nil || c.options == nil {
		return
	}
	c.options.OIDCSecret = value
}

// OIDCIssuerOnSiteDomain reports whether the configured OIDC issuer is served from
// this node's own site host (a shared-domain Portal OP). The OP session cookie is
// host-only to that domain, so this gates whether an instance can clear it on
// logout. It compares the site host, not PortalUrl (which may be a loopback).
func (c *Config) OIDCIssuerOnSiteDomain() bool {
	issuer := c.OIDCUri()
	if issuer == nil || issuer.Hostname() == "" {
		return false
	}

	return strings.EqualFold(issuer.Hostname(), c.SiteDomain())
}

// OIDCScopes returns the user information scopes for single sign-on via OIDC.
func (c *Config) OIDCScopes() string {
	if c.options.OIDCScopes == "" {
		return authn.OidcDefaultScopes
	}

	return c.options.OIDCScopes
}

// OIDCPrompt returns the OpenID Connect "prompt" parameter sent on the authorization
// request (e.g. login or select_account); empty preserves the provider's default
// single sign-on behavior. Unsupported values are dropped when the client is built.
func (c *Config) OIDCPrompt() string {
	return strings.TrimSpace(c.options.OIDCPrompt)
}

// OIDCProvider returns the OIDC provider name.
func (c *Config) OIDCProvider() string {
	if c.options.OIDCProvider == "" {
		return OidcDefaultProviderName
	}

	return c.options.OIDCProvider
}

// OIDCIcon returns the OIDC provider icon URI.
func (c *Config) OIDCIcon() string {
	if c.options.OIDCIcon != "" {
		if themeIcon := filepath.Join(c.ThemePath(), c.options.OIDCIcon); fs.FileExistsNotEmpty(themeIcon) {
			return path.Join(ThemeUri, c.options.OIDCIcon)
		}

		return c.options.OIDCIcon
	}

	return c.StaticAssetUri(OidcDefaultProviderIcon)
}

// OIDCRedirect checks if unauthenticated users should automatically be redirected to the OIDC login page.
func (c *Config) OIDCRedirect() bool {
	return c.options.OIDCRedirect
}

// OIDCRegister checks if new accounts may be created via OIDC.
func (c *Config) OIDCRegister() bool {
	return c.options.OIDCRegister
}

// OIDCLogout checks if signing out should also end the provider session via OpenID
// Connect RP-initiated logout (redirect to the discovered end_session_endpoint).
func (c *Config) OIDCLogout() bool {
	return c.options.OIDCLogout
}

// OIDCUsername returns the preferred username claim for new users signing up via OIDC.
func (c *Config) OIDCUsername() string {
	switch c.options.OIDCUsername {
	case authn.OidcClaimName:
		return authn.OidcClaimName
	case authn.OidcClaimNickname:
		return authn.OidcClaimNickname
	case authn.OidcClaimEmail:
		return authn.OidcClaimEmail
	default:
		return authn.OidcClaimPreferredUsername
	}
}

// OIDCGroupClaim returns the claim name that should contain security group identifiers.
func (c *Config) OIDCGroupClaim() string {
	if claim := strings.TrimSpace(c.options.OIDCGroupClaim); claim != "" {
		return claim
	}

	return "groups"
}

// OIDCGroup returns the normalized list of required groups; empty means no group check.
func (c *Config) OIDCGroup() []string {
	if len(c.options.OIDCGroup) == 0 {
		return nil
	}

	result := make([]string, 0, len(c.options.OIDCGroup))

	for _, g := range c.options.OIDCGroup {
		if n := normalizeGroupID(g); n != "" {
			result = append(result, n)
		}
	}

	return result
}

// OIDCGroupRoles maps normalized group identifiers to roles.
func (c *Config) OIDCGroupRoles() map[string]acl.Role {
	result := make(map[string]acl.Role, len(c.options.OIDCGroupRole))

	for _, entry := range c.options.OIDCGroupRole {
		// splitGroupList tolerates comma- and whitespace-separated pairs, so a
		// single env value with several pairs resolves the same either way.
		for _, pair := range splitGroupList(entry) {
			group, roleName, ok := parseGroupRolePair(pair)

			if !ok {
				continue
			}

			role := acl.ParseRole(roleName)

			// Skip a mapping to a non-federatable role: the Portal operator role
			// cluster_admin and the anonymous visitor role must not be assignable
			// through the IdP group mechanism, even if the directory is compromised.
			if !acl.IsFederatedRole(role) {
				continue
			}

			result[group] = role
		}
	}

	return result
}

// OIDCDomain returns the email domain name for restricted single sign-on via OIDC.
func (c *Config) OIDCDomain() string {
	return clean.Domain(c.options.OIDCDomain)
}

// OIDCInitialRole returns the role of new accounts that a Portal admits without a specific role.
// It is the OIDC default role, or guest if that role is not usable or is admin.
func (c *Config) OIDCInitialRole() acl.Role {
	switch role := c.OIDCRole(); role {
	case acl.RoleNone, acl.RoleAdmin:
		return acl.RoleGuest
	default:
		return role
	}
}

// warnInitialRole warns when an instance starts if groups are mapped to the role default, but the
// configured OIDC role cannot be the initial role of their accounts. Editions register their roles in
// the init stage, so it must not be called before.
func (c *Config) warnInitialRole() {
	if c.Portal() || !c.Starting() || c.StartReport() || c.detachingServer() {
		return
	} else if role := c.OIDCRole(); role != acl.RoleNone && role != acl.RoleAdmin {
		return
	} else if _, _, defaults := c.ClusterGroupConfig(); len(defaults) == 0 {
		return
	}

	event.SystemWarn([]string{"config", "oidc-role %s cannot be used for groups mapped to default, new accounts get the role %s"},
		clean.LogQuote(c.options.OIDCRole), c.OIDCInitialRole().String())
}

// OIDCRole returns the default user role when signing up via OIDC.
func (c *Config) OIDCRole() acl.Role {
	if c.options.OIDCRole == "" {
		return acl.RoleGuest
	}

	// Ignore a configured default role that cannot be federated (cluster_admin /
	// visitor): new OIDC accounts must never be provisioned as a Portal operator
	// or an anonymous visitor.
	if role := acl.UserRoles[clean.Role(c.options.OIDCRole)]; acl.IsFederatedRole(role) {
		return role
	}

	return acl.RoleNone
}

// OIDCWebDAV checks if newly registered accounts should be allowed to use WebDAV if their role allows.
func (c *Config) OIDCWebDAV() bool {
	return c.options.OIDCWebDAV
}

// DisableOIDC checks if single sign-on via OpenID Connect (OIDC) should be disabled.
func (c *Config) DisableOIDC() bool {
	return c.options.DisableOIDC
}

// OIDCLoginUri returns the OIDC login API endpoint URI.
func (c *Config) OIDCLoginUri() string {
	return c.BaseUri(OidcLoginUri)
}

// OIDCRedirectUri returns the OIDC redirect API endpoint URI.
func (c *Config) OIDCRedirectUri() string {
	return c.BaseUri(OidcRedirectUri)
}

// OIDCReport returns the OpenID Connect config values as a table for reporting.
func (c *Config) OIDCReport() (rows [][]string, cols []string) {
	cols = []string{"Name", "Value"}

	rows = [][]string{
		{"oidc-uri", cluster.RedactedOptionUrl(c.OIDCUri().String())},
		{"oidc-client", c.OIDCClient()},
		{"oidc-secret", maskedSecret(c.OIDCSecret())},
		{"oidc-scopes", c.OIDCScopes()},
		{"oidc-prompt", c.OIDCPrompt()},
		{"oidc-provider", c.OIDCProvider()},
		{"oidc-icon", c.OIDCIcon()},
		{"oidc-redirect", fmt.Sprintf("%t", c.OIDCRedirect())},
		{"oidc-register", fmt.Sprintf("%t", c.OIDCRegister())},
		{"oidc-logout", fmt.Sprintf("%t", c.OIDCLogout())},
		{"oidc-username", c.OIDCUsername()},
	}

	if domain := c.OIDCDomain(); domain != "" {
		rows = append(rows, []string{"oidc-domain", domain})
	}

	if claim := c.OIDCGroupClaim(); claim != "" {
		rows = append(rows, []string{"oidc-group-claim", claim})
	}

	if c.OIDCGroupSet() {
		rows = append(rows, []string{"oidc-group", strings.Join(c.OIDCGroup(), ",")})
	}

	if roles := c.OIDCGroupRoles(); len(roles) > 0 {
		pairs := make([]string, 0, len(roles))

		for g, r := range roles {
			pairs = append(pairs, fmt.Sprintf("%s=%s", g, r))
		}

		sort.Strings(pairs)
		rows = append(rows, []string{"oidc-group-role", strings.Join(pairs, ",")})
	}

	rows = append(rows, [][]string{
		{"oidc-role", c.OIDCRole().String()},
		{"oidc-webdav", fmt.Sprintf("%t", c.OIDCWebDAV())},
		{"disable-oidc", fmt.Sprintf("%t", c.DisableOIDC())},
	}...)

	return rows, cols
}

// normalizeGroupID lowercases and sanitizes a group identifier (GUID or name) for comparisons,
// like oidc.NormalizeGroupID.
func normalizeGroupID(id string) string {
	return clean.GroupID(id)
}

// OIDCGroupSet reports whether required groups are configured, including entries that are not
// valid group IDs, so a list that normalizes to nothing still restricts login.
func (c *Config) OIDCGroupSet() bool {
	for _, g := range c.options.OIDCGroup {
		if strings.TrimSpace(g) != "" {
			return true
		}
	}

	return false
}
