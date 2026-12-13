package config

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/thumb"
)

// newPreviewAccessConfig returns a config with the preview options and an options file of its own.
func newPreviewAccessConfig(t *testing.T, access string, cookie bool) *Config {
	t.Helper()

	tempCfg := t.TempDir()
	c := NewConfig(CliTestContext())
	c.options.ConfigPath = tempCfg
	c.options.OptionsYaml = filepath.Join(tempCfg, "options.yml")
	c.options.PreviewAccess = access
	c.options.SessionCookie = cookie
	c.options.CdnUrl = ""
	c.options.HttpCachePublic = false

	return c
}

func TestConfig_SessionCookie(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.False(t, c.SessionCookie())
	c.options.SessionCookie = true
	assert.True(t, c.SessionCookie())
}

func TestConfig_PreviewAccess(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		assert.Equal(t, PreviewAccessToken, c.PreviewAccess())
		assert.False(t, c.PreviewSessionRequired())
	})
	t.Run("Empty", func(t *testing.T) {
		c := newPreviewAccessConfig(t, "", false)
		assert.Equal(t, PreviewAccessToken, c.PreviewAccess())
	})
	t.Run("Session", func(t *testing.T) {
		c := newPreviewAccessConfig(t, " Session ", true)
		assert.Equal(t, PreviewAccessSession, c.PreviewAccess())
		assert.True(t, c.PreviewSessionRequired())
	})
	t.Run("Unknown", func(t *testing.T) {
		c := newPreviewAccessConfig(t, "strict", true)
		assert.Equal(t, "strict", c.PreviewAccess())
		assert.False(t, c.PreviewSessionRequired())
	})
	t.Run("PublicMode", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessSession, true)
		c.options.Public = true
		assert.False(t, c.PreviewSessionRequired())
	})
	t.Run("Portal", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessSession, true)
		c.options.Edition = Portal
		assert.False(t, c.PreviewSessionRequired())
	})
}

func TestConfig_CheckPreviewAccess(t *testing.T) {
	t.Run("Token", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessToken, false)
		c.options.CdnUrl = "https://cdn.example.com/"
		assert.NoError(t, c.checkPreviewAccess())
	})
	t.Run("SessionCookieWithCdn", func(t *testing.T) {
		c := newPreviewAccessConfig(t, "", true)
		c.options.CdnUrl = "https://cdn.example.com/"
		assert.NoError(t, c.checkPreviewAccess())
	})
	t.Run("Session", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessSession, true)
		assert.NoError(t, c.checkPreviewAccess())
	})
	t.Run("SessionWithoutCookie", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessSession, false)
		err := c.checkPreviewAccess()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "preview-access session requires session-cookie")
	})
	t.Run("SessionWithCdnUrl", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessSession, true)
		c.options.CdnUrl = "https://cdn.example.com/"
		err := c.checkPreviewAccess()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "preview-access session cannot be used with public caching, which cdn-url enables")
	})
	t.Run("SessionWithCdnUrlEqualToSiteUrl", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessSession, true)
		c.options.CdnUrl = c.SiteUrl()
		require.False(t, c.UseCdn())
		err := c.checkPreviewAccess()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cdn-url")
	})
	t.Run("SessionWithHttpCachePublic", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessSession, true)
		c.options.HttpCachePublic = true
		err := c.checkPreviewAccess()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "which http-cache-public enables")
	})
	t.Run("Unknown", func(t *testing.T) {
		c := newPreviewAccessConfig(t, "strict", true)
		err := c.checkPreviewAccess()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "preview-access must be token or session, not strict")
	})
	t.Run("PublicModeIgnoresSession", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessSession, false)
		c.options.Public = true
		assert.NoError(t, c.checkPreviewAccess())
	})
	t.Run("PortalIgnoresSession", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessSession, false)
		c.options.Edition = Portal
		c.options.CdnUrl = "https://cdn.example.com/"
		assert.NoError(t, c.checkPreviewAccess())
	})
	t.Run("InitRefuses", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessSession, false)
		err := c.Init()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "session-cookie")
	})
}

func TestConfig_CheckPreviewAccessPatch(t *testing.T) {
	t.Run("RefusesCdnUrl", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessSession, true)
		wrote, err := c.SaveOptionsPatch(Values{"CdnUrl": "https://cdn.example.com/"})
		assert.ErrorIs(t, err, ErrInvalidOptionValue)
		assert.False(t, wrote)
		assert.Empty(t, c.options.CdnUrl)
	})
	t.Run("RefusesHttpCachePublic", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessSession, true)
		wrote, err := c.SaveOptionsPatch(Values{"HttpCachePublic": true})
		assert.ErrorIs(t, err, ErrInvalidOptionValue)
		assert.False(t, wrote)
		assert.False(t, c.options.HttpCachePublic)
	})
	t.Run("AcceptsDisablingPublicCaching", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessSession, true)
		c.options.HttpCachePublic = true
		_, err := c.SaveOptionsPatch(Values{"HttpCachePublic": false})
		assert.NoError(t, err)
		assert.False(t, c.options.HttpCachePublic)
	})
	t.Run("AcceptsOtherOptions", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessSession, true)
		wrote, err := c.SaveOptionsPatch(Values{"JpegQuality": 90})
		assert.NoError(t, err)
		assert.True(t, wrote)
	})
	t.Run("TokenAcceptsCdnUrl", func(t *testing.T) {
		c := newPreviewAccessConfig(t, PreviewAccessToken, true)
		wrote, err := c.SaveOptionsPatch(Values{"CdnUrl": "https://cdn.example.com/"})
		assert.NoError(t, err)
		assert.True(t, wrote)
		assert.Equal(t, "https://cdn.example.com/", c.options.CdnUrl)
	})
}

func TestConfig_PropagatePreviewAccess(t *testing.T) {
	c := newPreviewAccessConfig(t, PreviewAccessSession, true)

	prevRequired, prevCachePublic := entity.PreviewSessionRequired, thumb.CachePublic
	t.Cleanup(func() {
		entity.PreviewSessionRequired, thumb.CachePublic = prevRequired, prevCachePublic
	})

	// Public caching enabled at runtime keeps preview responses private while session is set.
	c.options.HttpCachePublic = true
	c.Propagate()
	assert.True(t, entity.PreviewSessionRequired)
	assert.False(t, thumb.CachePublic)

	c.options.PreviewAccess = PreviewAccessToken
	c.Propagate()
	assert.False(t, entity.PreviewSessionRequired)
	assert.True(t, thumb.CachePublic)
}

func TestConfig_ReportPreviewAccess(t *testing.T) {
	c := newPreviewAccessConfig(t, PreviewAccessSession, true)
	rows, _ := c.Report()

	values := make(map[string]string, len(rows))

	for _, row := range rows {
		if len(row) >= 2 {
			values[row[0]] = row[1]
		}
	}

	assert.Equal(t, "true", values["session-cookie"])
	assert.Equal(t, PreviewAccessSession, values["preview-access"])
}

func TestConfig_PublicCacheOption(t *testing.T) {
	c := newPreviewAccessConfig(t, PreviewAccessSession, true)
	assert.Equal(t, "cdn-url", c.publicCacheOption())
	c.options.HttpCachePublic = true
	assert.Equal(t, "http-cache-public", c.publicCacheOption())
}

func TestConfig_PreviewSessionRequired(t *testing.T) {
	assert.True(t, newPreviewAccessConfig(t, PreviewAccessSession, true).PreviewSessionRequired())
	assert.False(t, newPreviewAccessConfig(t, PreviewAccessToken, true).PreviewSessionRequired())

	public := newPreviewAccessConfig(t, PreviewAccessSession, true)
	public.options.Public = true
	assert.False(t, public.PreviewSessionRequired())

	portal := newPreviewAccessConfig(t, PreviewAccessSession, true)
	portal.options.Edition = Portal
	assert.False(t, portal.PreviewSessionRequired())
}
