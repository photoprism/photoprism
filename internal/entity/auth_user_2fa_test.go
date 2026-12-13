package entity

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// newTwoFactorTestUser creates a local account with a passcode, activated if requested, and deletes both after the
// test.
func newTwoFactorTestUser(t *testing.T, activated bool) *User {
	t.Helper()

	m := &User{UserName: "twofa-" + rnd.Base36(8), UserRole: acl.RoleAdmin.String(), AuthProvider: authn.ProviderLocal.String(), CanLogin: true}
	require.NoError(t, m.Create())
	t.Cleanup(func() {
		assert.NoError(t, UnscopedDb().Delete(&Passcode{}, "uid = ?", m.UserUID).Error)
		deleteTestUser(t, m)
	})

	passcode, err := NewPasscode(m.UserUID, "otpauth://totp/PhotoPrism:"+m.UserName+"?secret=JBSWY3DPEHPK3PXP&issuer=PhotoPrism", rnd.RecoveryCode())
	require.NoError(t, err)
	passcode.VerifiedAt = TimeStamp()
	require.NoError(t, passcode.Create())

	if activated {
		_, err = m.ActivatePasscode()
		require.NoError(t, err)
		require.Equal(t, authn.Method2FA, m.Method())
	}

	return m
}

// setStoredProvider changes the provider of a freshly loaded copy of the account, saves it, and returns its method.
func setStoredProvider(t *testing.T, uid string, provider authn.ProviderType) authn.MethodType {
	t.Helper()

	m := FindUserByUID(uid)
	require.NotNil(t, m)
	m.SetProvider(provider)
	require.NoError(t, m.Save())

	return FindUserByUID(uid).Method()
}

func TestUser_SetProvider_TwoFactor(t *testing.T) {
	t.Run("NoneAndBack", func(t *testing.T) {
		m := newTwoFactorTestUser(t, true)
		assert.Equal(t, authn.MethodUndefined, setStoredProvider(t, m.UserUID, authn.ProviderNone))
		assert.Equal(t, authn.Method2FA, setStoredProvider(t, m.UserUID, authn.ProviderLocal))
	})
	t.Run("UnknownAndBack", func(t *testing.T) {
		m := newTwoFactorTestUser(t, true)
		assert.Equal(t, authn.MethodUndefined, setStoredProvider(t, m.UserUID, "off"))
		assert.Equal(t, authn.Method2FA, setStoredProvider(t, m.UserUID, authn.ProviderLocal))
	})
	t.Run("OidcAndBack", func(t *testing.T) {
		m := newTwoFactorTestUser(t, true)
		assert.Equal(t, authn.Method2FA, setStoredProvider(t, m.UserUID, authn.ProviderOIDC))
		assert.Equal(t, authn.Method2FA, setStoredProvider(t, m.UserUID, authn.ProviderLocal))
	})
	t.Run("DetourThroughLdap", func(t *testing.T) {
		m := newTwoFactorTestUser(t, true)
		assert.Equal(t, authn.MethodUndefined, setStoredProvider(t, m.UserUID, authn.ProviderNone))
		assert.Equal(t, authn.Method2FA, setStoredProvider(t, m.UserUID, authn.ProviderLDAP))
		assert.Equal(t, authn.Method2FA, setStoredProvider(t, m.UserUID, authn.ProviderLocal))
	})
	t.Run("PasscodeNotActivated", func(t *testing.T) {
		m := newTwoFactorTestUser(t, false)
		assert.NotEqual(t, authn.Method2FA, FindUserByUID(m.UserUID).Method())
		setStoredProvider(t, m.UserUID, authn.ProviderNone)
		assert.NotEqual(t, authn.Method2FA, setStoredProvider(t, m.UserUID, authn.ProviderLocal))
	})
	t.Run("NoPasscode", func(t *testing.T) {
		m := &User{UserName: "twofa-" + rnd.Base36(8), UserRole: acl.RoleAdmin.String(), AuthProvider: authn.ProviderLocal.String()}
		require.NoError(t, m.Create())
		t.Cleanup(func() { deleteTestUser(t, m) })
		setStoredProvider(t, m.UserUID, authn.ProviderNone)
		assert.NotEqual(t, authn.Method2FA, setStoredProvider(t, m.UserUID, authn.ProviderLocal))
	})
	t.Run("NewAccount", func(t *testing.T) {
		m := NewUser().SetProvider(authn.ProviderLocal)
		assert.NotEqual(t, authn.Method2FA, m.Method())
	})
}

func TestUser_DeleteRestore_TwoFactor(t *testing.T) {
	m := newTwoFactorTestUser(t, true)
	require.NoError(t, m.Delete())

	deleted := FindUserByUID(m.UserUID)
	require.NotNil(t, deleted)
	require.True(t, deleted.IsDeleted())
	assert.Equal(t, authn.Method2FA, deleted.Method())

	deleted.DeletedAt = DeletedAt{}
	require.NoError(t, deleted.Save())

	restored := FindUserByUID(m.UserUID)
	require.False(t, restored.IsDeleted())
	assert.Equal(t, authn.Method2FA, restored.Method())

	passcode := restored.Passcode(authn.KeyTOTP)
	require.NotNil(t, passcode)
	assert.NotNil(t, passcode.ActivatedAt)
}

func TestUser_SaveForm_TwoFactorDisabled(t *testing.T) {
	superAdmin := UserFixtures.Pointer("alice")
	require.True(t, superAdmin.IsSuperAdmin())

	t.Run("StaysOffAfterProviderNone", func(t *testing.T) {
		m := newTwoFactorTestUser(t, true)
		m = FindUserByUID(m.UserUID)
		frm, err := m.Form()
		require.NoError(t, err)
		frm.AuthMethod = authn.MethodDefault.String()
		require.NoError(t, m.SaveForm(frm, superAdmin, true, false))

		assert.NotEqual(t, authn.Method2FA, FindUserByUID(m.UserUID).Method())
		assert.Nil(t, FindUserByUID(m.UserUID).Passcode(authn.KeyTOTP))

		setStoredProvider(t, m.UserUID, authn.ProviderNone)
		assert.NotEqual(t, authn.Method2FA, setStoredProvider(t, m.UserUID, authn.ProviderLocal))
	})
	t.Run("BackOnWithoutDisable", func(t *testing.T) {
		m := newTwoFactorTestUser(t, true)
		m = FindUserByUID(m.UserUID)
		frm, err := m.Form()
		require.NoError(t, err)
		frm.AuthProvider = authn.ProviderNone.String()
		require.NoError(t, m.SaveForm(frm, superAdmin, true, false))
		assert.Equal(t, authn.MethodUndefined, FindUserByUID(m.UserUID).Method())

		m = FindUserByUID(m.UserUID)
		frm, err = m.Form()
		require.NoError(t, err)
		frm.AuthProvider = authn.ProviderLocal.String()
		require.NoError(t, m.SaveForm(frm, superAdmin, true, false))
		assert.Equal(t, authn.Method2FA, FindUserByUID(m.UserUID).Method())
	})
}

func TestUser_hasActivatedPasscode(t *testing.T) {
	t.Run("Activated", func(t *testing.T) {
		assert.True(t, newTwoFactorTestUser(t, true).hasActivatedPasscode())
	})
	t.Run("NotActivated", func(t *testing.T) {
		assert.False(t, newTwoFactorTestUser(t, false).hasActivatedPasscode())
	})
	t.Run("NoUID", func(t *testing.T) {
		assert.False(t, (&User{}).hasActivatedPasscode())
	})
	t.Run("Nil", func(t *testing.T) {
		var m *User
		assert.False(t, m.hasActivatedPasscode())
	})
}

func TestUser_deleteDisabledPasscode(t *testing.T) {
	t.Run("Disabled", func(t *testing.T) {
		m := FindUserByUID(newTwoFactorTestUser(t, true).UserUID)
		m.SetMethod(authn.MethodDefault)
		require.NoError(t, m.Save())
		assert.Nil(t, m.Passcode(authn.KeyTOTP))
	})
	t.Run("EnabledAgainBeforeSave", func(t *testing.T) {
		m := FindUserByUID(newTwoFactorTestUser(t, true).UserUID)
		m.SetMethod(authn.MethodDefault)
		m.SetMethod(authn.Method2FA)
		assert.False(t, m.dropPasscode)
		require.NoError(t, m.Save())
		m.SetProvider(authn.ProviderNone)
		require.NoError(t, m.Save())
		assert.NotNil(t, m.Passcode(authn.KeyTOTP))
	})
	t.Run("NotDisabled", func(t *testing.T) {
		m := FindUserByUID(newTwoFactorTestUser(t, true).UserUID)
		m.DisplayName = "Not Disabled"
		require.NoError(t, m.Save())
		assert.NotNil(t, m.Passcode(authn.KeyTOTP))
	})
	t.Run("Nil", func(t *testing.T) {
		var m *User
		m.deleteDisabledPasscode()
	})
}

func TestUser_setProviderAndMethod(t *testing.T) {
	t.Run("DisabledWithProviderNone", func(t *testing.T) {
		m := FindUserByUID(newTwoFactorTestUser(t, true).UserUID)
		m.setProviderAndMethod(form.User{AuthProvider: authn.ProviderNone.String(), AuthMethod: authn.MethodDefault.String()})
		assert.True(t, m.dropPasscode)
		require.NoError(t, m.Save())
		assert.Nil(t, m.Passcode(authn.KeyTOTP))
		assert.NotEqual(t, authn.Method2FA, setStoredProvider(t, m.UserUID, authn.ProviderLocal))
	})
	t.Run("ProviderNoneOnly", func(t *testing.T) {
		m := FindUserByUID(newTwoFactorTestUser(t, true).UserUID)
		m.setProviderAndMethod(form.User{AuthProvider: authn.ProviderNone.String()})
		assert.False(t, m.dropPasscode)
		require.NoError(t, m.Save())
		assert.NotNil(t, m.Passcode(authn.KeyTOTP))
	})
	t.Run("MethodKept", func(t *testing.T) {
		m := FindUserByUID(newTwoFactorTestUser(t, true).UserUID)
		m.setProviderAndMethod(form.User{AuthProvider: authn.ProviderLocal.String(), AuthMethod: authn.Method2FA.String()})
		assert.False(t, m.dropPasscode)
		assert.Equal(t, authn.Method2FA, m.Method())
	})
}

func TestUser_SetFormValues_TwoFactor(t *testing.T) {
	t.Run("MethodOmitted", func(t *testing.T) {
		m := FindUserByUID(newTwoFactorTestUser(t, true).UserUID)
		require.NoError(t, m.SetFormValues(form.User{UserName: m.UserName, AuthProvider: authn.ProviderLocal.String(), UserRole: m.UserRole}).Save())
		assert.Equal(t, authn.Method2FA, FindUserByUID(m.UserUID).Method())
		assert.NotNil(t, m.Passcode(authn.KeyTOTP))
	})
	t.Run("MethodDefault", func(t *testing.T) {
		m := FindUserByUID(newTwoFactorTestUser(t, true).UserUID)
		require.NoError(t, m.SetFormValues(form.User{UserName: m.UserName, AuthProvider: authn.ProviderLocal.String(), AuthMethod: authn.MethodDefault.String(), UserRole: m.UserRole}).Save())
		assert.NotEqual(t, authn.Method2FA, FindUserByUID(m.UserUID).Method())
		assert.Nil(t, m.Passcode(authn.KeyTOTP))
	})
}

func TestUser_SetProvider_TwoFactorDisabledBefore(t *testing.T) {
	t.Run("MethodDefaultWithPasscode", func(t *testing.T) {
		// An account whose 2FA was disabled while its passcode was kept does not get 2FA back.
		m := newTwoFactorTestUser(t, true)
		require.NoError(t, UnscopedDb().Model(&User{}).Where("user_uid = ?", m.UserUID).UpdateColumn("auth_method", authn.MethodDefault.String()).Error)
		setStoredProvider(t, m.UserUID, authn.ProviderNone)
		assert.Equal(t, authn.MethodDefault, setStoredProvider(t, m.UserUID, authn.ProviderLocal))
	})
	t.Run("ProviderNoneWithTwoFactor", func(t *testing.T) {
		// An account whose provider was set to none without clearing its method, and whose 2FA is then disabled.
		m := newTwoFactorTestUser(t, true)
		require.NoError(t, UnscopedDb().Model(&User{}).Where("user_uid = ?", m.UserUID).UpdateColumn("auth_provider", authn.ProviderNone.String()).Error)
		stored := FindUserByUID(m.UserUID)
		require.Equal(t, authn.Method2FA, stored.Method())

		frm, err := stored.Form()
		require.NoError(t, err)
		frm.AuthMethod = authn.MethodDefault.String()
		require.NoError(t, stored.SaveForm(frm, UserFixtures.Pointer("alice"), true, false))
		assert.Nil(t, stored.Passcode(authn.KeyTOTP))
		assert.NotEqual(t, authn.Method2FA, setStoredProvider(t, m.UserUID, authn.ProviderLocal))
	})
}
