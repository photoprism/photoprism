package commands

import (
	"errors"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/txt"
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

// TestItemCommands_Activity checks which changes to cameras and lenses the commands record.
func TestItemCommands_Activity(t *testing.T) {
	reopenConnection()
	log := activitytest.Start(t)
	model := "Model " + rnd.Base36(5)

	for _, tc := range []struct {
		channel         string
		add, update, rm *cli.Command
		column          string
		find            func(name string) uint
	}{
		{"camera", CamerasAddCommand, CamerasUpdateCommand, CamerasRemoveCommand, "camera_id", func(name string) uint { return entity.FindCamerasByMakeModel("Activity", name)[0].ID }},
		{"lens", LensesAddCommand, LensesUpdateCommand, LensesRemoveCommand, "lens_id", func(name string) uint { return entity.FindLensesByMakeModel("Activity", name)[0].ID }},
	} {
		t.Run(tc.channel, func(t *testing.T) {
			// run runs a command and returns what it has recorded.
			run := func(cmd *cli.Command, args ...string) []activitytest.Event {
				_, err := RunWithTestContext(cmd, args)
				require.NoError(t, err)
				reopenConnection()

				return log.Events()
			}

			require.Equal(t, []string{tc.channel + "/create"}, activitytest.Names(run(tc.add, "add", "--make=Activity", "--model="+model)))
			assert.Empty(t, run(tc.add, "add", "--make=Activity", "--model="+model), "it exists")
			id := tc.find(model)
			target := tc.channel + "/" + strconv.Itoa(int(id))
			events := run(tc.update, "update", "--id="+strconv.Itoa(int(id)), "--make=Activity", "--model="+model+" II")
			require.Equal(t, []string{tc.channel + "/update"}, activitytest.Names(events))
			assert.Equal(t, map[string]any{"old": model, "new": model + " II"}, events[0].Targets[target]["Model"])

			// The pictures that are assigned to the unknown item are named.
			photo := entity.NewPhoto(false)
			require.NoError(t, photo.Create())
			t.Cleanup(func() { _, _ = photo.DeletePermanently() })
			require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", photo.PhotoUID).UpdateColumn(tc.column, id).Error)
			events = run(tc.rm, "rm", "--yes", "--reassign", "--id="+strconv.Itoa(int(id)))
			require.Equal(t, []string{"update/batch", tc.channel + "/delete"}, activitytest.Names(events))
			change := events[0].Targets[photo.PhotoUID][txt.UpperFirst(tc.channel)].(map[string]any)
			assert.Equal(t, float64(id), change["old"])
			assert.Contains(t, change["names"].(map[string]any)[strconv.Itoa(int(id))], model+" II", "the item is gone")
			assert.Equal(t, "cli", events[1].Source)
			assert.Contains(t, events[1].Values["name"], model)
		})
	}
}

// TestPeopleReset checks what is recorded about removed people and faces.
func TestPeopleReset(t *testing.T) {
	reopenConnection()
	assert.Nil(t, trackPeople())
	(*peopleReset)(nil).record()

	log := activitytest.Start(t)
	subject := entity.FirstOrCreateSubject(entity.NewSubject("Reset "+rnd.Base36(5), entity.SubjPerson, entity.SrcManual))
	require.NotNil(t, subject)
	t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(subject) })

	before := trackPeople()
	before.record()
	assert.Empty(t, log.Events(), "nothing was removed")
	require.NoError(t, entity.UnscopedDb().Unscoped().Delete(subject).Error)
	before.record()
	e := log.One(activity.ChannelSubject, activity.ActionUpdate)
	before.err = errors.New("failed")
	before.record()
	assert.Equal(t, "failed", log.One(activity.ChannelSubject, activity.ActionUpdate).Outcome, "the number of people is unknown")
	assert.Equal(t, []any{"reset", 1.0, []any{subject.SubjName}, 0.0}, []any{e.Values["op"], e.Values["people"], e.Values["names"], e.Values["faces"]})
}

// TestGeneratedData checks that a reset of generated data is recorded with numbers only.
func TestGeneratedData(t *testing.T) {
	reopenConnection()
	assert.Nil(t, trackGenerated("image"))
	(*generatedData)(nil).record(nil)

	log := activitytest.Start(t)
	photo := entity.NewPhoto(false)
	photo.PhotoCaption, photo.CaptionSrc = "Generated text", "activity"
	require.NoError(t, photo.Create())
	t.Cleanup(func() { _, _ = photo.DeletePermanently() })

	before := trackGenerated("activity")
	require.EqualValues(t, 1, before.captions)
	before.record([]string{"caption"})
	assert.Empty(t, log.Events())
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", photo.PhotoUID).UpdateColumn("caption_src", "").Error)
	before.record([]string{"caption"})
	e := log.One(activity.ChannelUpdate, activity.ActionBatch)
	assert.Equal(t, []any{"reset", 1.0, 0.0, "activity"}, []any{e.Values["op"], e.Values["captions"], e.Values["labels"], e.Values["source"]})
	assert.NotContains(t, e.JSON(), "Generated text")
	assert.Equal(t, vision.DefaultSrc, trackGenerated("").source)
	before.err = errors.New("failed")
	before.record([]string{"caption"})
	e = log.One(activity.ChannelUpdate, activity.ActionBatch)
	assert.Equal(t, "failed", e.Outcome)
	assert.NotContains(t, e.Values, "captions")
}

// TestRecordConfig_OtherRecorder checks that commands do not connect to the database if the actions are not stored.
func TestRecordConfig_OtherRecorder(t *testing.T) {
	conf := reopenConnection()
	received := 0

	activity.SetRecorder(func(activity.Event) { received++ })
	entity.SetDbProvider(nil)
	t.Cleanup(func() {
		activity.SetRecorder(nil)
		reopenConnection()
	})

	require.NotNil(t, conf.DbIfConnected())
	RecordConfig(conf, activity.ActionKeys, status.Succeeded, nil)
	assert.Equal(t, 1, received)
	connectActivity(conf)
	assert.False(t, entity.HasDbProvider())
}

// TestRecordConfig checks that changes to the configuration by commands name keys only.
func TestRecordConfig(t *testing.T) {
	conf := config.NewMinimalTestConfig(t.TempDir())
	calls := 0
	save := func() error {
		calls++
		_, err := conf.SaveOptionsPatch(config.Values{"SiteTitle": "Secret " + strconv.Itoa(calls)})

		return err
	}

	require.NoError(t, recordOptions(conf, save), "recording is off")
	reopenConnection()
	log := activitytest.Start(t)
	RecordConfig(get.Config(), activity.ActionKeys, status.Succeeded, map[string]any{"key": "jwt"})
	e := log.One(activity.ChannelConfig, activity.ActionKeys)
	assert.Equal(t, []any{"cli", "jwt"}, []any{e.Source, e.Values["key"]})

	require.NoError(t, recordOptions(conf, save))
	e = log.One(activity.ChannelConfig, activity.ActionOptions)
	assert.Equal(t, []any{"SiteTitle"}, e.Values["keys"])
	assert.NotContains(t, e.JSON(), "Secret")
	assert.Nil(t, conf.DbIfConnected(), "recording does not connect after the change")

	recordAlbumsRestored(0)
	assert.Empty(t, log.Events())
	recordAlbumsRestored(3)
	assert.Equal(t, 3.0, log.One(activity.ChannelAlbum, activity.ActionUpdate).Values["count"])
	assert.Nil(t, trackVideo("ps6sg6be2lvl0yh7", true), "a sidecar file replaces no original")
	assert.NotNil(t, trackVideo("ps6sg6be2lvl0yh7", false))
	trackPhotosWith("no_column", 1).Record(activity.ActionBatch, 0)
	assert.Equal(t, "failed", log.One(activity.ChannelUpdate, activity.ActionBatch).Outcome, "the pictures could not be found")
}

// TestVisionReset_Activity checks that the command records what it has removed.
func TestVisionReset_Activity(t *testing.T) {
	reopenConnection()
	log := activitytest.Start(t)
	photo := entity.NewPhoto(false)
	photo.PhotoCaption, photo.CaptionSrc = "Generated text", entity.SrcImage
	require.NoError(t, photo.Create())
	t.Cleanup(func() { _, _ = photo.DeletePermanently() })
	file := entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileName: "vision-reset.jpg", FileRoot: entity.RootOriginals, FileHash: rnd.GenerateUID(entity.FileUID), FileType: "jpg", FilePrimary: true}
	require.NoError(t, file.Create())

	_, err := RunWithTestContext(VisionResetCommand, []string{"reset", "--yes", "--models=caption", "--source=auto", "uid:" + photo.PhotoUID})
	require.NoError(t, err)
	reopenConnection()
	e := log.One(activity.ChannelUpdate, activity.ActionBatch)
	assert.Equal(t, []any{"succeeded", "image", 1.0, []any{"caption"}}, []any{e.Outcome, e.Values["source"], e.Values["captions"], e.Values["models"]})
}

// TestResetActivity checks that the log starts again with an entry about the reset.
func TestResetActivity(t *testing.T) {
	log := activitytest.Start(t)
	db := entity.UnscopedDb()

	for range 3 {
		activity.Record(activity.Entry{Channel: activity.ChannelDelete, Action: activity.ActionDelete, Targets: []activity.Target{{UID: "ps6sg6be2lvl0yh7"}}})
	}

	require.Len(t, log.Events(), 3)
	require.NoError(t, ResetActivity(db))

	e := log.One(activity.ChannelAudit, activity.ActionReset)
	assert.EqualValues(t, 4, e.ID)
	assert.EqualValues(t, 1, e.Values["first"])
	assert.EqualValues(t, 3, e.Values["last"])

	var events, targets int64
	require.NoError(t, db.Model(&entity.AuditEvent{}).Count(&events).Error)
	require.NoError(t, db.Model(&entity.AuditEventTarget{}).Count(&targets).Error)
	assert.EqualValues(t, 1, events)
	assert.Zero(t, targets)

	// The chain goes on.
	activity.Record(activity.Entry{Channel: activity.ChannelDelete, Action: activity.ActionDelete})
	result, err := audit.Verify(t.Context())
	require.NoError(t, err)
	assert.Equal(t, audit.Result{Checked: 2, Restores: []audit.Break{{First: 1, Last: 3, Reason: "reset"}}}, result)

	// The reset is also recorded if another table cannot be removed afterwards.
	log.Events()
	require.Error(t, ResetActivity(db, struct{}{}))

	e = log.One(activity.ChannelAudit, activity.ActionReset)
	assert.EqualValues(t, 5, e.Values["last"])

	result, err = audit.Verify(t.Context())
	require.NoError(t, err)
	assert.EqualValues(t, 1, result.Checked)
	assert.Empty(t, result.New)

	// Without recording, the tables are emptied as well.
	audit.Disable()
	require.NoError(t, ResetActivity(db))
	require.NoError(t, db.Model(&entity.AuditEvent{}).Count(&events).Error)
	assert.Zero(t, events)
}
