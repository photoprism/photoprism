package activity

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// newTestAccount creates an account and returns a function that lists the entries written since the last call.
func newTestAccount(t *testing.T) (*entity.User, func() []entity.AuditEvent) {
	t.Helper()

	createAccountTables(t)
	resetLog(t)
	Configure(testOptions(t))
	t.Cleanup(Disable)

	user, err := entity.AddNewUser(form.User{UserName: "test-" + rnd.Base36(8), Password: "old-password", UserRole: "guest", CanLogin: true})
	require.NoError(t, err)
	t.Cleanup(func() { _ = user.Delete() })

	n := 0

	return user, func() (result []entity.AuditEvent) {
		result = findEvents(t)[n:]
		n += len(result)
		return result
	}
}

// eventActions returns the actions of the entries.
func eventActions(events []entity.AuditEvent) (result []string) {
	for _, e := range events {
		result = append(result, e.Action)
	}

	return result
}

func TestTrackAccount(t *testing.T) {
	t.Run("Off", func(t *testing.T) {
		user, _ := newTestAccount(t)
		Disable()

		account := TrackAccount(Actor{}, user)
		assert.Nil(t, account)
		account.Set("node", "photos")
		account.Record(200)
	})
	t.Run("NoAccount", func(t *testing.T) {
		newTestAccount(t)
		assert.Nil(t, TrackAccount(Actor{}, nil))
		assert.Nil(t, TrackAccount(Actor{}, &entity.User{}))
	})
}

func TestAccount_Record(t *testing.T) {
	admin := Actor{UserUID: "uqxetse3cy5eo9z2", Source: SourceWeb}

	t.Run("Unchanged", func(t *testing.T) {
		user, events := newTestAccount(t)
		TrackAccount(admin, user).Record(200)
		assert.Empty(t, events())
	})
	t.Run("Update", func(t *testing.T) {
		user, events := newTestAccount(t)
		account := TrackAccount(admin, user)
		account.Set("node", "photos")
		user.WebDAV, user.UserDetails.UserPhone = true, "123456789"
		require.NoError(t, user.Save())
		account.Record(200)

		got := events()
		require.Equal(t, []string{"update"}, eventActions(got))
		assert.Equal(t, []string{"account", admin.UserUID, user.UserUID, "succeeded"}, []string{got[0].Channel, got[0].UserUID, got[0].OwnerUID, got[0].Outcome})
		assert.Equal(t, 200, got[0].Status)
		assert.JSONEq(t, `{"name":"`+user.UserName+`","node":"photos"}`, got[0].Data)
		targets := findTargets(t, got[0].ID)
		require.Len(t, targets, 1)
		assert.Equal(t, user.UserUID, targets[0].TargetUID)
		assert.JSONEq(t, `{"WebDAV":{"old":false,"new":true},"Details":{"changed":true}}`, string(targets[0].Changes))
	})
	t.Run("RoleNameAndPassword", func(t *testing.T) {
		// What was saved is recorded, whichever function saved it.
		user, events := newTestAccount(t)
		account := TrackAccount(admin, user)
		user.SetRole("admin")
		user.UserName = "renamed-" + rnd.Base36(8)
		require.NoError(t, user.Save())
		require.NoError(t, user.SetPassword("new-password"))
		account.Record(200)

		got := events()
		require.Equal(t, []string{"role", "password"}, eventActions(got))
		changed := string(findTargets(t, got[0].ID)[0].Changes)
		assert.Contains(t, changed, `"Role":{"new":"admin","old":"guest"}`)
		assert.Contains(t, changed, `"Name":`)
		assert.JSONEq(t, `{"Password":{"changed":true}}`, string(findTargets(t, got[1].ID)[0].Changes))
	})
	t.Run("DeleteAndRestore", func(t *testing.T) {
		user, events := newTestAccount(t)
		account := TrackAccount(admin, user)
		require.NoError(t, user.Delete())
		account.Record(200)
		require.Equal(t, []string{"delete"}, eventActions(events()))

		account = TrackAccount(admin, user)
		user.DeletedAt = entity.DeletedAt{}
		user.CanLogin = false
		require.NoError(t, user.Save())
		account.Record(200)
		assert.Equal(t, []string{"restore", "update"}, eventActions(events()))
	})
	t.Run("StaysDeleted", func(t *testing.T) {
		// A deleted account can be changed before it is restored.
		user, events := newTestAccount(t)
		require.NoError(t, user.Delete())
		account := TrackAccount(admin, user)
		user.SetRole("admin")
		require.NoError(t, user.Save())
		account.Record(200)
		assert.Equal(t, []string{"role"}, eventActions(events()))
	})
	t.Run("Repeated", func(t *testing.T) {
		// Each call records only what has changed since the last one.
		user, events := newTestAccount(t)
		account := TrackAccount(admin, user)
		require.NoError(t, user.SetPassword("new-password"))
		account.Record(200)
		account.Record(200)
		assert.Equal(t, []string{"password"}, eventActions(events()))
		user.SetRole("admin")
		require.NoError(t, user.Save())
		account.Record(400)
		assert.Equal(t, []string{"role"}, eventActions(events()))
	})
	t.Run("Unreadable", func(t *testing.T) {
		user, events := newTestAccount(t)
		account := TrackAccount(admin, user)
		require.NoError(t, entity.UnscopedDb().Migrator().RenameTable("passcodes", "passcodes_test"))
		account.Record(200)
		unreadable := TrackAccount(admin, user)
		require.NoError(t, entity.UnscopedDb().Migrator().RenameTable("passcodes_test", "passcodes"))

		got := events()
		require.Equal(t, []string{"update"}, eventActions(got))
		assert.Equal(t, []string{"failed", "changes could not be determined"}, []string{got[0].Outcome, got[0].Message})

		unreadable.Record(200)
		assert.Equal(t, []string{"update"}, eventActions(events()), "the state before is unknown")
		account.Record(200)
		unreadable.Record(200)
		assert.Len(t, events(), 1, "only the first tracker still lacks a state to compare with")
	})
	t.Run("Passcode", func(t *testing.T) {
		user, events := newTestAccount(t)
		account := TrackAccount(admin, user)
		key, err := entity.NewPasscode(user.UserUID, "otpauth://totp/PhotoPrism:alice?algorithm=SHA1&digits=6&issuer=PhotoPrism%20Pro&period=30&secret=LKBTPGHABW2BVQVIROIGFTLQV4IRBXMV", "0t37foocgp2w")
		require.NoError(t, err)
		require.NoError(t, key.Save())
		account.Record(201)

		got := events()
		require.Equal(t, []string{"passcode"}, eventActions(got))
		assert.NotContains(t, string(findTargets(t, got[0].ID)[0].Changes), "LKBTPGHABW2BVQVIROIGFTLQV4IRBXMV")
	})
}

func TestRecordNewAccount(t *testing.T) {
	user, events := newTestAccount(t)
	RecordNewAccount(Actor{Source: SourceCLI}, user, 0)
	RecordNewAccount(Actor{}, nil, 0)

	got := events()
	require.Equal(t, []string{"create"}, eventActions(got))
	changed := string(findTargets(t, got[0].ID)[0].Changes)
	assert.Contains(t, changed, `"Role":{"new":"guest","old":""}`)
	assert.Contains(t, changed, `"Password":{"changed":true}`)
	assert.NotContains(t, changed, "old-password")
}

func TestAccountAction(t *testing.T) {
	for want, name := range map[Action]string{ActionRole: "Role", ActionRename: "Name", ActionUpdate: "Email"} {
		assert.Equal(t, want, accountAction(changes.Changes{name: {}}))
	}

	assert.Equal(t, ActionRole, accountAction(changes.Changes{"SuperAdmin": {}, "Name": {}}))
	assert.Equal(t, ActionUpdate, accountAction(nil))
}

// TestAccount_Detached checks that an account which loses its authentication ID to another one is a target.
func TestAccount_Detached(t *testing.T) {
	user, events := newTestAccount(t)
	other, err := entity.AddNewUser(form.User{UserName: "test-" + rnd.Base36(8), AuthProvider: "oidc", AuthID: "sub-" + rnd.Base36(8), UserRole: "guest"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = other.Delete() })

	account := TrackAccount(Actor{}, user)
	user.AuthProvider = "oidc"
	user.SetAuthID(other.AuthID, "")
	require.NoError(t, user.Save())
	account.Record(200)

	got := events()
	require.Equal(t, []string{"update"}, eventActions(got))
	targets := make(map[string]string)

	for _, target := range findTargets(t, got[0].ID) {
		targets[target.TargetUID] = string(target.Changes)
	}

	require.Len(t, targets, 2)
	assert.Contains(t, targets[other.UserUID], `"AuthProvider":{"new":"none","old":"oidc"}`)

	// The other account is named once, also if the same user is changed again later.
	account = TrackAccount(Actor{}, user)
	require.NoError(t, user.SetPassword("new-password"))
	account.Record(200)
	assert.Equal(t, []string{"password"}, eventActions(events()))
}
