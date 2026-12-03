package customize

import (
	"encoding/json"

	"github.com/photoprism/photoprism/pkg/clean"
)

// UISettings represents user interface settings.
type UISettings struct {
	Scrollbar    bool   `json:"scrollbar" yaml:"Scrollbar"`
	Zoom         bool   `json:"zoom" yaml:"Zoom"`
	OpenOnHover  bool   `json:"openOnHover" yaml:"OpenOnHover"`
	ReduceMotion bool   `json:"reduceMotion" yaml:"ReduceMotion"`
	Theme        string `json:"theme" yaml:"Theme"`
	Language     string `json:"language" yaml:"Language"`
	TimeZone     string `json:"timeZone" yaml:"TimeZone"`
	StartPage    string `json:"startPage" yaml:"StartPage"`
}

// MarshalJSON returns the settings as JSON, with a language alias such as "ku" replaced by the code it stands for.
// The stored value is kept, since settings are saved as YAML and user preferences in their own columns.
func (s UISettings) MarshalJSON() ([]byte, error) {
	type uiSettings UISettings
	v := uiSettings(s)
	v.Language = clean.LocaleAlias(v.Language)
	return json.Marshal(v)
}
