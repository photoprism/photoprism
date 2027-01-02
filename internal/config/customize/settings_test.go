package customize

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/pkg/fs"
)

func TestNewSettings(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		s := NewDefaultSettings()
		assert.IsType(t, new(Settings), s)
		assert.Equal(t, DefaultTheme, s.UI.Theme)
		assert.Equal(t, DefaultLanguage, s.UI.Language)
		assert.Equal(t, DefaultTimeZone, s.UI.TimeZone)
		assert.Equal(t, DefaultStartPage, s.UI.StartPage)
		assert.Equal(t, true, s.UI.Scrollbar)
		assert.Equal(t, false, s.UI.Zoom)
		assert.Equal(t, true, s.UI.OpenOnHover)
		assert.Equal(t, false, s.UI.ReduceMotion)
		assert.Equal(t, DefaultMapsStyle, s.Maps.Style)
	})
	t.Run("Custom", func(t *testing.T) {
		s := NewSettings("test", "fr", "Europe/Paris")
		assert.IsType(t, new(Settings), s)
		assert.Equal(t, "test", s.UI.Theme)
		assert.Equal(t, "fr", s.UI.Language)
		assert.Equal(t, "Europe/Paris", s.UI.TimeZone)
		assert.Equal(t, true, s.Search.ListView)
		assert.Equal(t, true, s.Search.ShowTitles)
		assert.Equal(t, true, s.Search.ShowCaptions)
		assert.Equal(t, DefaultStartPage, s.UI.StartPage)
		assert.Equal(t, DefaultMapsStyle, s.Maps.Style)
		s.UI.Language = ""
		s.UI.TimeZone = ""
		s.UI.StartPage = ""
		s.Maps.Style = ""
		s.Propagate()
		assert.Equal(t, DefaultLanguage, s.UI.Language)
		assert.Equal(t, DefaultTimeZone, s.UI.TimeZone)
		assert.Equal(t, DefaultStartPage, s.UI.StartPage)
		assert.Equal(t, DefaultMapsStyle, s.Maps.Style)
	})
	t.Run("ImportDest", func(t *testing.T) {
		s := NewDefaultSettings()
		// A normalized, valid pattern is preserved.
		s.Import.Dest = "2006/01/20060102_150405_82F63B78.jpg"
		s.Propagate()
		assert.Equal(t, "2006/01/20060102_150405_82F63B78.jpg", s.Import.Dest)
		// An invalid or denormalized pattern is reset so GetDest falls back to the default.
		s.Import.Dest = "/1/2/20060102_150405_82F63B78.jpg"
		s.Propagate()
		assert.Equal(t, "", s.Import.Dest)
		assert.Equal(t, DefaultImportDest, s.Import.GetDest())
	})
}

func TestSettings_Load(t *testing.T) {
	t.Run("ExistingFilename", func(t *testing.T) {
		s := NewDefaultSettings()

		if err := s.Load("testdata/settings.yml"); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "onyx", s.UI.Theme)
		assert.Equal(t, "de", s.UI.Language)
	})
	t.Run("NotExistingFilename", func(t *testing.T) {
		s := NewDefaultSettings()

		err := s.Load("testdata/settings_123.yml")

		assert.Error(t, err)

		assert.Equal(t, "default", s.UI.Theme)
		assert.Equal(t, "en", s.UI.Language)
	})
}

// TestSettings_Audit checks that the audit page is shown unless this was turned off, whatever permissions the admin has who
// saves the settings.
func TestSettings_Audit(t *testing.T) {
	fileName := filepath.Join(t.TempDir(), "settings.yml")

	// load returns the stored feature, or the default without one.
	load := func(t *testing.T, yaml string) *Settings {
		t.Helper()
		require.NoError(t, os.WriteFile(fileName, []byte(yaml), fs.ModeFile))
		s := NewDefaultSettings()
		require.NoError(t, s.Load(fileName))

		return s
	}

	assert.True(t, load(t, "Features:\n  Logs: false\n").Features.Audit)
	assert.False(t, load(t, "Features:\n  Audit: false\n").Features.Audit)
	assert.True(t, load(t, "Features:\n  Audit: true\n").Features.Audit)

	require.False(t, acl.Rules.Allow(acl.ResourceAudit, acl.RoleAdmin, acl.ActionView))

	for _, enabled := range []bool{true, false} {
		s := NewDefaultSettings()
		s.Features.Audit = enabled
		assert.Equal(t, enabled, s.ApplyACL(acl.Rules, acl.RoleAdmin).Features.Audit)
		assert.Equal(t, enabled, s.ApplyScope("audit").Features.Audit)
		assert.False(t, s.ApplyScope("photos").Features.Audit)
	}
}

func TestSettings_Save(t *testing.T) {
	t.Run("ExistingFilename", func(t *testing.T) {
		s := NewDefaultSettings()

		assert.Equal(t, "default", s.UI.Theme)
		assert.Equal(t, "en", s.UI.Language)

		s.UI.Theme = "onyx"
		s.UI.Language = "de"

		assert.Equal(t, "onyx", s.UI.Theme)
		assert.Equal(t, "de", s.UI.Language)

		if err := s.Save("testdata/settings.yml"); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("NotExistingFilename", func(t *testing.T) {
		s := NewDefaultSettings()
		s.UI.Theme = "onyx"
		s.UI.Language = "de"
		// Set the UI booleans to non-default values so the round-trip proves their yaml tags map.
		s.UI.Scrollbar = false
		s.UI.ReduceMotion = true

		assert.Equal(t, "onyx", s.UI.Theme)
		assert.Equal(t, "de", s.UI.Language)

		if err := s.Save("testdata/settings_tmp.yml"); err != nil {
			t.Fatal(err)
		}

		reloaded := NewDefaultSettings()
		if err := reloaded.Load("testdata/settings_tmp.yml"); err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, false, reloaded.UI.Scrollbar)
		assert.Equal(t, true, reloaded.UI.ReduceMotion)

		if err := os.Remove("testdata/settings_tmp.yml"); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSettings_Stacks(t *testing.T) {
	s := NewDefaultSettings()

	assert.False(t, s.StackSequences())
	assert.True(t, s.StackUUID())
	assert.True(t, s.StackMeta())
}

// TestSettings_Export checks defaults, legacy YAML, and explicit choices on disk.
func TestSettings_Export(t *testing.T) {
	original := DefaultFeatures
	t.Cleanup(func() { DefaultFeatures = original })
	t.Setenv("PHOTOPRISM_DISABLE_FEATURES", "")
	DefaultFeatures = initDefaultFeatures()

	t.Run("DefaultAndCopy", func(t *testing.T) {
		settings := NewDefaultSettings()
		assert.True(t, settings.Features.Export)
		settings.Features.Export = false
		assert.True(t, DefaultFeatures.Export)
	})
	t.Run("LegacyYaml", func(t *testing.T) {
		name := filepath.Join(t.TempDir(), "settings.yml")
		require.NoError(t, os.WriteFile(name, []byte("Features:\n  Download: false\n"), fs.ModeConfigFile))
		settings := NewDefaultSettings()
		require.NoError(t, settings.Load(name))
		assert.True(t, settings.Features.Export)
		assert.False(t, settings.Features.Download)
	})
	t.Run("LegacyYamlDisabledDefault", func(t *testing.T) {
		t.Setenv("PHOTOPRISM_DISABLE_FEATURES", "export")
		DefaultFeatures = initDefaultFeatures()
		t.Cleanup(func() { DefaultFeatures = original })
		name := filepath.Join(t.TempDir(), "settings.yml")
		require.NoError(t, os.WriteFile(name, []byte("Features:\n  Download: true\n"), fs.ModeConfigFile))
		settings := NewDefaultSettings()
		require.NoError(t, settings.Load(name))
		assert.False(t, settings.Features.Export)
		assert.True(t, settings.Features.Download)
	})

	for _, test := range []struct {
		name    string
		enabled bool
	}{
		{"Enabled", true},
		{"Disabled", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			name := filepath.Join(t.TempDir(), "settings.yml")
			settings := NewDefaultSettings()
			settings.Features.Export = test.enabled
			settings.Features.Download = !test.enabled
			require.NoError(t, settings.Save(name))

			yamlData, err := os.ReadFile(name) // #nosec G304 -- path is confined to t.TempDir()
			require.NoError(t, err)
			assert.Contains(t, string(yamlData), "Export: "+strconv.FormatBool(test.enabled))
			jsonData, err := json.Marshal(settings.Features)
			require.NoError(t, err)
			assert.Contains(t, string(jsonData), "\"export\":"+strconv.FormatBool(test.enabled))

			reloaded := NewDefaultSettings()
			reloaded.Features.Export = !test.enabled
			require.NoError(t, reloaded.Load(name))
			assert.Equal(t, test.enabled, reloaded.Features.Export)
			assert.Equal(t, !test.enabled, reloaded.Features.Download)
		})
	}
}

func TestSettings_DownloadEnabled(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		assert.True(t, NewDefaultSettings().DownloadEnabled())
	})
	t.Run("FeatureDisabled", func(t *testing.T) {
		s := NewDefaultSettings()
		s.Features.Download = false
		assert.False(t, s.DownloadEnabled())
	})
	t.Run("DownloadDisabled", func(t *testing.T) {
		s := NewDefaultSettings()
		s.Download.Disabled = true
		assert.False(t, s.DownloadEnabled())
	})
	t.Run("Nil", func(t *testing.T) {
		var s *Settings
		assert.False(t, s.DownloadEnabled())
	})
}
