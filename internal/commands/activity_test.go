package commands

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/activity"
	"github.com/photoprism/photoprism/internal/auth/activity/activitytest"
	"github.com/photoprism/photoprism/internal/entity"
)

func TestActivityActor(t *testing.T) {
	assert.Equal(t, activity.Actor{Source: "cli"}, ActivityActor())
}

// TestUsersCommands_Activity checks which account changes the commands record.
func TestUsersCommands_Activity(t *testing.T) {
	const name = "activity-test"

	reopenConnection()
	log := activitytest.Start(t)

	// run runs a command and returns what it has recorded.
	run := func(t *testing.T, args ...string) []activitytest.Event {
		t.Helper()

		cmd := map[string]func() error{
			"add":    func() error { _, err := RunWithTestContext(UsersAddCommand, args); return err },
			"mod":    func() error { _, err := RunWithTestContext(UsersModCommand, args); return err },
			"rm":     func() error { _, err := RunWithTestContext(UsersRemoveCommand, args); return err },
			"passwd": func() error { _, err := RunWithTestContext(PasswdCommand, args); return err },
		}[args[0]]

		require.NoError(t, cmd())
		reopenConnection()

		return log.Events()
	}

	deleteUserAfterTest(t, name)

	created := run(t, "add", "--password=test1234", "--role=guest", "--email=activity@example.com", name)
	require.Equal(t, []string{"account/create"}, activitytest.Names(created))
	user := entity.FindUserByName(name)
	require.NotNil(t, user)
	assert.Equal(t, []string{"cli", "", user.UserUID, name}, []string{created[0].Source, created[0].UserUID, created[0].OwnerUID, created[0].Values["name"].(string)})
	assert.Equal(t, map[string]any{"old": "", "new": "guest"}, created[0].Targets[user.UserUID]["Role"])
	assert.NotContains(t, created[0].JSON(), "test1234")

	assert.Empty(t, run(t, "mod", "--role=guest", name), "nothing changed")

	changed := run(t, "mod", "--role=admin", "--password=other1234", name)
	require.Equal(t, []string{"account/role", "account/password"}, activitytest.Names(changed))
	assert.Equal(t, map[string]any{"old": "guest", "new": "admin"}, changed[0].Targets[user.UserUID]["Role"])
	assert.NotContains(t, changed[1].JSON(), "other1234")

	assert.Equal(t, []string{"account/password"}, activitytest.Names(run(t, "passwd", "--rm", name)))
	assert.Equal(t, []string{"account/delete"}, activitytest.Names(run(t, "rm", "--yes", name)))
	assert.Equal(t, []string{"account/restore", "account/password"}, activitytest.Names(run(t, "add", "--restore", "--password=test1234", name)))
}

func TestRecordUsersReset(t *testing.T) {
	reopenConnection()
	db := entity.UnscopedDb()
	assert.Zero(t, CountUsers(db), "not counted while recording is off")
	log := activitytest.Start(t)

	var all, current int64
	require.NoError(t, db.Unscoped().Model(&entity.User{}).Where("id > 0").Count(&all).Error)
	require.NoError(t, entity.Db().Model(&entity.User{}).Where("id > 0").Count(&current).Error)
	require.Greater(t, all, current, "some accounts are deleted")

	count := CountUsers(db)
	assert.Equal(t, all, count)
	RecordUsersReset(count)

	e := log.One(activity.ChannelAccount, activity.ActionDelete)
	assert.Equal(t, map[string]any{"op": "reset", "count": float64(count)}, e.Values)
	assert.Empty(t, e.Targets)
}

func TestRecordIndexReset(t *testing.T) {
	reopenConnection()
	log := activitytest.Start(t)
	RecordIndexReset(3, 20)

	events := log.Events()
	require.Equal(t, []string{"account/delete", "delete/delete"}, activitytest.Names(events))
	assert.Equal(t, map[string]any{"op": "reset", "count": 20.0}, events[1].Values)
}
