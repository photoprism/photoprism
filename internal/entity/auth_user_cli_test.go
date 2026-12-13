package entity

import (
	"flag"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/time/unix"
)

// TestUser_RevokeSessionsFromCli checks that sessions are revoked once the account is saved after a privilege
// level change, including sessions stored after the values were set, while app passwords are kept.
func TestUser_RevokeSessionsFromCli(t *testing.T) {
	// newCliTestUser creates an account that may sign in, with a login session and an app password.
	newCliTestUser := func(t *testing.T) (*User, *Session, *Session) {
		m := NewUser()
		m.UserName = "cli-revoke-" + rnd.Base36(8)
		m.UserRole = acl.RoleAdmin.String()
		m.CanLogin = true
		require.NoError(t, m.Create())
		t.Cleanup(func() {
			UnscopedDb().Delete(&Session{}, "user_uid = ?", m.UserUID)
			UnscopedDb().Unscoped().Delete(&UserDetails{}, "user_uid = ?", m.UserUID)
			UnscopedDb().Unscoped().Delete(&UserSettings{}, "user_uid = ?", m.UserUID)
			UnscopedDb().Unscoped().Delete(m)
		})

		login := NewSession(unix.Day, 0).SetUser(m)
		require.NoError(t, login.Create())
		app, err := AddClientSession("CLI Revoke Test", unix.Day, "*", authn.GrantPassword, m)
		require.NoError(t, err)

		return m, login, app
	}

	// cliContext returns a context with the flags parsed from args.
	cliContext := func(t *testing.T, args ...string) *cli.Context {
		set := flag.NewFlagSet("users mod", flag.ContinueOnError)
		_ = set.Bool("no-login", false, "")
		_ = set.String("name", "", "")
		require.NoError(t, set.Parse(args))
		return cli.NewContext(cli.NewApp(), set, nil)
	}

	// exists reports whether the session is stored.
	exists := func(s *Session) bool {
		_, err := FindSession(s.ID)
		return err == nil
	}

	t.Run("PrivilegeLevelChange", func(t *testing.T) {
		m, login, app := newCliTestUser(t)

		require.NoError(t, m.SetValuesFromCli(cliContext(t, "--no-login")))
		assert.True(t, exists(login), "sessions are kept until the account is saved")

		// A session stored before the change is saved.
		late := NewSession(unix.Day, 0).SetUser(m)
		require.NoError(t, late.Create())

		require.NoError(t, m.Save())
		m.RevokeSessionsFromCli()
		assert.False(t, exists(login))
		assert.False(t, exists(late))
		assert.True(t, exists(app))
		assert.False(t, m.cliRevoke)
	})
	t.Run("NoPrivilegeLevelChange", func(t *testing.T) {
		m, login, _ := newCliTestUser(t)

		require.NoError(t, m.SetValuesFromCli(cliContext(t, "--name", "CLI Revoke")))
		require.NoError(t, m.Save())
		m.RevokeSessionsFromCli()
		assert.True(t, exists(login))
	})
	t.Run("Restore", func(t *testing.T) {
		m, login, app := newCliTestUser(t)
		require.NoError(t, UnscopedDb().Model(m).UpdateColumn("deleted_at", Now()).Error)

		require.NoError(t, m.RestoreFromCli(cliContext(t, "--no-login"), ""))
		assert.False(t, m.IsDeleted())
		assert.False(t, exists(login))
		assert.True(t, exists(app))
	})
	t.Run("AfterSave", func(t *testing.T) {
		m, login, app := newCliTestUser(t)

		m.RevokeSessionsAfterCliSave()
		require.NoError(t, m.SetValuesFromCli(cliContext(t, "--name", "CLI Revoke")))
		assert.True(t, exists(login), "sessions are kept until the account is saved")

		require.NoError(t, m.Save())
		m.RevokeSessionsFromCli()
		assert.False(t, exists(login))
		assert.True(t, exists(app))
		assert.False(t, m.cliRevoke)
	})
	t.Run("Nil", func(t *testing.T) {
		var m *User
		assert.NotPanics(t, m.RevokeSessionsFromCli)
		assert.NotPanics(t, m.RevokeSessionsAfterCliSave)
	})
}
