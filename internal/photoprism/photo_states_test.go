package photoprism

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestPhotoStateFields fails if a value of a picture or file is missing in its map, or a map has an unknown one.
func TestPhotoStateFields(t *testing.T) {
	_, err := changes.Compare(photoState{}, photoState{}, photoStateFields)
	assert.NoError(t, err)
	assert.Empty(t, photoStateFields.Unknown(photoState{}))
	_, err = changes.Compare(fileState{}, fileState{}, fileStateFields)
	assert.NoError(t, err)
	assert.Empty(t, fileStateFields.Unknown(fileState{}))
}

func TestPhotoTracker(t *testing.T) {
	p := newPurgeTestPhoto(t)
	uid := p.photo.PhotoUID

	assert.Nil(t, TrackPhotos(itemTestActor, PhotoAll, uid), "recording is off")
	(*PhotoTracker)(nil).Record(activity.ActionPhoto, 200)

	log := activitytest.Start(t)
	assert.Nil(t, TrackPhotos(itemTestActor, PhotoAll))

	t.Run("Details", func(t *testing.T) {
		tracker := TrackPhotos(itemTestActor, PhotoAll|PhotoFiles, uid)
		tracker.Record(activity.ActionPhoto, 200)
		assert.Empty(t, log.Events())
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", uid).
			UpdateColumns(entity.Values{"photo_title": "Changed", "title_src": "manual", "cell_id": "s2:4777ee456dd4", "photo_quality": 1}).Error)
		tracker.Record(activity.ActionPhoto, 200)
		e := log.One(activity.ChannelUpdate, activity.ActionPhoto)
		assert.Equal(t, map[string]any{
			"Title":    map[string]any{"old": "Purge Photo Test", "new": "Changed", "src": "manual"},
			"Approved": map[string]any{"old": true, "new": false},
			"Cell":     map[string]any{"old": "zz", "new": "s2:4777ee456dd4"},
		}, e.Targets[uid])
		assert.Equal(t, 200, e.Status)
		tracker.Record(activity.ActionPhoto, 200)
		assert.Empty(t, log.Events())
	})
	t.Run("OtherParts", func(t *testing.T) {
		// Only the selected parts are compared.
		tracker := TrackPhotos(itemTestActor, PhotoLabels|PhotoAlbums|PhotoPeople, uid)
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", uid).UpdateColumn("photo_title", "Again").Error)
		tracker.Record(activity.ActionPhoto, 200)
		assert.Empty(t, log.Events())
	})
	t.Run("Files", func(t *testing.T) {
		tracker := TrackPhotos(itemTestActor, PhotoFiles, uid)
		file := p.photo.AllFiles()[0]
		require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("file_uid = ?", file.FileUID).UpdateColumn("file_orientation", 6).Error)
		tracker.Record(activity.ActionFile, 200)
		e := log.One(activity.ChannelUpdate, activity.ActionFile)
		assert.Equal(t, map[string]any{"Orientation": map[string]any{"old": 0.0, "new": 6.0}}, e.Targets[file.FileUID])
		assert.Contains(t, e.Targets, uid)
	})
	t.Run("Unknown", func(t *testing.T) {
		tracker := TrackPhotos(itemTestActor, PhotoDetails, uid)
		tracker.err = errors.New("failed")
		tracker.Record(activity.ActionBatch, 200)
		e := log.One(activity.ChannelUpdate, activity.ActionBatch)
		assert.Equal(t, "failed", e.Outcome)
		assert.Contains(t, e.Targets, uid)
		assert.NotEmpty(t, e.Path)
	})
}

// TestPhotoTracker_Add checks that further pictures can be compared with other parts, and an action can be discarded.
func TestPhotoTracker_Add(t *testing.T) {
	first, second := newPurgeTestPhoto(t), newPurgeTestPhoto(t)
	uid, other := first.photo.PhotoUID, second.photo.PhotoUID

	(*PhotoTracker)(nil).Add(PhotoDetails, nil)
	(*PhotoTracker)(nil).Discard()
	log := activitytest.Start(t)

	// rename changes the titles of both pictures.
	rename := func() {
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid IN (?)", []string{uid, other}).
			UpdateColumn("photo_title", rnd.Base36(8)).Error)
	}

	t.Run("OtherParts", func(t *testing.T) {
		tracker := TrackPhotos(itemTestActor, PhotoDetails, uid)
		tracker.Add(PhotoPeople, func() ([]string, error) { return []string{uid, other}, nil })
		rename()
		tracker.Record(activity.ActionPhoto, 200)
		assert.NotContains(t, log.One(activity.ChannelUpdate, activity.ActionPhoto).Targets, other)
	})
	t.Run("SeveralPictures", func(t *testing.T) {
		tracker := TrackPhotos(itemTestActor, PhotoDetails, uid)
		tracker.Add(PhotoDetails, func() ([]string, error) { return []string{uid, other}, nil })
		rename()
		tracker.Record(activity.ActionPhoto, 200)
		e := log.One(activity.ChannelUpdate, activity.ActionBatch)
		assert.Contains(t, e.Targets, other)
		assert.Equal(t, 2.0, e.Values["count"])
	})
	t.Run("Discard", func(t *testing.T) {
		tracker := TrackPhotos(itemTestActor, PhotoDetails, uid)
		rename()
		tracker.Discard()
		tracker.Record(activity.ActionBatch, 429)
		assert.Empty(t, log.Events())
	})
	t.Run("NotFound", func(t *testing.T) {
		tracker := TrackFoundPhotos(itemTestActor, PhotoDetails, func() ([]string, error) { return nil, errors.New("failed") })
		tracker.Record(activity.ActionBatch, 200)
		assert.Equal(t, "failed", log.One(activity.ChannelUpdate, activity.ActionBatch).Outcome)
	})
}

func TestChangedEntries(t *testing.T) {
	c := changedEntries[string](changes.Change{
		Old: map[string]string{"a": "valid", "b": "valid", "gone": ""},
		New: map[string]string{"a": "valid", "b": "rejected", "new": "valid"},
	})
	assert.Equal(t, map[string]string{"b": "valid", "gone": ""}, c.Old)
	assert.Equal(t, map[string]string{"b": "rejected", "new": "valid"}, c.New)
}
