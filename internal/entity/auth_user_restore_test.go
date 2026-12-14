package entity

import (
	"flag"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// restoreTestPassword is the password a deleted test account keeps.
const restoreTestPassword = "restore-old-password"

// newDeletedPasswordUser creates a deleted account with the provider, an auth id for oidc, and restoreTestPassword.
func newDeletedPasswordUser(t *testing.T, name string, provider authn.ProviderType) *User {
	t.Helper()

	m := NewUser()
	m.UserName = name + "-" + rnd.Base36(6)
	m.UserRole = acl.RoleAdmin.String()
	m.AuthProvider = provider.String()
	m.CanLogin = true

	if provider.Is(authn.ProviderOIDC) {
		m.AuthID = rnd.UUID()
	}

	require.NoError(t, m.Create())
	t.Cleanup(func() {
		assert.NoError(t, UnscopedDb().Delete(&Password{}, "uid = ?", m.UserUID).Error)
		assert.NoError(t, UnscopedDb().Delete(&Session{}, "user_uid = ?", m.UserUID).Error)
		deleteTestUser(t, m)
	})

	require.NoError(t, m.SetPassword(restoreTestPassword))
	require.NoError(t, Db().Delete(m).Error)

	m = FindUser(User{UserUID: m.UserUID})
	require.NotNil(t, m)
	require.True(t, m.IsDeleted())

	return m
}

// restoreCliContext returns a context for the users add command with the flags parsed from args.
func restoreCliContext(t *testing.T, args ...string) *cli.Context {
	t.Helper()

	set := flag.NewFlagSet("users add", flag.ContinueOnError)
	_ = set.String("auth", "", "")
	require.NoError(t, set.Parse(args))

	return cli.NewContext(cli.NewApp(), set, nil)
}

// localSignIn reports whether the account signs in with the password through the local provider.
func localSignIn(m *User, password string) bool {
	_, _, err := AuthLocal(FindUserByUID(m.UserUID), form.Login{Username: m.UserName, Password: password}, nil, nil)
	return err == nil
}

// oidcSignInAccount returns the account an OIDC sign-in with the subject of m finds, or nil.
func oidcSignInAccount(m *User) *User {
	return FindUser(User{AuthProvider: authn.ProviderOIDC.String(), AuthID: m.AuthID})
}

func TestUser_ClearRestoredPassword(t *testing.T) {
	t.Run("Oidc", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "clear-restored-oidc", authn.ProviderOIDC)
		require.NotNil(t, FindPassword(m.UserUID))
		require.NoError(t, m.ClearRestoredPassword())
		assert.Nil(t, FindPassword(m.UserUID))
	})
	t.Run("FlushesWebDAVCache", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "clear-restored-cache", authn.ProviderOIDC)
		key := "clear-restored-cache-" + rnd.Base36(8)
		CacheWebDAVUser(key, m, CurrentAuthCacheGeneration())
		require.NotNil(t, CachedWebDAVUser(key))
		require.NoError(t, m.ClearRestoredPassword())
		assert.Nil(t, CachedWebDAVUser(key))
	})
	t.Run("Local", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "clear-restored-local", authn.ProviderLocal)
		require.NoError(t, m.ClearRestoredPassword())
		assert.True(t, m.VerifyPassword(restoreTestPassword))
	})
	t.Run("Default", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "clear-restored-default", authn.ProviderDefault)
		require.NoError(t, m.ClearRestoredPassword())
		assert.True(t, m.VerifyPassword(restoreTestPassword))
	})
	t.Run("Ldap", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "clear-restored-ldap", authn.ProviderLDAP)
		require.NoError(t, m.ClearRestoredPassword())
		assert.NotNil(t, FindPassword(m.UserUID))
	})
	t.Run("None", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "clear-restored-none-provider", authn.ProviderNone)
		require.NoError(t, m.ClearRestoredPassword())
		assert.NotNil(t, FindPassword(m.UserUID))
	})
	t.Run("NoPassword", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "clear-restored-none", authn.ProviderOIDC)
		require.NoError(t, m.DeletePassword())
		assert.NoError(t, m.ClearRestoredPassword())
	})
	t.Run("Nil", func(t *testing.T) {
		var m *User
		assert.NoError(t, m.ClearRestoredPassword())
	})
}

func TestUser_RestoreFromCli_Password(t *testing.T) {
	t.Run("OidcWithoutPassword", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restore-cli-oidc", authn.ProviderOIDC)
		require.NoError(t, m.RestoreFromCli(restoreCliContext(t), ""))
		assert.False(t, m.IsDeleted())
		assert.Nil(t, FindPassword(m.UserUID))
		assert.False(t, localSignIn(m, restoreTestPassword))

		found := oidcSignInAccount(m)
		require.NotNil(t, found)
		assert.Equal(t, m.UserUID, found.UserUID)
		assert.True(t, found.CanLogIn())
	})
	t.Run("RestoredAsOidc", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restore-cli-as-oidc", authn.ProviderLocal)
		require.NoError(t, m.RestoreFromCli(restoreCliContext(t, "--auth", "oidc"), ""))
		assert.True(t, m.Provider().Is(authn.ProviderOIDC))
		assert.Nil(t, FindPassword(m.UserUID))
	})
	t.Run("OidcWithPassword", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restore-cli-oidc-pw", authn.ProviderOIDC)
		require.NoError(t, m.RestoreFromCli(restoreCliContext(t), "restore-new-password"))
		assert.False(t, localSignIn(m, restoreTestPassword))
		assert.True(t, localSignIn(m, "restore-new-password"))
	})
	t.Run("LocalWithoutPassword", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restore-cli-local", authn.ProviderLocal)
		require.NoError(t, m.RestoreFromCli(restoreCliContext(t), ""))
		assert.True(t, localSignIn(m, restoreTestPassword))
	})
}

func TestUser_SaveForm_RestorePassword(t *testing.T) {
	restore := func(t *testing.T, m *User) {
		t.Helper()
		frm, err := m.Form()
		require.NoError(t, err)
		frm.DeletedAt = nil
		require.NoError(t, m.SaveForm(frm, FindUserByName("admin"), true, false))
		require.False(t, FindUserByUID(m.UserUID).IsDeleted())
	}

	t.Run("Oidc", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restore-form-oidc", authn.ProviderOIDC)
		restore(t, m)
		assert.Nil(t, FindPassword(m.UserUID))
		assert.False(t, localSignIn(m, restoreTestPassword))
		assert.NotNil(t, oidcSignInAccount(m))
	})
	t.Run("Local", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restore-form-local", authn.ProviderLocal)
		restore(t, m)
		assert.True(t, localSignIn(m, restoreTestPassword))
	})
	t.Run("RestoredAsOidc", func(t *testing.T) {
		// A super admin switches the provider of a local account to oidc with the restore.
		m := newDeletedPasswordUser(t, "restore-form-as-oidc", authn.ProviderLocal)
		frm, err := m.Form()
		require.NoError(t, err)
		frm.DeletedAt = nil
		frm.AuthProvider = authn.ProviderOIDC.String()
		frm.AuthID = rnd.UUID()
		require.NoError(t, m.SaveForm(frm, FindUserByName("admin"), true, true))
		require.True(t, FindUserByUID(m.UserUID).Provider().Is(authn.ProviderOIDC))
		assert.Nil(t, FindPassword(m.UserUID))
	})
	t.Run("RestoredAsLocal", func(t *testing.T) {
		// A super admin switches the provider of an oidc account to local with the restore.
		m := newDeletedPasswordUser(t, "restore-form-as-local", authn.ProviderOIDC)
		frm, err := m.Form()
		require.NoError(t, err)
		frm.DeletedAt = nil
		frm.AuthProvider = authn.ProviderLocal.String()
		require.NoError(t, m.SaveForm(frm, FindUserByName("admin"), true, true))
		require.True(t, FindUserByUID(m.UserUID).Provider().Is(authn.ProviderLocal))
		assert.True(t, localSignIn(m, restoreTestPassword))
	})
	t.Run("NotDeleted", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restore-form-active", authn.ProviderOIDC)
		restore(t, m)
		require.NoError(t, m.SetPassword(restoreTestPassword))

		frm, err := m.Form()
		require.NoError(t, err)
		require.NoError(t, m.SaveForm(frm, FindUserByName("admin"), true, false))
		assert.True(t, localSignIn(m, restoreTestPassword))
	})
}
