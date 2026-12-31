package entity

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/service/maps"
	"github.com/photoprism/photoprism/pkg/fs"
)

func TestNewCountry(t *testing.T) {
	t.Run("UnknownCountry", func(t *testing.T) {
		country := NewCountry("", "")

		assert.Equal(t, &UnknownCountry, country)
	})
	t.Run("UnitedStates", func(t *testing.T) {
		country := NewCountry("us", "United States")

		assert.Equal(t, "United States", country.CountryName)
		assert.Equal(t, "united-states", country.CountrySlug)
	})
	t.Run("AlternativeName", func(t *testing.T) {
		for _, name := range []string{"us", "USA", "United States of America"} {
			assert.Equal(t, "United States", NewCountry("us", name).CountryName, name)
		}
	})
	t.Run("Germany", func(t *testing.T) {
		country := NewCountry("de", "Germany")

		assert.Equal(t, "Germany", country.CountryName)
		assert.Equal(t, "germany", country.CountrySlug)
	})
}

func TestFirstOrCreateCountry(t *testing.T) {
	t.Run("Es", func(t *testing.T) {
		country := NewCountry("es", "spain")
		country = FirstOrCreateCountry(country)
		if country == nil {
			t.Fatal("country must not be nil")
		}
	})
	t.Run("De", func(t *testing.T) {
		country := &Country{ID: "de"}
		r := FirstOrCreateCountry(country)
		if r == nil {
			t.Fatal("country must not be nil")
		}
	})
}

// TestCountry_EntityEvents pins the countries content-channel payload to the UID-only
// invariant: countries.created carries a []string of stable country codes, never entity fields.
func TestCountry_EntityEvents(t *testing.T) {
	t.Run("CreatedPublishesCodeOnly", func(t *testing.T) {
		const code = "qq" // User-assigned ISO 3166 range; not a real fixture country.

		// Force the create branch to fire regardless of prior runs, -count>1, or cache state.
		removeTestCountry := func() {
			countryCache.Delete(code)
			assert.NoError(t, UnscopedDb().Delete(&Country{}, "id = ?", code).Error)
		}
		removeTestCountry()
		t.Cleanup(removeTestCountry)

		sub := event.Subscribe("countries.created")
		t.Cleanup(func() { event.Unsubscribe(sub) })

		country := FirstOrCreateCountry(NewCountry(code, "Event Test Country"))

		if country == nil {
			t.Fatal("country must not be nil")
		}

		assert.Equal(t, code, country.ID)

		select {
		case msg := <-sub.Receiver:
			assert.Equal(t, "countries.created", msg.Name)
			ids, ok := msg.Fields["entities"].([]string)
			assert.True(t, ok, "entities payload should be []string, got %T", msg.Fields["entities"])
			assert.Equal(t, []string{code}, ids)
		case <-time.After(2 * time.Second):
			t.Fatal("expected one countries.created event")
		}
	})
}

func TestCountry_Name(t *testing.T) {
	country := NewCountry("xy", "Neverland")
	assert.Equal(t, "Neverland", country.Name())
}

func TestCountry_Code(t *testing.T) {
	country := NewCountry("xy", "Neverland")
	assert.Equal(t, "xy", country.Code())
}

func TestFindCountryCode(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		for value, want := range map[string]string{
			"DE":                       "de",
			"de":                       "de",
			" De\t":                    "de",
			"Germany":                  "de",
			"GERMANY":                  "de",
			"Deutschland":              "de",
			"UK":                       "gb",
			"United Kingdom":           "gb",
			"USA":                      "us",
			"united states of america": "us",
			"Congo":                    "cg",
			"CD":                       "cd",
			"American Samoa":           "as",
			"R\u00e9union":             "re",
			"R\u00c9UNION":             "re",
			"C\u00f4te d'Ivoire":       "ci",
			"\u00c5land Islands":       "ax",
			"\u00d6sterreich":          "at",
		} {
			assert.Equal(t, want, FindCountryCode(value), "%q", value)
		}
	})
	t.Run("Territories", func(t *testing.T) {
		// Territories have a code of their own, also if pictures get that of the country they belong to.
		for value, want := range map[string]string{
			"American Samoa":       "as",
			"Aruba":                "aw",
			"Curacao":              "cw",
			"CURA\u00c7AO":         "cw",
			"French Guiana":        "gf",
			"French Polynesia":     "pf",
			"Guadeloupe":           "gp",
			"Guam":                 "gu",
			"Hong Kong":            "hk",
			"Macao":                "mo",
			"Macau":                "mo",
			"Martinique":           "mq",
			"MART\u0130N\u0130QUE": "mq",
			"Mayotte":              "yt",
			"New Caledonia":        "nc",
			"Puerto Rico":          "pr",
			"Sint Maarten":         "sx",
			"Svalbard":             "sj",
			"US Virgin":            "vi",
			"US Virgin Islands":    "vi",
			"\u00c5land":           "ax",
		} {
			assert.Equal(t, want, FindCountryCode(value), "%q", value)
		}
	})
	t.Run("AlternativeNames", func(t *testing.T) {
		// Each alternative name must exist in the list, or txt.Countries decides.
		names := make(map[string]bool, len(maps.CountryNames))

		for _, name := range maps.CountryNames {
			names[name] = true
		}

		for alt, name := range altCountryNames {
			assert.True(t, names[name], alt)
		}
	})
	t.Run("Unknown", func(t *testing.T) {
		// Values are neither matched by single words nor shortened.
		for _, value := range []string{"", " ", "zz", "ZZ", "Unknown", "unknown", "-", "xx", "Atlantis", "Ger", "germany 1",
			"Federal Republic of Germany", "Germany, France", "\u010cad", "de\x00", "_"} {
			assert.Empty(t, FindCountryCode(value), "%q", value)
		}
	})
	t.Run("SharedName", func(t *testing.T) {
		// Repeated, since the order in which the names are compared is random.
		for range 50 {
			assert.Equal(t, "cg", FindCountryCode("Congo"))
		}
	})
	t.Run("SharedNames", func(t *testing.T) {
		// The code of each name that several countries have in the list must be defined.
		count := make(map[string]int, len(maps.CountryNames))

		for _, name := range maps.CountryNames {
			count[strings.ToLower(name)]++
		}

		for name, n := range count {
			_, defined := sharedCountryNames[name]
			assert.Equal(t, n > 1, defined, name)
		}

		assert.Len(t, sharedCountryNames, 1)
	})
	t.Run("AllNames", func(t *testing.T) {
		// Each name in the list gives its own code, except for those that several countries share.
		for code, name := range maps.CountryNames {
			want := code

			if code == UnknownID {
				want = ""
			} else if shared, ok := sharedCountryNames[strings.ToLower(name)]; ok {
				want = shared
			}

			assert.Equal(t, want, FindCountryCode(name), name)
		}
	})
}

// TestCountryCodes checks that country codes from forms and YAML files are stored in lower case.
func TestCountryCodes(t *testing.T) {
	t.Run("PhotoForm", func(t *testing.T) {
		m := createKeywordPhoto(t, "Belarus Form")
		m.PhotoCountry = "by"
		frm, err := form.NewPhoto(m)
		require.NoError(t, err)
		frm.PhotoCountry, frm.PlaceSrc = "BY", SrcManual
		require.NoError(t, SavePhotoForm(m, frm))

		var stored string
		require.NoError(t, UnscopedDb().Model(&Photo{}).Where("id = ?", m.ID).Pluck("photo_country", &stored).Error)
		assert.Equal(t, "by", stored)

		var ids []string
		require.NoError(t, UnscopedDb().Model(&Country{}).Where("id IN ('by', 'BY')").Pluck("id", &ids).Error)
		assert.NotContains(t, ids, "BY")
	})
	t.Run("PhotoYaml", func(t *testing.T) {
		// Sidecar files do not contain the country, and one in a file is ignored.
		data, err := (&Photo{PhotoUID: "ps6sg6be2lvl0y99", PhotoCountry: "BY"}).Yaml()
		require.NoError(t, err)
		assert.NotContains(t, string(data), "BY")

		fileName := filepath.Join(t.TempDir(), "photo.yml")
		require.NoError(t, fs.WriteFile(fileName, []byte("Title: Belarus\nCountry: BY\nPhotoCountry: BY\n"), fs.ModeFile))
		m := Photo{PhotoCountry: "zz"}
		require.NoError(t, m.LoadFromYaml(fileName))
		assert.Equal(t, "Belarus", m.PhotoTitle)
		assert.Equal(t, "zz", m.PhotoCountry)
	})
	t.Run("AlbumForm", func(t *testing.T) {
		m := NewAlbum("Belarus Form", AlbumManual)
		require.NoError(t, m.Create())
		t.Cleanup(func() { _ = m.DeletePermanently() })
		frm, err := form.NewAlbum(m)
		require.NoError(t, err)
		frm.AlbumCountry = "BY"
		require.NoError(t, m.SaveForm(frm))
		assert.Equal(t, "by", FindAlbum(Album{AlbumUID: m.AlbumUID}).AlbumCountry)
	})
	t.Run("AlbumYaml", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "album.yml")
		require.NoError(t, fs.WriteFile(fileName, []byte("Title: Belarus\nCountry: BY\n"), fs.ModeFile))
		m := Album{}
		require.NoError(t, m.LoadFromYaml(fileName))
		assert.Equal(t, "Belarus", m.AlbumTitle)
		assert.Equal(t, "by", m.AlbumCountry)
	})
	t.Run("UserForm", func(t *testing.T) {
		m := FirstOrCreateUser(&User{UserName: "saveformcountry", DisplayName: "Save Form Country", UserRole: acl.RoleGuest.String()})
		require.NotNil(t, m)
		t.Cleanup(func() { deleteTestUser(t, m) })
		frm, err := m.Form()
		require.NoError(t, err)
		frm.UserDetails.UserCountry = "BY"
		require.NoError(t, m.SaveForm(frm, m, false, false))
		assert.Equal(t, "by", FindUserByUID(m.UserUID).Details().UserCountry)
	})
}
