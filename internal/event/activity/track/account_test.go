package track

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// newTestAccount creates an account and returns a function that lists the entries written since the last call.
func newTestAccount(t *testing.T) (*entity.User, func() []activitytest.Event) {
	t.Helper()

	log := activitytest.Start(t)

	user, err := entity.AddNewUser(form.User{UserName: "test-" + rnd.Base36(8), Password: "old-password", UserRole: "guest", CanLogin: true})
	require.NoError(t, err)
	t.Cleanup(func() { _ = user.Delete() })

	return user, log.Events
}

// eventActions returns the actions of the entries.
func eventActions(events []activitytest.Event) (result []string) {
	for _, e := range events {
		result = append(result, e.Action)
	}

	return result
}

func TestAccount(t *testing.T) {
	t.Run("Off", func(t *testing.T) {
		user, _ := newTestAccount(t)
		audit.Disable()

		account := Account(activity.Actor{}, user)
		assert.Nil(t, account)
		account.Set("node", "photos")
		account.Record(200)
	})
	t.Run("NoAccount", func(t *testing.T) {
		newTestAccount(t)
		assert.Nil(t, Account(activity.Actor{}, nil))
		assert.Nil(t, Account(activity.Actor{}, &entity.User{}))
	})
}

func TestAccountTracker_Record(t *testing.T) {
	admin := activity.Actor{UserUID: "uqxetse3cy5eo9z2", Source: activity.SourceWeb}

	t.Run("Unchanged", func(t *testing.T) {
		user, events := newTestAccount(t)
		Account(admin, user).Record(200)
		assert.Empty(t, events())
	})
	t.Run("Update", func(t *testing.T) {
		user, events := newTestAccount(t)
		account := Account(admin, user)
		account.Set("node", "photos")
		user.WebDAV, user.UserDetails.UserPhone = true, "123456789"
		require.NoError(t, user.Save())
		account.Record(200)

		got := events()
		require.Equal(t, []string{"update"}, eventActions(got))
		assert.Equal(t, []string{"account", admin.UserUID, user.UserUID, "succeeded"}, []string{got[0].Channel, got[0].UserUID, got[0].OwnerUID, got[0].Outcome})
		assert.Equal(t, 200, got[0].Status)
		assert.JSONEq(t, `{"name":"`+user.UserName+`","node":"photos"}`, string(got[0].Data))
		assert.Equal(t, map[string]map[string]any{user.UserUID: {"WebDAV": map[string]any{"old": false, "new": true}, "Details": changed}}, got[0].Targets)
	})
	t.Run("DefaultDetails", func(t *testing.T) {
		// The database has defaults for values that were not set, which a later save replaces.
		user, events := newTestAccount(t)
		details := entity.UnscopedDb().Model(&entity.UserDetails{}).Where("user_uid = ?", user.UserUID).Session(&gorm.Session{})
		require.NoError(t, details.UpdateColumns(entity.Values{"user_country": "zz", "birth_day": -1, "birth_month": -1, "birth_year": -1}).Error)
		account := Account(admin, user)
		require.NoError(t, details.UpdateColumns(entity.Values{"user_country": "", "birth_day": 0, "birth_month": 0, "birth_year": 0}).Error)
		account.Record(200)
		assert.Empty(t, events())

		for _, values := range []entity.Values{
			{"user_country": "de", "birth_year": 1990, "birth_month": -1}, {"user_location": "Berlin"}, {"user_country": "zz"},
			{"birth_year": -1}, {"birth_year": -5}, {"user_country": "ZZ"}, {"user_location": ""},
		} {
			require.NoError(t, details.UpdateColumns(values).Error)
			account.Record(200)
			got := events()
			require.Equal(t, []string{"update"}, eventActions(got), values)
			assert.Equal(t, map[string]any{"Details": changed}, got[0].Targets[user.UserUID])
		}
	})
	t.Run("RoleNameAndPassword", func(t *testing.T) {
		// What was saved is recorded, whichever function saved it.
		user, events := newTestAccount(t)
		account := Account(admin, user)
		user.SetRole("admin")
		user.UserName = "renamed-" + rnd.Base36(8)
		require.NoError(t, user.Save())
		require.NoError(t, user.SetPassword("new-password"))
		account.Record(200)

		got := events()
		require.Equal(t, []string{"role", "password"}, eventActions(got))
		assert.Equal(t, map[string]any{"new": "admin", "old": "guest"}, got[0].Targets[user.UserUID]["Role"])
		assert.Contains(t, got[0].Targets[user.UserUID], "Name")
		assert.Equal(t, map[string]map[string]any{user.UserUID: {"Password": changed}}, got[1].Targets)
	})
	t.Run("DeleteAndRestore", func(t *testing.T) {
		user, events := newTestAccount(t)
		account := Account(admin, user)
		require.NoError(t, user.Delete())
		account.Record(200)
		require.Equal(t, []string{"delete"}, eventActions(events()))

		account = Account(admin, user)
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
		account := Account(admin, user)
		user.SetRole("admin")
		require.NoError(t, user.Save())
		account.Record(200)
		assert.Equal(t, []string{"role"}, eventActions(events()))
	})
	t.Run("Repeated", func(t *testing.T) {
		// Each call records only what has changed since the last one.
		user, events := newTestAccount(t)
		account := Account(admin, user)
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
		account := Account(admin, user)
		require.NoError(t, entity.UnscopedDb().Migrator().RenameTable("passcodes", "passcodes_test"))
		account.Record(200)
		unreadable := Account(admin, user)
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
		account := Account(admin, user)
		key, err := entity.NewPasscode(user.UserUID, "otpauth://totp/PhotoPrism:alice?algorithm=SHA1&digits=6&issuer=PhotoPrism%20Pro&period=30&secret=LKBTPGHABW2BVQVIROIGFTLQV4IRBXMV", "0t37foocgp2w")
		require.NoError(t, err)
		require.NoError(t, key.Save())
		account.Record(201)

		got := events()
		require.Equal(t, []string{"passcode"}, eventActions(got))
		assert.NotContains(t, got[0].JSON(), "LKBTPGHABW2BVQVIROIGFTLQV4IRBXMV")
	})
}

func TestClearDefaults(t *testing.T) {
	details := &form.UserDetails{UserCountry: "zz", BirthYear: -1, BirthMonth: -1, BirthDay: -1}
	clearDefaults(details)
	assert.Equal(t, &form.UserDetails{}, details)

	details = &form.UserDetails{UserCountry: "de", BirthYear: 1990, BirthMonth: 5, BirthDay: -2}
	clearDefaults(details)
	assert.Equal(t, &form.UserDetails{UserCountry: "de", BirthYear: 1990, BirthMonth: 5, BirthDay: -2}, details)
}

func TestRecordNewAccount(t *testing.T) {
	user, events := newTestAccount(t)
	RecordNewAccount(activity.Actor{Source: activity.SourceCLI}, user, 0)
	RecordNewAccount(activity.Actor{}, nil, 0)

	got := events()
	require.Equal(t, []string{"create"}, eventActions(got))
	assert.Equal(t, map[string]any{"new": "guest", "old": ""}, got[0].Targets[user.UserUID]["Role"])
	assert.Equal(t, changed, got[0].Targets[user.UserUID]["Password"])
	assert.NotContains(t, got[0].JSON(), "old-password")
}

func TestAccountAction(t *testing.T) {
	for want, name := range map[activity.Action]string{activity.ActionRole: "Role", activity.ActionRename: "Name", activity.ActionUpdate: "Email"} {
		assert.Equal(t, want, accountAction(changes.Changes{name: {}}))
	}

	assert.Equal(t, activity.ActionRole, accountAction(changes.Changes{"SuperAdmin": {}, "Name": {}}))
	assert.Equal(t, activity.ActionUpdate, accountAction(nil))
}

// TestAccountTracker_Detached checks that an account which loses its authentication ID to another one is a target.
func TestAccountTracker_Detached(t *testing.T) {
	user, events := newTestAccount(t)
	other, err := entity.AddNewUser(form.User{UserName: "test-" + rnd.Base36(8), AuthProvider: "oidc", AuthID: "sub-" + rnd.Base36(8), UserRole: "guest"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = other.Delete() })

	account := Account(activity.Actor{}, user)
	user.AuthProvider = "oidc"
	user.SetAuthID(other.AuthID, "")
	require.NoError(t, user.Save())
	account.Record(200)

	got := events()
	require.Equal(t, []string{"update"}, eventActions(got))
	require.Len(t, got[0].Targets, 2)
	assert.Equal(t, map[string]any{"new": "none", "old": "oidc"}, got[0].Targets[other.UserUID]["AuthProvider"])

	// The other account is named once, also if the same user is changed again later.
	account = Account(activity.Actor{}, user)
	require.NoError(t, user.SetPassword("new-password"))
	account.Record(200)
	assert.Equal(t, []string{"password"}, eventActions(events()))
}
