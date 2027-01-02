package customize

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/fs"
)

// restoreLabelSources restores the label sources in use after the test.
func restoreLabelSources(t *testing.T) {
	t.Helper()
	saved := activeLabelSources.Load()
	t.Cleanup(func() { activeLabelSources.Store(saved) })
}

func TestNewLabelSettings(t *testing.T) {
	assert.Equal(t, LabelSources{Title: true, Caption: true, Subject: true, Keywords: true}, NewLabelSettings().Sources)
	assert.Equal(t, NewLabelSettings(), NewDefaultSettings().Labels)
}

func TestActiveLabelSources(t *testing.T) {
	restoreLabelSources(t)

	t.Run("Default", func(t *testing.T) {
		activeLabelSources.Store(nil)
		assert.Equal(t, NewLabelSettings().Sources, ActiveLabelSources())
	})
	t.Run("Concurrent", func(t *testing.T) {
		var wg sync.WaitGroup

		for i := range 8 {
			wg.Go(func() {
				for range 100 {
					SetActiveLabelSources(LabelSources{Title: i%2 == 0, Caption: i%2 == 0})
					sources := ActiveLabelSources()
					assert.Equal(t, sources.Title, sources.Caption)
				}
			})
		}

		wg.Wait()
	})
}

func TestSetActiveLabelSources(t *testing.T) {
	restoreLabelSources(t)
	sources := LabelSources{Subject: true}
	SetActiveLabelSources(sources)
	sources.Title = true
	assert.Equal(t, LabelSources{Subject: true}, ActiveLabelSources())
}

func TestSettings_Labels(t *testing.T) {
	restoreLabelSources(t)
	all := NewLabelSettings().Sources

	for name, tt := range map[string]struct {
		yaml     string
		expected LabelSources
	}{
		"Missing":      {"Stack:\n  Name: true\n", all},
		"Empty":        {"Labels:\n", all},
		"EmptySources": {"Labels:\n  Sources:\n", all},
		"EmptyMap":     {"Labels: {}\n", all},
		"EmptyValue":   {"Labels:\n  Sources:\n    Title:\n    Caption: false\n", LabelSources{Title: true, Subject: true, Keywords: true}},
		"TitleOnly":    {"Labels:\n  Sources:\n    Title: false\n", LabelSources{Caption: true, Subject: true, Keywords: true}},
		"All":          {"Labels:\n  Sources:\n    Title: false\n    Caption: false\n    Subject: false\n    Keywords: false\n", LabelSources{}},
	} {
		t.Run(name, func(t *testing.T) {
			fileName := filepath.Join(t.TempDir(), "settings.yml")
			require.NoError(t, os.WriteFile(fileName, []byte(tt.yaml), fs.ModeConfigFile))
			SetActiveLabelSources(LabelSources{Keywords: true})
			s := NewDefaultSettings()
			require.NoError(t, s.Load(fileName))
			assert.Equal(t, tt.expected, s.Labels.Sources)
			assert.Equal(t, tt.expected, ActiveLabelSources())

			// The sources are also used and stored when the settings are saved.
			SetActiveLabelSources(LabelSources{Keywords: true})
			require.NoError(t, s.Save(fileName))
			assert.Equal(t, tt.expected, ActiveLabelSources())
			reloaded := NewDefaultSettings()
			require.NoError(t, reloaded.Load(fileName))
			assert.Equal(t, tt.expected, reloaded.Labels.Sources)
		})
	}
	t.Run("Json", func(t *testing.T) {
		s := NewDefaultSettings()
		require.NoError(t, json.Unmarshal([]byte(`{"labels":{"sources":{"caption":false}}}`), s))
		assert.Equal(t, LabelSources{Title: true, Subject: true, Keywords: true}, s.Labels.Sources)
	})
	t.Run("JsonNull", func(t *testing.T) {
		for _, body := range []string{`{"labels":null}`, `{"labels":{"sources":null}}`, `{"labels":{"sources":{"title":null}}}`} {
			s := NewDefaultSettings()
			require.NoError(t, json.Unmarshal([]byte(body), s))
			assert.Equal(t, all, s.Labels.Sources, body)
		}
	})
}

// TestSettings_Labels_Invalid checks that an invalid value does not affect other settings, as they are saved again
// if the file cannot be loaded.
func TestSettings_Labels_Invalid(t *testing.T) {
	restoreLabelSources(t)
	all := NewLabelSettings().Sources

	for name, tt := range map[string]struct {
		yaml     string
		expected LabelSources
	}{
		"String":       {"Labels:\n  Sources:\n    Title: \"false\"\n    Caption: false\n", LabelSources{Title: true, Subject: true, Keywords: true}},
		"Number":       {"Labels:\n  Sources:\n    Title: 0\n", all},
		"List":         {"Labels:\n  Sources: [Title, Caption]\n", all},
		"Bool":         {"Labels: false\n", all},
		"OtherSetting": {"Labels:\nIndex:\n  Convert: [1]\n", all},
	} {
		t.Run(name, func(t *testing.T) {
			fileName := filepath.Join(t.TempDir(), "settings.yml")
			require.NoError(t, os.WriteFile(fileName, []byte("UI:\n  Theme: onyx\n"+tt.yaml+"Stack:\n  Name: true\n"), fs.ModeConfigFile))
			s := NewDefaultSettings()
			assert.Error(t, s.Load(fileName))
			assert.Equal(t, "onyx", s.UI.Theme)
			assert.True(t, s.Stack.Name)
			assert.Equal(t, tt.expected, s.Labels.Sources)
		})
	}
}

func TestLoadLabelSources(t *testing.T) {
	t.Run("Defaults", func(t *testing.T) {
		defaults := LabelSources{Subject: true}
		assert.Equal(t, LabelSources{Title: true, Subject: true}, loadLabelSources([]byte("Labels:\n  Sources:\n    Title: true\n"), defaults))
		assert.Equal(t, LabelSources{Subject: true}, defaults)
	})
	t.Run("Invalid", func(t *testing.T) {
		assert.Equal(t, LabelSources{Title: true}, loadLabelSources([]byte("\t"), LabelSources{Title: true}))
	})
}
