package oidc

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/photoprism/photoprism/pkg/authn"
)

// entraUserInfo is a userinfo response shaped like the one of Microsoft Entra ID, which has no username claim.
const entraUserInfo = `{"sub":"OQwbK4n9H1u2xqN8yZJ4h3l7aPzX0c5vR6sT2eW1dYk","name":"Søren Møller","given_name":"Søren",
"family_name":"Møller","picture":"https://graph.microsoft.com/v1.0/me/photo/$value","email":"soren.moller@example.com"}`

// testUserInfo decodes a userinfo response.
func testUserInfo(t *testing.T, data string) *oidc.UserInfo {
	t.Helper()
	info := &oidc.UserInfo{}
	require.NoError(t, json.Unmarshal([]byte(data), info))
	return info
}

// testIDToken decodes the claims of an ID token.
func testIDToken(t *testing.T, data string) *oidc.IDTokenClaims {
	t.Helper()
	claims := &oidc.IDTokenClaims{}
	require.NoError(t, json.Unmarshal([]byte(data), claims))
	return claims
}

func TestUsernameClaims(t *testing.T) {
	const sub = "OQwbK4n9H1u2xqN8yZJ4h3l7aPzX0c5vR6sT2eW1dYk"

	t.Run("EntraShaped", func(t *testing.T) {
		info := testUserInfo(t, entraUserInfo)
		idToken := testIDToken(t, `{"iss":"https://login.microsoftonline.com/tenant/v2.0","sub":"`+sub+`",
			"name":"Søren Møller","preferred_username":"soren.moller@example.com","email":"soren.moller@example.com"}`)

		// Without the ID token, no claim yields an ASCII username.
		assert.Empty(t, Username(info, authn.OidcClaimPreferredUsername))
		assert.True(t, SkipsClaim(info, authn.OidcClaimPreferredUsername))

		result := UsernameClaims(info, idToken, authn.OidcClaimPreferredUsername)
		assert.Equal(t, "soren.moller@example.com", result.PreferredUsername)
		assert.Equal(t, "Søren Møller", result.Name)
		assert.False(t, bool(result.EmailVerified))
		assert.Equal(t, "soren.moller", Username(result, authn.OidcClaimPreferredUsername))
		assert.Empty(t, info.PreferredUsername, "userinfo unchanged")
	})
	t.Run("UserInfoValuesKept", func(t *testing.T) {
		info := testUserInfo(t, `{"sub":"`+sub+`","name":"Jane Doe","nickname":"jd","preferred_username":"jane"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","name":"Other","nickname":"other","preferred_username":"other"}`)

		result := UsernameClaims(info, idToken, authn.OidcClaimPreferredUsername)
		assert.Equal(t, "jane", result.PreferredUsername)
		assert.Equal(t, "Jane Doe", result.Name)
		assert.Equal(t, "jd", result.Nickname)
		assert.Equal(t, "jane", Username(result, authn.OidcClaimPreferredUsername))
	})
	t.Run("EmptyUserInfoValuesKept", func(t *testing.T) {
		// A claim the userinfo returns, even empty, is not taken from the ID token.
		info := testUserInfo(t, `{"sub":"`+sub+`","name":"","nickname":"","preferred_username":""}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","name":"Jane Doe","nickname":"jd","preferred_username":"jane"}`)

		result := UsernameClaims(info, idToken, authn.OidcClaimPreferredUsername)
		assert.Empty(t, result.PreferredUsername)
		assert.Empty(t, result.Name)
		assert.Empty(t, result.Nickname)
	})
	t.Run("NoSubject", func(t *testing.T) {
		info := testUserInfo(t, `{"email":"jane@example.com"}`)
		idToken := testIDToken(t, `{"preferred_username":"jane"}`)

		assert.Same(t, info, UsernameClaims(info, idToken, authn.OidcClaimPreferredUsername))
	})
	t.Run("NameAndNickname", func(t *testing.T) {
		info := testUserInfo(t, `{"sub":"`+sub+`"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","name":"Jane Doe","nickname":"jd"}`)

		result := UsernameClaims(info, idToken, authn.OidcClaimPreferredUsername)
		assert.Equal(t, "Jane Doe", result.Name)
		assert.Equal(t, "jd", result.Nickname)
		assert.Equal(t, "jd", Username(result, authn.OidcClaimNickname))
	})
	t.Run("NotASCII", func(t *testing.T) {
		// Claims from the ID token are subject to the same username rules.
		info := testUserInfo(t, entraUserInfo)
		idToken := testIDToken(t, `{"sub":"`+sub+`","preferred_username":"søren"}`)

		result := UsernameClaims(info, idToken, authn.OidcClaimPreferredUsername)
		assert.Equal(t, "søren", result.PreferredUsername)
		assert.Empty(t, Username(result, authn.OidcClaimPreferredUsername))
		assert.True(t, SkipsClaim(result, authn.OidcClaimPreferredUsername))
	})
	t.Run("OtherSubject", func(t *testing.T) {
		info := testUserInfo(t, entraUserInfo)
		idToken := testIDToken(t, `{"sub":"other","preferred_username":"soren.moller@example.com"}`)

		assert.Same(t, info, UsernameClaims(info, idToken, authn.OidcClaimPreferredUsername))
	})
	t.Run("NoIDToken", func(t *testing.T) {
		info := testUserInfo(t, entraUserInfo)

		assert.Same(t, info, UsernameClaims(info, nil, authn.OidcClaimPreferredUsername))
		assert.Nil(t, UsernameClaims(nil, testIDToken(t, `{"sub":"`+sub+`"}`), authn.OidcClaimPreferredUsername))
	})
	t.Run("EmailVerified", func(t *testing.T) {
		info := testUserInfo(t, `{"sub":"`+sub+`","email":"Jane@Example.com"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","email":"jane@example.com","email_verified":true}`)

		result := UsernameClaims(info, idToken, authn.OidcClaimEmail)
		assert.True(t, bool(result.EmailVerified))
		assert.Equal(t, "jane@example.com", VerifiedEmail(result))
		assert.False(t, bool(info.EmailVerified), "userinfo unchanged")
	})
	t.Run("EmailVerifiedOtherClaim", func(t *testing.T) {
		// Other username claims do not take the verification from the ID token.
		info := testUserInfo(t, `{"sub":"`+sub+`","email":"jane@example.com"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","email":"jane@example.com","email_verified":true}`)

		for _, claim := range []string{authn.OidcClaimPreferredUsername, authn.OidcClaimName, authn.OidcClaimNickname} {
			assert.False(t, bool(UsernameClaims(info, idToken, claim).EmailVerified), claim)
		}
	})
	t.Run("EmailUsername", func(t *testing.T) {
		info := testUserInfo(t, `{"sub":"`+sub+`","email":"jane@example.com"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","email":"jane@example.com","email_verified":true}`)

		assert.Empty(t, Username(info, authn.OidcClaimEmail))
		assert.Equal(t, "jane@example.com", Username(UsernameClaims(info, idToken, authn.OidcClaimEmail), authn.OidcClaimEmail))
	})
	t.Run("EmailVerifiedString", func(t *testing.T) {
		info := testUserInfo(t, `{"sub":"`+sub+`","email":"jane@example.com"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","email":"jane@example.com","email_verified":"true"}`)

		assert.False(t, bool(UsernameClaims(info, idToken, authn.OidcClaimEmail).EmailVerified))
	})
	t.Run("EmailVerifiedOtherAddress", func(t *testing.T) {
		info := testUserInfo(t, `{"sub":"`+sub+`","email":"jane@example.com"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","email":"john@example.com","email_verified":true}`)

		assert.False(t, bool(UsernameClaims(info, idToken, authn.OidcClaimEmail).EmailVerified))
	})
	t.Run("EmailVerifiedNoAddress", func(t *testing.T) {
		info := testUserInfo(t, `{"sub":"`+sub+`"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","email":"jane@example.com","email_verified":true}`)

		result := UsernameClaims(info, idToken, authn.OidcClaimEmail)
		assert.False(t, bool(result.EmailVerified))
		assert.Empty(t, result.Email)
	})
	t.Run("EmailNotVerifiedInUserInfo", func(t *testing.T) {
		// A userinfo that states the address is not verified keeps that.
		info := testUserInfo(t, `{"sub":"`+sub+`","email":"jane@example.com","email_verified":false}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","email":"jane@example.com","email_verified":true}`)

		assert.False(t, bool(UsernameClaims(info, idToken, authn.OidcClaimEmail).EmailVerified))
	})
}

func TestLacksClaim(t *testing.T) {
	t.Run("Missing", func(t *testing.T) {
		assert.True(t, lacksClaim(testUserInfo(t, `{"sub":"s"}`), authn.OidcClaimName, ""))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.False(t, lacksClaim(testUserInfo(t, `{"sub":"s","name":""}`), authn.OidcClaimName, ""))
	})
	t.Run("Value", func(t *testing.T) {
		// A value counts also without the key, as in userinfo built in code.
		info := &oidc.UserInfo{}
		info.Name = "Jane"
		assert.False(t, lacksClaim(info, authn.OidcClaimName, info.Name))
	})
}

func TestIdTokenEmailVerified(t *testing.T) {
	t.Run("Verified", func(t *testing.T) {
		assert.True(t, idTokenEmailVerified(testIDToken(t, `{"email":"Jane@Example.com","email_verified":true}`), "jane@example.com"))
	})
	t.Run("False", func(t *testing.T) {
		assert.False(t, idTokenEmailVerified(testIDToken(t, `{"email":"jane@example.com","email_verified":false}`), "jane@example.com"))
	})
	t.Run("String", func(t *testing.T) {
		assert.False(t, idTokenEmailVerified(testIDToken(t, `{"email":"jane@example.com","email_verified":"true"}`), "jane@example.com"))
	})
	t.Run("OtherAddress", func(t *testing.T) {
		assert.False(t, idTokenEmailVerified(testIDToken(t, `{"email":"john@example.com","email_verified":true}`), "jane@example.com"))
	})
	t.Run("NoAddress", func(t *testing.T) {
		assert.False(t, idTokenEmailVerified(testIDToken(t, `{"email_verified":true}`), ""))
	})
	t.Run("NotASCII", func(t *testing.T) {
		// Addresses are compared as provided, so a Kelvin sign is not folded to "k" on either side.
		assert.False(t, idTokenEmailVerified(testIDToken(t, `{"email":"\u212Aelly@example.com","email_verified":true}`), "kelly@example.com"))
		assert.False(t, idTokenEmailVerified(testIDToken(t, `{"email":"kelly@example.com","email_verified":true}`), "\u212Aelly@example.com"))
	})
}
