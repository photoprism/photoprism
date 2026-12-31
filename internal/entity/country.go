package entity

import (
	"strings"

	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/service/maps"
	"github.com/photoprism/photoprism/pkg/txt"
)

// altCountryNames captures alternate spellings mapped to canonical country names, including those of territories
// for which txt.Countries has the code of the country they belong to.
var altCountryNames = map[string]string{
	"us":                       "United States",
	"usa":                      "United States",
	"US":                       "United States",
	"USA":                      "United States",
	"United States of America": "United States",
	"united states of america": "United States",
	"uk":                       "United Kingdom",
	"macau":                    "Macao",
	"curacao":                  "Curaçao",
	"åland":                    "Åland Islands",
	"svalbard":                 "Svalbard and Jan Mayen",
	"us virgin":                "US Virgin Islands",
	"":                         "Unknown",
}

// sharedCountryNames maps lowercase names that several countries have in maps.CountryNames to the code of the
// country with this short name in ISO 3166.
var sharedCountryNames = map[string]string{
	"congo": "cg",
}

// Countries represents a list of countries.
type Countries []Country

// Country represents a country entry used for labeling photos and locations.
type Country struct {
	ID                 string `gorm:"type:bytes;size:2;primaryKey" json:"ID" yaml:"ID"`
	CountrySlug        string `gorm:"type:bytes;size:160;uniqueIndex:uix_countries_country_slug;" json:"Slug" yaml:"-"`
	CountryName        string `gorm:"size:160;" json:"Name" yaml:"Name,omitempty"`
	CountryDescription string `gorm:"size:2048;" json:"Description,omitempty" yaml:"Description,omitempty"`
	CountryNotes       string `gorm:"size:1024;" json:"Notes,omitempty" yaml:"Notes,omitempty"`
	CountryPhoto       *Photo `gorm:"-:migration" json:"-" yaml:"-"`
	CountryPhotoID     uint   `gorm:"size:32" json:"-" yaml:"-"`
	New                bool   `gorm:"-" json:"-" yaml:"-"`
}

// TableName returns the entity table name.
func (Country) TableName() string {
	return "countries"
}

// UnknownCountry is the fallback entry used when no country code is known.
var UnknownCountry = Country{
	ID:          UnknownID,
	CountryName: maps.CountryNames[UnknownID],
	CountrySlug: UnknownID,
}

// CreateUnknownCountry ensures the fallback country exists in the database.
func CreateUnknownCountry() {
	UnknownCountry = *FirstOrCreateCountry(&UnknownCountry)
}

// NewCountry creates a new Country entity, normalizing name and slug.
func NewCountry(countryCode string, countryName string) *Country {
	if countryCode == "" {
		return &UnknownCountry
	}

	if altName, ok := altCountryNames[countryName]; ok {
		countryName = altName
	}

	result := &Country{
		ID:          countryCode,
		CountryName: txt.Clip(countryName, txt.ClipName),
		CountrySlug: txt.Slug(countryName),
	}

	return result
}

// FindCountryCode returns the code of the country with the given two-letter code or name, or an empty string if
// there is none. The value is compared as a whole, ignoring letter case and surrounding spaces.
func FindCountryCode(s string) string {
	key := strings.ToLower(strings.TrimSpace(s))
	name := key

	if _, ok := maps.CountryNames[key]; ok && key != UnknownID {
		return key
	} else if code, shared := sharedCountryNames[key]; shared {
		return code
	}

	if alt, ok := altCountryNames[key]; ok {
		name = alt
	}

	for code, n := range maps.CountryNames {
		if code != UnknownID && strings.EqualFold(n, name) {
			return code
		}
	}

	return txt.Countries[key]
}

// Create inserts a new row to the database.
func (m *Country) Create() error {
	return Db().Create(m).Error
}

// FirstOrCreateCountry returns the existing row, inserts a new row or nil in case of errors.
func FirstOrCreateCountry(m *Country) *Country {
	if cacheData, ok := countryCache.Get(m.ID); ok {
		log.Tracef("country: cache hit for %s", m.ID)

		return cacheData.(*Country)
	}

	result := Country{}

	if findErr := Db().Where("id = ?", m.ID).First(&result).Error; findErr == nil {
		countryCache.SetDefault(m.ID, &result)
		return &result
	} else if createErr := m.Create(); createErr == nil {
		if !m.Unknown() {
			// Content channels carry only stable identities, never entity fields; publish the country code.
			event.EntitiesCreated("countries", []string{m.ID})

			event.Publish("count.countries", event.Data{
				"count": 1,
			})
		}
		countryCache.SetDefault(m.ID, m)
		return m
	} else if err := Db().Where("id = ?", m.ID).First(&result).Error; err == nil {
		countryCache.SetDefault(m.ID, &result)
		return &result
	} else {
		log.Errorf("country: %s (find or create %s)", createErr, m.ID)
	}

	return &UnknownCountry
}

// AfterCreate sets the New column used for database callback
func (m *Country) AfterCreate(tx *gorm.DB) error {
	m.New = true
	return nil
}

// Code returns country code
func (m *Country) Code() string {
	return m.ID
}

// Name returns country name
func (m *Country) Name() string {
	return m.CountryName
}

// Unknown returns true if the country is not a known country.
func (m *Country) Unknown() bool {
	return m.ID == "" || m.ID == UnknownCountry.ID
}
