package config

import (
	"maps"
	"net/url"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/authn"
)

func TestConfig_OIDCEnabled(t *testing.T) {
	t.Run("DisableForHTTP", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		c.options.SiteUrl = "http://photos.myphotos.com"
		assert.False(t, c.OIDCEnabled())
	})
	t.Run("OIDCDisabled", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		c.options.DisableOIDC = true
		assert.False(t, c.OIDCEnabled())
	})
	t.Run("InvalidOIDCUri", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		c.options.SiteUrl = "https://photos.myphotos.com"
		assert.True(t, c.SiteHttps())
		c.options.OIDCUri = "http://example.com"
		assert.False(t, c.OIDCEnabled())
	})
	t.Run("Enabled", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		c.options.SiteUrl = "https://photos.myphotos.com"
		assert.True(t, c.SiteHttps())
		c.options.OIDCUri = "https://example.com"
		c.options.OIDCClient = "test"
		c.options.OIDCSecret = "test123467"
		assert.True(t, c.OIDCEnabled())
	})
}

func TestConfig_OIDCUri(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.IsType(t, &url.URL{}, c.OIDCUri())
	assert.Equal(t, "", c.OIDCUri().Path)

	c.options.OIDCUri = "test"
	assert.Equal(t, "", c.OIDCUri().String())
	assert.Equal(t, "", c.OIDCUri().Path)

	c.options.OIDCUri = "http://test/"
	assert.Equal(t, "", c.OIDCUri().String())
	assert.Equal(t, "", c.OIDCUri().Path)

	c.options.OIDCUri = "https://test/"
	assert.Equal(t, "https://test/", c.OIDCUri().String())
	assert.Equal(t, "/", c.OIDCUri().Path)

	c.options.OIDCUri = ""
	assert.IsType(t, &url.URL{}, c.OIDCUri())
	assert.Equal(t, "", c.OIDCUri().String())
}

func TestConfig_OIDCUriWarning(t *testing.T) {
	c := NewMinimalTestConfig(t.TempDir())

	for value, want := range map[string]string{ //nolint:gosec // test URLs
		"http://idp.example.com/realm":                         "http://idp.example.com/realm › insecure or unsupported",
		"http://node:s3cret@idp.example.com":                   "http://node:***@idp.example.com › insecure or unsupported",
		"http://idp.example.com/?t=1:2&client_secret=a@s3cret": "http://idp.example.com/?t=1:*** › insecure or unsupported",
		"http://idp.example.com/?client_secret=s3cret":         "http://idp.example.com/?client_secret=*** › insecure or unsupported",
		"https//node:p@s3cret/x@host":                          "https//node:***@host › insecure or unsupported",
		"https://node:s3 cret@idp.example.com":                 "https://node:***@idp.example.com › cannot be parsed",
		"https://node:s3cret/x@host":                           "https://node:***@host › cannot be parsed",
		"https://idp.example.com:abc/":                         "https://idp.example.com:abc/ › cannot be parsed",
	} {
		c.options.OIDCUri = value

		out := captureSystemLog(t, func() { assert.Empty(t, c.OIDCUri().String(), value) })
		assert.Contains(t, out, "oidc: provider uri › "+want)
		assert.NotContains(t, out, "s3")
	}

	// A valid value is used as configured and not reported.
	c.options.OIDCUri = "https://node:s3cret@idp.example.com/realm"
	assert.Empty(t, captureSystemLog(t, func() { assert.Equal(t, c.options.OIDCUri, c.OIDCUri().String()) }))
}

func TestConfig_OIDCClient(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "", c.OIDCClient())
}

func TestConfig_SetOIDCClient(t *testing.T) {
	c := NewConfig(CliTestContext())
	c.SetOIDCClient("  cs5cpu17n6gj2qo5  ")
	assert.Equal(t, "cs5cpu17n6gj2qo5", c.OIDCClient())
	c.SetOIDCClient("")
	assert.Equal(t, "", c.OIDCClient())
}

func TestConfig_SetOIDCSecret(t *testing.T) {
	c := NewConfig(CliTestContext())
	c.SetOIDCSecret("topsecret123456")
	assert.Equal(t, "topsecret123456", c.OIDCSecret())
	c.SetOIDCSecret("")
	assert.Equal(t, "", c.OIDCSecret())
}

func TestConfig_SetOIDCUri(t *testing.T) {
	c := NewConfig(CliTestContext())
	c.SetOIDCUri("  https://app.localssl.dev/  ")
	assert.Equal(t, "https://app.localssl.dev/", c.OIDCUri().String())
	c.SetOIDCUri("")
	assert.Equal(t, "", c.OIDCUri().String())
}

func TestConfig_ClusterOIDC(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.False(t, c.ClusterOIDC())
	c.options.ClusterOIDC = true
	assert.True(t, c.ClusterOIDC())
}

func TestConfig_OIDCPortal(t *testing.T) {
	t.Run("NodeClient", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		c.options.ClusterOIDC = true
		c.options.NodeClientID = "cs5gfen1bgxz7s9i"
		c.options.OIDCClient = "cs5gfen1bgxz7s9i"
		assert.True(t, c.OIDCPortal())
	})
	t.Run("ConfiguredNodeClient", func(t *testing.T) {
		// The node client configured by hand, without cluster OIDC, still has the Portal as issuer.
		c := NewConfig(CliTestContext())
		c.options.NodeClientID = "cs5gfen1bgxz7s9i"
		c.options.OIDCClient = "cs5gfen1bgxz7s9i"
		assert.True(t, c.OIDCPortal())
	})
	t.Run("OtherClient", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		c.options.ClusterOIDC = true
		c.options.NodeClientID = "cs5gfen1bgxz7s9i"
		c.options.OIDCClient = "csg6yqvykh0780f9"
		assert.False(t, c.OIDCPortal())
	})
	t.Run("NotRegistered", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		c.options.ClusterOIDC = true
		assert.False(t, c.OIDCPortal())
	})
	t.Run("NilConfig", func(t *testing.T) {
		var c *Config
		assert.False(t, c.OIDCPortal())
	})
}

func TestConfig_OIDCIssuerOnSiteDomain(t *testing.T) {
	t.Run("SharedDomainMatch", func(t *testing.T) {
		// Instance under /i/pro-1 with the Portal OP at the shared-domain root.
		c := NewConfig(CliTestContext())
		c.options.SiteUrl = "https://app.localssl.dev/i/pro-1/"
		c.options.OIDCUri = "https://app.localssl.dev/"
		assert.True(t, c.OIDCIssuerOnSiteDomain())
	})
	t.Run("SubdomainIsolatedIssuerDiffers", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		c.options.SiteUrl = "https://node1.example.com/"
		c.options.OIDCUri = "https://portal.example.com/"
		assert.False(t, c.OIDCIssuerOnSiteDomain())
	})
	t.Run("ExternalIdP", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		c.options.SiteUrl = "https://app.localssl.dev/i/pro-1/"
		c.options.OIDCUri = "https://keycloak.example.com/realms/main"
		assert.False(t, c.OIDCIssuerOnSiteDomain())
	})
	t.Run("NoIssuer", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		c.options.SiteUrl = "https://app.localssl.dev/i/pro-1/"
		assert.False(t, c.OIDCIssuerOnSiteDomain())
	})
}

func TestConfig_OIDCSecret(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "", c.OIDCSecret())
}

func TestConfig_OIDCScopes(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, authn.OidcDefaultScopes, c.OIDCScopes())

	c.options.OIDCScopes = ""

	assert.Equal(t, authn.OidcDefaultScopes, c.OIDCScopes())
}

func TestConfig_OIDCProvider(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "OpenID", c.OIDCProvider())

	c.options.OIDCProvider = "test"

	assert.Equal(t, "test", c.OIDCProvider())
}

func TestConfig_OIDCIcon(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "/static/img/oidc.svg", c.OIDCIcon())

	c.options.OIDCIcon = "./test.svg"

	assert.Equal(t, "./test.svg", c.OIDCIcon())
}

func TestConfig_OIDCRedirect(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.False(t, c.OIDCRedirect())
}

func TestConfig_OIDCPrompt(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "", c.OIDCPrompt())

	c.options.OIDCPrompt = "  select_account  "

	assert.Equal(t, "select_account", c.OIDCPrompt())
}

func TestConfig_OIDCUsername(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, authn.OidcClaimPreferredUsername, c.OIDCUsername())

	c.options.OIDCUsername = "name"

	assert.Equal(t, authn.OidcClaimName, c.OIDCUsername())

	c.options.OIDCUsername = "nickname"

	assert.Equal(t, authn.OidcClaimNickname, c.OIDCUsername())

	c.options.OIDCUsername = "email"

	assert.Equal(t, authn.OidcClaimEmail, c.OIDCUsername())

	c.options.OIDCUsername = ""

	assert.Equal(t, authn.OidcClaimPreferredUsername, c.OIDCUsername())
}

func TestConfig_OIDCGroupClaim(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "groups", c.OIDCGroupClaim())

	c.options.OIDCGroupClaim = " roles "

	assert.Equal(t, "roles", c.OIDCGroupClaim())
}

func TestConfig_OIDCGroup(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Nil(t, c.OIDCGroup())

	c.options.OIDCGroup = []string{"ABC-123", "  DEF-456  ", "", strings.Repeat("a", 256)}

	assert.Equal(t, []string{"abc-123", "def-456"}, c.OIDCGroup())
}

func TestConfig_OIDCGroupSet(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.False(t, c.OIDCGroupSet())

	c.options.OIDCGroup = []string{"", " "}
	assert.False(t, c.OIDCGroupSet())

	c.options.OIDCGroup = []string{strings.Repeat("a", 256)}
	assert.True(t, c.OIDCGroupSet())
	assert.Empty(t, c.OIDCGroup())

	c.options.OIDCGroup = []string{"Staff", strings.Repeat("a", 256)}
	assert.Equal(t, []string{"staff"}, c.OIDCGroup())
}

func TestNormalizeGroupID(t *testing.T) {
	assert.Equal(t, "photo admins", normalizeGroupID(" Photo Admins "))
	assert.Equal(t, strings.Repeat("a", 255), normalizeGroupID(strings.Repeat("A", 255)))
	assert.Equal(t, "", normalizeGroupID(strings.Repeat("a", 253)+"  users"))
}

func TestConfig_OIDCGroupRoles(t *testing.T) {
	c := NewConfig(CliTestContext())

	c.options.OIDCGroupRole = []string{
		"ABC-123=admin",
		"def-456:guest",
		"invalid",
		"=none",
		"ghi-789=visitor",
		"jkl-012=default",
	}

	roles := c.OIDCGroupRoles()

	assert.Equal(t, acl.RoleAdmin, roles["abc-123"])
	assert.Equal(t, acl.RoleGuest, roles["def-456"])
	// A mapping to a role that cannot be federated, such as visitor or default, is dropped.
	assert.NotContains(t, roles, "ghi-789")
	assert.NotContains(t, roles, "jkl-012")
	assert.Len(t, roles, 2)

	// A single env value with whitespace-separated pairs (StringSlice env only
	// splits on commas) must still resolve every pair.
	c.options.OIDCGroupRole = []string{"abc-123=admin def-456=guest"}
	roles = c.OIDCGroupRoles()
	assert.Equal(t, acl.RoleAdmin, roles["abc-123"])
	assert.Equal(t, acl.RoleGuest, roles["def-456"])
	assert.Len(t, roles, 2)
}

func TestConfig_OIDCDomain(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "", c.OIDCDomain())

	c.options.OIDCDomain = "example.com"

	assert.Equal(t, "example.com", c.OIDCDomain())

	c.options.OIDCDomain = "foo"

	assert.Equal(t, "", c.OIDCDomain())

	c.options.OIDCDomain = ""

	assert.Equal(t, "", c.OIDCDomain())
}

func TestConfig_OIDCRegister(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.False(t, c.OIDCRegister())
}

func TestConfig_OIDCLogout(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.False(t, c.OIDCLogout())

	c.options.OIDCLogout = true

	assert.True(t, c.OIDCLogout())
}

func TestConfig_OIDCInitialRole(t *testing.T) {
	c := NewConfig(CliTestContext())

	// Register a role that the default edition does not have.
	prevRoles := acl.UserRoles
	t.Cleanup(func() { acl.UserRoles = prevRoles })
	acl.UserRoles = maps.Clone(prevRoles)
	acl.UserRoles["viewer"] = acl.RoleViewer

	t.Run("Success", func(t *testing.T) {
		c.options.OIDCRole = "viewer"
		assert.Equal(t, acl.RoleViewer, c.OIDCInitialRole())
	})
	t.Run("Guest", func(t *testing.T) {
		for _, role := range []string{"", "guest", "none", "invalid", "default", "visitor", "cluster_admin", "manager", "admin", "Admin"} {
			c.options.OIDCRole = role
			assert.Equal(t, acl.RoleGuest, c.OIDCInitialRole(), role)
		}
	})
}

func TestConfig_WarnInitialRole(t *testing.T) {
	// newConfig returns the config of a starting instance with the OIDC role and group mappings.
	newConfig := func(role string, pairs ...string) *Config {
		c := NewConfig(CliTestContext())
		c.options.OIDCRole = role
		c.options.ClusterAllowGroupRoles = pairs
		c.SetStarting(true)
		return c
	}

	// warnings returns the number of warnings logged for the config.
	warnings := func(t *testing.T, c *Config) int {
		t.Helper()

		hook := systemLogHook(t)
		c.warnInitialRole()

		for _, entry := range hook.AllEntries() {
			assert.Equal(t, logrus.WarnLevel, entry.Level)
			assert.Contains(t, entry.Message, "oidc-role '"+c.options.OIDCRole+"' cannot be used for groups mapped to default, new accounts get the role guest")
		}

		return len(hook.AllEntries())
	}

	t.Run("NotUsable", func(t *testing.T) {
		for _, role := range []string{"admin", "none", "invalid", "default", "visitor"} {
			assert.Equal(t, 1, warnings(t, newConfig(role, "media-acme=default")), role)
		}
	})
	t.Run("Usable", func(t *testing.T) {
		assert.Equal(t, 0, warnings(t, newConfig("", "media-acme=default")))
		assert.Equal(t, 0, warnings(t, newConfig("guest", "media-acme=default")))
	})
	t.Run("NoDefaultMapping", func(t *testing.T) {
		assert.Equal(t, 0, warnings(t, newConfig("admin")))
		assert.Equal(t, 0, warnings(t, newConfig("admin", "media-acme=admin")))
		assert.Equal(t, 0, warnings(t, newConfig("admin", "media-acme=default", "media-acme=user")))
	})
	t.Run("NotStarting", func(t *testing.T) {
		c := newConfig("admin", "media-acme=default")
		c.SetStarting(false)
		assert.Equal(t, 0, warnings(t, c))
	})
	t.Run("StartReport", func(t *testing.T) {
		c := newConfig("admin", "media-acme=default")
		c.SetStartReport(true)
		assert.Equal(t, 0, warnings(t, c))
	})
	t.Run("DetachingServer", func(t *testing.T) {
		c := newConfig("admin", "media-acme=default")
		c.options.DetachServer = true
		assert.Equal(t, 0, warnings(t, c))
		c.reborn = true
		assert.Equal(t, 1, warnings(t, c))
	})
	t.Run("Portal", func(t *testing.T) {
		c := newConfig("admin", "media-acme=default")
		c.options.Edition = Portal
		assert.Equal(t, 0, warnings(t, c))
	})
}

// TestConfig_InitWarnsInitialRole checks that Init reports the role after the extensions registered theirs.
func TestConfig_InitWarnsInitialRole(t *testing.T) {
	for role, expected := range map[string]int{"viewer": 0, "admin": 1} {
		t.Run(role, func(t *testing.T) {
			t.Cleanup(resetExtensionsForTest(t))

			c := NewIsolatedTestConfig("init-role-"+role, t.TempDir(), true)
			c.options.OIDCRole = role
			c.options.ClusterAllowGroupRoles = []string{"media-acme=default"}
			c.SetStarting(true)

			prevRoles := acl.UserRoles
			hook := systemLogHook(t)

			t.Cleanup(func() {
				acl.UserRoles = prevRoles
				_ = c.CloseDb()
				entity.SetDbProvider(TestConfig())
				TestConfig().Propagate()
			})

			Register(StageInit, "roles", func(*Config) error {
				acl.UserRoles = maps.Clone(prevRoles)
				acl.UserRoles["viewer"] = acl.RoleViewer
				return nil
			}, nil)

			require.NoError(t, c.Init())

			found := 0

			for _, entry := range hook.AllEntries() {
				if strings.Contains(entry.Message, "oidc-role") {
					found++
				}
			}

			assert.Equal(t, expected, found)
		})
	}
}

func TestConfig_OIDCRole(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, acl.RoleGuest, c.OIDCRole())

	c.options.OIDCRole = "invalid"

	assert.Equal(t, acl.RoleNone, c.OIDCRole())

	c.options.OIDCRole = "admin"

	assert.Equal(t, acl.RoleAdmin, c.OIDCRole())

	// A non-federatable default role (visitor, like cluster_admin) is ignored so
	// new OIDC accounts are never provisioned as an operator or anonymous role.
	c.options.OIDCRole = "visitor"

	assert.Equal(t, acl.RoleNone, c.OIDCRole())
}

func TestConfig_OIDCWebDAV(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.False(t, c.OIDCWebDAV())
}

func TestConfig_DisableOIDC(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.False(t, c.DisableOIDC())
}

func TestConfig_OIDCLoginUri(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "/api/v1/oidc/login", c.OIDCLoginUri())
}

func TestConfig_OIDCRedirectUri(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, "/api/v1/oidc/redirect", c.OIDCRedirectUri())
}

func TestConfig_OIDCReport(t *testing.T) {
	c := NewConfig(CliTestContext())

	r, _ := c.OIDCReport()
	assert.GreaterOrEqual(t, len(r), 6)

	for value, want := range map[string]string{ //nolint:gosec // test URLs
		"":                                      "",
		"https://idp.example.com:8443/realm/":   "https://idp.example.com:8443/realm/",
		"https://node:s3cret@idp.example.com":   "https://node:***@idp.example.com",
		"https://node:12/s3cret@idp.example":    "https://node:***@idp.example",
		"https://s3cret:@idp.example.com/realm": "https://***@idp.example.com/realm",
		"http://idp.example.com":                "",
		"https://idp.example.com/?token=s3cret": "https://idp.example.com/?token=***",
	} {
		c.options.OIDCUri = value
		rows, _ := c.OIDCReport()
		assert.Equal(t, []string{"oidc-uri", want}, rows[0])
	}
}
