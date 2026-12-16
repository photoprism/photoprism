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

// newDeletedOidcUser creates a deleted oidc account with the auth id and no password, and removes it after the test.
func newDeletedOidcUser(t *testing.T, name, authId string) *User {
	t.Helper()

	m := NewUser()
	m.UserName = name + "-" + rnd.Base36(6)
	m.UserRole = acl.RoleUser.String()
	m.AuthProvider = authn.ProviderOIDC.String()
	m.AuthID = authId
	m.AuthIssuer = "https://issuer.example.com"
	m.CanLogin = true

	require.NoError(t, m.Create())
	t.Cleanup(func() { deleteTestUser(t, m) })
	require.NoError(t, Db().Delete(m).Error)

	m = FindUser(User{UserUID: m.UserUID})
	require.NotNil(t, m)
	require.True(t, m.IsDeleted())

	return m
}

func TestUser_RestoreChangesCredentials(t *testing.T) {
	t.Run("AnyPassword", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restore-changes-same", authn.ProviderLocal)
		assert.True(t, m.RestoreChangesCredentials(form.User{AuthProvider: "local", Password: restoreTestPassword}), "the stored password")
		assert.True(t, m.RestoreChangesCredentials(form.User{AuthProvider: "local", Password: "restore-new-password"}))
	})
	t.Run("Provider", func(t *testing.T) {
		m := newDeletedOidcUser(t, "restore-changes-provider", "sub-provider")
		assert.True(t, m.RestoreChangesCredentials(form.User{AuthProvider: "ldap"}))
		assert.True(t, m.RestoreChangesCredentials(form.User{}), "an empty provider restores as default")
		assert.False(t, m.RestoreChangesCredentials(form.User{AuthProvider: "openid"}), "an alias of the stored provider")
	})
	t.Run("StoredEmptyProvider", func(t *testing.T) {
		m := newDeletedOidcUser(t, "restore-changes-empty", "sub-empty")
		require.NoError(t, UnscopedDb().Model(m).Updates(Values{"auth_provider": "", "auth_id": "", "auth_issuer": ""}).Error)
		m.AuthProvider, m.AuthID, m.AuthIssuer = "", "", ""
		assert.False(t, m.RestoreChangesCredentials(form.User{}))
		assert.False(t, m.RestoreChangesCredentials(form.User{AuthProvider: "default"}))
	})
	t.Run("Method", func(t *testing.T) {
		m := newDeletedOidcUser(t, "restore-changes-method", "sub-method")
		require.Equal(t, authn.MethodUndefined, m.Method())
		assert.False(t, m.RestoreChangesCredentials(form.User{AuthProvider: "oidc", AuthMethod: "default"}), "the default method applies when none is set")
		assert.True(t, m.RestoreChangesCredentials(form.User{AuthProvider: "oidc", AuthMethod: "oauth2"}))
	})
	t.Run("TwoFactorMethod", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restore-changes-2fa", authn.ProviderLocal)
		require.NoError(t, m.DeletePassword())
		m.AuthMethod = authn.Method2FA.String()
		assert.True(t, m.RestoreChangesCredentials(form.User{AuthProvider: "local", AuthMethod: "default"}))
		assert.False(t, m.RestoreChangesCredentials(form.User{AuthProvider: "local", AuthMethod: "totp"}), "an alias of the stored method")
		assert.False(t, m.RestoreChangesCredentials(form.User{AuthProvider: "local"}), "an empty method keeps the stored one")
	})
	t.Run("AuthID", func(t *testing.T) {
		m := newDeletedOidcUser(t, "restore-changes-authid", "sub-stored")
		assert.False(t, m.RestoreChangesCredentials(form.User{AuthProvider: "oidc"}), "an empty auth id keeps the stored one")
		assert.False(t, m.RestoreChangesCredentials(form.User{AuthProvider: "oidc", AuthID: "sub-stored", AuthIssuer: "https://issuer.example.com"}))
		assert.True(t, m.RestoreChangesCredentials(form.User{AuthProvider: "oidc", AuthID: "sub-other", AuthIssuer: "https://issuer.example.com"}))
		assert.True(t, m.RestoreChangesCredentials(form.User{AuthProvider: "oidc", AuthID: "sub-stored"}), "an auth id with another issuer")
	})
	t.Run("OidcDropsPassword", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restore-changes-oidc", authn.ProviderOIDC)
		m.AuthID = ""
		assert.True(t, m.RestoreChangesCredentials(form.User{AuthProvider: "oidc"}))
		require.NoError(t, m.DeletePassword())
		assert.False(t, m.RestoreChangesCredentials(form.User{AuthProvider: "oidc"}))
	})
	t.Run("LdapKeepsPassword", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restore-changes-ldap", authn.ProviderLDAP)
		assert.False(t, m.RestoreChangesCredentials(form.User{AuthProvider: "ldap"}))
	})
	t.Run("LeavesAccountUnchanged", func(t *testing.T) {
		m := newDeletedOidcUser(t, "restore-changes-unchanged", "sub-unchanged")
		assert.True(t, m.RestoreChangesCredentials(form.User{AuthProvider: "local", AuthMethod: "oauth2", AuthID: "sub-new"}))
		assert.Equal(t, authn.ProviderOIDC.String(), m.AuthProvider)
		assert.Equal(t, "", m.AuthMethod)
		assert.Equal(t, "sub-unchanged", m.AuthID)
	})
	t.Run("Nil", func(t *testing.T) {
		var m *User
		assert.False(t, m.RestoreChangesCredentials(form.User{Password: restoreTestPassword}))
	})
}

// TestUser_RestoreChangesCredentials_Agreement checks that a restore the check passes leaves the credentials as they
// were, running the steps of the AddUser restore on the account.
func TestUser_RestoreChangesCredentials_Agreement(t *testing.T) {
	type credentials struct {
		provider authn.ProviderType
		method   authn.MethodType
		authId   string
		issuer   string
		password string
	}

	// stored returns the credentials of the account as saved.
	stored := func(uid string) credentials {
		u := User{}
		require.NoError(t, UnscopedDb().Where("user_uid = ?", uid).First(&u).Error)
		c := credentials{provider: u.Provider(), method: effectiveMethod(u.Method()), authId: u.AuthID, issuer: u.AuthIssuer}

		if pw := FindPassword(uid); pw != nil {
			c.password = pw.Hash
		}

		return c
	}

	accounts := map[string]func() *User{
		"OidcWithoutPassword": func() *User { return newDeletedOidcUser(t, "restore-agree-oidc", "sub-agree") },
		"LdapWithPassword":    func() *User { return newDeletedPasswordUser(t, "restore-agree-ldap", authn.ProviderLDAP) },
		"LocalTwoFactor": func() *User {
			m := newDeletedPasswordUser(t, "restore-agree-2fa", authn.ProviderLocal)
			require.NoError(t, m.DeletePassword())
			require.NoError(t, UnscopedDb().Model(m).UpdateColumn("auth_method", authn.Method2FA.String()).Error)
			m.AuthMethod = authn.Method2FA.String()
			return m
		},
	}

	forms := []form.User{
		{AuthProvider: "oidc"},
		{AuthProvider: "openid", AuthMethod: "default"},
		{AuthProvider: "oidc", AuthID: "sub-agree"},
		{AuthProvider: "oidc", AuthID: "sub-agree", AuthIssuer: "https://issuer.example.com"},
		{AuthProvider: "oidc", AuthID: "sub-other", AuthIssuer: "https://issuer.example.com"},
		{AuthProvider: "oidc", AuthMethod: "2fa"},
		{AuthProvider: "ldap"},
		{AuthProvider: "ldap", AuthMethod: "default"},
		{AuthProvider: "local"},
		{AuthProvider: "local", AuthMethod: "totp"},
		{},
	}

	compared := map[string]int{}

	for name, account := range accounts {
		for i, frm := range forms {
			m := account()
			frm.UserName, frm.UserRole = m.UserName, m.UserRole

			if m.RestoreChangesCredentials(frm) {
				continue
			}

			compared[name]++
			before := stored(m.UserUID)

			m.DeletedAt = DeletedAt{}
			require.NoError(t, m.SetFormValues(frm).Save())

			if frm.Password != "" {
				require.NoError(t, m.SetPassword(frm.Password))
			} else {
				require.NoError(t, m.ClearRestoredPassword())
			}

			assert.Equal(t, before, stored(m.UserUID), "%s, form %d", name, i)
			assert.NoError(t, UnscopedDb().Delete(&Password{}, "uid = ?", m.UserUID).Error)
		}
	}

	// Each kind of account has restores that keep its credentials, so none of them is skipped entirely.
	for name := range accounts {
		assert.GreaterOrEqual(t, compared[name], 1, name)
	}
}

func TestEffectiveMethod(t *testing.T) {
	assert.Equal(t, authn.MethodDefault, effectiveMethod(authn.MethodUndefined))
	assert.Equal(t, authn.MethodDefault, effectiveMethod(authn.MethodDefault))
	assert.Equal(t, authn.Method2FA, effectiveMethod(authn.Method2FA))
	assert.Equal(t, authn.MethodType("custom"), effectiveMethod(authn.MethodType("custom")))
}
