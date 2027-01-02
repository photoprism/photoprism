package entity

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/photoprism/photoprism/pkg/time/tz"
)

func TestUser_OidcUserInfo(t *testing.T) {
	t.Run("NilUser", func(t *testing.T) {
		var user *User
		assert.Nil(t, user.OidcUserInfo())
	})
	t.Run("EmptyUID", func(t *testing.T) {
		user := &User{UserName: "alice"}
		assert.Nil(t, user.OidcUserInfo())
	})
	t.Run("CompleteProfile", func(t *testing.T) {
		verified := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
		updated := time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC)

		user := &User{
			UserUID:     "uqxetse3cy5eo9z2",
			UserName:    "alice",
			DisplayName: "Alice Example",
			UserEmail:   "alice@example.com",
			VerifiedAt:  &verified,
			UpdatedAt:   updated,
			UserDetails: &UserDetails{
				NameTitle:    "Dr.",
				GivenName:    "Alice",
				MiddleName:   "B.",
				FamilyName:   "Example",
				NickName:     "Ali",
				UserGender:   "Female",
				UserPhone:    "+1 555 0100",
				UserLocation: "Berlin",
				UserCountry:  "de",
				ProfileURL:   "https://example.com/alice",
				AvatarURL:    "https://example.com/alice.jpg",
				SiteURL:      "https://alice.example.com",
				BirthYear:    1990,
				BirthMonth:   5,
				BirthDay:     17,
			},
			UserSettings: &UserSettings{
				UILanguage: "de_DE",
				UITimeZone: "Europe/Berlin",
			},
		}

		info := user.OidcUserInfo()
		require.NotNil(t, info)
		assert.Equal(t, "uqxetse3cy5eo9z2", info.Subject)
		assert.Equal(t, "alice", info.PreferredUsername)
		assert.Equal(t, "Alice Example", info.Name)
		assert.Equal(t, "Alice", info.GivenName)
		assert.Equal(t, "B.", info.MiddleName)
		assert.Equal(t, "Example", info.FamilyName)
		assert.Equal(t, "Ali", info.Nickname)
		assert.Equal(t, "https://example.com/alice", info.Profile)
		assert.Equal(t, "https://example.com/alice.jpg", info.Picture)
		assert.Equal(t, "https://alice.example.com", info.Website)
		assert.Equal(t, oidc.Gender("female"), info.Gender)
		assert.Equal(t, "1990-05-17", info.Birthdate)
		assert.Equal(t, "alice@example.com", info.Email)
		assert.Equal(t, oidc.Bool(true), info.EmailVerified)
		assert.Equal(t, "+1 555 0100", info.PhoneNumber)
		require.NotNil(t, info.Address)
		assert.Equal(t, "Berlin", info.Address.Locality)
		assert.Equal(t, "de", info.Address.Country)
		require.NotNil(t, info.Locale)
		assert.Equal(t, "de-DE", info.Locale.String())
		assert.Equal(t, "Europe/Berlin", info.Zoneinfo)
		assert.Equal(t, oidc.FromTime(updated), info.UpdatedAt)
	})
	t.Run("MinimalProfile", func(t *testing.T) {
		user := &User{
			UserUID:   "uqxqg7i1kperxvu7",
			UserName:  "guest",
			UserEmail: "guest@example.com",
		}

		info := user.OidcUserInfo()
		require.NotNil(t, info)
		assert.Equal(t, "uqxqg7i1kperxvu7", info.Subject)
		assert.Equal(t, "guest", info.PreferredUsername)
		assert.Empty(t, info.Name)
		assert.Equal(t, "guest@example.com", info.Email)
		assert.Equal(t, oidc.Bool(false), info.EmailVerified)
		assert.Empty(t, info.Birthdate)
		assert.Nil(t, info.Address)
		assert.Nil(t, info.Locale)
		assert.Empty(t, info.Zoneinfo)
		assert.Equal(t, oidc.Time(0), info.UpdatedAt)
	})
	t.Run("DisplayNameFromDetails", func(t *testing.T) {
		user := &User{
			UserUID:  "uqxc08w3d0ej2283",
			UserName: "bob",
			UserDetails: &UserDetails{
				GivenName:  "Robert",
				FamilyName: "Rich",
				NickName:   "Bob",
			},
		}

		info := user.OidcUserInfo()
		require.NotNil(t, info)
		assert.Equal(t, "Robert Rich", info.Name)
		assert.Equal(t, "Bob", info.Nickname)
	})
	t.Run("UnverifiedEmail", func(t *testing.T) {
		user := &User{
			UserUID:   "uqxc08w3d0ej2283",
			UserName:  "bob",
			UserEmail: "bob@example.com",
		}

		info := user.OidcUserInfo()
		require.NotNil(t, info)
		assert.Equal(t, oidc.Bool(false), info.EmailVerified)
	})
	t.Run("InvalidSettings", func(t *testing.T) {
		user := &User{
			UserUID:  "uqxc08w3d0ej2283",
			UserName: "bob",
			UserSettings: &UserSettings{
				UILanguage: "invalid_locale_code",
				UITimeZone: "not a timezone!",
			},
		}

		info := user.OidcUserInfo()
		require.NotNil(t, info)
		assert.Nil(t, info.Locale)
		assert.Empty(t, info.Zoneinfo)
	})
	t.Run("LocalTimeZone", func(t *testing.T) {
		user := &User{
			UserUID:  "uqxc08w3d0ej2283",
			UserName: "bob",
			UserSettings: &UserSettings{
				UITimeZone: tz.Local,
			},
		}

		info := user.OidcUserInfo()
		require.NotNil(t, info)
		assert.Empty(t, info.Zoneinfo)
	})
}

func TestOidcBirthdate(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, "1981-01-22", oidcBirthdate(&UserDetails{BirthYear: 1981, BirthMonth: 1, BirthDay: 22}))
	})
	t.Run("NilDetails", func(t *testing.T) {
		assert.Equal(t, "", oidcBirthdate(nil))
	})
	t.Run("Incomplete", func(t *testing.T) {
		assert.Equal(t, "", oidcBirthdate(&UserDetails{BirthYear: 1981, BirthMonth: -1, BirthDay: -1}))
	})
	t.Run("InvalidDay", func(t *testing.T) {
		assert.Equal(t, "", oidcBirthdate(&UserDetails{BirthYear: 1981, BirthMonth: 2, BirthDay: 30}))
	})
	t.Run("OutOfRange", func(t *testing.T) {
		assert.Equal(t, "", oidcBirthdate(&UserDetails{BirthYear: 999, BirthMonth: 1, BirthDay: 1}))
	})
}

func TestOidcAddress(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		address := oidcAddress(&UserDetails{UserLocation: "Berlin", UserCountry: "de"})
		require.NotNil(t, address)
		assert.Equal(t, "Berlin", address.Locality)
		assert.Equal(t, "de", address.Country)
	})
	t.Run("LocalityOnly", func(t *testing.T) {
		address := oidcAddress(&UserDetails{UserLocation: "Berlin", UserCountry: "zz"})
		require.NotNil(t, address)
		assert.Equal(t, "Berlin", address.Locality)
		assert.Empty(t, address.Country)
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Nil(t, oidcAddress(&UserDetails{UserCountry: "zz"}))
	})
	t.Run("NilDetails", func(t *testing.T) {
		assert.Nil(t, oidcAddress(nil))
	})
}

func TestOidcLocale(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		locale := oidcLocale(&UserSettings{UILanguage: "pt_BR"})
		require.NotNil(t, locale)
		assert.Equal(t, "pt-BR", locale.String())
	})
	t.Run("Invalid", func(t *testing.T) {
		assert.Nil(t, oidcLocale(&UserSettings{UILanguage: "invalid_locale_code"}))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Nil(t, oidcLocale(&UserSettings{}))
	})
	t.Run("NilSettings", func(t *testing.T) {
		assert.Nil(t, oidcLocale(nil))
	})
}
