package search

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestUsers_AuthID checks that the auth ID filter finds the accounts linked to an OIDC subject of exactly the issuer,
// or of no recorded issuer, every OIDC account of the subject without an issuer, and changes nothing without it.
func TestUsers_AuthID(t *testing.T) {
	// newAccount creates an account with the auth fields and returns its UID.
	newAccount := func(t *testing.T, provider authn.ProviderType, authIssuer, authID string) string {
		m := entity.NewUser()
		m.UserName = "authid-" + rnd.Base36(8)
		m.UserRole = acl.RoleAdmin.String()
		m.AuthProvider = provider.String()
		m.AuthIssuer = authIssuer
		m.AuthID = authID
		require.NoError(t, m.Create())
		t.Cleanup(func() {
			entity.UnscopedDb().Unscoped().Delete(&entity.UserDetails{}, "user_uid = ?", m.UserUID)
			entity.UnscopedDb().Unscoped().Delete(&entity.UserSettings{}, "user_uid = ?", m.UserUID)
			entity.UnscopedDb().Unscoped().Delete(m)
		})
		return m.UserUID
	}

	// uids returns the UIDs the search finds.
	uids := func(t *testing.T, frm form.SearchUsers) []string {
		frm.Count = 10000
		results, searchErr := Users(frm)
		require.NoError(t, searchErr)
		found := make([]string, 0, len(results))
		for _, m := range results {
			found = append(found, m.UserUID)
		}
		return found
	}

	// Issuers seen in practice, with and without a trailing slash; the other form must not match.
	for _, tc := range []struct{ name, issuer, variant string }{
		{"Keycloak", "https://keycloak.localssl.dev/realms/master", "https://keycloak.localssl.dev/realms/master/"},
		{"Google", "https://accounts.google.com", "https://accounts.google.com/"},
		{"Portal", "https://portal.photoprism.berlin/", "https://portal.photoprism.berlin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			subject := rnd.GenerateUID(entity.UserUID)
			holder := newAccount(t, authn.ProviderOIDC, tc.issuer, subject)

			assert.Equal(t, []string{holder}, uids(t, form.SearchUsers{AuthID: subject, AuthIssuer: tc.issuer}))
			assert.Empty(t, uids(t, form.SearchUsers{AuthID: subject, AuthIssuer: tc.variant}))
		})
	}

	const issuer = "https://portal.example.com/"
	subject := rnd.GenerateUID(entity.UserUID)
	other := rnd.GenerateUID(entity.UserUID)

	before, err := Users(form.SearchUsers{Count: 10000})
	require.NoError(t, err)

	holder := newAccount(t, authn.ProviderOIDC, issuer, subject)
	unpinned := newAccount(t, authn.ProviderOIDC, "", other)
	foreign := newAccount(t, authn.ProviderOIDC, "https://other.example.com/", subject)
	newAccount(t, authn.ProviderLocal, "", subject)

	t.Run("Match", func(t *testing.T) {
		assert.Equal(t, []string{holder}, uids(t, form.SearchUsers{AuthID: subject, AuthIssuer: issuer}))
	})
	t.Run("EmptyIssuer", func(t *testing.T) {
		assert.Equal(t, []string{unpinned}, uids(t, form.SearchUsers{AuthID: other, AuthIssuer: issuer}))
	})
	t.Run("NoMatch", func(t *testing.T) {
		assert.Empty(t, uids(t, form.SearchUsers{AuthID: rnd.GenerateUID(entity.UserUID), AuthIssuer: issuer}))
	})
	t.Run("AnyIssuer", func(t *testing.T) {
		// Without an issuer, every OIDC account of the subject matches, and never a local one.
		assert.ElementsMatch(t, []string{holder, foreign}, uids(t, form.SearchUsers{AuthID: subject}))
	})
	t.Run("IssuerNotFromQuery", func(t *testing.T) {
		// The query cannot set the issuer, so the search is refused or finds nothing.
		results, searchErr := Users(form.SearchUsers{Query: "auth_issuer:" + issuer, AuthID: subject, Count: 10000})
		if searchErr == nil {
			assert.Empty(t, results)
		}
	})
	t.Run("WithoutFilter", func(t *testing.T) {
		assert.Len(t, uids(t, form.SearchUsers{}), len(before)+4)
	})
}
