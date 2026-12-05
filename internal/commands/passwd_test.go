package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/time/unix"
)

func TestPasswdCommand(t *testing.T) {
	t.Run("UserNotFound", func(t *testing.T) {
		// Run command with test context.
		output, err := RunWithTestContext(PasswdCommand, []string{"passwd", "--show", "mila"})

		// Check command output for plausibility.
		assert.Error(t, err)
		assert.Empty(t, output)
	})
	t.Run("DeletedUser", func(t *testing.T) {
		// Run command with test context.
		output, err := RunWithTestContext(PasswdCommand, []string{"passwd", "--show", "uqxqg7i1kperxvu8"})

		// Check command output for plausibility.
		assert.Error(t, err)
		assert.Empty(t, output)
	})
	t.Run("DeletePassword", func(t *testing.T) {
		// Run command with test context.
		output, err := RunWithTestContext(PasswdCommand, []string{"passwd", "--rm", "no_local_auth"})

		// Check command output for plausibility.
		assert.NoError(t, err)
		assert.Empty(t, output)
	})
	t.Run("ChangePasswordRevokesSessions", func(t *testing.T) {
		// A new password ends the account's login sessions and keeps its app passwords.
		_, err := RunWithTestContext(UsersAddCommand, []string{"add", "--password=test1234", "--role=admin", "passwd-change"})
		require.NoError(t, err)

		m := entity.FindUserByName("passwd-change")
		require.NotNil(t, m)
		t.Cleanup(func() {
			m.RevokeSessions(nil, authn.RevokeAllSessions)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.Password{}, "uid = ?", m.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserDetails{}, "user_uid = ?", m.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserSettings{}, "user_uid = ?", m.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.User{}, "user_uid = ?", m.UserUID).Error)
		})

		prevGetPassword := getPassword
		t.Cleanup(func() { getPassword = prevGetPassword })
		typed := "changed1234"
		getPassword = func(string) string { return typed }

		login := entity.NewSession(unix.Day, 0).SetUser(m)
		require.NoError(t, login.Create())
		app, err := entity.AddClientSession("Passwd Change Test", unix.Day, "*", authn.GrantPassword, m)
		require.NoError(t, err)

		_, err = RunWithTestContext(PasswdCommand, []string{"passwd", "passwd-change"})
		require.NoError(t, err)
		assert.False(t, entity.FindPassword(m.UserUID).Invalid("changed1234"))

		_, err = entity.FindSession(login.ID)
		assert.Error(t, err)
		_, err = entity.FindSession(app.ID)
		assert.NoError(t, err)
	})
	t.Run("PasswordsDoNotMatch", func(t *testing.T) {
		prevGetPassword := getPassword
		t.Cleanup(func() { getPassword = prevGetPassword })
		typed := []string{"changed1234", "changed5678"}
		getPassword = func(string) string {
			next := typed[0]
			typed = typed[1:]
			return next
		}

		_, err := RunWithTestContext(PasswdCommand, []string{"passwd", "alice"})
		assert.Error(t, err)
		assert.False(t, entity.FindPassword(entity.UserFixtures.Get("alice").UserUID).Valid("changed1234"))
	})
	t.Run("DeletePasswordRevokesSessions", func(t *testing.T) {
		// Removing the password ends the account's login sessions and keeps its app passwords.
		_, err := RunWithTestContext(UsersAddCommand, []string{"add", "--password=test1234", "--role=admin", "passwd-revoke"})
		require.NoError(t, err)

		m := entity.FindUserByName("passwd-revoke")
		require.NotNil(t, m)
		t.Cleanup(func() {
			m.RevokeSessions(nil, authn.RevokeAllSessions)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.Password{}, "uid = ?", m.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserDetails{}, "user_uid = ?", m.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserSettings{}, "user_uid = ?", m.UserUID).Error)
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.User{}, "user_uid = ?", m.UserUID).Error)
		})

		login := entity.NewSession(unix.Day, 0).SetUser(m)
		require.NoError(t, login.Create())
		app, err := entity.AddClientSession("Passwd Revoke Test", unix.Day, "*", authn.GrantPassword, m)
		require.NoError(t, err)

		_, err = RunWithTestContext(PasswdCommand, []string{"passwd", "--rm", "passwd-revoke"})
		require.NoError(t, err)
		assert.Nil(t, entity.FindPassword(m.UserUID))

		_, err = entity.FindSession(login.ID)
		assert.Error(t, err)
		_, err = entity.FindSession(app.ID)
		assert.NoError(t, err)
	})
}
