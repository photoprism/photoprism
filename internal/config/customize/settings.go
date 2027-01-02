package customize

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v2"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/i18n"
)

// RootPath defines the default root directory used for import and index settings.
const (
	RootPath = "/"
)

// Settings represents user settings for Web UI, indexing, and import.
type Settings struct {
	UI        UISettings       `json:"ui" yaml:"UI"`
	Search    SearchSettings   `json:"search" yaml:"Search"`
	Maps      MapsSettings     `json:"maps" yaml:"Maps"`
	Features  FeatureSettings  `json:"features" yaml:"Features"`
	Import    ImportSettings   `json:"import" yaml:"Import"`
	Index     IndexSettings    `json:"index" yaml:"Index"`
	Stack     StackSettings    `json:"stack" yaml:"Stack"`
	Labels    LabelSettings    `json:"labels" yaml:"Labels"`
	Share     ShareSettings    `json:"share" yaml:"Share"`
	Download  DownloadSettings `json:"download" yaml:"Download"`
	Albums    AlbumsSettings   `json:"albums" yaml:"Albums"`
	Templates TemplateSettings `json:"templates" yaml:"Templates"`
}

// NewDefaultSettings creates a new default Settings instance.
func NewDefaultSettings() *Settings {
	return NewSettings(DefaultTheme, DefaultLanguage, DefaultTimeZone)
}

// NewSettings creates a new Settings instance.
func NewSettings(theme, language, timeZone string) *Settings {
	if theme == "" {
		theme = DefaultTheme
	}

	if language == "" {
		language = DefaultLanguage
	}

	if timeZone == "" {
		timeZone = DefaultTimeZone
	}

	return &Settings{
		UI: UISettings{
			Scrollbar:    true,
			Zoom:         false,
			OpenOnHover:  true,
			ReduceMotion: false,
			Theme:        theme,
			Language:     language,
			TimeZone:     timeZone,
			StartPage:    DefaultStartPage,
		},
		Search: SearchSettings{
			BatchSize:    -1,
			ListView:     true,
			ShowTitles:   true,
			ShowCaptions: true,
		},
		Maps: MapsSettings{
			Animate: 0,
			Style:   DefaultMapsStyle,
		},
		Features: NewFeatures(),
		Import: ImportSettings{
			Path: RootPath,
			Move: false,
			Dest: "",
		},
		Index: IndexSettings{
			Path:    RootPath,
			Rescan:  false,
			Convert: true,
		},
		Stack: StackSettings{
			UUID: true,
			Meta: true,
			Name: false,
		},
		Labels: NewLabelSettings(),
		Share: ShareSettings{
			Title: "",
		},
		Albums:   NewAlbumSettings(),
		Download: NewDownloadSettings(),
		Templates: TemplateSettings{
			Default: "index.gohtml",
		},
	}
}

// Propagate updates settings in other packages as needed.
func (s *Settings) Propagate() {
	if s.UI.Language == "" {
		s.UI.Language = DefaultLanguage
	}

	if s.UI.TimeZone == "" {
		s.UI.TimeZone = DefaultTimeZone
	}

	if s.UI.StartPage == "" {
		s.UI.StartPage = DefaultStartPage
	}

	if s.Maps.Style == "" {
		s.Maps.Style = DefaultMapsStyle
	}

	// Reset the import destination pattern unless it is already a normalized, valid value,
	// so GetDest can stay side-effect free for concurrent import workers.
	if s.Import.Dest != "" && s.Import.GetDest() != s.Import.Dest {
		s.Import.Dest = ""
	}

	SetActiveLabelSources(s.Labels.Sources)

	i18n.SetLocale(s.UI.Language)
}

// DownloadEnabled reports whether the download settings allow downloads: the Download feature is on and
// Download.Disabled is not set. Roles and exemptions are decided by the callers.
func (s *Settings) DownloadEnabled() bool {
	return s != nil && s.Features.Download && !s.Download.Disabled
}

// StackSequences checks if files should be stacked based on their file name prefix (sequential names).
func (s Settings) StackSequences() bool {
	return s.Stack.Name
}

// StackUUID checks if files should be stacked based on unique image or instance id.
func (s Settings) StackUUID() bool {
	return s.Stack.UUID
}

// StackMeta checks if files should be stacked based on their place and time metadata.
func (s Settings) StackMeta() bool {
	return s.Stack.Meta
}

// Load user settings from file.
func (s *Settings) Load(fileName string) error {
	if fileName == "" {
		return fmt.Errorf("missing settings filename")
	} else if !fs.FileExists(fileName) {
		return fmt.Errorf("settings file not found: %s", clean.Log(fileName))
	}

	name := filepath.Clean(fileName)

	yamlConfig, err := os.ReadFile(name) // #nosec G304 -- file path is provided by the caller and validated above

	if err != nil {
		return err
	}

	labelSources := loadLabelSources(yamlConfig, s.Labels.Sources)
	err = yaml.Unmarshal(yamlConfig, s)
	s.Labels.Sources = labelSources

	if err != nil {
		return err
	}

	s.Propagate()

	return nil
}

// Save user settings to a file.
func (s *Settings) Save(fileName string) error {
	if fileName == "" {
		return fmt.Errorf("missing settings filename")
	}

	data, err := yaml.Marshal(s)

	if err != nil {
		return err
	}

	s.Propagate()

	return os.WriteFile(fileName, data, fs.ModeConfigFile)
}
