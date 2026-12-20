package batch

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestPreparePhotoSaveRequestsResolvesItemTitles(t *testing.T) {
	albumTitle := fmt.Sprintf("Batch Album %d", time.Now().UnixNano())
	labelTitle := fmt.Sprintf("Batch Label %d", time.Now().UnixNano())

	values := &PhotosForm{
		Albums: Items{
			Action: ActionUpdate,
			Items: []Item{
				{Title: albumTitle, Action: ActionAdd},
				{Title: albumTitle, Action: ActionAdd},
				{Title: albumTitle, Action: ActionRemove},
			},
		},
		Labels: Items{
			Action: ActionUpdate,
			Items: []Item{
				{Title: labelTitle, Action: ActionAdd},
				{Title: labelTitle, Action: ActionRemove},
			},
		},
	}

	requests, _, _ := PreparePhotoSaveRequests(search.PhotoResults{}, nil, values, "")
	require.Len(t, requests, 0)

	albumUID := values.Albums.Items[0].Value
	labelUID := values.Labels.Items[0].Value
	require.True(t, rnd.IsUID(albumUID, entity.AlbumUID))
	require.True(t, rnd.IsUID(labelUID, entity.LabelUID))
	require.Equal(t, albumUID, values.Albums.Items[1].Value)
	require.Equal(t, "", values.Albums.Items[2].Value)
	require.Equal(t, "", values.Labels.Items[1].Value)

	t.Cleanup(func() {
		if albumUID != "" {
			if album := entity.FindAlbum(entity.Album{AlbumUID: albumUID}); album != nil {
				_ = album.Delete()
			}
		}
		if labelUID != "" {
			var label entity.Label
			if err := entity.Db().Where("label_uid = ?", labelUID).First(&label).Error; err == nil {
				_ = label.Delete()
			}
		}
	})
}

// TestEnsureAlbumUID verifies that albums created by batch edit record the requesting user,
// while albums found by title are reused as they are, whoever created them.
func TestEnsureAlbumUID(t *testing.T) {
	t.Run("NewAlbumRecordsUser", func(t *testing.T) {
		title := albumTitle("New")
		userUid := rnd.GenerateUID(entity.UserUID)
		t.Cleanup(func() { removeAlbums(title) })

		uid := ensureAlbumUID(title, userUid)
		require.True(t, rnd.IsUID(uid, entity.AlbumUID))

		albums := findAlbums(t, title)
		require.Len(t, albums, 1)
		assert.Equal(t, uid, albums[0].AlbumUID)
		assert.Equal(t, userUid, albums[0].CreatedBy)
	})
	t.Run("ReusesOwnAlbum", func(t *testing.T) {
		title := albumTitle("Own")
		userUid := rnd.GenerateUID(entity.UserUID)
		t.Cleanup(func() { removeAlbums(title) })

		uid := ensureAlbumUID(title, userUid)
		require.True(t, rnd.IsUID(uid, entity.AlbumUID))
		assert.Equal(t, uid, ensureAlbumUID(title, userUid))
		assert.Equal(t, uid, ensureAlbumUID(title, entity.OwnerUnknown))
		assert.Len(t, findAlbums(t, title), 1)
	})
	t.Run("NoUserKeepsOwnerUnknown", func(t *testing.T) {
		title := albumTitle("Unknown")
		t.Cleanup(func() { removeAlbums(title) })

		uid := ensureAlbumUID(title, entity.OwnerUnknown)
		require.True(t, rnd.IsUID(uid, entity.AlbumUID))

		albums := findAlbums(t, title)
		require.Len(t, albums, 1)
		assert.Equal(t, entity.OwnerUnknown, albums[0].CreatedBy)
	})
	t.Run("ReusesAlbumOfAnotherUser", func(t *testing.T) {
		title := albumTitle("Shared")
		ownerUid := rnd.GenerateUID(entity.UserUID)
		userUid := rnd.GenerateUID(entity.UserUID)
		t.Cleanup(func() { removeAlbums(title) })

		existing := entity.NewUserAlbum(title, entity.AlbumManual, entity.DefaultOrderAlbum, ownerUid)
		require.NoError(t, existing.Create())
		require.Nil(t, existing.PublishedAt)

		assert.Equal(t, existing.AlbumUID, ensureAlbumUID(title, userUid))

		albums := findAlbums(t, title)
		require.Len(t, albums, 1)
		assert.Equal(t, ownerUid, albums[0].CreatedBy)
	})
	t.Run("RestoresDeletedAlbumOfAnotherUser", func(t *testing.T) {
		title := albumTitle("Deleted")
		ownerUid := rnd.GenerateUID(entity.UserUID)
		userUid := rnd.GenerateUID(entity.UserUID)
		t.Cleanup(func() { removeAlbums(title) })

		existing := entity.NewUserAlbum(title, entity.AlbumManual, entity.DefaultOrderAlbum, ownerUid)
		require.NoError(t, existing.Create())
		require.NoError(t, existing.Delete())

		assert.Equal(t, existing.AlbumUID, ensureAlbumUID(title, userUid))

		albums := findAlbums(t, title)
		require.Len(t, albums, 1)
		assert.False(t, albums[0].Deleted())
		assert.Equal(t, ownerUid, albums[0].CreatedBy)
	})
	t.Run("EmptyTitle", func(t *testing.T) {
		assert.Equal(t, "", ensureAlbumUID("", rnd.GenerateUID(entity.UserUID)))
	})
}

// TestPreparePhotoSaveRequestsRecordsAlbumCreator verifies that the requesting user's UID reaches the albums
// created for add actions, through both entry points of the package.
func TestPreparePhotoSaveRequestsRecordsAlbumCreator(t *testing.T) {
	// addValues returns batch values that add pictures to the album with the title.
	addValues := func(title string) *PhotosForm {
		return &PhotosForm{Albums: Items{Action: ActionUpdate, Items: []Item{{Title: title, Action: ActionAdd}}}}
	}

	// assertCreator checks that the album resolved for the first item records the user.
	assertCreator := func(t *testing.T, values *PhotosForm, userUid string) {
		albumUID := values.Albums.Items[0].Value
		require.True(t, rnd.IsUID(albumUID, entity.AlbumUID))
		album := entity.FindAlbum(entity.Album{AlbumUID: albumUID})
		require.NotNil(t, album)
		assert.Equal(t, userUid, album.CreatedBy)
	}

	t.Run("PreparePhotoSaveRequests", func(t *testing.T) {
		title := albumTitle("Prepare")
		userUid := rnd.GenerateUID(entity.UserUID)
		t.Cleanup(func() { removeAlbums(title) })

		values := addValues(title)
		_, _, _ = PreparePhotoSaveRequests(search.PhotoResults{}, nil, values, userUid)
		assertCreator(t, values, userUid)
	})
	t.Run("PrepareAndSavePhotos", func(t *testing.T) {
		title := albumTitle("Save")
		userUid := rnd.GenerateUID(entity.UserUID)
		t.Cleanup(func() { removeAlbums(title) })

		values := addValues(title)
		_, err := PrepareAndSavePhotos(search.PhotoResults{}, nil, values, userUid)
		require.NoError(t, err)
		assertCreator(t, values, userUid)
	})
}

// albumTitle returns an album title no other test uses.
func albumTitle(name string) string {
	return fmt.Sprintf("Batch %s %s", name, rnd.Base36(8))
}

// findAlbums returns every album with the title, including deleted ones.
func findAlbums(t *testing.T, title string) []entity.Album {
	t.Helper()
	var albums []entity.Album
	require.NoError(t, entity.UnscopedDb().Where("album_title = ?", title).Find(&albums).Error)
	return albums
}

// removeAlbums permanently deletes the albums with the title.
func removeAlbums(title string) {
	var albums []entity.Album
	if err := entity.UnscopedDb().Where("album_title = ?", title).Find(&albums).Error; err == nil {
		for i := range albums {
			_ = albums[i].DeletePermanently()
		}
	}
	entity.FlushAlbumCache()
}

func TestEnsureLabelUIDCreatesAndReuses(t *testing.T) {
	title := fmt.Sprintf("Resolver Label %d", time.Now().UnixNano())

	uid := ensureLabelUID(title)
	require.True(t, rnd.IsUID(uid, entity.LabelUID))
	assert.Equal(t, uid, ensureLabelUID(title))

	t.Cleanup(func() {
		var label entity.Label
		if err := entity.Db().Where("label_uid = ?", uid).First(&label).Error; err == nil {
			_ = label.Delete()
		}
	})
}

// Regression pin for the user-reported batch-edit homophone bug:
// when only `问` exists (slug `wen`) and the user adds `吻` (same pinyin
// slug `wen`), the batch resolver must create a NEW `吻` label instead
// of collapsing onto the existing `问`. The pre-fix code routed through
// FindLabel, whose slug fallback returned `问` and silently dropped the
// user's typed label.
func TestEnsureLabelUIDDoesNotCollapseHomophones(t *testing.T) {
	first := entity.FirstOrCreateLabel(entity.NewLabel("问", 0))
	require.NotNil(t, first)
	require.True(t, first.HasUID())

	t.Cleanup(func() {
		entity.FlushLabelCache()
		_ = entity.Db().Unscoped().Delete(first).Error
	})

	uid := ensureLabelUID("吻")
	require.True(t, rnd.IsUID(uid, entity.LabelUID))
	assert.NotEqual(t, first.LabelUID, uid)

	var resolved entity.Label
	require.NoError(t, entity.Db().Where("label_uid = ?", uid).First(&resolved).Error)
	assert.Equal(t, "吻", resolved.LabelName)

	t.Cleanup(func() {
		_ = entity.Db().Unscoped().Delete(&resolved).Error
	})
}

// TestEnsureLabelUIDPrefersActiveTwin checks that a deleted label is not restored beside an active label with its name.
func TestEnsureLabelUIDPrefersActiveTwin(t *testing.T) {
	suffix := rnd.GenerateUID(entity.LabelUID)
	deleted := entity.NewLabel("Resolver Twin "+suffix, 0)
	require.NoError(t, deleted.Create())
	active := entity.NewLabel("Resolver Twin Other "+suffix, 0)
	require.NoError(t, active.Create())
	t.Cleanup(func() {
		_ = entity.UnscopedDb().Delete(&entity.Label{}, "id IN (?)", []uint{deleted.ID, active.ID}).Error
	})
	require.NoError(t, deleted.Delete())
	require.NoError(t, active.Rename(deleted.LabelName))

	assert.Equal(t, active.LabelUID, ensureLabelUID(deleted.LabelName))
	assert.Error(t, entity.Db().First(&entity.Label{}, deleted.ID).Error)
}
