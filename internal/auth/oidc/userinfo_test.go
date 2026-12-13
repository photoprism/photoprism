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

func TestUserInfoWithIDToken(t *testing.T) {
	const sub = "OQwbK4n9H1u2xqN8yZJ4h3l7aPzX0c5vR6sT2eW1dYk"

	t.Run("EntraShaped", func(t *testing.T) {
		info := testUserInfo(t, entraUserInfo)
		idToken := testIDToken(t, `{"iss":"https://login.microsoftonline.com/tenant/v2.0","sub":"`+sub+`",
			"name":"Søren Møller","preferred_username":"soren.moller@example.com","email":"soren.moller@example.com"}`)

		// Without the ID token, no claim yields an ASCII username.
		assert.Empty(t, Username(info, authn.OidcClaimPreferredUsername))
		assert.True(t, SkipsClaim(info, authn.OidcClaimPreferredUsername))

		result := UserInfoWithIDToken(info, idToken)
		assert.Equal(t, "soren.moller@example.com", result.PreferredUsername)
		assert.Equal(t, "Søren Møller", result.Name)
		assert.False(t, bool(result.EmailVerified))
		assert.Equal(t, "soren.moller", Username(result, authn.OidcClaimPreferredUsername))
		assert.Empty(t, info.PreferredUsername, "userinfo unchanged")
	})
	t.Run("UserInfoValuesKept", func(t *testing.T) {
		info := testUserInfo(t, `{"sub":"`+sub+`","name":"Jane Doe","nickname":"jd","preferred_username":"jane","email":"jane@example.com"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","name":"Other","nickname":"other","preferred_username":"other","email":"other@example.com"}`)

		result := UserInfoWithIDToken(info, idToken)
		assert.Equal(t, "jane", result.PreferredUsername)
		assert.Equal(t, "Jane Doe", result.Name)
		assert.Equal(t, "jd", result.Nickname)
		assert.Equal(t, "jane@example.com", result.Email)
		assert.Equal(t, "jane", Username(result, authn.OidcClaimPreferredUsername))
	})
	t.Run("EmptyUserInfoValuesKept", func(t *testing.T) {
		// A claim the userinfo returns, even empty, is not taken from the ID token.
		info := testUserInfo(t, `{"sub":"`+sub+`","name":"","nickname":"","preferred_username":"","email":""}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","name":"Jane Doe","nickname":"jd","preferred_username":"jane","email":"jane@example.com","email_verified":true}`)

		result := UserInfoWithIDToken(info, idToken)
		assert.Empty(t, result.PreferredUsername)
		assert.Empty(t, result.Name)
		assert.Empty(t, result.Nickname)
		assert.Empty(t, result.Email)
		assert.False(t, bool(result.EmailVerified))
	})
	t.Run("NameAndNickname", func(t *testing.T) {
		info := testUserInfo(t, `{"sub":"`+sub+`"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","name":"Jane Doe","nickname":"jd"}`)

		result := UserInfoWithIDToken(info, idToken)
		assert.Equal(t, "Jane Doe", result.Name)
		assert.Equal(t, "jd", result.Nickname)
		assert.Equal(t, "jd", Username(result, authn.OidcClaimNickname))
	})
	t.Run("NotASCII", func(t *testing.T) {
		// Claims from the ID token are subject to the same username rules.
		info := testUserInfo(t, entraUserInfo)
		idToken := testIDToken(t, `{"sub":"`+sub+`","preferred_username":"søren"}`)

		result := UserInfoWithIDToken(info, idToken)
		assert.Equal(t, "søren", result.PreferredUsername)
		assert.Empty(t, Username(result, authn.OidcClaimPreferredUsername))
		assert.True(t, SkipsClaim(result, authn.OidcClaimPreferredUsername))
	})
	t.Run("OtherSubject", func(t *testing.T) {
		info := testUserInfo(t, entraUserInfo)
		idToken := testIDToken(t, `{"sub":"other","preferred_username":"soren.moller@example.com"}`)

		assert.Same(t, info, UserInfoWithIDToken(info, idToken))
	})
	t.Run("NoSubject", func(t *testing.T) {
		info := testUserInfo(t, `{"email":"jane@example.com"}`)
		idToken := testIDToken(t, `{"preferred_username":"jane","email":"jane@example.com","email_verified":true}`)

		assert.Same(t, info, UserInfoWithIDToken(info, idToken))
	})
	t.Run("NoIDToken", func(t *testing.T) {
		info := testUserInfo(t, entraUserInfo)

		assert.Same(t, info, UserInfoWithIDToken(info, nil))
		assert.Nil(t, UserInfoWithIDToken(nil, testIDToken(t, `{"sub":"`+sub+`"}`)))
	})
	t.Run("EmailVerified", func(t *testing.T) {
		info := testUserInfo(t, `{"sub":"`+sub+`","email":"Jane@Example.com"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","email":"jane@example.com","email_verified":true}`)

		result := UserInfoWithIDToken(info, idToken)
		assert.True(t, bool(result.EmailVerified))
		assert.Equal(t, "jane@example.com", VerifiedEmail(result))
		assert.False(t, bool(info.EmailVerified), "userinfo unchanged")
		assert.Equal(t, "jane@example.com", Username(result, authn.OidcClaimEmail))
	})
	t.Run("EmailFromIDToken", func(t *testing.T) {
		// Without an address in userinfo, the ID token's address and its verification are used.
		info := testUserInfo(t, `{"sub":"`+sub+`"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","email":"jane@example.com","email_verified":true}`)

		result := UserInfoWithIDToken(info, idToken)
		assert.Equal(t, "jane@example.com", result.Email)
		assert.Equal(t, "jane@example.com", VerifiedEmail(result))
	})
	t.Run("EmailFromIDTokenVerifiedInUserInfo", func(t *testing.T) {
		// A userinfo that verifies no address does not verify the address of the ID token.
		for _, idToken := range []string{
			`{"sub":"` + sub + `","email":"jane@example.com","email_verified":false}`,
			`{"sub":"` + sub + `","email":"jane@example.com"}`,
		} {
			result := UserInfoWithIDToken(testUserInfo(t, `{"sub":"`+sub+`","email_verified":true}`), testIDToken(t, idToken))
			assert.Equal(t, "jane@example.com", result.Email, idToken)
			assert.Empty(t, VerifiedEmail(result), idToken)
		}
	})
	t.Run("EmailFromIDTokenNotVerifiedInUserInfo", func(t *testing.T) {
		result := UserInfoWithIDToken(testUserInfo(t, `{"sub":"`+sub+`","email_verified":false}`),
			testIDToken(t, `{"sub":"`+sub+`","email":"jane@example.com","email_verified":true}`))
		assert.Empty(t, VerifiedEmail(result))
	})
	t.Run("EmailFromIDTokenNotVerified", func(t *testing.T) {
		info := testUserInfo(t, `{"sub":"`+sub+`"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","email":"jane@example.com"}`)

		result := UserInfoWithIDToken(info, idToken)
		assert.Equal(t, "jane@example.com", result.Email)
		assert.Empty(t, VerifiedEmail(result))
	})
	t.Run("EmailVerifiedString", func(t *testing.T) {
		info := testUserInfo(t, `{"sub":"`+sub+`","email":"jane@example.com"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","email":"jane@example.com","email_verified":"true"}`)

		assert.False(t, bool(UserInfoWithIDToken(info, idToken).EmailVerified))
	})
	t.Run("EmailVerifiedOtherAddress", func(t *testing.T) {
		info := testUserInfo(t, `{"sub":"`+sub+`","email":"jane@example.com"}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","email":"john@example.com","email_verified":true}`)

		result := UserInfoWithIDToken(info, idToken)
		assert.Equal(t, "jane@example.com", result.Email)
		assert.False(t, bool(result.EmailVerified))
	})
	t.Run("EmailNotVerifiedInUserInfo", func(t *testing.T) {
		// A userinfo that states the address is not verified keeps that.
		info := testUserInfo(t, `{"sub":"`+sub+`","email":"jane@example.com","email_verified":false}`)
		idToken := testIDToken(t, `{"sub":"`+sub+`","email":"jane@example.com","email_verified":true}`)

		assert.False(t, bool(UserInfoWithIDToken(info, idToken).EmailVerified))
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
