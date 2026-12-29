package photoprism

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// itemTestActor is the actor of the entries in the tests below.
var itemTestActor = activity.Actor{UserUID: "uqxetse3cy5eo9z2", UserName: "alice", Source: activity.SourceWeb}

func TestItemTracker(t *testing.T) {
	assert.Nil(t, TrackItems(itemTestActor, activity.ChannelAlbum, "as1"), "recording is off")
	(*ItemTracker)(nil).Record(200)
	(*ItemTracker)(nil).RecordUpdates(200)
	(*ItemTracker)(nil).MergedInto("as1")
	(*ItemTracker)(nil).CoverSet()
	RecordNewItem(itemTestActor, activity.ChannelAlbum, "as1", 201)

	log := activitytest.Start(t)
	album := entity.NewUserAlbum("Item Tracker "+rnd.Base36(5), entity.AlbumManual, "", itemTestActor.UserUID)
	require.NoError(t, album.Create())
	t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(album) })

	t.Run("Changes", func(t *testing.T) {
		tracker := TrackItems(itemTestActor, activity.ChannelAlbum, album.AlbumUID, album.AlbumUID, "")
		tracker.Record(200)
		assert.Empty(t, log.Events())

		// Each call records what has changed since the last one, and automatic covers do not count.
		require.NoError(t, album.Update("AlbumNotes", "A"))
		require.NoError(t, album.Update("Thumb", "1e2f"))
		tracker.Record(200)
		e := log.One(activity.ChannelAlbum, activity.ActionUpdate)
		assert.Equal(t, map[string]any{"Notes": map[string]any{"old": "", "new": "A"}}, e.Targets[album.AlbumUID])
		assert.Equal(t, []any{"alice", itemTestActor.UserUID, album.AlbumTitle, 200}, []any{e.UserName, e.OwnerUID, e.Values["name"], e.Status})
		tracker.Record(200)
		assert.Empty(t, log.Events())

		require.NoError(t, album.Update("ThumbSrc", "manual"))
		require.NoError(t, album.Update("Thumb", "3a4b"))
		tracker.Record(200)
		assert.Contains(t, log.One(activity.ChannelAlbum, activity.ActionUpdate).Targets[album.AlbumUID], "Thumb")
	})
	t.Run("CoverSet", func(t *testing.T) {
		require.NoError(t, album.Update("ThumbSrc", ""))
		tracker := TrackItems(itemTestActor, activity.ChannelAlbum, album.AlbumUID)
		tracker.CoverSet()
		require.NoError(t, album.Update("Thumb", "5c6d"))
		tracker.Record(200)
		assert.Contains(t, log.One(activity.ChannelAlbum, activity.ActionUpdate).Targets[album.AlbumUID], "Thumb")
	})
	t.Run("Face", func(t *testing.T) {
		face := entity.Face{ID: "ITEMTRACKERTEST"}
		require.NoError(t, entity.UnscopedDb().Create(&face).Error)
		t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Face{}, "id = ?", face.ID) })
		tracker := TrackItems(itemTestActor, activity.ChannelSubject, FaceTarget(face.ID))
		require.NoError(t, face.Update("FaceHidden", true))
		tracker.Record(200)
		e := log.One(activity.ChannelSubject, activity.ActionUpdate)
		assert.Equal(t, map[string]any{"Hidden": map[string]any{"old": false, "new": true}}, e.Targets["face/ITEMTRACKERTEST"])
		assert.NotContains(t, e.Values, "name")
	})
	t.Run("DeleteAndRestore", func(t *testing.T) {
		tracker := TrackItems(itemTestActor, activity.ChannelAlbum, album.AlbumUID)
		require.NoError(t, album.Delete())
		tracker.RecordUpdates(200)
		assert.Empty(t, log.Events())

		tracker = TrackItems(itemTestActor, activity.ChannelAlbum, album.AlbumUID)
		require.NoError(t, album.Restore())
		tracker.Record(200)
		assert.Equal(t, true, log.One(activity.ChannelAlbum, activity.ActionCreate).Values["restored"])
		require.NoError(t, album.DeletePermanently())
		tracker.Record(200)
		e := log.One(activity.ChannelAlbum, activity.ActionDelete)
		assert.Equal(t, []any{album.AlbumTitle, true}, []any{e.Values["name"], e.Values["permanent"]})
	})
	t.Run("Unknown", func(t *testing.T) {
		tracker := TrackItems(itemTestActor, activity.ChannelLabel, "ls6sg6b1wowuy3c5")
		tracker.failed["ls6sg6b1wowuy3c5"] = true
		tracker.Record(200)
		assert.Equal(t, "failed", log.One(activity.ChannelLabel, activity.ActionUpdate).Outcome)
	})
}

func TestItemTargets(t *testing.T) {
	assert.Equal(t, "camera/12", CameraTarget(12))
	assert.Equal(t, "lens/3", LensTarget(3))
	assert.Equal(t, "face/ABC", FaceTarget("ABC"))
	assert.Empty(t, FaceTarget(""))
}

// TestItemSnapshot checks which items are found to be created, restored, or deleted with a change to pictures.
func TestItemSnapshot(t *testing.T) {
	log := activitytest.Start(t)

	// newLabel creates a label.
	newLabel := func() *entity.Label {
		label := entity.FirstOrCreateLabel(entity.NewLabel("Snapshot "+rnd.Base36(6), 1))
		require.NotNil(t, label)
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(label) })

		return label
	}

	existing, deleted := newLabel(), newLabel()
	require.NoError(t, deleted.Delete())
	snapshot, err := newItemSnapshot(PhotoLabels)
	require.NoError(t, err)
	created := newLabel()
	require.NoError(t, deleted.Restore())

	items := []PhotoChange{{PhotoUID: "ps1", Changes: changes.Changes{
		"Labels": {Old: map[string]query.PhotoLabelState{}, New: map[string]query.PhotoLabelState{existing.LabelUID: {}, created.LabelUID: {}, deleted.LabelUID: {}}},
	}}}

	snapshot.record(itemTestActor, 200, items)
	events := log.Events()
	require.Equal(t, []string{"label/create", "label/create"}, activitytest.Names(events))

	for _, e := range events {
		if _, ok := e.Targets[deleted.LabelUID]; ok {
			assert.Equal(t, true, e.Values["restored"])
		} else {
			assert.Contains(t, e.Targets, created.LabelUID)
			assert.NotContains(t, e.Values, "restored")
		}
	}

	// Recorded once.
	snapshot.labelID = 1 << 30
	snapshot.record(itemTestActor, 200, items)
	assert.Empty(t, log.Events())
	require.NoError(t, existing.Delete())
	snapshot.recordTargets(itemTestActor, 200, []activity.Target{{UID: "ps1", Changes: items[0].Changes}})
	assert.Contains(t, log.One(activity.ChannelLabel, activity.ActionDelete).Targets, existing.LabelUID)
	(*itemSnapshot)(nil).record(itemTestActor, 200, items)
}

// TestItemSnapshot_People checks that all people who are deleted meanwhile are found, also if they are in no picture.
func TestItemSnapshot_People(t *testing.T) {
	log := activitytest.Start(t)
	person := entity.FirstOrCreateSubject(entity.NewSubject("Snapshot "+rnd.Base36(6), entity.SubjPerson, entity.SrcManual))
	require.NotNil(t, person)
	t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(person) })
	snapshot, err := newItemSnapshot(PhotoPeople | PhotoOrphans)
	require.NoError(t, err)
	snapshot.record(itemTestActor, 200, nil)
	assert.Empty(t, log.Events())
	require.NoError(t, person.Delete())
	snapshot.record(itemTestActor, 200, nil)
	e := log.One(activity.ChannelSubject, activity.ActionDelete)
	assert.Equal(t, person.SubjName, e.Values["name"])
	assert.Contains(t, e.Targets, person.SubjUID)
	snapshot.record(itemTestActor, 200, nil)
	assert.Empty(t, log.Events(), "recorded once")

	// Without PhotoOrphans, only the people in the changed pictures are compared.
	require.NoError(t, person.Restore())
	other, err := newItemSnapshot(PhotoPeople)
	require.NoError(t, err)
	require.NoError(t, person.Delete())
	other.record(itemTestActor, 200, nil)
	assert.Empty(t, log.Events())

	// A person who is only named by a rejected face is found by the state of the face.
	require.NoError(t, person.Restore())
	snapshot.record(itemTestActor, 200, []PhotoChange{{PhotoUID: "ps1", Changes: changes.Changes{
		"Faces": {New: map[string]query.PhotoFaceState{"m1": {State: query.FaceRejected, SubjUID: person.SubjUID}}},
	}}})
	assert.Equal(t, true, log.One(activity.ChannelSubject, activity.ActionCreate).Values["restored"])
}

func TestChangedItems(t *testing.T) {
	assert.Equal(t, map[string]activity.Channel{"as2": activity.ChannelAlbum, "js1": activity.ChannelSubject}, changedItems([]PhotoChange{
		{Changes: changes.Changes{"Albums": {Old: []string{"as1"}, New: []string{"as1", "as2"}}, "People": {Old: []string{"js1"}, New: []string{}}}},
		{Changes: changes.Changes{"Title": {Old: "a", New: "b"}}},
	}))
	assert.Empty(t, changedItems(nil))
}
