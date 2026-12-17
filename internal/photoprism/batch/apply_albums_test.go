package batch

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
)

// TestApplyAlbums exercises batch action logic.
func TestApplyAlbums(t *testing.T) {
	t.Run("AddPhotoToExistingAlbumByUID", func(t *testing.T) {
		photo := entity.PhotoFixtures.Get("Photo01")
		albumUID := entity.AlbumFixtures.Get("christmas2030").AlbumUID

		albums := Items{
			Items: []Item{
				{Action: ActionAdd, Value: albumUID},
			},
		}

		if err := ApplyAlbums(&photo, albums); err != nil {
			t.Fatal(err)
		}

		// Verify photo was added to album by checking photos_albums table
		var photoAlbum entity.PhotoAlbum
		if err := entity.Db().Where("album_uid = ? AND photo_uid = ? AND hidden = ?", albumUID, photo.PhotoUID, false).First(&photoAlbum).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, entity.UnscopedDb().Delete(&photoAlbum).Error) })
	})
	t.Run("AddPhotoToNewAlbumByTitle", func(t *testing.T) {
		photo := entity.PhotoFixtures.Get("Photo02")
		albumTitle := "Test Album for Actions"

		albums := Items{
			Items: []Item{
				{Action: ActionAdd, Title: albumTitle},
			},
		}

		if err := ApplyAlbums(&photo, albums); err != nil {
			t.Fatal(err)
		}

		// Verify album was created and photo added
		var album entity.Album
		if err := entity.Db().Where("album_title = ?", albumTitle).First(&album).Error; err != nil {
			t.Fatal(err)
		}
		testentity.CleanupTestRemoveAlbums(t, "test-album-for-actions")

		if album.AlbumTitle != albumTitle {
			t.Errorf("expected album title %s, got %s", albumTitle, album.AlbumTitle)
		}

		var photoAlbum entity.PhotoAlbum
		if err := entity.Db().Where("album_uid = ? AND photo_uid = ? AND hidden = ?", album.AlbumUID, photo.PhotoUID, false).First(&photoAlbum).Error; err != nil {
			t.Fatal(err)
		}
	})
	t.Run("RemovePhotoFromAlbum", func(t *testing.T) {
		testentity.CleanupTestSavePhotoAlbums(t, "6")
		// First add photo to album
		photo := entity.PhotoFixtures.Get("Photo03")
		album := entity.AlbumFixtures.Get("holiday-2030")

		// Create photo-album relation manually
		var existing entity.PhotoAlbum
		err := entity.Db().Where("album_uid = ? AND photo_uid = ?", album.AlbumUID, photo.PhotoUID).First(&existing).Error
		if err != nil {
			photoAlbumEntry := entity.PhotoAlbum{
				PhotoUID: photo.PhotoUID,
				AlbumUID: album.AlbumUID,
				Hidden:   false,
			}

			if err = entity.Db().Create(&photoAlbumEntry).Error; err != nil {
				t.Fatal(err)
			}
		} else if existing.Hidden {
			existing.Hidden = false
			if err = entity.Db().Save(&existing).Error; err != nil {
				t.Fatal(err)
			}
		}

		// Verify photo is in album
		var checkEntry entity.PhotoAlbum
		if err = entity.Db().Where("album_uid = ? AND photo_uid = ? AND hidden = ?", album.AlbumUID, photo.PhotoUID, false).First(&checkEntry).Error; err != nil {
			t.Fatal(err)
		}

		// Now remove it
		albums := Items{
			Items: []Item{
				{Action: ActionRemove, Value: album.AlbumUID},
			},
		}

		if errs := ApplyAlbums(&photo, albums); errs != nil {
			t.Fatal(errs)
		}

		// Verify photo was removed (should be marked as hidden)
		var removedEntry entity.PhotoAlbum
		if err = entity.Db().Where("album_uid = ? AND photo_uid = ?", album.AlbumUID, photo.PhotoUID).First(&removedEntry).Error; err != nil {
			t.Fatal(err)
		}

		if !removedEntry.Hidden {
			t.Error("expected photo to be marked as hidden in album")
		}
	})
	t.Run("HideAndRestoreInFilterAlbum", func(t *testing.T) {
		// Removing a picture from an album with a filter hides it there, and adding it again shows it.
		albumUID := entity.AlbumFixtures.Get("cows").AlbumUID
		inAlbum := func(t *testing.T, photoUID string) bool {
			t.Helper()
			results, _, err := search.Photos(form.SearchPhotos{Scope: albumUID, Count: 1000})
			require.NoError(t, err)
			return slices.ContainsFunc(results, func(r search.Photo) bool { return r.PhotoUID == photoUID })
		}

		results, _, err := search.Photos(form.SearchPhotos{Scope: albumUID, Count: 1})
		require.NoError(t, err)
		require.NotEmpty(t, results)
		photo := entity.FindPhoto(entity.Photo{PhotoUID: results[0].PhotoUID})
		require.NotNil(t, photo)

		var saved []entity.PhotoAlbum
		require.NoError(t, entity.UnscopedDb().Where("album_uid = ? AND photo_uid = ?", albumUID, photo.PhotoUID).Find(&saved).Error)
		t.Cleanup(func() {
			assert.NoError(t, entity.UnscopedDb().Where("album_uid = ? AND photo_uid = ?", albumUID, photo.PhotoUID).Delete(&entity.PhotoAlbum{}).Error)
			for i := range saved {
				assert.NoError(t, entity.UnscopedDb().Create(&saved[i]).Error)
			}
		})

		// entries returns the number of album entries and how many of them hide the picture.
		entries := func(t *testing.T) (total, hidden int) {
			t.Helper()
			var rows []entity.PhotoAlbum
			require.NoError(t, entity.UnscopedDb().Where("album_uid = ? AND photo_uid = ?", albumUID, photo.PhotoUID).Find(&rows).Error)
			for _, r := range rows {
				if r.Hidden {
					hidden++
				}
			}
			return len(rows), hidden
		}

		// Adding removes the entry that hides the picture and stores none, since the filter decides membership.
		assert.Empty(t, ApplyAlbums(photo, Items{Items: []Item{{Action: ActionRemove, Value: albumUID}}}))
		total, hidden := entries(t)
		assert.Equal(t, 1, total)
		assert.Equal(t, 1, hidden)
		assert.False(t, inAlbum(t, photo.PhotoUID))
		assert.Empty(t, ApplyAlbums(photo, Items{Items: []Item{{Action: ActionAdd, Value: albumUID}}}))
		total, _ = entries(t)
		assert.Equal(t, 0, total)
		assert.True(t, inAlbum(t, photo.PhotoUID))
	})
	// Error cases
	t.Run("AddPhotoToNonExistingAlbumByUID", func(t *testing.T) {
		photo := entity.PhotoFixtures.Get("Photo04")
		nonExistingAlbumUID := "at9lxuqxpoaaaaaa" // Invalid/non-existing UID

		albums := Items{
			Items: []Item{
				{Action: ActionAdd, Value: nonExistingAlbumUID},
			},
		}

		err := ApplyAlbums(&photo, albums)
		if err == nil {
			t.Error("expected error when adding photo to non-existing album, but got none")
		}
	})
	t.Run("AddPhotoToAlbumWithInvalidUID", func(t *testing.T) {
		photo := entity.PhotoFixtures.Get("Photo04")
		invalidUID := "invalid-uid-format" // Invalid UID format

		albums := Items{
			Items: []Item{
				{Action: ActionAdd, Value: invalidUID},
			},
		}

		err := ApplyAlbums(&photo, albums)
		if err == nil {
			t.Error("expected error when adding photo to album with invalid UID, but got none")
		}
	})
	t.Run("RemovePhotoFromNonExistingAlbum", func(t *testing.T) {
		photo := entity.PhotoFixtures.Get("Photo05")
		nonExistingAlbumUID := "at9lxuqxpobbbbbb" // Non-existing UID

		albums := Items{
			Items: []Item{
				{Action: ActionRemove, Value: nonExistingAlbumUID},
			},
		}

		err := ApplyAlbums(&photo, albums)
		if err == nil {
			t.Error("expected error when removing photo from non-existing album, but got none")
		}
	})
	t.Run("InvalidActionOnAlbum", func(t *testing.T) {
		photo := entity.PhotoFixtures.Get("Photo06")
		albumUID := entity.AlbumFixtures.Get("christmas2030").AlbumUID

		albums := Items{
			Items: []Item{
				{Action: "invalid-action", Value: albumUID}, // Invalid action
			},
		}

		err := ApplyAlbums(&photo, albums)
		if err == nil {
			t.Error("expected error for invalid action, but got none")
		}
	})
	t.Run("EmptyAlbumItems", func(t *testing.T) {
		photo := entity.PhotoFixtures.Get("Photo07")

		albums := Items{
			Items: []Item{}, // Empty items
		}

		// This should not error, but should be a no-op
		err := ApplyAlbums(&photo, albums)
		if err != nil {
			t.Errorf("expected no error for empty album items, but got: %v", err)
		}
	})
	t.Run("AddPhotoToAlbumWithEmptyValueAndTitle", func(t *testing.T) {
		photo := entity.PhotoFixtures.Get("Photo08")

		albums := Items{
			Items: []Item{
				{Action: ActionAdd, Value: "", Title: ""}, // Both empty
			},
		}

		err := ApplyAlbums(&photo, albums)
		if err == nil {
			t.Error("expected error when both Value and Title are empty, but got none")
		}
	})
	t.Run("InvalidPhotoUID", func(t *testing.T) {
		invalidPhotoUID := "invalid-photo-uid"
		albumUID := entity.AlbumFixtures.Get("christmas2030").AlbumUID

		albums := Items{
			Items: []Item{
				{Action: ActionAdd, Value: albumUID},
			},
		}

		if err := ApplyAlbums(&entity.Photo{PhotoUID: invalidPhotoUID}, albums); err == nil {
			t.Error("expected error for invalid photo UID, but got none")
		}
	})
}
