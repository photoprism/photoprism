package entity

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestPhoto_Stackable(t *testing.T) {
	t.Run("IsStackable", func(t *testing.T) {
		m := Photo{ID: 1, PhotoUID: "pr32t8j3feogit2t", PhotoName: "foo", PhotoStack: IsStackable, TakenAt: Now(), TakenAtLocal: time.Time{}, TakenSrc: SrcMeta, TimeZone: "Europe/Berlin"}
		assert.True(t, m.Stackable())
	})
	t.Run("IsStacked", func(t *testing.T) {
		m := Photo{ID: 1, PhotoUID: "pr32t8j3feogit2t", PhotoName: "foo", PhotoStack: IsStacked, TakenAt: Now(), TakenAtLocal: time.Time{}, TakenSrc: SrcMeta, TimeZone: "Europe/Berlin"}
		assert.True(t, m.Stackable())
	})
	t.Run("NoName", func(t *testing.T) {
		m := Photo{ID: 1, PhotoUID: "pr32t8j3feogit2t", PhotoName: "", TakenAt: time.Time{}, TakenAtLocal: Now(), TakenSrc: SrcMeta, TimeZone: "Europe/Berlin"}
		assert.False(t, m.Stackable())
	})
	t.Run("IsUnstacked", func(t *testing.T) {
		m := Photo{ID: 1, PhotoUID: "pr32t8j3feogit2t", PhotoName: "foo", PhotoStack: IsUnstacked, TakenAt: Now(), TakenAtLocal: time.Time{}, TakenSrc: SrcMeta, TimeZone: "Europe/Berlin"}
		assert.False(t, m.Stackable())
	})
	t.Run("NoID", func(t *testing.T) {
		m := Photo{ID: 0, PhotoUID: "pr32t8j3feogit2t", PhotoName: "foo", PhotoStack: IsStacked, TakenAt: Now(), TakenAtLocal: time.Time{}, TakenSrc: SrcMeta, TimeZone: "Europe/Berlin"}
		assert.False(t, m.Stackable())
	})
	t.Run("NoPhotoUID", func(t *testing.T) {
		m := Photo{ID: 1, PhotoUID: "", PhotoName: "foo", PhotoStack: IsStacked, TakenAt: Now(), TakenAtLocal: time.Time{}, TakenSrc: SrcMeta, TimeZone: "Europe/Berlin"}
		assert.False(t, m.Stackable())
	})
}

func TestPhoto_IdenticalIdentical(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		photo := PhotoFixtures.Get("Photo19")

		result, err := photo.Identical(true, true)

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("result: %#v", result)
		assert.Equal(t, 1, len(result))
	})
	t.Run("UnstackedPhoto", func(t *testing.T) {
		photo := &Photo{PhotoStack: IsUnstacked, PhotoName: "testName"}

		result, err := photo.Identical(true, true)

		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, 0, len(result))
	})
	t.Run("Success", func(t *testing.T) {
		photo := PhotoFixtures.Get("Photo23")

		result, err := photo.Identical(true, true)

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("result: %#v", result)
		assert.Equal(t, 2, len(result))
	})
	t.Run("Success", func(t *testing.T) {
		photo := PhotoFixtures.Get("Photo23")
		result, err := photo.Identical(true, false)

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("result: %#v", result)
		assert.Equal(t, 2, len(result))
	})
}

func TestPhoto_MergeLogString(t *testing.T) {
	t.Run("Names", func(t *testing.T) {
		m := &Photo{PhotoUID: "ps6sg6be2lvl0y11", PhotoPath: "2020/my trip", PhotoName: "a"}
		original := &Photo{PhotoUID: "ps6sg6be2lvl0y12", PhotoPath: "2020", PhotoName: "b"}
		assert.Equal(t, "'2020/my trip/a' (ps6sg6be2lvl0y11) into 2020/b (ps6sg6be2lvl0y12)", m.MergeLogString(original))
	})
	t.Run("Sanitized", func(t *testing.T) {
		m := &Photo{PhotoUID: "ps6sg6be2lvl0y11", PhotoName: "a\nindex: b"}
		assert.NotContains(t, m.MergeLogString(m), "\n")
	})
}

func TestPhoto_Merge(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		photo := PhotoFixtures.Get("Photo23")
		actual := FindPhoto(Photo{ID: photo.ID})
		assert.Equal(t, 1, len(actual.Labels))

		original, merged, err := photo.Merge(true, false)

		if err != nil {
			t.Fatal(err)
		}
		assert.EqualValues(t, 1000023, original.ID)
		assert.EqualValues(t, 1000024, merged[0].ID)

		actual = FindPhoto(Photo{ID: original.ID})
		assert.Equal(t, 2, len(actual.Labels))
	})
	t.Run("SyncVideoTypeFromMergedFiles", func(t *testing.T) {
		takenAt := time.Date(2026, 1, 21, 12, 34, 56, 0, time.UTC)

		imagePhoto := NewPhoto(true)
		imagePhoto.PhotoUID = rnd.GenerateUID(PhotoUID)
		imagePhoto.PhotoPath = "merge"
		imagePhoto.PhotoName = "PhotoMerge"
		imagePhoto.PhotoType = MediaImage
		imagePhoto.TypeSrc = SrcAuto
		imagePhoto.PhotoQuality = 5
		imagePhoto.TakenAt = takenAt
		imagePhoto.TakenAtLocal = takenAt
		imagePhoto.TakenSrc = SrcMeta
		imagePhoto.PlaceSrc = SrcMeta
		imagePhoto.CellID = UnknownLocation.ID
		imagePhoto.CameraID = UnknownCamera.ID
		imagePhoto.CameraSerial = "merge-camera"

		if err := imagePhoto.Create(); err != nil {
			t.Fatal(err)
		}

		videoPhoto := NewPhoto(true)
		videoPhoto.PhotoUID = rnd.GenerateUID(PhotoUID)
		videoPhoto.PhotoPath = "merge"
		videoPhoto.PhotoName = "PhotoMerge"
		videoPhoto.PhotoType = MediaVideo
		videoPhoto.TypeSrc = SrcAuto
		videoPhoto.PhotoQuality = 4
		videoPhoto.TakenAt = takenAt
		videoPhoto.TakenAtLocal = takenAt
		videoPhoto.TakenSrc = SrcMeta
		videoPhoto.PlaceSrc = SrcMeta
		videoPhoto.CellID = UnknownLocation.ID
		videoPhoto.CameraID = UnknownCamera.ID
		videoPhoto.CameraSerial = "merge-camera"

		if err := videoPhoto.Create(); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			photoIDs := []uint{imagePhoto.ID, videoPhoto.ID}

			_ = UnscopedDb().Where("photo_id IN (?)", photoIDs).Delete(&File{}).Error
			_ = UnscopedDb().Where("photo_id IN (?)", photoIDs).Delete(&Details{}).Error
			_ = UnscopedDb().Where("id IN (?)", photoIDs).Delete(&Photo{}).Error
		})

		imageFile := File{
			PhotoID:      imagePhoto.ID,
			PhotoUID:     imagePhoto.PhotoUID,
			FileUID:      rnd.GenerateUID(FileUID),
			FileName:     "merge/" + imagePhoto.PhotoUID + ".jpg",
			FileRoot:     RootOriginals,
			FileHash:     "merge-image-" + imagePhoto.PhotoUID,
			FileType:     "jpg",
			MediaType:    media.Image.String(),
			FilePrimary:  true,
			FileMissing:  false,
			FileSidecar:  false,
			FileDuration: 0,
		}

		if err := imageFile.Create(); err != nil {
			t.Fatal(err)
		}

		videoFile := File{
			PhotoID:      videoPhoto.ID,
			PhotoUID:     videoPhoto.PhotoUID,
			FileUID:      rnd.GenerateUID(FileUID),
			FileName:     "merge/" + videoPhoto.PhotoUID + ".mp4",
			FileRoot:     RootOriginals,
			FileHash:     "merge-video-" + videoPhoto.PhotoUID,
			FileType:     "mp4",
			MediaType:    media.Video.String(),
			FilePrimary:  true,
			FileVideo:    true,
			FileMissing:  false,
			FileSidecar:  false,
			FileDuration: time.Second * 8,
		}

		if err := videoFile.Create(); err != nil {
			t.Fatal(err)
		}

		// The label of the photo that is merged is cached for it, and as missing for the original.
		label := NewLabel("Quarbelmerge", 0)
		assert.NoError(t, label.Create())
		assert.NoError(t, NewPhotoLabel(videoPhoto.ID, label.ID, 0, SrcManual).Create())
		_, findErr := FindPhotoLabel(videoPhoto.ID, label.ID, true)
		assert.NoError(t, findErr)
		_, findErr = FindPhotoLabel(imagePhoto.ID, label.ID, true)
		assert.Error(t, findErr)
		t.Cleanup(func() {
			_ = UnscopedDb().Where("label_id = ?", label.ID).Delete(&PhotoLabel{}).Error
			_ = UnscopedDb().Delete(label).Error
		})

		// Entries of other photos stay cached.
		photoLabelCache.SetDefault(photoLabelCacheKey(900000201, label.ID), PhotoLabel{PhotoID: 900000201, LabelID: label.ID})

		original, merged, err := videoPhoto.Merge(true, false)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, imagePhoto.ID, original.ID)
		assert.Equal(t, 1, len(merged))

		_, found := photoLabelCache.Get(photoLabelCacheKey(900000201, label.ID))
		assert.True(t, found)
		_, findErr = FindPhotoLabel(imagePhoto.ID, label.ID, true)
		assert.NoError(t, findErr)
		_, findErr = FindPhotoLabel(videoPhoto.ID, label.ID, true)
		assert.Error(t, findErr)

		var refreshed Photo

		if err := Db().First(&refreshed, "id = ?", original.ID).Error; err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, MediaVideo, refreshed.PhotoType)
		assert.Equal(t, SrcFile, refreshed.TypeSrc)
	})
}

func TestPhoto_SyncMediaTypeFromFiles(t *testing.T) {
	t.Run("NoMainFiles", func(t *testing.T) {
		photo := NewPhoto(true)
		photo.PhotoUID = rnd.GenerateUID(PhotoUID)
		photo.PhotoPath = "merge"
		photo.PhotoName = "NoMainFiles"
		photo.PhotoType = MediaVideo
		photo.TypeSrc = SrcAuto

		if err := photo.Create(); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_ = UnscopedDb().Where("photo_id = ?", photo.ID).Delete(&File{}).Error
			_ = UnscopedDb().Where("photo_id = ?", photo.ID).Delete(&Details{}).Error
			_ = UnscopedDb().Where("id = ?", photo.ID).Delete(&Photo{}).Error
		})

		sidecar := File{
			PhotoID:     photo.ID,
			PhotoUID:    photo.PhotoUID,
			FileUID:     rnd.GenerateUID(FileUID),
			FileName:    "merge/" + photo.PhotoUID + ".xmp",
			FileRoot:    RootOriginals,
			FileHash:    "merge-sidecar-" + photo.PhotoUID,
			FileType:    "xmp",
			MediaType:   media.Sidecar.String(),
			FilePrimary: false,
			FileMissing: false,
			FileSidecar: true,
		}

		if err := sidecar.Create(); err != nil {
			t.Fatal(err)
		}

		if err := photo.SyncMediaTypeFromFiles(SrcFile); err != nil {
			t.Fatal(err)
		}

		var refreshed Photo

		if err := Db().First(&refreshed, "id = ?", photo.ID).Error; err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, MediaVideo, refreshed.PhotoType)
		assert.Equal(t, SrcAuto, refreshed.TypeSrc)
	})
	t.Run("PreservesManualOverride", func(t *testing.T) {
		photo := NewPhoto(true)
		photo.PhotoUID = rnd.GenerateUID(PhotoUID)
		photo.PhotoPath = "merge"
		photo.PhotoName = "ManualOverride"
		photo.PhotoType = MediaImage
		photo.TypeSrc = SrcManual

		if err := photo.Create(); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_ = UnscopedDb().Where("photo_id = ?", photo.ID).Delete(&File{}).Error
			_ = UnscopedDb().Where("photo_id = ?", photo.ID).Delete(&Details{}).Error
			_ = UnscopedDb().Where("id = ?", photo.ID).Delete(&Photo{}).Error
		})

		video := File{
			PhotoID:      photo.ID,
			PhotoUID:     photo.PhotoUID,
			FileUID:      rnd.GenerateUID(FileUID),
			FileName:     "merge/" + photo.PhotoUID + ".mp4",
			FileRoot:     RootOriginals,
			FileHash:     "merge-manual-video-" + photo.PhotoUID,
			FileType:     "mp4",
			MediaType:    media.Video.String(),
			FilePrimary:  true,
			FileMissing:  false,
			FileSidecar:  false,
			FileVideo:    true,
			FileDuration: time.Second * 3,
		}

		if err := video.Create(); err != nil {
			t.Fatal(err)
		}

		if err := photo.SyncMediaTypeFromFiles(SrcFile); err != nil {
			t.Fatal(err)
		}

		var refreshed Photo

		if err := Db().First(&refreshed, "id = ?", photo.ID).Error; err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, MediaImage, refreshed.PhotoType)
		assert.Equal(t, SrcManual, refreshed.TypeSrc)
	})
}

func TestPhoto_Merge_Hook(t *testing.T) {
	// newPhotos creates two pictures with the same unique ID.
	newPhotos := func(t *testing.T) (first, second *Photo) {
		uuid := rnd.UUID()
		photos := make(Photos, 2)

		for i := range photos {
			photos[i] = &Photo{PhotoUID: rnd.GenerateUID(PhotoUID), UUID: uuid, PhotoPath: "merge-hook", PhotoName: rnd.Base36(10), PhotoQuality: 5 - i}
			require.NoError(t, photos[i].Create())
			t.Cleanup(func() { _, _ = photos[i].DeletePermanently() })
		}

		return photos[0], photos[1]
	}

	var calls []string

	// hook records its calls, and whether the second picture was already removed.
	hook := func(photos Photos) func() {
		calls = append(calls, photos[0].PhotoUID, photos[1].PhotoUID)

		return func() {
			if FindPhoto(Photo{PhotoUID: photos[1].PhotoUID}).DeletedAt.Valid {
				calls = append(calls, "removed")
			} else {
				calls = append(calls, "unchanged")
			}
		}
	}

	t.Run("Success", func(t *testing.T) {
		calls = nil
		first, second := newPhotos(t)
		_, merged, err := second.Merge(false, true, hook)
		require.NoError(t, err)
		require.Len(t, merged, 1)
		assert.Equal(t, []string{first.PhotoUID, second.PhotoUID, "removed"}, calls)

		calls = nil
		_, _, err = first.Merge(false, true, hook)
		require.NoError(t, err)
		assert.Empty(t, calls, "nothing to merge")
	})
	t.Run("Error", func(t *testing.T) {
		calls = nil
		first, second := newPhotos(t)
		require.NoError(t, Db().Callback().Raw().Before("gorm:raw").Register("test:merge", func(db *gorm.DB) { _ = db.AddError(gorm.ErrInvalidDB) }))
		_, _, err := first.Merge(false, true, hook)
		require.NoError(t, Db().Callback().Raw().Remove("test:merge"))
		require.ErrorIs(t, err, gorm.ErrInvalidDB)
		assert.Equal(t, []string{first.PhotoUID, second.PhotoUID, "unchanged"}, calls)
	})
}

func TestPhoto_MergeLog(t *testing.T) {
	logger, ok := log.(*logrus.Logger)
	require.True(t, ok)
	hooks := logger.Hooks
	logger.ReplaceHooks(make(logrus.LevelHooks))
	t.Cleanup(func() { logger.ReplaceHooks(hooks) })
	hook := logtest.NewLocal(logger)

	// merge creates two photos with the same name, merges them, and returns the messages logged.
	merge := func(t *testing.T) (original, merged *Photo, messages []string, err error) {
		t.Helper()
		original, merged = createKeywordPhoto(t, ""), createKeywordPhoto(t, "")

		for _, m := range []*Photo{original, merged} {
			m.PhotoPath, m.PhotoName = "log", original.PhotoUID
			require.NoError(t, m.Updates(Values{"PhotoPath": m.PhotoPath, "PhotoName": m.PhotoName}))
		}

		hook.Reset()
		_, _, err = merged.Merge(false, false)

		for _, entry := range hook.AllEntries() {
			if strings.Contains(entry.Message, "merged") {
				assert.Equal(t, logrus.InfoLevel, entry.Level)
				messages = append(messages, entry.Message)
			}
		}

		return original, merged, messages, err
	}

	t.Run("Success", func(t *testing.T) {
		original, merged, messages, err := merge(t)
		require.NoError(t, err)
		assert.Equal(t, []string{"index: merged " + merged.MergeLogString(original)}, messages)

		// There is no other photo with this name anymore.
		hook.Reset()
		_, photos, err := original.Merge(false, false)
		require.NoError(t, err)
		assert.Empty(t, photos)

		for _, entry := range hook.AllEntries() {
			assert.NotContains(t, entry.Message, "merged")
		}
	})
	t.Run("Failed", func(t *testing.T) {
		const name = "test:merge_failed"
		require.NoError(t, Db().Callback().Raw().Before("gorm:raw").Register(name, func(tx *gorm.DB) {
			if strings.HasPrefix(tx.Statement.SQL.String(), "UPDATE photos SET photo_quality") {
				_ = tx.AddError(errors.New("update failed"))
			}
		}))
		t.Cleanup(func() { _ = Db().Callback().Raw().Remove(name) })

		_, _, messages, err := merge(t)
		require.Error(t, err)
		assert.Empty(t, messages)
	})
}
