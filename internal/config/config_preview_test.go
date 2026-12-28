package config

import (
	"path/filepath"
	"testing"

	"github.com/sirupsen/logrus"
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

	// Previews that require a session need the cookie, also if the option is disabled.
	assert.True(t, newPreviewAccessConfig(t, PreviewAccessSession, false).SessionCookie())

	public := newPreviewAccessConfig(t, PreviewAccessSession, false)
	public.options.Public = true
	assert.False(t, public.SessionCookie())

	portal := newPreviewAccessConfig(t, PreviewAccessSession, false)
	portal.options.Edition = Portal
	assert.False(t, portal.SessionCookie())
}

func TestConfig_PreviewAccessOption(t *testing.T) {
	assert.Empty(t, newPreviewAccessConfig(t, " ", false).previewAccessOption())
	assert.Equal(t, PreviewAccessSession, newPreviewAccessConfig(t, " Session ", false).previewAccessOption())
	assert.Equal(t, "sesion", newPreviewAccessConfig(t, "Sesion", false).previewAccessOption())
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
		c := newPreviewAccessConfig(t, "sesion", true)
		assert.Equal(t, PreviewAccessToken, c.PreviewAccess())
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

// previewAccessWarnings returns the messages that reportPreviewAccess logs as system warnings.
func previewAccessWarnings(t *testing.T, c *Config) (messages []string) {
	t.Helper()

	hook := systemLogHook(t)

	c.reportPreviewAccess()

	for _, entry := range hook.AllEntries() {
		assert.Equal(t, logrus.WarnLevel, entry.Level)
		messages = append(messages, entry.Message)
	}

	return messages
}

func TestConfig_ReportPreviewAccessWarnings(t *testing.T) {
	const cdnUrl = "https://cdn.example.com/"

	cases := []struct {
		name     string
		access   string
		cookie   bool
		modify   func(o *Options)
		warnings []string
	}{
		{"Token", PreviewAccessToken, false, func(o *Options) { o.CdnUrl = cdnUrl }, nil},
		{"Empty", "", true, func(o *Options) { o.CdnUrl = cdnUrl }, nil},
		{"Session", PreviewAccessSession, true, nil, nil},
		{"SessionWithoutCookie", PreviewAccessSession, false, nil, nil},
		{"SessionWithCdnUrl", PreviewAccessSession, true, func(o *Options) { o.CdnUrl = cdnUrl }, []string{"not from cdn-url"}},
		{"SessionWithCdnUrlEqualToSiteUrl", PreviewAccessSession, true, func(o *Options) { o.SiteUrl, o.CdnUrl = cdnUrl, cdnUrl }, []string{"cdn-url enables public caching"}},
		{"SessionWithHttpCachePublic", PreviewAccessSession, true, func(o *Options) { o.HttpCachePublic = true }, []string{"http-cache-public is enabled"}},
		{"SessionWithAll", PreviewAccessSession, false, func(o *Options) { o.CdnUrl, o.HttpCachePublic = cdnUrl, true },
			[]string{"not from cdn-url", "http-cache-public is enabled"}},
		{"Misspelled", " Sesion ", false, func(o *Options) { o.CdnUrl = cdnUrl }, []string{"'sesion' is not supported, using token, so previews do not require a session (use token or session)"}},
		{"Strict", "strict", true, nil, []string{"'strict' is not supported"}},
		{"PublicMode", PreviewAccessSession, false, func(o *Options) { o.Public = true }, []string{"ignored in public mode"}},
		{"Portal", PreviewAccessSession, false, func(o *Options) { o.Edition, o.CdnUrl = Portal, cdnUrl }, []string{"ignored by the portal"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newPreviewAccessConfig(t, tc.access, tc.cookie)

			if tc.modify != nil {
				tc.modify(c.options)
			}

			warnings := previewAccessWarnings(t, c)
			require.Len(t, warnings, len(tc.warnings))

			for i, expected := range tc.warnings {
				assert.Contains(t, warnings[i], "preview-access")
				assert.Contains(t, warnings[i], expected)
			}
		})
	}
}

func TestConfig_PreviewAccessContentUri(t *testing.T) {
	const cdnUrl = "https://cdn.example.com"

	withCdn := func(access string) *Config {
		c := newPreviewAccessConfig(t, access, true)
		c.options.CdnUrl = cdnUrl + "/"
		c.options.CdnVideo = true
		return c
	}

	t.Run("Session", func(t *testing.T) {
		c := withCdn(PreviewAccessSession)
		assert.Equal(t, c.ApiUri(), c.ContentUri())
		assert.Equal(t, c.ApiUri(), c.VideoUri())
		assert.Equal(t, cdnUrl+c.BaseUri(StaticUri), c.StaticUri())
	})
	t.Run("Token", func(t *testing.T) {
		c := withCdn(PreviewAccessToken)
		assert.Equal(t, cdnUrl+c.ApiUri(), c.ContentUri())
		assert.Equal(t, cdnUrl+c.ApiUri(), c.VideoUri())
	})
	t.Run("SessionInPublicMode", func(t *testing.T) {
		c := withCdn(PreviewAccessSession)
		c.options.Public = true
		assert.Equal(t, cdnUrl+c.ApiUri(), c.ContentUri())
	})
}

func TestConfig_PreviewAccessClientConfig(t *testing.T) {
	c := NewTestConfig("config")
	t.Cleanup(c.CleanupTestFolder)

	prev := *c.options
	t.Cleanup(func() { *c.options = prev; c.Propagate() })

	c.SetAuthMode(AuthModePasswd)
	c.options.PreviewAccess = PreviewAccessSession
	c.options.CdnUrl = "https://cdn.example.com/"
	c.options.CdnVideo = true
	c.Propagate()

	for name, cfg := range map[string]*ClientConfig{"Public": c.ClientPublic(), "Share": c.ClientShare(), "User": c.ClientUser(false)} {
		assert.Equal(t, c.ApiUri(), cfg.ContentUri, name)
		assert.Equal(t, c.ApiUri(), cfg.VideoUri, name)
		assert.Equal(t, "https://cdn.example.com"+c.BaseUri(StaticUri), cfg.StaticUri, name)
	}
}

func TestConfig_PreviewAccessPatch(t *testing.T) {
	c := newPreviewAccessConfig(t, PreviewAccessSession, true)

	for _, patch := range []Values{{"CdnUrl": "https://cdn.example.com/"}, {"HttpCachePublic": true}} {
		wrote, err := c.SaveOptionsPatch(patch)
		require.NoError(t, err)
		assert.True(t, wrote)
	}

	assert.Equal(t, "https://cdn.example.com/", c.options.CdnUrl)
	assert.True(t, c.options.HttpCachePublic)
	assert.Equal(t, c.ApiUri(), c.ContentUri())
	assert.True(t, c.PreviewSessionRequired())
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
