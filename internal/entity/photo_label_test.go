package entity

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/ai/classify"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestNewPhotoLabel(t *testing.T) {
	t.Run("NameChristmasNum2018", func(t *testing.T) {
		photoLabel := NewPhotoLabel(1, 3, 80, "source")
		assert.Equal(t, uint(0x1), photoLabel.PhotoID)
		assert.Equal(t, uint(0x3), photoLabel.LabelID)
		assert.Equal(t, 80, photoLabel.Uncertainty)
		assert.Equal(t, "source", photoLabel.LabelSrc)
	})
}

func TestPhotoLabel_TableName(t *testing.T) {
	photoLabel := &PhotoLabel{}
	tableName := photoLabel.TableName()

	assert.Equal(t, "photos_labels", tableName)
}

func TestFirstOrCreatePhotoLabel(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		model := LabelFixtures.PhotoLabel(1000000, "flower", 38, "image")
		result := FirstOrCreatePhotoLabel(&model)

		if result == nil {
			t.Fatal("result must not be nil")
		}

		if result.PhotoID != model.PhotoID {
			t.Errorf("PhotoID should be the same: %d %d", result.PhotoID, model.PhotoID)
		}

		if result.LabelID != model.LabelID {
			t.Errorf("LabelID should be the same: %d %d", result.LabelID, model.LabelID)
		}
	})
	t.Run("Cached", func(t *testing.T) {
		// A cached assignment is returned as it is, also if the row has been changed since.
		relation := createTestPhotoLabel(t)
		cachePhotoLabel(t, relation.PhotoID, relation.LabelID)
		require.NoError(t, UnscopedDb().Exec("UPDATE photos_labels SET uncertainty = 77 WHERE label_id = ?", relation.LabelID).Error)
		result := FirstOrCreatePhotoLabel(NewPhotoLabel(relation.PhotoID, relation.LabelID, 0, SrcImage))
		require.NotNil(t, result)
		assert.Equal(t, relation.Uncertainty, result.Uncertainty)
	})
	t.Run("Invalid", func(t *testing.T) {
		assert.Nil(t, FirstOrCreatePhotoLabel(NewPhotoLabel(0, 1, 38, "image")))
		assert.Nil(t, FirstOrCreatePhotoLabel(NewPhotoLabel(1, 0, 38, "image")))
	})
	t.Run("ClearsStaleNotFoundCache", func(t *testing.T) {
		FlushPhotoLabelCache()
		relation := createTestPhotoLabel(t)

		photoLabelCache.Set(relation.CacheKey(), PhotoLabel{}, labelCacheErrorExpiration)

		result := FirstOrCreatePhotoLabel(NewPhotoLabel(relation.PhotoID, relation.LabelID, relation.Uncertainty, relation.LabelSrc))
		require.NotNil(t, result)
		assert.Equal(t, relation.PhotoID, result.PhotoID)
		assert.Equal(t, relation.LabelID, result.LabelID)

		cached, err := FindPhotoLabel(relation.PhotoID, relation.LabelID, true)
		require.NoError(t, err)
		assert.Equal(t, relation.PhotoID, cached.PhotoID)
		assert.Equal(t, relation.LabelID, cached.LabelID)
	})
}

func TestPhotoLabel_ClassifyLabel(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		pl := LabelFixtures.PhotoLabel(1000000, "flower", 38, "image")
		r := pl.ClassifyLabel()
		assert.Equal(t, "Flower", r.Name)
		assert.Equal(t, 38, r.Uncertainty)
		assert.Equal(t, "image", r.Source)
	})
	t.Run("Invalid", func(t *testing.T) {
		photoLabel := NewPhotoLabel(1, 3, 80, "source")
		result := photoLabel.ClassifyLabel()
		assert.Equal(t, classify.Label{}, result)
	})
}

func TestPhotoLabel_Save(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		photoLabel := NewPhotoLabel(13, 1000, 99, "image")
		err := photoLabel.Save()
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("PhotoNotNilAndLabelNotNil", func(t *testing.T) {
		label := &Label{LabelName: "LabelSaveUnique", LabelSlug: "unique-slug"}
		photo := &Photo{}

		photoLabel := PhotoLabel{PhotoID: 900000003, LabelID: 900000004, Photo: photo, Label: label}
		err := photoLabel.Save()
		if err != nil {
			t.Fatal(err)
		}
	})
}

func TestPhotoLabel_Update(t *testing.T) {
	t.Run("FlushesCache", func(t *testing.T) {
		FlushPhotoLabelCache()
		relation := createTestPhotoLabel(t)

		photoLabelCache.SetDefault(relation.CacheKey(), *relation)

		require.NoError(t, relation.Update("uncertainty", relation.Uncertainty+1))

		_, found := photoLabelCache.Get(relation.CacheKey())
		assert.False(t, found)
	})
	t.Run("RetryDeadlock", func(t *testing.T) {
		relation := createTestPhotoLabel(t)
		attempts := failFirstWrite(t, "update", relation.TableName())
		require.NoError(t, relation.Update("uncertainty", 37))
		assert.Equal(t, 2, *attempts)
		var stored PhotoLabel
		require.NoError(t, Db().Where("photo_id = ? AND label_id = ?", relation.PhotoID, relation.LabelID).First(&stored).Error)
		assert.Equal(t, 37, stored.Uncertainty)
	})
	t.Run("NilPhotoLabel", func(t *testing.T) {
		var label *PhotoLabel
		err := label.Update("uncertainty", 0)
		assert.EqualError(t, err, "photo label must not be nil - you may have found a bug")
	})
	t.Run("MissingID", func(t *testing.T) {
		label := &PhotoLabel{PhotoID: 0, LabelID: 1}
		err := label.Update("uncertainty", 0)
		assert.EqualError(t, err, "photo label ID must not be empty - you may have found a bug")
	})
}

func TestPhotoLabel_Updates(t *testing.T) {
	t.Run("FlushesCache", func(t *testing.T) {
		FlushPhotoLabelCache()
		relation := createTestPhotoLabel(t)

		photoLabelCache.SetDefault(relation.CacheKey(), *relation)

		require.NoError(t, relation.Updates(&PhotoLabel{Uncertainty: relation.Uncertainty + 1}))

		_, found := photoLabelCache.Get(relation.CacheKey())
		assert.False(t, found)
	})
	t.Run("RetryDeadlock", func(t *testing.T) {
		relation := createTestPhotoLabel(t)
		attempts := failFirstWrite(t, "update", relation.TableName())
		require.NoError(t, relation.Updates(Values{"uncertainty": 38, "label_src": SrcBatch}))
		assert.Equal(t, 2, *attempts)
		var stored PhotoLabel
		require.NoError(t, Db().Where("photo_id = ? AND label_id = ?", relation.PhotoID, relation.LabelID).First(&stored).Error)
		assert.Equal(t, 38, stored.Uncertainty)
		assert.Equal(t, SrcBatch, stored.LabelSrc)
	})
	t.Run("NilPhotoLabel", func(t *testing.T) {
		var label *PhotoLabel
		err := label.Updates(&PhotoLabel{Uncertainty: 0})
		assert.EqualError(t, err, "photo label must not be nil - you may have found a bug")
	})
	t.Run("MissingID", func(t *testing.T) {
		label := &PhotoLabel{PhotoID: 0, LabelID: 1}
		err := label.Updates(&PhotoLabel{Uncertainty: 0})
		assert.EqualError(t, err, "photo label ID must not be empty - you may have found a bug")
	})
}

func TestFirstOrCreateStoredPhotoLabel(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		relation := createTestPhotoLabel(t)
		cachePhotoLabel(t, relation.PhotoID, relation.LabelID)

		// The row is removed without updating the cache, as another process does.
		require.NoError(t, UnscopedDb().Exec("DELETE FROM photos_labels WHERE label_id = ?", relation.LabelID).Error)

		result := FirstOrCreateStoredPhotoLabel(NewPhotoLabel(relation.PhotoID, relation.LabelID, 5, SrcManual))
		require.NotNil(t, result)
		assert.Equal(t, 5, result.Uncertainty)
		_, found := storedPhotoLabel(t, relation.PhotoID, relation.LabelID)
		assert.True(t, found)
	})
	t.Run("Existing", func(t *testing.T) {
		relation := createTestPhotoLabel(t)
		result := FirstOrCreateStoredPhotoLabel(NewPhotoLabel(relation.PhotoID, relation.LabelID, 5, SrcBatch))
		require.NotNil(t, result)
		assert.Equal(t, SrcManual, result.LabelSrc)
	})
	t.Run("Invalid", func(t *testing.T) {
		assert.Nil(t, FirstOrCreateStoredPhotoLabel(nil))
		assert.Nil(t, FirstOrCreateStoredPhotoLabel(NewPhotoLabel(0, 1, 0, SrcManual)))
	})
}

func TestPhotoLabel_Delete(t *testing.T) {
	t.Run("CachedInBetween", func(t *testing.T) {
		relation := createTestPhotoLabel(t)
		cacheAfterDelete(t, relation)
		require.NoError(t, relation.Delete())
		assert.False(t, photoLabelCached(relation.PhotoID, relation.LabelID))
	})
	t.Run("FlushesCache", func(t *testing.T) {
		FlushPhotoLabelCache()
		relation := createTestPhotoLabel(t)
		photoLabelCache.SetDefault(relation.CacheKey(), *relation)

		require.NoError(t, relation.Delete())

		_, found := photoLabelCache.Get(relation.CacheKey())
		assert.False(t, found)
	})
	t.Run("RetryDeadlock", func(t *testing.T) {
		relation := createTestPhotoLabel(t)
		attempts := failFirstWrite(t, "delete", relation.TableName())
		require.NoError(t, relation.Delete())
		assert.Equal(t, 2, *attempts)
		var count int64
		require.NoError(t, Db().Model(&PhotoLabel{}).Where("photo_id = ? AND label_id = ?", relation.PhotoID, relation.LabelID).Count(&count).Error)
		assert.Zero(t, count)
	})
}

func TestPhotoLabel_HasID(t *testing.T) {
	t.Run("Nil", func(t *testing.T) {
		var label *PhotoLabel
		assert.False(t, label.HasID())
	})
	t.Run("Missing", func(t *testing.T) {
		label := &PhotoLabel{PhotoID: 1}
		assert.False(t, label.HasID())
	})
	t.Run("Complete", func(t *testing.T) {
		label := &PhotoLabel{PhotoID: 1, LabelID: 2}
		assert.True(t, label.HasID())
	})
}

func TestPhotoLabel_CacheKey(t *testing.T) {
	label := &PhotoLabel{PhotoID: 1, LabelID: 2}
	assert.Equal(t, "1-2", label.CacheKey())
}

func createTestPhotoLabel(t *testing.T) *PhotoLabel {
	t.Helper()
	photo := &Photo{}
	require.NoError(t, Db().First(photo).Error)
	label := NewLabel(fmt.Sprintf("photo-label-test-%d", time.Now().UnixNano()), 0)
	require.NoError(t, label.Save())

	relation := NewPhotoLabel(photo.ID, label.ID, 0, SrcManual)
	require.NoError(t, relation.Create())

	t.Cleanup(func() {
		_ = Db().Where("photo_id = ? AND label_id = ?", relation.PhotoID, relation.LabelID).Delete(&PhotoLabel{}).Error
		_ = Db().Delete(label).Error
	})

	return relation
}

// newCachedLabelPhoto creates a photo and labels with unique single-word names for tests of the photo label cache.
func newCachedLabelPhoto(t *testing.T, names ...string) (*Photo, []*Label) {
	t.Helper()

	photo := &Photo{PhotoUID: rnd.GenerateUID(PhotoUID)}
	createShapePhoto(t, photo)

	labels := make([]*Label, 0, len(names))
	ids := make([]uint, 0, len(names))

	for _, name := range names {
		label := NewLabel(name, 0)
		require.NoError(t, label.Create())
		labels = append(labels, label)
		ids = append(ids, label.ID)
	}

	t.Cleanup(func() {
		_ = UnscopedDb().Where("photo_id = ? OR label_id IN (?)", photo.ID, ids).Delete(&PhotoLabel{}).Error
		_ = UnscopedDb().Where("id IN (?)", ids).Delete(&Label{}).Error
		FlushLabelCache()
		FlushPhotoLabelCache()
	})

	return photo, labels
}

// storedPhotoLabel returns the source of a label assignment in the database, and whether it exists.
func storedPhotoLabel(t *testing.T, photoId, labelId uint) (src string, found bool) {
	t.Helper()

	var rows PhotoLabels
	require.NoError(t, UnscopedDb().Where("photo_id = ? AND label_id = ?", photoId, labelId).Find(&rows).Error)

	if len(rows) == 0 {
		return "", false
	}

	return rows[0].LabelSrc, true
}

// cachePhotoLabel caches an existing assignment by looking it up.
func cachePhotoLabel(t *testing.T, photoId, labelId uint) {
	t.Helper()

	_, err := FindPhotoLabel(photoId, labelId, true)
	require.NoError(t, err)
	require.True(t, photoLabelCached(photoId, labelId))
}

// photoLabelCached reports whether the cache has an entry for the assignment.
func photoLabelCached(photoId, labelId uint) bool {
	_, found := photoLabelCache.Get(photoLabelCacheKey(photoId, labelId))
	return found
}

// cacheAfterDelete caches the assignment again once the rows have been deleted, like a request in between.
func cacheAfterDelete(t *testing.T, m *PhotoLabel) {
	t.Helper()

	const name = "test:cache_after_delete"

	require.NoError(t, Db().Callback().Delete().After("gorm:commit_or_rollback_transaction").Register(name, func(tx *gorm.DB) {
		if tx.Statement.Table == m.TableName() {
			photoLabelCache.SetDefault(m.CacheKey(), *m)
		}
	}))
	t.Cleanup(func() { _ = Db().Callback().Delete().Remove(name) })
}

// TestPhotoLabel_AddAgain checks that a label is stored when it is added again, however it was removed.
func TestPhotoLabel_AddAgain(t *testing.T) {
	// assertAdded adds a label by hand and checks that it is stored.
	assertAdded := func(t *testing.T, photo *Photo, label *Label) {
		t.Helper()
		_, found := storedPhotoLabel(t, photo.ID, label.ID)
		require.False(t, found, "the label must have been removed")
		require.NotNil(t, FirstOrCreatePhotoLabel(NewPhotoLabel(photo.ID, label.ID, 0, SrcManual)))
		src, found := storedPhotoLabel(t, photo.ID, label.ID)
		assert.True(t, found, "the label must be stored")
		assert.Equal(t, SrcManual, src)
	}

	// assertCached checks that the label is stored with the source and cached.
	assertCached := func(t *testing.T, photo *Photo, label *Label, want string) {
		t.Helper()
		src, _ := storedPhotoLabel(t, photo.ID, label.ID)
		require.Equal(t, want, src)
		require.True(t, photoLabelCached(photo.ID, label.ID))
	}

	sources := map[string]string{"Title": SrcTitle, "Caption": SrcCaption, "Subject": SrcSubject, "Keywords": SrcKeyword}

	// The text of each source assigns labels, and another text replaces them.
	setText := map[string]func(photo *Photo, text string) error{
		"Title": func(photo *Photo, text string) error {
			photo.PhotoTitle, photo.TitleSrc = text, SrcManual
			return photo.UpdateTitleLabels()
		},
		"Caption": func(photo *Photo, text string) error {
			photo.PhotoCaption, photo.CaptionSrc = text, SrcManual
			return photo.UpdateCaptionLabels()
		},
		"Subject": func(photo *Photo, text string) error {
			details := photo.GetDetails()
			details.Subject, details.SubjectSrc = text, SrcManual
			return photo.UpdateSubjectLabels()
		},
		"Keywords": func(photo *Photo, text string) error {
			photo.GetDetails().Keywords = text
			return photo.UpdateKeywordLabels()
		},
	}

	for name, set := range setText {
		t.Run(name+"Changed", func(t *testing.T) {
			photo, labels := newCachedLabelPhoto(t, "Quarbel"+name, "Vintrel"+name)
			for range 3 {
				require.NoError(t, set(photo, labels[0].LabelName))
			}
			assertCached(t, photo, labels[0], sources[name])
			require.NoError(t, set(photo, labels[1].LabelName))
			assertAdded(t, photo, labels[0])
		})
		t.Run(name+"ChangedBack", func(t *testing.T) {
			photo, labels := newCachedLabelPhoto(t, "Quarbel"+name, "Vintrel"+name)
			for range 3 {
				require.NoError(t, set(photo, labels[0].LabelName))
			}
			assertCached(t, photo, labels[0], sources[name])
			require.NoError(t, set(photo, labels[1].LabelName))
			require.NoError(t, set(photo, labels[0].LabelName))
			_, found := storedPhotoLabel(t, photo.ID, labels[0].ID)
			assert.True(t, found)
			_, found = storedPhotoLabel(t, photo.ID, labels[1].ID)
			assert.False(t, found)
		})
	}
	t.Run("LabelDeleted", func(t *testing.T) {
		photo, labels := newCachedLabelPhoto(t, "Quarbeldeleted")
		require.NotNil(t, FirstOrCreatePhotoLabel(NewPhotoLabel(photo.ID, labels[0].ID, 0, SrcManual)))
		require.NoError(t, setText["Title"](photo, labels[0].LabelName))
		src, _ := storedPhotoLabel(t, photo.ID, labels[0].ID)
		require.Equal(t, SrcManual, src)

		require.NoError(t, labels[0].Delete())

		// Indexing neither restores the label nor assigns it again.
		require.NoError(t, setText["Title"](photo, labels[0].LabelName))
		photo.AddLabels(classify.Labels{{Name: labels[0].LabelName, Source: SrcImage, Uncertainty: 10}})
		_, found := storedPhotoLabel(t, photo.ID, labels[0].ID)
		require.False(t, found)
		require.Error(t, Db().First(&Label{}, labels[0].ID).Error)

		deleted := FirstOrCreateLabel(NewLabel(labels[0].LabelName, 0))
		require.NotNil(t, deleted)
		restored, err := deleted.RestoreOrActive()
		require.NoError(t, err)
		assertAdded(t, photo, restored)
	})
	t.Run("LocationChanged", func(t *testing.T) {
		for _, preload := range []bool{false, true} {
			photo, labels := newCachedLabelPhoto(t, fmt.Sprintf("Quarbellocation%t", preload))
			location := classify.Labels{classify.LocationLabel(labels[0].LabelName, 0)}
			photo.AddLabels(location)
			cachePhotoLabel(t, photo.ID, labels[0].ID)

			if !preload {
				photo.Labels = nil
			}

			photo.RemoveLocationLabels()
			_, found := storedPhotoLabel(t, photo.ID, labels[0].ID)
			require.False(t, found)

			photo.AddLabels(location)
			src, _ := storedPhotoLabel(t, photo.ID, labels[0].ID)
			assert.Equal(t, SrcLocation, src, "preload %t", preload)
		}
	})
	t.Run("Reset", func(t *testing.T) {
		photo, labels := newCachedLabelPhoto(t, "Quarbelreset", "Vintrelreset")
		require.NoError(t, NewPhotoLabel(photo.ID, labels[1].ID, 10, SrcManual).Create())
		cachePhotoLabel(t, photo.ID, labels[1].ID)
		require.NoError(t, NewPhotoLabel(photo.ID, labels[0].ID, 10, SrcImage).Create())
		cachePhotoLabel(t, photo.ID, labels[0].ID)
		deleted, err := photo.ResetLabels(SrcImage)
		require.NoError(t, err)
		assert.Equal(t, int64(1), deleted)
		assert.True(t, photoLabelCached(photo.ID, labels[1].ID), "other entries must stay cached")
		assertAdded(t, photo, labels[0])
	})
	t.Run("ResetCaption", func(t *testing.T) {
		photo, labels := newCachedLabelPhoto(t, "Quarbelresetcaption", "Vintrelresetcaption")
		require.NoError(t, NewPhotoLabel(photo.ID, labels[1].ID, 10, SrcManual).Create())
		cachePhotoLabel(t, photo.ID, labels[1].ID)
		for range 3 {
			require.NoError(t, setText["Caption"](photo, labels[0].LabelName))
		}
		assertCached(t, photo, labels[0], SrcCaption)
		reset, err := photo.ResetCaption(SrcManual)
		require.NoError(t, err)
		require.True(t, reset)
		assert.True(t, photoLabelCached(photo.ID, labels[1].ID), "other entries must stay cached")
		assertAdded(t, photo, labels[0])
	})
	t.Run("PhotoDeleted", func(t *testing.T) {
		photo, labels := newCachedLabelPhoto(t, "Quarbelphoto")
		require.NoError(t, NewPhotoLabel(photo.ID, labels[0].ID, 10, SrcImage).Create())
		cachePhotoLabel(t, photo.ID, labels[0].ID)
		_, err := photo.DeletePermanently()
		require.NoError(t, err)
		_, found := photoLabelCache.Get(photoLabelCacheKey(photo.ID, labels[0].ID))
		assert.False(t, found)
	})
}

func TestPhotoLabelKeys(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		photo, labels := newCachedLabelPhoto(t, "Quarbelkeys", "Vintrelkeys")
		require.NoError(t, NewPhotoLabel(photo.ID, labels[0].ID, 10, SrcImage).Create())
		require.NoError(t, NewPhotoLabel(photo.ID, labels[1].ID, 10, SrcTitle).Create())

		keys, err := PhotoLabelKeys(UnscopedDb(), "photo_id = ?", photo.ID)
		require.NoError(t, err)
		assert.Len(t, keys, 2)

		keys, err = PhotoLabelKeys(UnscopedDb(), "photo_id = ? AND label_src = ?", photo.ID, SrcTitle)
		require.NoError(t, err)
		require.Len(t, keys, 1)
		assert.Equal(t, photo.ID, keys[0].PhotoID)
		assert.Equal(t, labels[1].ID, keys[0].LabelID)
	})
	t.Run("InvalidCondition", func(t *testing.T) {
		keys, err := PhotoLabelKeys(UnscopedDb(), "invalid_column = ?", 1)
		assert.Error(t, err)
		assert.Empty(t, keys)
	})
}

func TestDeletePhotoLabels(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		photo, labels := newCachedLabelPhoto(t, "Quarbelsome", "Vintrelsome")
		require.NoError(t, NewPhotoLabel(photo.ID, labels[0].ID, 10, SrcImage).Create())
		require.NoError(t, NewPhotoLabel(photo.ID, labels[1].ID, 10, SrcTitle).Create())
		cachePhotoLabel(t, photo.ID, labels[0].ID)
		cachePhotoLabel(t, photo.ID, labels[1].ID)

		deleted, err := DeletePhotoLabels("photo_id = ? AND label_src = ?", photo.ID, SrcTitle)
		require.NoError(t, err)
		assert.Equal(t, int64(1), deleted)

		// Only the deleted label is removed from the cache.
		_, found := photoLabelCache.Get(photoLabelCacheKey(photo.ID, labels[0].ID))
		assert.True(t, found)
		_, found = photoLabelCache.Get(photoLabelCacheKey(photo.ID, labels[1].ID))
		assert.False(t, found)
		_, found = storedPhotoLabel(t, photo.ID, labels[0].ID)
		assert.True(t, found)
		_, found = storedPhotoLabel(t, photo.ID, labels[1].ID)
		assert.False(t, found)
	})
	t.Run("NoMatch", func(t *testing.T) {
		photo, _ := newCachedLabelPhoto(t)
		statements := countedStatements(t, func() {
			deleted, err := DeletePhotoLabels("photo_id = ? AND label_src = ?", photo.ID, SrcTitle)
			assert.NoError(t, err)
			assert.Zero(t, deleted)
		})

		// Other statements may come from background updates.
		assert.NotEmpty(t, statements)

		for _, statement := range statements {
			assert.False(t, strings.HasPrefix(strings.ToUpper(statement), "DELETE"), statement)
		}
	})
	t.Run("CachedInBetween", func(t *testing.T) {
		relation := createTestPhotoLabel(t)
		cacheAfterDelete(t, relation)
		_, err := DeletePhotoLabels("photo_id = ? AND label_id = ?", relation.PhotoID, relation.LabelID)
		require.NoError(t, err)
		assert.False(t, photoLabelCached(relation.PhotoID, relation.LabelID))
	})
	t.Run("InvalidCondition", func(t *testing.T) {
		deleted, err := DeletePhotoLabels("invalid_column = ?", 1)
		assert.Error(t, err)
		assert.Zero(t, deleted)
	})
	t.Run("RetryDeadlock", func(t *testing.T) {
		relation := createTestPhotoLabel(t)
		attempts := failFirstWrite(t, "delete", relation.TableName())
		deleted, err := DeletePhotoLabels("photo_id = ? AND label_id = ?", relation.PhotoID, relation.LabelID)
		require.NoError(t, err)
		assert.Equal(t, int64(1), deleted)
		assert.Equal(t, 2, *attempts)
	})
}

func TestDeleteLabelAssignments(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		relation := createTestPhotoLabel(t)
		cachePhotoLabel(t, relation.PhotoID, relation.LabelID)

		require.NoError(t, DeleteLabelAssignments(relation.LabelID))

		_, found := storedPhotoLabel(t, relation.PhotoID, relation.LabelID)
		assert.False(t, found)
		_, found = photoLabelCache.Get(relation.CacheKey())
		assert.False(t, found)
	})
	t.Run("RetryDeadlock", func(t *testing.T) {
		relation := createTestPhotoLabel(t)
		attempts := failFirstWrite(t, "delete", relation.TableName())
		require.NoError(t, DeleteLabelAssignments(relation.LabelID))
		assert.Equal(t, 2, *attempts)
	})
	t.Run("CachedInBetween", func(t *testing.T) {
		relation := createTestPhotoLabel(t)
		cacheAfterDelete(t, relation)
		require.NoError(t, DeleteLabelAssignments(relation.LabelID))
		assert.False(t, photoLabelCached(relation.PhotoID, relation.LabelID))
	})
	t.Run("InvalidLabel", func(t *testing.T) {
		assert.EqualError(t, DeleteLabelAssignments(0), "invalid label id")
	})
}
