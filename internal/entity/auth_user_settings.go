package entity

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/time/tz"
)

// UserSettings stores per-user UI, indexing, and workflow preferences.
type UserSettings struct {
	UserUID              string    `gorm:"type:bytes;size:42;primaryKey;autoIncrement:false;" json:"-" yaml:"UserUID"`
	UITheme              string    `gorm:"type:bytes;size:32;column:ui_theme;" json:"UITheme,omitempty" yaml:"UITheme,omitempty"`
	UIStartPage          string    `gorm:"size:64;column:ui_start_page;default:'default';" json:"UIStartPage,omitempty" yaml:"UIStartPage,omitempty"`
	UILanguage           string    `gorm:"type:bytes;size:32;column:ui_language;" json:"UILanguage,omitempty" yaml:"UILanguage,omitempty"`
	UITimeZone           string    `gorm:"type:bytes;size:64;column:ui_time_zone;" json:"UITimeZone,omitempty" yaml:"UITimeZone,omitempty"`
	MapsStyle            string    `gorm:"type:bytes;size:32;" json:"MapsStyle,omitempty" yaml:"MapsStyle,omitempty"`
	MapsAnimate          int       `gorm:"default:0;size:32;" json:"MapsAnimate,omitempty" yaml:"MapsAnimate,omitempty"`
	IndexPath            string    `gorm:"type:bytes;size:1024;" json:"IndexPath,omitempty" yaml:"IndexPath,omitempty"`
	IndexRescan          int       `gorm:"default:0;size:32;" json:"IndexRescan,omitempty" yaml:"IndexRescan,omitempty"`
	ImportPath           string    `gorm:"type:bytes;size:1024;" json:"ImportPath,omitempty" yaml:"ImportPath,omitempty"`
	ImportMove           int       `gorm:"default:0;size:32;" json:"ImportMove,omitempty" yaml:"ImportMove,omitempty"`
	DownloadOriginals    int       `gorm:"default:0;size:32;" json:"DownloadOriginals,omitempty" yaml:"DownloadOriginals,omitempty"`
	DownloadMediaRaw     int       `gorm:"default:0;size:32;" json:"DownloadMediaRaw,omitempty" yaml:"DownloadMediaRaw,omitempty"`
	DownloadMediaSidecar int       `gorm:"default:0;size:32;" json:"DownloadMediaSidecar,omitempty" yaml:"DownloadMediaSidecar,omitempty"`
	SearchListView       int       `gorm:"default:0;size:32;" json:"SearchListView,omitempty" yaml:"SearchListView,omitempty"`
	SearchShowTitles     int       `gorm:"default:0;size:32;" json:"SearchShowTitles,omitempty" yaml:"SearchShowTitles,omitempty"`
	SearchShowCaptions   int       `gorm:"default:0;size:32;" json:"SearchShowCaptions,omitempty" yaml:"SearchShowCaptions,omitempty"`
	UploadPath           string    `gorm:"type:bytes;size:1024;" json:"UploadPath,omitempty" yaml:"UploadPath,omitempty"`
	CreatedAt            time.Time `json:"CreatedAt" yaml:"-"`
	UpdatedAt            time.Time `json:"UpdatedAt" yaml:"-"`
}

// userSettingsTypeBytes is the byte budget of the theme, language, and maps style columns.
const userSettingsTypeBytes = 32

// TableName returns the entity table name.
func (UserSettings) TableName() string {
	return "auth_users_settings"
}

// MarshalJSON returns the settings as JSON, with a language alias such as "ku" replaced by the code it stands for.
// The stored value is kept, as in customize.UISettings.
func (m UserSettings) MarshalJSON() ([]byte, error) {
	type userSettings UserSettings
	v := userSettings(m)
	v.UILanguage = clean.LocaleAlias(v.UILanguage)
	return json.Marshal(v)
}

// NewUserSettings allocates a settings record bound to the provided user UID.
func NewUserSettings(uid string) *UserSettings {
	return &UserSettings{UserUID: uid}
}

// CreateUserSettings ensures settings exist for the given user, creating them if missing.
func CreateUserSettings(user *User) error {
	if user == nil {
		return fmt.Errorf("user is nil")
	}

	if user.GetUID() == "" {
		return fmt.Errorf("empty user uid")
	}

	user.UserSettings = NewUserSettings(user.GetUID())

	if err := Db().Where("user_uid = ?", user.GetUID()).First(user.UserSettings).Error; err == nil {
		return nil
	}

	return user.UserSettings.Create()
}

// HasID tests if the entity has a valid uid.
func (m *UserSettings) HasID() bool {
	return rnd.IsUID(m.UserUID, UserUID)
}

// Create inserts the settings, which requires a valid user UID.
func (m *UserSettings) Create() error {
	if !m.HasID() {
		return ErrInvalidUserUID
	}

	return Db().Create(m).Error
}

// Save updates the settings or inserts them if they do not exist yet, which requires a valid user UID.
func (m *UserSettings) Save() error {
	if !m.HasID() {
		return ErrInvalidUserUID
	}

	return Db().Save(m).Error
}

// Updates multiple properties in the database.
func (m *UserSettings) Updates(values any) error {
	return UnscopedDb().Model(m).Updates(values).Error
}

// Apply applies the settings provided to the user preferences and keeps current values if they are not specified.
func (m *UserSettings) Apply(s *customize.Settings) *UserSettings {
	// UI preferences.
	if s.UI.Theme != "" {
		m.UITheme = Clip(clean.Type(s.UI.Theme), userSettingsTypeBytes)
	}

	if s.UI.StartPage != "" {
		m.UIStartPage = clean.Type(s.UI.StartPage)
	}

	if s.UI.Language != "" {
		m.UILanguage = Clip(clean.Type(s.UI.Language), userSettingsTypeBytes)
	}

	if zone := tz.Sanitize(s.UI.TimeZone); zone != "" {
		m.UITimeZone = zone
	}

	// Maps preferences.
	if s.Maps.Style != "" {
		m.MapsStyle = Clip(clean.Type(s.Maps.Style), userSettingsTypeBytes)

		if s.Maps.Animate > 0 {
			m.MapsAnimate = min(s.Maps.Animate, math.MaxInt32)
		} else {
			m.MapsAnimate = -1
		}
	}

	// Index preferences.
	if s.Index.Path != "" {
		m.IndexPath = ClipPath(clean.StripControl(s.Index.Path))

		if s.Index.Rescan {
			m.IndexRescan = 1
		} else {
			m.IndexRescan = -1
		}
	}

	// Import preferences.
	if s.Import.Path != "" {
		m.ImportPath = ClipPath(clean.StripControl(s.Import.Path))

		if s.Import.Move {
			m.ImportMove = 1
		} else {
			m.ImportMove = -1
		}
	}

	// Download preferences.
	if s.Download.Name != "" {
		if s.Download.Originals {
			m.DownloadOriginals = 1
		} else {
			m.DownloadOriginals = -1
		}

		if s.Download.MediaRaw {
			m.DownloadMediaRaw = 1
		} else {
			m.DownloadMediaRaw = -1
		}

		if s.Download.MediaSidecar {
			m.DownloadMediaSidecar = 1
		} else {
			m.DownloadMediaSidecar = -1
		}
	}

	// Search preferences.
	if s.Search.BatchSize != 0 {
		if s.Search.ListView {
			m.SearchListView = 1
		} else {
			m.SearchListView = -1
		}

		if s.Search.ShowTitles {
			m.SearchShowTitles = 1
		} else {
			m.SearchShowTitles = -1
		}

		if s.Search.ShowCaptions {
			m.SearchShowCaptions = 1
		} else {
			m.SearchShowCaptions = -1
		}
	}

	return m
}

// ApplyTo applies the user preferences to the client settings and keeps the default settings if they are not specified.
func (m *UserSettings) ApplyTo(s *customize.Settings) *customize.Settings {
	if m.UITheme != "" {
		s.UI.Theme = m.UITheme
	}

	if m.UIStartPage != "" {
		s.UI.StartPage = clean.Type(m.UIStartPage)
	} else if s.UI.StartPage == "" {
		s.UI.StartPage = "default"
	}

	if m.UILanguage != "" {
		s.UI.Language = m.UILanguage
	}

	if m.UITimeZone != "" {
		s.UI.TimeZone = m.UITimeZone
	}

	if m.MapsStyle != "" {
		s.Maps.Style = m.MapsStyle
	}

	if m.MapsAnimate > 0 {
		s.Maps.Animate = m.MapsAnimate
	} else if m.MapsAnimate < 0 {
		s.Maps.Animate = 0
	}

	if m.IndexPath != "" {
		s.Index.Path = m.IndexPath
	}

	if m.IndexRescan > 0 {
		s.Index.Rescan = true
	} else if m.IndexRescan < 0 {
		s.Index.Rescan = false
	}

	if m.ImportPath != "" {
		s.Import.Path = m.ImportPath
	}

	if m.ImportMove > 0 {
		s.Import.Move = true
	} else if m.ImportMove < 0 {
		s.Import.Move = false
	}

	if m.DownloadOriginals > 0 {
		s.Download.Originals = true
	} else if m.DownloadOriginals < 0 {
		s.Download.Originals = false
	}

	if m.DownloadMediaRaw > 0 {
		s.Download.MediaRaw = true
	} else if m.DownloadMediaRaw < 0 {
		s.Download.MediaRaw = false
	}

	if m.DownloadMediaSidecar > 0 {
		s.Download.MediaSidecar = true
	} else if m.DownloadMediaSidecar < 0 {
		s.Download.MediaSidecar = false
	}

	if s.Search.BatchSize <= 0 {
		s.Search.BatchSize = -1
	}

	if m.SearchListView > 0 {
		s.Search.ListView = true
	} else if m.SearchListView < 0 {
		s.Search.ListView = false
	}

	if m.SearchShowTitles > 0 {
		s.Search.ShowTitles = true
	} else if m.SearchShowTitles < 0 {
		s.Search.ShowTitles = false
	}

	if m.SearchShowCaptions > 0 {
		s.Search.ShowCaptions = true
	} else if m.SearchShowCaptions < 0 {
		s.Search.ShowCaptions = false
	}

	return s
}
