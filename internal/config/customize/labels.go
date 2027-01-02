package customize

import (
	"sync/atomic"

	"gopkg.in/yaml.v2"
)

// LabelSettings represents settings for the labels of pictures.
type LabelSettings struct {
	Sources LabelSources `json:"sources" yaml:"Sources"`
}

// LabelSources represents the texts that assign labels to pictures.
type LabelSources struct {
	Title    bool `json:"title" yaml:"Title"`
	Caption  bool `json:"caption" yaml:"Caption"`
	Subject  bool `json:"subject" yaml:"Subject"`
	Keywords bool `json:"keywords" yaml:"Keywords"`
}

// activeLabelSources holds the label sources set by Settings.Propagate.
var activeLabelSources atomic.Pointer[LabelSources]

// NewLabelSettings returns the default label settings.
func NewLabelSettings() LabelSettings {
	return LabelSettings{
		Sources: LabelSources{
			Title:    true,
			Caption:  true,
			Subject:  true,
			Keywords: true,
		},
	}
}

// ActiveLabelSources returns the label sources of the settings in use, or the defaults if there are none yet.
// It can be called while the settings are being changed.
func ActiveLabelSources() LabelSources {
	if sources := activeLabelSources.Load(); sources != nil {
		return *sources
	}

	return NewLabelSettings().Sources
}

// SetActiveLabelSources changes the label sources in use.
func SetActiveLabelSources(sources LabelSources) {
	activeLabelSources.Store(&sources)
}

// loadLabelSources returns the label sources in the YAML settings, with the specified defaults for values that are
// missing, empty, or invalid. Decoding an empty section or value into the settings sets it to false.
func loadLabelSources(data []byte, defaults LabelSources) LabelSources {
	type sources struct {
		Title    *bool `yaml:"Title"`
		Caption  *bool `yaml:"Caption"`
		Subject  *bool `yaml:"Subject"`
		Keywords *bool `yaml:"Keywords"`
	}

	var settings struct {
		Labels struct {
			Sources sources `yaml:"Sources"`
		} `yaml:"Labels"`
	}

	// Empty values replace the pointers and not the values they point to.
	settings.Labels.Sources = sources{&defaults.Title, &defaults.Caption, &defaults.Subject, &defaults.Keywords}

	// Errors are reported when the settings are decoded.
	_ = yaml.Unmarshal(data, &settings)

	return defaults
}
