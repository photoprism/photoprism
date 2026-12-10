package api

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	authoidc "github.com/photoprism/photoprism/internal/auth/oidc"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/i18n"
)

func TestOidcDomainRefusal(t *testing.T) {
	// verifiedEmail returns the address a sign-in with the userinfo and ID token claims counts as verified.
	verifiedEmail := func(t *testing.T, userInfo, idToken string) string {
		t.Helper()
		info, claims := &oidc.UserInfo{}, &oidc.IDTokenClaims{}
		require.NoError(t, json.Unmarshal([]byte(userInfo), info))
		require.NoError(t, json.Unmarshal([]byte(idToken), claims))
		return authoidc.VerifiedEmail(authoidc.UserInfoWithIDToken(info, claims))
	}

	t.Run("NoDomain", func(t *testing.T) {
		outcome, msg, refused := oidcDomainRefusal("", "")
		assert.False(t, refused)
		assert.Empty(t, outcome)
		assert.Zero(t, msg)
	})
	t.Run("OtherDomainSameSuffix", func(t *testing.T) {
		outcome, msg, refused := oidcDomainRefusal("example.com", "jane@badexample.com")
		assert.True(t, refused)
		assert.Equal(t, "domain must match 'example.com'", outcome)
		assert.Equal(t, i18n.ErrForbidden, msg)
	})
	t.Run("VerifiedWithoutAddress", func(t *testing.T) {
		// A userinfo verification without an address does not verify the address of the ID token.
		email := verifiedEmail(t, `{"sub":"s1","email_verified":true}`, `{"sub":"s1","email":"jane@example.com","email_verified":false}`)
		_, msg, refused := oidcDomainRefusal("example.com", email)
		assert.True(t, refused)
		assert.Equal(t, i18n.ErrVerifiedEmailRequired, msg)
	})
	t.Run("VerifiedByIDToken", func(t *testing.T) {
		email := verifiedEmail(t, `{"sub":"s1","email":"jane@example.com"}`, `{"sub":"s1","email":"jane@example.com","email_verified":true}`)
		_, _, refused := oidcDomainRefusal("example.com", email)
		assert.False(t, refused)
	})
	t.Run("AddressFromIDToken", func(t *testing.T) {
		email := verifiedEmail(t, `{"sub":"s1"}`, `{"sub":"s1","email":"jane@dev.example.com","email_verified":true}`)
		_, _, refused := oidcDomainRefusal("example.com", email)
		assert.False(t, refused)
	})
	t.Run("OtherAddress", func(t *testing.T) {
		email := verifiedEmail(t, `{"sub":"s1","email":"jane@example.com"}`, `{"sub":"s1","email":"john@example.com","email_verified":true}`)
		outcome, msg, refused := oidcDomainRefusal("example.com", email)
		assert.True(t, refused)
		assert.Equal(t, authn.ErrVerifiedEmailRequired.Error(), outcome)
		assert.Equal(t, i18n.ErrVerifiedEmailRequired, msg)
	})
	t.Run("NotBoolean", func(t *testing.T) {
		email := verifiedEmail(t, `{"sub":"s1","email":"jane@example.com"}`, `{"sub":"s1","email":"jane@example.com","email_verified":"true"}`)
		_, msg, refused := oidcDomainRefusal("example.com", email)
		assert.True(t, refused)
		assert.Equal(t, i18n.ErrVerifiedEmailRequired, msg)
	})
	t.Run("OtherDomain", func(t *testing.T) {
		email := verifiedEmail(t, `{"sub":"s1","email":"jane@example.org"}`, `{"sub":"s1","email":"jane@example.org","email_verified":true}`)
		outcome, msg, refused := oidcDomainRefusal("example.com", email)
		assert.True(t, refused)
		assert.Equal(t, "domain must match 'example.com'", outcome)
		assert.Equal(t, i18n.ErrForbidden, msg)
	})
	t.Run("UserInfoNotVerified", func(t *testing.T) {
		// A userinfo that states the address is not verified keeps that.
		email := verifiedEmail(t, `{"sub":"s1","email":"jane@example.com","email_verified":false}`, `{"sub":"s1","email":"jane@example.com","email_verified":true}`)
		_, _, refused := oidcDomainRefusal("example.com", email)
		assert.True(t, refused)
	})
}
