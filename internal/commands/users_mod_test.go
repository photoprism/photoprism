package commands

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/time/unix"
)

func TestUsersModCommand(t *testing.T) {
	t.Run("Description", func(t *testing.T) {
		assert.Equal(t, UsersModDescription, UsersModCommand.Description)
	})
	t.Run("ModNotExistingUser", func(t *testing.T) {
		// Run command with test context.
		output, err := RunWithTestContext(UsersModCommand, []string{"mod", "--name=New", "--email=new@test.de", "uqxqg7i1kperxxx0"})

		// Check command output for plausibility.
		// t.Logf(output)
		assert.Error(t, err)
		assert.Empty(t, output)
	})
	t.Run("ModDeletedUser", func(t *testing.T) {
		t.Setenv("PHOTOPRISM_CLI", "")

		// Restoring the deleted account needs a confirmation, which cannot be asked without a terminal.
		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--name=New", "--email=new@test.de", "deleted"})

		assert.Equal(t, 1, ExitCode(err))
		assert.True(t, entity.FindUserByName("deleted").IsDeleted())
	})
	t.Run("RoleNone", func(t *testing.T) {
		// Role none disables the account, and another role lets it sign in again.
		_, err := RunWithTestContext(UsersAddCommand, []string{"add", "--password=test1234", "--role=admin", "mod-none"})
		require.NoError(t, err)
		deleteUserAfterTest(t, "mod-none")

		_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--role=none", "mod-none"})
		require.NoError(t, err)

		m := entity.FindUserByName("mod-none")
		require.NotNil(t, m)
		assert.Equal(t, acl.RoleNone, m.AclRole())
		assert.False(t, m.CanLogIn())

		_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--role=admin", "mod-none"})
		require.NoError(t, err)
		assert.True(t, entity.FindUserByName("mod-none").CanLogIn())

		// An unknown role is refused and changes nothing.
		_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--role=admn", "mod-none"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unsupported user role")
		assert.Equal(t, acl.RoleAdmin, entity.FindUserByName("mod-none").AclRole())
		assert.True(t, entity.FindUserByName("mod-none").CanLogIn())

		// A super admin cannot get role none, which would not change its role.
		_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--superadmin", "--role=none", "mod-none"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "super admin must not have role none")
		assert.False(t, entity.FindUserByName("mod-none").SuperAdmin)
	})
	t.Run("AuthHeldByOtherAccount", func(t *testing.T) {
		// A provider change is refused while another account holds the auth id.
		const authId = "mod-held-subject-91c3"
		require.NoError(t, entity.AddUser(form.User{UserName: "mod-held-oidc", UserRole: "admin", AuthProvider: "oidc", AuthID: authId}))
		deleteUserAfterTest(t, "mod-held-oidc")
		require.NoError(t, entity.AddUser(form.User{UserName: "mod-held-none", UserRole: "admin", AuthProvider: "none", AuthID: authId}))
		deleteUserAfterTest(t, "mod-held-none")

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--auth=oidc", "mod-held-none"})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "'mod-held-oidc'")
		assert.Equal(t, "none", entity.FindUserByName("mod-held-none").AuthProvider)
		assert.Equal(t, "oidc", entity.FindUserByName("mod-held-oidc").AuthProvider)
	})
	t.Run("RevokeSessionsAfterSave", func(t *testing.T) {
		// A privilege level change ends the account's login sessions and keeps its app passwords.
		_, err := RunWithTestContext(UsersAddCommand, []string{"add", "--password=test1234", "--role=admin", "mod-revoke"})
		require.NoError(t, err)

		deleteUserAfterTest(t, "mod-revoke")
		m := entity.FindUserByName("mod-revoke")
		require.NotNil(t, m)
		t.Cleanup(func() { m.RevokeSessions(nil, authn.RevokeAllSessions) })

		login := entity.NewSession(unix.Day, 0).SetUser(m)
		require.NoError(t, login.Create())
		app, err := entity.AddClientSession("Mod Revoke Test", unix.Day, "*", authn.GrantPassword, m)
		require.NoError(t, err)

		_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--no-login", "mod-revoke"})
		require.NoError(t, err)

		_, err = entity.FindSession(login.ID)
		assert.Error(t, err)
		_, err = entity.FindSession(app.ID)
		assert.NoError(t, err)
	})
	t.Run("RevokeSessionsOnProviderNone", func(t *testing.T) {
		// Setting the provider to none ends the login sessions and keeps app passwords and client tokens.
		_, err := RunWithTestContext(UsersAddCommand, []string{"add", "--password=test1234", "--role=admin", "mod-none"})
		require.NoError(t, err)

		deleteUserAfterTest(t, "mod-none")
		m := entity.FindUserByName("mod-none")
		require.NotNil(t, m)
		require.True(t, m.CanLogIn())
		t.Cleanup(func() { m.RevokeSessions(nil, authn.RevokeAllSessions) })

		login := entity.NewSession(unix.Day, 0).SetUser(m)
		require.NoError(t, login.Create())
		app, err := entity.AddClientSession("Mod None Test", unix.Day, "*", authn.GrantPassword, m)
		require.NoError(t, err)
		client := entity.NewClient().SetName("Mod None Client").SetUser(m)
		require.NoError(t, client.Create())
		t.Cleanup(func() { _ = client.Delete() })
		token := entity.NewSession(unix.Day, 0).SetClient(client).SetGrantType(authn.GrantClientCredentials)
		require.NoError(t, token.Create())

		_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--auth=none", "mod-none"})
		require.NoError(t, err)
		assert.Equal(t, authn.ProviderNone, entity.FindUserByName("mod-none").Provider())

		_, err = entity.FindSession(login.ID)
		assert.Error(t, err)
		_, err = entity.FindSession(app.ID)
		assert.NoError(t, err)
		_, err = entity.FindSession(token.ID)
		assert.NoError(t, err)
	})
	t.Run("KeepsProviderAsStored", func(t *testing.T) {
		// A provider the edition does not support or know is stored as given with --auth, and kept when other
		// properties change.
		for _, provider := range []string{authn.ProviderLDAP.String(), "off"} {
			name := "mod-keep-" + provider
			_, err := RunWithTestContext(UsersAddCommand, []string{"add", "--password=test1234", "--role=admin", name})
			require.NoError(t, err)
			deleteUserAfterTest(t, name)

			_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--auth=" + provider, name})
			require.NoError(t, err)
			require.Equal(t, provider, entity.FindUserByName(name).AuthProvider)

			_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--name=Changed", "--webdav", name})
			require.NoError(t, err)

			saved := entity.FindUserByName(name)
			assert.Equal(t, provider, saved.AuthProvider)
			assert.Equal(t, "Changed", saved.DisplayName)
		}
	})
	t.Run("TwoFactor", func(t *testing.T) {
		// newTwoFactorUser adds an account with an activated passcode and returns it.
		newTwoFactorUser := func(t *testing.T, name string) *entity.User {
			_, err := RunWithTestContext(UsersAddCommand, []string{"add", "--password=test1234", "--role=admin", name})
			require.NoError(t, err)
			deleteUserAfterTest(t, name)

			m := entity.FindUserByName(name)
			require.NotNil(t, m)
			t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Passcode{}, "uid = ?", m.UserUID) })

			passcode, err := entity.NewPasscode(m.UserUID, "otpauth://totp/PhotoPrism:"+name+"?secret=JBSWY3DPEHPK3PXP&issuer=PhotoPrism", rnd.RecoveryCode())
			require.NoError(t, err)
			passcode.VerifiedAt = entity.TimeStamp()
			require.NoError(t, passcode.Create())
			_, err = m.ActivatePasscode()
			require.NoError(t, err)

			return m
		}

		mod := func(t *testing.T, args ...string) {
			_, err := RunWithTestContext(UsersModCommand, append([]string{"mod"}, args...))
			require.NoError(t, err)
		}

		t.Run("BackOnAfterProviderNone", func(t *testing.T) {
			m := newTwoFactorUser(t, "mod-twofa-back")
			mod(t, "--auth=none", m.UserName)
			assert.NotEqual(t, authn.Method2FA, entity.FindUserByName(m.UserName).Method())
			mod(t, "--auth=local", m.UserName)
			assert.Equal(t, authn.Method2FA, entity.FindUserByName(m.UserName).Method())
		})
		t.Run("DisabledStaysOffAfterProviderNone", func(t *testing.T) {
			m := newTwoFactorUser(t, "mod-twofa-off")
			mod(t, "--disable-2fa", m.UserName)
			assert.Nil(t, entity.FindUserByName(m.UserName).Passcode(authn.KeyTOTP))
			mod(t, "--auth=none", m.UserName)
			mod(t, "--auth=local", m.UserName)
			assert.NotEqual(t, authn.Method2FA, entity.FindUserByName(m.UserName).Method())
		})
		t.Run("DisabledTogetherWithProviderNone", func(t *testing.T) {
			m := newTwoFactorUser(t, "mod-twofa-none")
			mod(t, "--auth=none", "--disable-2fa", m.UserName)
			assert.Nil(t, entity.FindUserByName(m.UserName).Passcode(authn.KeyTOTP))
			mod(t, "--auth=local", m.UserName)
			assert.NotEqual(t, authn.Method2FA, entity.FindUserByName(m.UserName).Method())
		})
	})
	t.Run("RevokeSessionsAfterPasswordChange", func(t *testing.T) {
		// A new password ends the account's login sessions and keeps its app passwords.
		_, err := RunWithTestContext(UsersAddCommand, []string{"add", "--password=test1234", "--role=admin", "mod-password"})
		require.NoError(t, err)

		deleteUserAfterTest(t, "mod-password")
		m := entity.FindUserByName("mod-password")
		require.NotNil(t, m)
		t.Cleanup(func() { m.RevokeSessions(nil, authn.RevokeAllSessions) })

		login := entity.NewSession(unix.Day, 0).SetUser(m)
		require.NoError(t, login.Create())
		app, err := entity.AddClientSession("Mod Password Test", unix.Day, "*", authn.GrantPassword, m)
		require.NoError(t, err)

		_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--password=changed1234", "mod-password"})
		require.NoError(t, err)

		_, err = entity.FindSession(login.ID)
		assert.Error(t, err)
		_, err = entity.FindSession(app.ID)
		assert.NoError(t, err)
	})
	t.Run("RevokeSessionsWhenSaveFails", func(t *testing.T) {
		// A new password is stored before the account is saved, so its sessions end also when the save fails.
		_, err := RunWithTestContext(UsersAddCommand, []string{"add", "--password=test1234", "--role=admin", "mod-savefail"})
		require.NoError(t, err)
		deleteUserAfterTest(t, "mod-savefail")

		m := entity.FindUserByName("mod-savefail")
		require.NotNil(t, m)
		t.Cleanup(func() { m.RevokeSessions(nil, authn.RevokeAllSessions) })

		login := entity.NewSession(unix.Day, 0).SetUser(m)
		require.NoError(t, login.Create())
		app, err := entity.AddClientSession("Mod Save Fails Test", unix.Day, "*", authn.GrantPassword, m)
		require.NoError(t, err)

		const table = "test_mod_save_fails"
		entity.UserRenameHandlers[table] = func(*gorm.DB, *entity.User, string, string) error { return errors.New("rename failed") }
		t.Cleanup(func() { delete(entity.UserRenameHandlers, table) })

		_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--password=changed1234", "--username=mod-savefail-new", "mod-savefail"})
		require.Error(t, err)
		assert.True(t, entity.FindPassword(m.UserUID).Valid("changed1234"))

		_, err = entity.FindSession(login.ID)
		assert.Error(t, err)
		_, err = entity.FindSession(app.ID)
		assert.NoError(t, err)
	})
	t.Run("AdoptOidcIdentityWithIssuer", func(t *testing.T) {
		// Create a fresh local account, then adopt it into an OIDC identity with a
		// pinned issuer — the documented reconcile path for a pre-existing account.
		_, err := RunWithTestContext(UsersAddCommand, []string{"add", "--name=Adopt Me", "--email=adopt@example.com", "--password=test1234", "--role=admin", "adoptme"})
		require.NoError(t, err)
		deleteUserAfterTest(t, "adoptme")

		_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--auth=oidc", "--auth-id=us9k2lqd8m3n7abc", "--auth-issuer=https://portal.example.com/", "adoptme"})
		require.NoError(t, err)

		m := entity.FindUserByName("adoptme")
		require.NotNil(t, m)
		assert.Equal(t, "oidc", m.AuthProvider)
		assert.Equal(t, "us9k2lqd8m3n7abc", m.AuthID)
		assert.Equal(t, "https://portal.example.com/", m.AuthIssuer)
	})
	t.Run("AuthIDTakenOver", func(t *testing.T) {
		// Setting an auth id that another account holds detaches it from that account once this one is saved.
		const sub = "usersmod-takeover-4b8d"
		for _, name := range []string{"takeover-holder", "takeover-taker"} {
			_, err := RunWithTestContext(UsersAddCommand, []string{"add", "--password=test1234", "--role=admin", name})
			require.NoError(t, err)
			deleteUserAfterTest(t, name)

			m := entity.FindUserByName(name)
			require.NotNil(t, m)
			t.Cleanup(func() { m.RevokeSessions(nil, authn.RevokeAllSessions) })
		}

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--auth=oidc", "--auth-id=" + sub, "takeover-holder"})
		require.NoError(t, err)
		require.Equal(t, sub, entity.FindUserByName("takeover-holder").AuthID)

		_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--auth=oidc", "--auth-id=" + sub, "takeover-taker"})
		require.NoError(t, err)
		assert.Equal(t, sub, entity.FindUserByName("takeover-taker").AuthID)

		holder := entity.FindUserByName("takeover-holder")
		require.NotNil(t, holder)
		assert.Equal(t, "", holder.AuthID)
		assert.Equal(t, authn.ProviderNone.String(), holder.AuthProvider)
	})
	t.Run("SharedEmail", func(t *testing.T) {
		// Accounts may share an email address, and changing one of them does not depend on it.
		for _, name := range []string{"sharedmail1", "sharedmail2"} {
			_, err := RunWithTestContext(UsersAddCommand, []string{"add", "--email=shared@example.com", "--password=test1234", "--role=guest", name})
			require.NoError(t, err)
			deleteUserAfterTest(t, name)
			require.NotNil(t, entity.FindUserByName(name))
		}

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--role=admin", "sharedmail1"})
		require.NoError(t, err)

		m := entity.FindUserByName("sharedmail1")
		require.NotNil(t, m)
		assert.Equal(t, "admin", m.UserRole)
		assert.Equal(t, "shared@example.com", m.UserEmail)

		// Changing the address clears its verification.
		require.NoError(t, entity.UnscopedDb().Model(m).Update("VerifiedAt", entity.TimeStamp()).Error)
		require.True(t, entity.FindUserByName("sharedmail1").EmailVerified())

		_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--email=other@example.com", "sharedmail1"})
		require.NoError(t, err)

		m = entity.FindUserByName("sharedmail1")
		require.NotNil(t, m)
		assert.Equal(t, "other@example.com", m.UserEmail)
		assert.False(t, m.EmailVerified())
	})
	t.Run("RejectFlagsAfterPositional", func(t *testing.T) {
		// Run with the broken arg order QA reported (positional first, then flags).
		// The stdlib flag parser stops at "alice", so --name / --role would
		// silently no-op without RejectTrailingFlags.
		output, err := RunWithTestContext(UsersModCommand, []string{"mod", "alice", "--name", "Alicia", "--role", "guest"})

		require.Error(t, err)
		assert.Contains(t, err.Error(), "must appear before positional arguments")
		assert.Empty(t, output)

		// Confirm the alice fixture is untouched when it still exists. Earlier
		// tests in the suite may have deleted it, so skip the comparison in
		// that case rather than coupling this test to suite ordering.
		if alice := entity.FindUserByName("alice"); alice != nil {
			assert.Equal(t, "Alice", alice.DisplayName)
			assert.Equal(t, "admin", alice.UserRole)
		}
	})
	t.Run("ExistingNotASCII", func(t *testing.T) {
		m := entity.NewUser()
		m.UserName = "mod-josé"
		m.UserRole = "guest"
		m.AuthProvider = authn.ProviderLocal.String()

		require.NoError(t, entity.Db().Create(m).Error)
		t.Cleanup(func() {
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserDetails{}, "user_uid = ?", m.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserSettings{}, "user_uid = ?", m.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.User{}, "user_uid = ?", m.UserUID).Error)
		})

		// Other values change without changing the stored name.
		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--name=José Example", "--role=admin", "--email=jose@example.com", "mod-josé"})
		require.NoError(t, err)

		stored := entity.FindUserByUID(m.UserUID)
		require.NotNil(t, stored)
		assert.Equal(t, "mod-josé", stored.UserName)
		assert.Equal(t, "José Example", stored.DisplayName)
		assert.Equal(t, "admin", stored.UserRole)
		assert.Equal(t, "jose@example.com", stored.UserEmail)

		// A new name must be ASCII.
		_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--username=mod-josé2", "mod-josé"})
		require.ErrorIs(t, err, authn.ErrNotASCII)
		assert.Equal(t, "mod-josé", entity.FindUserByUID(m.UserUID).UserName)

		_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--username=mod-jose2", "mod-josé"})
		require.NoError(t, err)
		assert.Equal(t, "mod-jose2", entity.FindUserByUID(m.UserUID).UserName)
	})
}

func TestUsersModCommand_Restore(t *testing.T) {
	requireTestDb(t)
	t.Setenv("PHOTOPRISM_CLI", "")

	t.Run("NoTerminal", func(t *testing.T) {
		newDeletedTestUser(t, "restoremodtty")

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--name=Changed", "restoremodtty"})

		require.Error(t, err)
		assert.Equal(t, 1, ExitCode(err))
		assert.Contains(t, err.Error(), "--restore")
		assert.True(t, entity.FindUserByName("restoremodtty").IsDeleted())
	})
	t.Run("NonInteractiveEnv", func(t *testing.T) {
		t.Setenv("PHOTOPRISM_CLI", NONINTERACTIVE)
		newDeletedTestUser(t, "restoremodenv")

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--name=Changed", "restoremodenv"})

		require.Error(t, err)
		assert.Equal(t, 1, ExitCode(err))
		assert.Contains(t, err.Error(), "--restore")
		assert.True(t, entity.FindUserByName("restoremodenv").IsDeleted())
	})
	t.Run("Declined", func(t *testing.T) {
		newDeletedTestUser(t, "restoremodno")
		pipeResetAnswers(t, "n\n")

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--name=Changed", "restoremodno"})

		assert.EqualError(t, err, "user already exists")

		m := entity.FindUserByName("restoremodno")
		assert.True(t, m.IsDeleted())
		assert.NotEqual(t, "Changed", m.DisplayName)
	})
	t.Run("Confirmed", func(t *testing.T) {
		newDeletedTestUser(t, "restoremodyes")
		pipeResetAnswers(t, "y\n")

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--name=Changed", "restoremodyes"})

		assert.NoError(t, err)

		m := entity.FindUserByName("restoremodyes")
		assert.False(t, m.IsDeleted())
		assert.Equal(t, "Changed", m.DisplayName)
	})
	t.Run("YesDoesNotRestore", func(t *testing.T) {
		newDeletedTestUser(t, "restoremodyes2")

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--yes", "--name=Changed", "restoremodyes2"})

		assert.Error(t, err)
		assert.True(t, entity.FindUserByName("restoremodyes2").IsDeleted())
	})
	t.Run("RestoreFlag", func(t *testing.T) {
		newDeletedTestUser(t, "restoremodflag")

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--restore", "--name=Changed", "restoremodflag"})

		assert.NoError(t, err)
		assert.False(t, entity.FindUserByName("restoremodflag").IsDeleted())
	})
	t.Run("RestoreOtherName", func(t *testing.T) {
		m := entity.NewUser()
		m.UserName = "restoremod-josé"
		m.UserRole = "admin"
		require.NoError(t, entity.Db().Create(m).Error)
		t.Cleanup(func() {
			reopenConnection()
			removeTestUser(t, m.UserUID)
		})
		require.NoError(t, m.Delete())

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--restore", "--name=Changed", "restoremod-jose"})
		require.EqualError(t, err, "user 'restoremod-jose' not found")
		assert.True(t, entity.FindUser(entity.User{UserUID: m.UserUID}).IsDeleted())

		_, err = RunWithTestContext(UsersModCommand, []string{"mod", "--restore", "--name=Changed", m.UserUID})
		require.NoError(t, err)
		restored := entity.FindUser(entity.User{UserUID: m.UserUID})
		assert.False(t, restored.IsDeleted())
		assert.Equal(t, "restoremod-josé", restored.UserName)
	})
	t.Run("RestoreLegacyName", func(t *testing.T) {
		m := entity.NewUser()
		m.UserName = "Restoremod-Legacy"
		m.UserRole = "admin"
		require.NoError(t, entity.Db().Create(m).Error)
		t.Cleanup(func() {
			reopenConnection()
			removeTestUser(t, m.UserUID)
		})
		require.NoError(t, m.Delete())

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--restore", "restoremod-legacy"})

		// Only MariaDB finds the stored name by its sanitized form.
		if entity.IsDialect(dsn.DriverMySQL) {
			require.NoError(t, err)
			restored := entity.FindUser(entity.User{UserUID: m.UserUID})
			assert.False(t, restored.IsDeleted())
			assert.Equal(t, "restoremod-legacy", restored.UserName)
		} else {
			require.EqualError(t, err, "user 'restoremod-legacy' not found")
		}
	})
	t.Run("RestoreHeld", func(t *testing.T) {
		newDeletedTestUser(t, "restoremodheld")
		deleted := entity.FindUserByName("restoremodheld")
		require.NotNil(t, deleted)
		active := &entity.User{UserName: "restoremodheld", UserRole: "admin", CanLogin: true}
		require.NoError(t, active.Create())
		t.Cleanup(func() {
			reopenConnection()
			removeTestUser(t, active.UserUID)
		})

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--restore", deleted.UserUID})
		require.EqualError(t, err, "user 'restoremodheld' already exists")
		assert.True(t, entity.FindUser(entity.User{UserUID: deleted.UserUID}).IsDeleted())
	})
}

func TestUsersModCommand_RestorePassword(t *testing.T) {
	requireTestDb(t)

	// newDeletedPasswordUser creates a deleted account with the provider and the password "restore-old-pw".
	newDeletedPasswordUser := func(t *testing.T, name string, provider authn.ProviderType) *entity.User {
		t.Helper()

		m := &entity.User{UserName: name, UserRole: "admin", CanLogin: true, AuthProvider: provider.String()}

		if provider.Is(authn.ProviderOIDC) {
			m.AuthID = rnd.UUID()
		}

		require.NoError(t, m.Create())
		t.Cleanup(func() {
			reopenConnection()
			removeTestUser(t, m.UserUID)
		})
		require.NoError(t, m.SetPassword("restore-old-pw"))
		require.NoError(t, m.Delete())

		return m
	}

	t.Run("OidcClearsPassword", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restoremodoidcpw", authn.ProviderOIDC)

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--restore", "restoremodoidcpw"})
		require.NoError(t, err)
		assert.False(t, entity.FindUserByName("restoremodoidcpw").IsDeleted())
		assert.Nil(t, entity.FindPassword(m.UserUID))
	})
	t.Run("RestoredAsOidc", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restoremodasoidc", authn.ProviderLocal)

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--restore", "--auth=oidc", "restoremodasoidc"})
		require.NoError(t, err)
		assert.Nil(t, entity.FindPassword(m.UserUID))
	})
	t.Run("OidcWithPassword", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restoremodoidcnew", authn.ProviderOIDC)

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--restore", "--password=restore-new-pw", "restoremodoidcnew"})
		require.NoError(t, err)
		pw := entity.FindPassword(m.UserUID)
		require.NotNil(t, pw)
		assert.True(t, pw.Invalid("restore-old-pw"))
		assert.False(t, pw.Invalid("restore-new-pw"))
	})
	t.Run("LocalKeepsPassword", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restoremodlocalpw", authn.ProviderLocal)

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--restore", "restoremodlocalpw"})
		require.NoError(t, err)
		pw := entity.FindPassword(m.UserUID)
		require.NotNil(t, pw)
		assert.False(t, pw.Invalid("restore-old-pw"))
	})
	t.Run("ActiveOidcKeepsPassword", func(t *testing.T) {
		m := newDeletedPasswordUser(t, "restoremodoidcactive", authn.ProviderOIDC)
		require.NoError(t, entity.UnscopedDb().Model(m).UpdateColumn("deleted_at", nil).Error)

		_, err := RunWithTestContext(UsersModCommand, []string{"mod", "--name=Changed", "restoremodoidcactive"})
		require.NoError(t, err)
		assert.NotNil(t, entity.FindPassword(m.UserUID))
	})
}
