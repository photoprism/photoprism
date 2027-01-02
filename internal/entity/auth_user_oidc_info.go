package entity

import (
	"strings"
	"time"

	"github.com/zitadel/oidc/v3/pkg/oidc"
	"golang.org/x/text/language"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/time/tz"
)

// OidcUserInfo returns the OpenID Connect standard claims for the user, using the user UID as the
// subject identifier, or nil if the user has no UID.
func (m *User) OidcUserInfo() *oidc.UserInfo {
	if m == nil || m.UserUID == "" {
		return nil
	}

	email := m.Email()

	info := &oidc.UserInfo{
		Subject: m.UserUID,
		UserInfoProfile: oidc.UserInfoProfile{
			PreferredUsername: m.Username(),
			UpdatedAt:         oidc.FromTime(m.UpdatedAt),
		},
		UserInfoEmail: oidc.UserInfoEmail{
			Email:         email,
			EmailVerified: oidc.Bool(email != "" && m.EmailVerified()),
		},
	}

	if name := clean.StripControl(m.DisplayName); name != "" {
		info.Name = name
	}

	if details := m.UserDetails; details != nil {
		if info.Name == "" {
			info.Name = clean.StripControl(details.DisplayName())
		}

		info.GivenName = clean.StripControl(details.GivenName)
		info.MiddleName = clean.StripControl(details.MiddleName)
		info.FamilyName = clean.StripControl(details.FamilyName)
		info.Nickname = clean.StripControl(details.NickName)
		info.Profile = clean.StripControl(details.ProfileURL)
		info.Picture = clean.StripControl(details.AvatarURL)
		info.Website = clean.StripControl(details.SiteURL)
		info.Birthdate = oidcBirthdate(details)
		info.PhoneNumber = clean.StripControl(details.UserPhone)
		info.Address = oidcAddress(details)

		switch gender := strings.ToLower(clean.StripControl(details.UserGender)); gender {
		case GenderMale, GenderFemale, GenderOther:
			info.Gender = oidc.Gender(gender)
		}
	}

	if settings := m.UserSettings; settings != nil {
		if locale := oidcLocale(settings); locale != nil {
			info.Locale = locale
		}

		if zone := tz.Sanitize(settings.UITimeZone); zone != "" && !tz.IsLocal(zone) {
			info.Zoneinfo = zone
		}
	}

	return info
}

// oidcBirthdate returns the user's birthdate in ISO 8601 YYYY-MM-DD format if all parts form a valid date.
func oidcBirthdate(details *UserDetails) string {
	if details == nil || details.BirthYear < 1000 || details.BirthYear > 9999 || details.BirthMonth < 1 || details.BirthMonth > 12 || details.BirthDay < 1 || details.BirthDay > 31 {
		return ""
	}

	date := time.Date(details.BirthYear, time.Month(details.BirthMonth), details.BirthDay, 0, 0, 0, 0, time.UTC)

	if date.Year() != details.BirthYear || int(date.Month()) != details.BirthMonth || date.Day() != details.BirthDay {
		return ""
	}

	return date.Format("2006-01-02")
}

// oidcAddress returns the user's address claim with the stored location and a recognized country code, or nil.
func oidcAddress(details *UserDetails) *oidc.UserInfoAddress {
	if details == nil {
		return nil
	}

	address := &oidc.UserInfoAddress{
		Locality: clean.StripControl(details.UserLocation),
		Country:  FindCountryCode(details.UserCountry),
	}

	if address.Locality == "" && address.Country == "" {
		return nil
	}

	return address
}

// oidcLocale returns the user's UI language as an OpenID Connect locale, or nil if it is not a valid locale.
func oidcLocale(settings *UserSettings) *oidc.Locale {
	if settings == nil {
		return nil
	}

	web := clean.WebLocale(settings.UILanguage, "")

	if web == "" {
		return nil
	}

	tag, err := language.Parse(web)

	if err != nil {
		return nil
	}

	return oidc.NewLocale(tag)
}
