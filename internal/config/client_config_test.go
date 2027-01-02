package config

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestConfig_ClientConfigThumbLimit checks the serving limit in all client configurations.
func TestConfig_ClientConfigThumbLimit(t *testing.T) {
	c := NewMinimalTestConfigWithDb("client-thumb-limit", t.TempDir())
	c.options.ThumbSize = 1920
	c.options.ThumbSizeUncached = 7680

	for _, tc := range []struct {
		name     string
		uncached bool
		want     int
	}{
		{"CachedOnly", false, 1920},
		{"OnDemand", true, 7680},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.options.ThumbUncached = tc.uncached
			for _, cfg := range []*ClientConfig{c.ClientPublic(), c.ClientShare(), c.ClientUser(true)} {
				assert.Equal(t, tc.want, cfg.ThumbLimit)
				data, err := json.Marshal(cfg)
				assert.NoError(t, err)
				var values map[string]any
				assert.NoError(t, json.Unmarshal(data, &values))
				assert.Equal(t, float64(tc.want), values["thumbLimit"])
			}
		})
	}
}

func TestConfig_ClientConfig(t *testing.T) {
	t.Run("TestConfig", func(t *testing.T) {
		c := TestConfig()
		result := c.ClientPublic()
		assert.IsType(t, &ClientConfig{}, result)
		assert.Equal(t, AuthModePublic, result.AuthMode)
		assert.Equal(t, c.FrontendUri(""), result.FrontendUri)
		assert.Equal(t, c.LoginUri(), result.LoginUri)
		assert.Equal(t, "", result.LoginInfo)
		assert.Equal(t, "", result.RegisterUri)
		assert.Equal(t, 0, result.PasswordLength)
		assert.Equal(t, "", result.PasswordResetUri)
		assert.Equal(t, true, result.Public)
	})
	t.Run("TestErrorConfig", func(t *testing.T) {
		c := NewTestErrorConfig()
		result2 := c.ClientPublic()
		assert.IsType(t, &ClientConfig{}, result2)
		assert.Equal(t, AuthModePasswd, result2.AuthMode)
		assert.Equal(t, false, result2.Public)
	})
	t.Run("SiteName", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		c.options.SiteName = "Acme Media"
		cfg := c.ClientPublic()
		assert.IsType(t, &ClientConfig{}, cfg)
		assert.Equal(t, "Acme Media", cfg.SiteName)
	})
	t.Run("Values", func(t *testing.T) {
		c := TestConfig()

		cfg := c.ClientRole(acl.RoleAdmin)

		assert.IsType(t, &ClientConfig{}, cfg)

		if cfg.JsUri == "" {
			t.Error("the JavaScript asset URI must not be empty, make sure that the frontend has been built")
		}

		if cfg.CssUri == "" {
			t.Error("the CSS asset URI must not be empty, make sure that the frontend has been built")
		}

		assert.NotEmpty(t, cfg.Name)
		assert.NotEmpty(t, cfg.Version)
		assert.NotEmpty(t, cfg.Copyright)
		assert.NotEmpty(t, cfg.Thumbs)
		assert.NotEmpty(t, cfg.ManifestUri)
		assert.Equal(t, true, cfg.Debug)
		assert.Equal(t, AuthModePublic, cfg.AuthMode)
		assert.Equal(t, false, cfg.Demo)
		assert.Equal(t, false, cfg.Portal)
		assert.Equal(t, true, cfg.Sponsor)
		assert.Equal(t, false, cfg.ReadOnly)

		// Counts.
		assert.NotEmpty(t, cfg.Count.All)
		assert.NotEmpty(t, cfg.Count.Photos)
		assert.LessOrEqual(t, 20, cfg.Count.Photos)
		assert.LessOrEqual(t, 1, cfg.Count.Live)
		assert.LessOrEqual(t, 4, cfg.Count.Videos)
		assert.LessOrEqual(t, cfg.Count.Photos+cfg.Count.Live+cfg.Count.Videos-cfg.Count.Review, cfg.Count.All)
		assert.LessOrEqual(t, 6, cfg.Count.Cameras)
		assert.LessOrEqual(t, 1, cfg.Count.Lenses)
		assert.LessOrEqual(t, 13, cfg.Count.Review)
		assert.LessOrEqual(t, 1, cfg.Count.Private)
		assert.LessOrEqual(t, 4, cfg.Count.Albums)
	})
}

func TestConfig_ClientConfigDisableMCP(t *testing.T) {
	// ClientPublic, ClientShare, and ClientUser must all propagate the MCP
	// disable flag so the frontend can hide any MCP-related controls when
	// the endpoint is turned off via --disable-mcp / PHOTOPRISM_DISABLE_MCP.
	c := NewMinimalTestConfigWithDb("client-mcp", t.TempDir())
	c.SetAuthMode(AuthModePasswd)

	original := c.Options().DisableMCP
	t.Cleanup(func() { c.Options().DisableMCP = original })

	c.Options().DisableMCP = false
	assert.False(t, c.ClientPublic().Disable.MCP)
	assert.False(t, c.ClientShare().Disable.MCP)
	assert.False(t, c.ClientUser(true).Disable.MCP)

	c.Options().DisableMCP = true
	assert.True(t, c.ClientPublic().Disable.MCP)
	assert.True(t, c.ClientShare().Disable.MCP)
	assert.True(t, c.ClientUser(true).Disable.MCP)
}

func TestConfig_ClientShareConfig(t *testing.T) {
	config := TestConfig()
	result := config.ClientShare()
	assert.IsType(t, &ClientConfig{}, result)
	assert.Equal(t, true, result.Public)
	assert.Equal(t, AuthModePublic, result.AuthMode)
	assert.Equal(t, true, result.Experimental)
	assert.Equal(t, false, result.ReadOnly)
	t.Run("NoBaseTokens", func(t *testing.T) {
		c := NewMinimalTestConfigWithDb("client-share-tokens", t.TempDir())
		c.SetAuthMode(AuthModePasswd)
		assert.Empty(t, c.ClientShare().PreviewToken)
		assert.Empty(t, c.ClientShare().DownloadToken)
		assert.Empty(t, c.ClientUser(false).PreviewToken)
		assert.Empty(t, c.ClientUser(false).DownloadToken)
	})
	t.Run("PublicModeTokens", func(t *testing.T) {
		cfg := TestConfig().ClientPublic()
		assert.Equal(t, entity.TokenPublic, cfg.PreviewToken)
		assert.Equal(t, entity.TokenPublic, cfg.DownloadToken)
	})
}

func TestClientConfig_ApplyACL(t *testing.T) {
	usage := Usage{
		StorageLow:   true,
		FilesUsed:    120,
		FilesUsedPct: 60,
		FilesFree:    80,
		FilesFreePct: 40,
		FilesTotal:   200,
		UsersUsedPct: 50,
		UsersFreePct: 50,
	}

	apply := func(role acl.Role) Usage {
		cfg := &ClientConfig{Usage: usage}
		return cfg.ApplyACL(acl.Rules, role).Usage
	}

	t.Run("RoleAdmin", func(t *testing.T) {
		u := apply(acl.RoleAdmin)
		assert.Equal(t, 60, u.FilesUsedPct)
		assert.EqualValues(t, 200, u.FilesTotal)
		assert.True(t, u.StorageLow)
		assert.Equal(t, 50, u.UsersUsedPct)
	})
	t.Run("RoleGuest", func(t *testing.T) {
		u := apply(acl.RoleGuest)
		assert.Equal(t, -1, u.FilesUsedPct)
		assert.Equal(t, -1, u.FilesFreePct)
		assert.EqualValues(t, 0, u.FilesUsed)
		assert.EqualValues(t, 0, u.FilesFree)
		assert.EqualValues(t, 0, u.FilesTotal)
		assert.False(t, u.StorageLow)
		// Guests hold view on their own user record, so the account quota stays visible.
		assert.Equal(t, 50, u.UsersUsedPct)
	})
	t.Run("RoleVisitor", func(t *testing.T) {
		u := apply(acl.RoleVisitor)
		assert.Equal(t, -1, u.FilesUsedPct)
		assert.EqualValues(t, 0, u.FilesTotal)
		assert.Equal(t, -1, u.UsersUsedPct)
		assert.Equal(t, -1, u.UsersFreePct)
	})
	t.Run("RoleUnknown", func(t *testing.T) {
		// An unrecognized role holds no grant, so the guard must clear rather than pass through.
		u := apply(acl.Role("unknown-role"))
		assert.Equal(t, -1, u.FilesUsedPct)
		assert.EqualValues(t, 0, u.FilesTotal)
	})
	t.Run("McpRoles", func(t *testing.T) {
		// Community Edition admins manage only their own account, so they do not receive the list.
		assert.Nil(t, (&ClientConfig{}).ApplyACL(acl.Rules, acl.RoleAdmin).McpRoles)

		a := acl.ACL{
			acl.ResourceUsers: acl.Roles{acl.RoleAdmin: acl.GrantFullAccess, acl.RoleGuest: acl.GrantViewUpdateOwn},
			acl.ResourceMCP:   acl.Roles{acl.RoleAdmin: acl.GrantFullAccess, acl.RoleGuest: acl.GrantSearchAll},
		}

		admin := (&ClientConfig{}).ApplyACL(a, acl.RoleAdmin)
		assert.Equal(t, []string{"admin", "guest"}, admin.McpRoles)

		// Roles that cannot manage all accounts do not receive the list, and a reused config is cleared.
		assert.Nil(t, admin.ApplyACL(a, acl.RoleGuest).McpRoles)
	})
}

func TestConfig_ClientUser(t *testing.T) {
	c := NewMinimalTestConfigWithDb("client-user", t.TempDir())
	c.SetAuthMode(AuthModePasswd)

	assert.Equal(t, AuthModePasswd, c.AuthMode())

	t.Run("AdminConfig", func(t *testing.T) {
		adminFeatures := c.ClientRole(acl.RoleAdmin).Settings.Features
		c.Settings().Features = adminFeatures
		result := c.ClientUser(true)

		assert.Equal(t, result.Settings.Features, adminFeatures)
	})
	t.Run("UserConfig", func(t *testing.T) {
		userFeatures := c.ClientRole(acl.RoleUser).Settings.Features
		c.Settings().Features = userFeatures
		result := c.ClientUser(true)

		assert.Equal(t, result.Settings.Features, userFeatures)
	})
	t.Run("GuestConfig", func(t *testing.T) {
		guestFeatures := c.ClientRole(acl.RoleGuest).Settings.Features
		c.Settings().Features = guestFeatures
		result := c.ClientUser(true)

		assert.Equal(t, result.Settings.Features.Private, false)
		assert.Equal(t, result.Settings.Features, guestFeatures)
	})
	t.Run("ManualCameras", func(t *testing.T) {
		added, created, err := entity.AddCamera("Minolta", "X-700")
		assert.NoError(t, err)
		assert.True(t, created)
		orphan := entity.FirstOrCreateCamera(entity.NewCamera("Minolta", "XD-7"))
		t.Cleanup(func() {
			entity.FlushCameraCache()
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.Camera{}, "id IN (?)", []uint{added.ID, orphan.ID}).Error)
		})

		c.Settings().Features = c.ClientRole(acl.RoleAdmin).Settings.Features
		result := c.ClientUser(true)

		// Cameras added manually are listed even though no picture references them, other orphans are not.
		slugs := make([]string, 0, len(result.Cameras))
		for _, camera := range result.Cameras {
			slugs = append(slugs, camera.CameraSlug)
		}
		assert.Contains(t, slugs, added.CameraSlug)
		assert.NotContains(t, slugs, orphan.CameraSlug)
	})
	t.Run("NilTesting", func(t *testing.T) {
		if testing.Short() {
			t.Skip("skipping test in short mode.")
		}
		t.Cleanup(func() {
			entity.ResetTestFixtures()
		})
		// Clean the database as if it's brand new
		entity.Entities.Truncate(entity.Db())
		entity.CreateDefaultFixtures()
		entity.FlushCaches()
		entity.File{}.RegenerateIndex()

		var count int64
		c.Db().Model(&entity.Photo{}).Count(&count)
		assert.Equal(t, int64(0), count)

		adminFeatures := c.ClientRole(acl.RoleAdmin).Settings.Features
		c.Settings().Features = adminFeatures
		result := c.ClientUser(true)
		assert.Nil(t, result.AlbumCategories, "AlbumCategories")
		assert.NotNil(t, result.Cameras, "Cameras")
		assert.NotNil(t, result.Lenses, "Lenses")
		assert.NotNil(t, result.Countries, "Countries")
		assert.NotNil(t, result.Thumbs, "Thumbs")
		assert.Nil(t, result.Years, "Years")
		assert.NotNil(t, result.Colors, "Colors")
		assert.NotNil(t, result.Categories, "Categories")
	})
}

// TestConfig_ClientRoleConfig checks feature settings across session grants.
func TestConfig_ClientRoleConfig(t *testing.T) {
	c := NewMinimalTestConfigWithDb("client-role", t.TempDir())
	c.SetAuthMode(AuthModePasswd)

	assert.Equal(t, AuthModePasswd, c.AuthMode())

	adminFeatures := c.ClientRole(acl.RoleAdmin).Settings.Features

	t.Run("RoleAdmin", func(t *testing.T) {
		cfg := c.ClientRole(acl.RoleAdmin)
		assert.IsType(t, &ClientConfig{}, cfg)
		assert.Equal(t, AuthModePasswd, cfg.AuthMode)
		assert.Equal(t, false, cfg.Public)

		f := cfg.Settings.Features
		assert.Equal(t, adminFeatures, f)

		expected := customize.FeatureSettings{
			Albums:       true,
			Archive:      true,
			Delete:       true,
			Download:     true,
			Export:       true,
			Edit:         true,
			BatchEdit:    true,
			Estimates:    true,
			Favorites:    true,
			Files:        true,
			Folders:      true,
			Import:       true,
			Labels:       true,
			Cameras:      true,
			Lenses:       true,
			Library:      true,
			Logs:         true,
			Audit:        true,
			Calendar:     true,
			Moments:      true,
			People:       true,
			Places:       true,
			Private:      true,
			Ratings:      true,
			Reactions:    true,
			Review:       true,
			Search:       true,
			Account:      true,
			AppPasswords: true,
			Settings:     true,
			Share:        true,
			Services:     true,
			Upload:       true,
			Videos:       true,
		}

		assert.Equal(t, expected, f)
	})
	t.Run("RoleGuest", func(t *testing.T) {
		cfg := c.ClientRole(acl.RoleGuest)
		f := cfg.Settings.Features

		assert.NotEqual(t, adminFeatures, f)

		expected := customize.FeatureSettings{
			Albums:       true,
			Archive:      false,
			Delete:       false,
			Download:     true,
			Export:       false,
			Edit:         false,
			BatchEdit:    false,
			Estimates:    true,
			Favorites:    false,
			Files:        false,
			Folders:      true,
			Import:       false,
			Labels:       false,
			Cameras:      false,
			Lenses:       false,
			Library:      false,
			Logs:         false,
			Audit:        true,
			Calendar:     true,
			Moments:      true,
			People:       false,
			Places:       true,
			Private:      false,
			Ratings:      false,
			Reactions:    true,
			Review:       true,
			Search:       true,
			Account:      true,
			AppPasswords: true,
			Settings:     true,
			Share:        false,
			Services:     false,
			Upload:       false,
			Videos:       true,
		}

		assert.Equal(t, expected, f)
	})
	t.Run("RoleVisitor", func(t *testing.T) {
		cfg := c.ClientRole(acl.RoleVisitor)
		f := cfg.Settings.Features

		assert.NotEqual(t, adminFeatures, f)

		expected := customize.FeatureSettings{
			Albums:       true,
			Archive:      false,
			Delete:       false,
			Download:     true,
			Export:       false,
			Edit:         false,
			BatchEdit:    false,
			Estimates:    true,
			Favorites:    false,
			Files:        false,
			Folders:      true,
			Import:       false,
			Labels:       false,
			Cameras:      false,
			Lenses:       false,
			Library:      false,
			Logs:         false,
			Audit:        true,
			Calendar:     true,
			Moments:      true,
			People:       false,
			Places:       true,
			Private:      false,
			Ratings:      false,
			Reactions:    false,
			Review:       true,
			Search:       false,
			Account:      false,
			AppPasswords: false,
			Settings:     false,
			Share:        false,
			Services:     false,
			Upload:       false,
			Videos:       false,
		}

		assert.Equal(t, expected, f)
	})
	t.Run("RoleNone", func(t *testing.T) {
		cfg := c.ClientRole(acl.RoleNone)
		f := cfg.Settings.Features

		assert.NotEqual(t, adminFeatures, f)
		assert.False(t, f.Search)
		assert.False(t, f.Videos)
		assert.False(t, f.Albums)
		assert.False(t, f.Calendar)
		assert.False(t, f.Moments)
		assert.False(t, f.Labels)
		assert.False(t, f.Cameras)
		assert.False(t, f.Lenses)
		assert.False(t, f.People)
		assert.False(t, f.Settings)
		assert.False(t, f.Edit)
		assert.False(t, f.BatchEdit)
		assert.False(t, f.Private)
		assert.False(t, f.Upload)
		assert.False(t, f.Download)
		assert.False(t, f.Services)
		assert.False(t, f.Delete)
		assert.False(t, f.Import)
		assert.False(t, f.Library)
		assert.False(t, f.Logs)
		assert.True(t, f.Review)
		assert.False(t, f.Share)
		assert.False(t, f.Favorites)
		assert.False(t, f.Reactions)
		assert.False(t, f.Ratings)
	})
}

func TestConfig_ClientSessionConfig(t *testing.T) {
	c := NewTestConfig("config")
	t.Cleanup(c.CleanupTestFolder)
	assert.Equal(t, filepath.Dir(c.StoragePath()), c.testFolder, "test folder")
	c.SetAuthMode(AuthModePasswd)

	// Propagate configures the download signer; without it no session gets a signed token and the
	// coarse fallback is empty.
	c.Propagate()

	assert.Equal(t, AuthModePasswd, c.AuthMode())

	adminFeatures := c.ClientRole(acl.RoleAdmin).Settings.Features

	t.Run("RoleAdmin", func(t *testing.T) {
		sess := entity.SessionFixtures.Pointer("alice")
		want := sess.PreviewToken
		cfg := c.ClientSession(sess)
		assert.IsType(t, &ClientConfig{}, cfg)
		assert.Equal(t, false, cfg.Public)
		assert.Equal(t, want, cfg.PreviewToken)
		assert.NotEmpty(t, cfg.DownloadToken)

		f := cfg.Settings.Features
		assert.Equal(t, adminFeatures, f)

		assert.True(t, f.Search)
		assert.True(t, f.Videos)
		assert.True(t, f.Albums)
		assert.True(t, f.Calendar)
		assert.True(t, f.Moments)
		assert.True(t, f.Labels)
		assert.True(t, f.Cameras)
		assert.True(t, f.Lenses)
		assert.True(t, f.People)
		assert.True(t, f.Settings)
		assert.True(t, f.Edit)
		assert.True(t, f.BatchEdit)
		assert.True(t, f.Private)
		assert.True(t, f.Upload)
		assert.True(t, f.Download)
		assert.True(t, f.Services)
		assert.True(t, f.Delete)
		assert.True(t, f.Import)
		assert.True(t, f.Library)
		assert.True(t, f.Logs)
		assert.True(t, f.Review)
		assert.True(t, f.Share)
	})
	t.Run("RoleAdminToken", func(t *testing.T) {
		sess := entity.SessionFixtures.Pointer("alice_token")
		want := sess.PreviewToken
		cfg := c.ClientSession(sess)

		assert.IsType(t, &ClientConfig{}, cfg)
		assert.Equal(t, false, cfg.Public)
		assert.Equal(t, want, cfg.PreviewToken)
		assert.NotEmpty(t, cfg.DownloadToken)

		f := cfg.Settings.Features
		assert.Equal(t, adminFeatures, f)

		assert.True(t, f.Search)
		assert.True(t, f.Videos)
		assert.True(t, f.Albums)
		assert.True(t, f.Calendar)
		assert.True(t, f.Moments)
		assert.True(t, f.Labels)
		assert.True(t, f.Cameras)
		assert.True(t, f.Lenses)
		assert.True(t, f.People)
		assert.True(t, f.Settings)
		assert.True(t, f.Edit)
		assert.True(t, f.BatchEdit)
		assert.True(t, f.Private)
		assert.True(t, f.Upload)
		assert.True(t, f.Download)
		assert.True(t, f.Services)
		assert.True(t, f.Delete)
		assert.True(t, f.Import)
		assert.True(t, f.Library)
		assert.True(t, f.Logs)
		assert.True(t, f.Review)
		assert.True(t, f.Share)
	})
	t.Run("RoleAdminTokenScope", func(t *testing.T) {
		sess := entity.SessionFixtures.Pointer("alice_token_scope")
		want := sess.PreviewToken
		cfg := c.ClientSession(sess)

		assert.IsType(t, &ClientConfig{}, cfg)
		assert.Equal(t, false, cfg.Public)
		assert.Equal(t, want, cfg.PreviewToken)
		assert.NotEmpty(t, cfg.DownloadToken)

		f := cfg.Settings.Features
		assert.NotEqual(t, adminFeatures, f)

		assert.True(t, f.Search)
		assert.True(t, f.Videos)
		assert.True(t, f.Albums)
		assert.False(t, f.Moments)
		assert.False(t, f.Labels)
		assert.False(t, f.Cameras)
		assert.False(t, f.Lenses)
		assert.False(t, f.People)
		assert.False(t, f.Settings)
		assert.True(t, f.Edit)
		assert.True(t, f.BatchEdit)
		assert.True(t, f.Private)
		assert.True(t, f.Upload)
		assert.True(t, f.Download)
		assert.False(t, f.Services)
		assert.True(t, f.Delete)
		assert.False(t, f.Import)
		assert.False(t, f.Library)
		assert.False(t, f.Logs)
		assert.True(t, f.Review)
		assert.False(t, f.Share)
	})
	t.Run("ScopeWithoutDownload", func(t *testing.T) {
		// A scope that covers no downloadable resource still receives its preview token, but no
		// download token.
		sess := entity.SessionFixtures.Pointer("alice_app_password_shares")
		cfg := c.ClientSession(sess)

		assert.Equal(t, sess.PreviewToken, cfg.PreviewToken)
		assert.Empty(t, cfg.DownloadToken)
	})
	t.Run("RoleVisitor", func(t *testing.T) {
		sess := entity.SessionFixtures.Pointer("visitor")
		want := sess.PreviewToken
		cfg := c.ClientSession(sess)

		assert.IsType(t, &ClientConfig{}, cfg)
		assert.Equal(t, false, cfg.Public)
		assert.Equal(t, want, cfg.PreviewToken)
		assert.NotEmpty(t, cfg.DownloadToken)

		f := cfg.Settings.Features
		assert.NotEqual(t, adminFeatures, f)

		assert.False(t, f.Search)
		assert.False(t, f.Videos)
		assert.True(t, f.Albums)
		assert.True(t, f.Calendar)
		assert.True(t, f.Moments)
		assert.True(t, f.Folders)
		assert.False(t, f.Labels)
		assert.False(t, f.Cameras)
		assert.False(t, f.Lenses)
		assert.False(t, f.People)
		assert.False(t, f.Settings)
		assert.False(t, f.Edit)
		assert.False(t, f.BatchEdit)
		assert.False(t, f.Private)
		assert.False(t, f.Upload)
		assert.True(t, f.Download)
		assert.False(t, f.Services)
		assert.False(t, f.Delete)
		assert.False(t, f.Import)
		assert.False(t, f.Library)
		assert.False(t, f.Logs)
		assert.True(t, f.Review)
		assert.False(t, f.Share)
	})
	t.Run("RoleVisitorTokenMetrics", func(t *testing.T) {
		sess := entity.SessionFixtures.Pointer("visitor_token_metrics")
		want := sess.PreviewToken
		cfg := c.ClientSession(sess)

		assert.IsType(t, &ClientConfig{}, cfg)
		assert.Equal(t, false, cfg.Public)
		assert.Equal(t, want, cfg.PreviewToken)
		// The metrics scope covers no downloadable resource.
		assert.Empty(t, cfg.DownloadToken)

		f := cfg.Settings.Features
		assert.NotEqual(t, adminFeatures, f)

		assert.False(t, f.Search)
		assert.False(t, f.Videos)
		assert.True(t, f.Albums)
		assert.True(t, f.Calendar)
		assert.True(t, f.Moments)
		assert.True(t, f.Folders)
		assert.False(t, f.Labels)
		assert.False(t, f.Cameras)
		assert.False(t, f.Lenses)
		assert.False(t, f.People)
		assert.False(t, f.Settings)
		assert.False(t, f.Edit)
		assert.False(t, f.Private)
		assert.False(t, f.Upload)
		assert.True(t, f.Download)
		assert.False(t, f.Services)
		assert.False(t, f.Delete)
		assert.False(t, f.Import)
		assert.False(t, f.Library)
		assert.False(t, f.Logs)
		assert.True(t, f.Review)
		assert.False(t, f.Share)
	})
	t.Run("RoleNone", func(t *testing.T) {
		sess := entity.SessionFixtures.Pointer("unauthorized")
		want := sess.PreviewToken

		cfg := c.ClientSession(sess)

		assert.IsType(t, &ClientConfig{}, cfg)
		assert.Equal(t, false, cfg.Public)
		assert.Equal(t, want, cfg.PreviewToken)
		assert.NotEmpty(t, cfg.DownloadToken)

		f := cfg.Settings.Features
		assert.NotEqual(t, adminFeatures, f)

		assert.False(t, f.Search)
		assert.False(t, f.Videos)
		assert.False(t, f.Albums)
		assert.False(t, f.Moments)
		assert.False(t, f.Labels)
		assert.False(t, f.Cameras)
		assert.False(t, f.Lenses)
		assert.False(t, f.People)
		assert.False(t, f.Settings)
		assert.False(t, f.Edit)
		assert.False(t, f.BatchEdit)
		assert.False(t, f.Private)
		assert.False(t, f.Upload)
		assert.False(t, f.Download)
		assert.False(t, f.Services)
		assert.False(t, f.Delete)
		assert.False(t, f.Import)
		assert.False(t, f.Library)
		assert.False(t, f.Logs)
		assert.True(t, f.Review)
		assert.False(t, f.Share)
	})
	t.Run("Bob", func(t *testing.T) {
		sess := entity.SessionFixtures.Pointer("bob")
		want := sess.PreviewToken
		cfg := c.ClientSession(sess)

		assert.IsType(t, &ClientConfig{}, cfg)
		assert.Equal(t, false, cfg.Public)
		assert.Equal(t, want, cfg.PreviewToken)
		assert.NotEmpty(t, cfg.DownloadToken)
		f := cfg.Settings.Features

		assert.True(t, f.Search)
		assert.True(t, f.Videos)
		assert.True(t, f.Albums)
		assert.True(t, f.Calendar)
		assert.True(t, f.Moments)
		assert.True(t, f.Labels)
		assert.True(t, f.Cameras)
		assert.True(t, f.Lenses)
		assert.True(t, f.People)
		assert.True(t, f.Settings)
		assert.True(t, f.Edit)
		assert.True(t, f.BatchEdit)
		assert.True(t, f.Private)
		assert.True(t, f.Upload)
		assert.True(t, f.Download)
		assert.True(t, f.Services)
		assert.True(t, f.Delete)
		assert.True(t, f.Import)
		assert.True(t, f.Library)
		assert.True(t, f.Logs)
		assert.True(t, f.Review)
		assert.True(t, f.Share)
	})
	t.Run("TokenMetrics", func(t *testing.T) {
		sess := entity.SessionFixtures.Pointer("token_metrics")
		cfg := c.ClientSession(sess)

		assert.IsType(t, &ClientConfig{}, cfg)
		assert.Equal(t, false, cfg.Public)
		assert.Empty(t, cfg.PreviewToken)
		assert.Empty(t, cfg.DownloadToken)

		f := cfg.Settings.Features
		assert.NotEqual(t, adminFeatures, f)

		assert.False(t, f.Search)
		assert.False(t, f.Videos)
		assert.False(t, f.Albums)
		assert.False(t, f.Moments)
		assert.False(t, f.Folders)
		assert.False(t, f.Labels)
		assert.False(t, f.Cameras)
		assert.False(t, f.Lenses)
		assert.False(t, f.People)
		assert.False(t, f.Settings)
		assert.False(t, f.Edit)
		assert.False(t, f.Private)
		assert.False(t, f.Upload)
		assert.False(t, f.Download)
		assert.False(t, f.Services)
		assert.False(t, f.Delete)
		assert.False(t, f.Import)
		assert.False(t, f.Library)
		assert.False(t, f.Logs)
		assert.True(t, f.Review)
		assert.False(t, f.Share)
	})
	t.Run("TokenSettings", func(t *testing.T) {
		sess := entity.SessionFixtures.Pointer("token_settings")
		cfg := c.ClientSession(sess)

		assert.IsType(t, &ClientConfig{}, cfg)
		assert.Equal(t, false, cfg.Public)
		assert.Empty(t, cfg.PreviewToken)
		assert.Empty(t, cfg.DownloadToken)

		f := cfg.Settings.Features
		assert.NotEqual(t, adminFeatures, f)

		assert.False(t, f.Search)
		assert.False(t, f.Videos)
		assert.False(t, f.Albums)
		assert.False(t, f.Calendar)
		assert.False(t, f.Moments)
		assert.False(t, f.Labels)
		assert.False(t, f.Cameras)
		assert.False(t, f.Lenses)
		assert.False(t, f.People)
		// The client role may view settings, but not change them.
		assert.False(t, f.Settings)
		assert.False(t, f.Edit)
		assert.False(t, f.Private)
		assert.False(t, f.Upload)
		assert.False(t, f.Download)
		assert.False(t, f.Services)
		assert.False(t, f.Delete)
		assert.False(t, f.Import)
		assert.False(t, f.Library)
		assert.False(t, f.Logs)
		assert.True(t, f.Review)
		assert.False(t, f.Share)
	})
	t.Run("Public", func(t *testing.T) {
		c.SetAuthMode(AuthModePublic)

		assert.Equal(t, AuthModePublic, c.AuthMode())
		s := &entity.Session{}
		cfg := c.ClientSession(s)

		assert.IsType(t, &ClientConfig{}, cfg)
		assert.Equal(t, cfg.PreviewToken, "public")
		assert.Equal(t, cfg.DownloadToken, "public")

		f := cfg.Settings.Features
		assert.Equal(t, adminFeatures, f)
	})
	c.CleanupTestFolder()
}

func TestConfig_Flags(t *testing.T) {
	config := TestConfig()

	// Remember flag state.
	develop := Develop
	experimental := config.options.Experimental
	readOnly := config.options.ReadOnly
	scrollBar := config.settings.UI.Scrollbar
	demo := config.options.Demo

	// Set flags.
	Develop = true
	config.options.Experimental = true
	config.options.ReadOnly = true
	config.settings.UI.Scrollbar = false
	config.options.Demo = true

	result := config.Flags()

	assert.Equal(t, []string{"public", "debug", "test", "demo", "sponsor", "develop", "experimental", "readonly", "settings", "hide-scrollbar"}, result)

	// Restore flag state.
	Develop = develop
	config.options.Experimental = experimental
	config.options.ReadOnly = readOnly
	config.settings.UI.Scrollbar = scrollBar
	config.options.Demo = demo
}

func TestConfig_ClientLanguageAlias(t *testing.T) {
	c := NewTestConfig("config")
	t.Cleanup(c.CleanupTestFolder)

	prev := c.Settings().UI.Language
	t.Cleanup(func() { c.Settings().UI.Language = prev })

	// language returns the UI language a client config or settings value sends to the browser.
	language := func(t *testing.T, v any, path string) string {
		t.Helper()
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return gjson.GetBytes(data, path).String()
	}

	t.Run("Instance", func(t *testing.T) {
		for stored, want := range map[string]string{"ku": "ckb", "ku_IQ": "ckb_IQ", "de": "de"} {
			c.Settings().UI.Language = stored
			assert.Equal(t, want, language(t, c.ClientPublic(), "settings.ui.language"), stored)
			assert.Equal(t, want, language(t, c.ClientShare(), "settings.ui.language"), stored)
			assert.Equal(t, want, language(t, c.ClientUser(true), "settings.ui.language"), stored)
			assert.Equal(t, stored, c.Settings().UI.Language)
		}
	})
	t.Run("User", func(t *testing.T) {
		c.Settings().UI.Language = "en"
		prevMode := c.AuthMode()
		c.SetAuthMode(AuthModePasswd)
		t.Cleanup(func() { c.SetAuthMode(prevMode) })

		sess := entity.SessionFixtures.Pointer("alice")
		settings := sess.GetUser().Settings()
		prevUser := settings.UILanguage
		t.Cleanup(func() { settings.UILanguage = prevUser })

		for stored, want := range map[string]string{"ku": "ckb", "ku_IQ": "ckb_IQ", "de": "de"} {
			settings.UILanguage = stored
			assert.Equal(t, want, language(t, c.ClientSession(sess), "settings.ui.language"), stored)
			assert.Equal(t, want, language(t, c.SessionSettings(sess), "ui.language"), stored)
			assert.Equal(t, "en", c.Settings().UI.Language)
		}
	})
}

// TestConfig_ClientUserPrivateCounts checks that the hidden and review counts leave out private pictures
// when private pictures are hidden, as the pages that list them do.
func TestConfig_ClientUserPrivateCounts(t *testing.T) {
	c := TestConfig()

	hidePrivate, review := c.Settings().Features.Private, c.Settings().Features.Review
	c.Settings().Features.Review = true
	t.Cleanup(func() { c.Settings().Features.Private, c.Settings().Features.Review = hidePrivate, review })

	counts := func(private bool) ClientCounts {
		c.Settings().Features.Private = private
		return c.ClientUser(false).Count
	}

	before, beforeShown := counts(true), counts(false)

	// A private picture in review and a hidden one, which the Review and Hidden pages leave out when
	// private pictures are hidden. The hidden picture is not in review.
	for _, quality := range []int{1, -1} {
		photo := entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoQuality: quality, PhotoPrivate: true, PhotoType: entity.MediaImage}
		require.NoError(t, c.Db().Create(&photo).Error)
		t.Cleanup(func() { c.Db().Unscoped().Delete(&photo) })
	}

	t.Run("Hidden", func(t *testing.T) {
		after := counts(true)
		assert.Equal(t, before.Review, after.Review)
		assert.Equal(t, before.Hidden, after.Hidden)
		assert.Equal(t, before.All, after.All)
		assert.Equal(t, before.Private+2, after.Private)
	})
	t.Run("Shown", func(t *testing.T) {
		after := counts(false)
		assert.Equal(t, beforeShown.Review+1, after.Review)
		assert.Equal(t, beforeShown.Hidden+1, after.Hidden)
		assert.Equal(t, beforeShown.All, after.All)
	})
}

// TestConfig_ClientUserPageCounts checks that the hidden, review and private counts use the conditions of the
// pages that list them.
func TestConfig_ClientUserPageCounts(t *testing.T) {
	c := TestConfig()

	hidePrivate, review := c.Settings().Features.Private, c.Settings().Features.Review
	c.Settings().Features.Review = true
	t.Cleanup(func() { c.Settings().Features.Private, c.Settings().Features.Review = hidePrivate, review })

	counts := func(private bool) ClientCounts {
		c.Settings().Features.Private = private
		return c.ClientUser(false).Count
	}

	// addPhoto adds a favorite picture, with a primary file that has an error if broken is true.
	addPhoto := func(quality int, private, broken bool) {
		photo := entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoQuality: quality, PhotoPrivate: private, PhotoFavorite: true, PhotoType: entity.MediaImage}
		require.NoError(t, c.Db().Create(&photo).Error)
		t.Cleanup(func() { c.Db().Unscoped().Delete(&photo) })

		if !broken {
			return
		}

		file := entity.File{FileUID: rnd.GenerateUID(entity.FileUID), PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileName: photo.PhotoUID + ".jpg",
			FileRoot: entity.RootOriginals, FileHash: rnd.GenerateUID('h'), FilePrimary: true, FileError: "failed"}
		require.NoError(t, c.Db().Create(&file).Error)
		t.Cleanup(func() { c.Db().Unscoped().Delete(&file) })
	}

	before, beforeShown := counts(true), counts(false)

	addPhoto(-1, false, true)  // Hidden, since its primary file has an error.
	addPhoto(-1, false, false) // Hidden and not in review, with a valid primary file.
	addPhoto(-1, true, false)  // Private, hidden and not in review.
	addPhoto(3, false, true)   // Not listed outside Hidden, since its primary file has an error.
	addPhoto(1, true, true)    // Private and not listed outside Hidden.
	addPhoto(0, false, false)  // In review.
	addPhoto(2, false, false)  // In review.
	addPhoto(3, false, false)  // Reviewed.

	t.Run("Hidden", func(t *testing.T) {
		after := counts(true)
		assert.Equal(t, before.Hidden+2, after.Hidden)
		assert.Equal(t, before.Review+2, after.Review)
		assert.Equal(t, before.All+1, after.All)
		assert.Equal(t, before.Photos+3, after.Photos)
		assert.Equal(t, before.Private+1, after.Private)
		assert.Equal(t, before.Favorites+3, after.Favorites)
	})
	t.Run("Shown", func(t *testing.T) {
		after := counts(false)
		assert.Equal(t, beforeShown.Hidden+3, after.Hidden)
		assert.Equal(t, beforeShown.Review+2, after.Review)
		assert.Equal(t, beforeShown.All+1, after.All)
		assert.Equal(t, beforeShown.Photos+3, after.Photos)
	})
}
