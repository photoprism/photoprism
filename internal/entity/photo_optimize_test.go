package entity

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/form"
)

// setStoredPhoto updates columns of the photo in the database only, as if they were changed by another request.
func setStoredPhoto(t *testing.T, id uint, values Values) {
	t.Helper()
	require.NoError(t, UnscopedDb().Model(&Photo{}).Where("id = ?", id).UpdateColumns(values).Error)
}

// loadCheckPhoto stores when the photo was last checked and updated, and loads it with its associations.
func loadCheckPhoto(t *testing.T, id uint, checkedAt *time.Time, values Values) *Photo {
	t.Helper()

	if values == nil {
		values = Values{}
	}

	values["checked_at"], values["updated_at"] = checkedAt, Now().Add(-time.Hour)
	setStoredPhoto(t, id, values)
	m := FindPhoto(Photo{ID: id})
	require.NotNil(t, m)

	return m
}

func TestPhoto_Optimize(t *testing.T) {
	t.Run("Update", func(t *testing.T) {
		photo := PhotoFixtures.Get("Photo19")

		if updated, merged, err := photo.Optimize(false, false, true, false); err != nil {
			t.Fatal(err)
		} else if !updated {
			t.Error("photo should be updated")
		} else if len(merged) > 0 {
			t.Error("no photos should be merged")
		}

		if updated, merged, err := photo.Optimize(false, false, true, false); err != nil {
			t.Fatal(err)
		} else if updated {
			t.Errorf("photo should NOT be updated, merged: %+v", merged)
		} else if len(merged) > 0 {
			t.Errorf("no photos should be merged")
		}
	})
	t.Run("PhotoWithoutId", func(t *testing.T) {
		photo := Photo{}
		result, merged, err := photo.Optimize(false, false, true, false)
		assert.Error(t, err)
		assert.False(t, result)

		if len(merged) > 0 {
			t.Error("no photos should be merged")
		}
	})
}

// TestPhoto_OptimizeLabels checks when the labels of texts are updated, and what is stored and reported then.
func TestPhoto_OptimizeLabels(t *testing.T) {
	checked := Now().Add(-100 * time.Hour)

	optimize := func(t *testing.T, m *Photo, force bool) bool {
		t.Helper()
		updated, merged, err := m.Optimize(false, false, false, force)
		require.NoError(t, err)
		assert.Empty(t, merged)

		return updated
	}

	// setup returns a photo with the label of its manual title that has been checked.
	setup := func(t *testing.T) (id uint, labels []*Label) {
		t.Helper()
		m, labels := newCachedLabelPhoto(t, "Quarbeltext", "Vintreltext")
		t.Cleanup(func() { _ = UnscopedDb().Where("photo_id = ?", m.ID).Delete(&PhotoKeyword{}).Error })
		m = loadCheckPhoto(t, m.ID, nil, Values{"photo_title": "Quarbeltext", "title_src": SrcManual})
		require.True(t, optimize(t, m, false))
		require.Equal(t, map[uint]Src{labels[0].ID: SrcTitle}, photoLabelSources(t, m.ID))

		return m.ID, labels
	}

	t.Run("Changed", func(t *testing.T) {
		id, labels := setup(t)
		m := loadCheckPhoto(t, id, nil, Values{"photo_title": "Vintreltext"})
		updatedAt := m.UpdatedAt
		assert.True(t, optimize(t, m, false))
		assert.Equal(t, map[uint]Src{labels[1].ID: SrcTitle}, photoLabelSources(t, id))
		assert.Contains(t, photoKeywordWords(t, id), "vintreltext")
		assert.NotContains(t, photoKeywordWords(t, id), "quarbeltext")

		// Neither the labels nor the keywords are part of the photo.
		m = FindPhoto(Photo{ID: id})
		assert.True(t, updatedAt.Equal(m.UpdatedAt))
		assert.NotNil(t, m.CheckedAt)
	})
	t.Run("LabelsOnly", func(t *testing.T) {
		id, labels := setup(t)
		require.NoError(t, UnscopedDb().Where("photo_id = ?", id).Delete(&PhotoLabel{}).Error)
		FlushPhotoLabelCache()
		assert.True(t, optimize(t, loadCheckPhoto(t, id, nil, nil), false))
		assert.Equal(t, map[uint]Src{labels[0].ID: SrcTitle}, photoLabelSources(t, id))
	})
	t.Run("KeywordsOnly", func(t *testing.T) {
		id, _ := setup(t)
		require.NoError(t, UnscopedDb().Where("photo_id = ?", id).Delete(&PhotoKeyword{}).Error)
		assert.True(t, optimize(t, loadCheckPhoto(t, id, &checked, nil), false))
		assert.Contains(t, photoKeywordWords(t, id), "quarbeltext")
	})
	t.Run("AlreadyChecked", func(t *testing.T) {
		// Labels are not looked up for photos that nobody has changed, unless this is forced.
		id, labels := setup(t)
		m := loadCheckPhoto(t, id, &checked, nil)
		require.NoError(t, UnscopedDb().Where("photo_id = ?", id).Delete(&PhotoLabel{}).Error)
		FlushPhotoLabelCache()
		assert.False(t, optimize(t, m, false))
		assert.Empty(t, photoLabelSources(t, id))
		assert.True(t, optimize(t, loadCheckPhoto(t, id, &checked, nil), true))
		assert.Equal(t, map[uint]Src{labels[0].ID: SrcTitle}, photoLabelSources(t, id))
	})
	t.Run("Unchanged", func(t *testing.T) {
		id, _ := setup(t)
		assert.False(t, optimize(t, loadCheckPhoto(t, id, nil, nil), false))

		for _, at := range []*time.Time{nil, &checked} {
			m := loadCheckPhoto(t, id, at, nil)
			updatedAt := m.UpdatedAt
			statements := countedStatements(t, func() { assert.False(t, optimize(t, m, false)) })

			var labels, writes int

			for _, s := range statements {
				// The primary file is only checked for hidden photos.
				assert.NotContains(t, s, "file_error")

				if strings.Contains(s, "photos_labels") {
					labels++
				}

				// The date is compared by the database, so that no file is updated if it is the same.
				if !strings.HasPrefix(s, "SELECT") && !strings.Contains(s, "photo_taken_at <>") {
					writes++
					assert.Contains(t, s, "checked_at")
					assert.NotContains(t, s, "updated_at")
				}
			}

			assert.Equal(t, 1, writes, "%q", statements)
			assert.True(t, updatedAt.Equal(FindPhoto(Photo{ID: id}).UpdatedAt))

			if at == nil {
				assert.Equal(t, 1, labels, "%q", statements)
			} else {
				assert.Zero(t, labels, "%q", statements)
			}
		}
	})
	t.Run("AutomaticTitle", func(t *testing.T) {
		m, labels := newCachedLabelPhoto(t, "Quarbeltext")
		t.Cleanup(func() { _ = UnscopedDb().Where("photo_id = ?", m.ID).Delete(&PhotoKeyword{}).Error })
		values := Values{"place_id": PlaceFixtures.Get("mexico").ID, "photo_caption": "Quarbeltext", "caption_src": SrcManual}

		// The title contains the best label, also if a text has just added it.
		assert.True(t, optimize(t, loadCheckPhoto(t, m.ID, nil, values), false))
		m = FindPhoto(Photo{ID: m.ID})
		assert.Contains(t, m.PhotoTitle, "Quarbeltext")
		assert.Equal(t, map[uint]Src{labels[0].ID: SrcCaption}, photoLabelSources(t, m.ID))

		// It follows when this label is removed with its text.
		assert.True(t, optimize(t, loadCheckPhoto(t, m.ID, nil, Values{"photo_caption": ""}), false))
		m = FindPhoto(Photo{ID: m.ID})
		assert.NotEmpty(t, m.PhotoTitle)
		assert.NotContains(t, m.PhotoTitle, "Quarbeltext")
		assert.Empty(t, m.Labels)
		assert.NotContains(t, photoKeywordWords(t, m.ID), "quarbeltext")
	})

	for name, src := range map[string]Src{"ManualTitle": SrcManual, "GeneratedTitle": SrcAuto} {
		t.Run(name+"EditedMeanwhile", func(t *testing.T) {
			id, labels := setup(t)

			// The automatic title in memory would be stored if the photo had not been edited.
			m := loadCheckPhoto(t, id, nil, Values{"title_src": src})
			setStoredPhoto(t, id, Values{"photo_title": "Edited Vintreltext", "title_src": SrcManual, "updated_at": Now(), "checked_at": nil})
			optimize(t, m, false)
			m = FindPhoto(Photo{ID: id})
			assert.Equal(t, "Edited Vintreltext", m.PhotoTitle)
			assert.Equal(t, SrcManual, m.TitleSrc)
			assert.Nil(t, m.CheckedAt)

			// The next run uses the new title.
			optimize(t, loadCheckPhoto(t, id, nil, nil), false)
			assert.Equal(t, map[uint]Src{labels[1].ID: SrcTitle}, photoLabelSources(t, id))
			assert.NotContains(t, photoKeywordWords(t, id), "quarbeltext")
		})
		t.Run(name+"MarkedMeanwhile", func(t *testing.T) {
			id, _ := setup(t)
			m := loadCheckPhoto(t, id, &checked, Values{"title_src": src})
			setStoredPhoto(t, id, Values{"checked_at": nil})
			optimize(t, m, false)
			assert.Nil(t, FindPhoto(Photo{ID: id}).CheckedAt)
		})
	}

	for name, force := range map[string]bool{"SavedFormMeanwhile": false, "SavedFormForced": true} {
		t.Run(name, func(t *testing.T) {
			// The edit form does not mark photos to be checked again.
			id, labels := setup(t)
			m := loadCheckPhoto(t, id, &checked, nil)
			saved := FindPhoto(Photo{ID: id})
			frm, err := form.NewPhoto(saved)
			require.NoError(t, err)
			frm.PhotoTitle = "Vintreltext"
			require.NoError(t, SavePhotoForm(saved, frm))
			optimize(t, m, force)
			require.Equal(t, "Vintreltext", FindPhoto(Photo{ID: id}).PhotoTitle)
			setStoredPhoto(t, id, Values{"updated_at": Now().Add(-time.Hour)})
			m = FindPhoto(Photo{ID: id})
			require.Nil(t, m.CheckedAt)
			optimize(t, m, false)
			assert.Equal(t, map[uint]Src{labels[1].ID: SrcTitle}, photoLabelSources(t, id))
			assert.Contains(t, photoKeywordWords(t, id), "vintreltext")
			assert.NotContains(t, photoKeywordWords(t, id), "quarbeltext")
		})
	}

	t.Run("StateChangedMeanwhile", func(t *testing.T) {
		id, _ := setup(t)

		// Only the quality score changes, which would save the photo.
		m := loadCheckPhoto(t, id, &checked, Values{"photo_quality": 99})
		setStoredPhoto(t, id, Values{"photo_private": true, "photo_favorite": true, "deleted_at": Now()})
		optimize(t, m, false)
		m = FindPhoto(Photo{ID: id})
		assert.Equal(t, 99, m.PhotoQuality)
		assert.True(t, m.PhotoPrivate)
		assert.True(t, m.PhotoFavorite)
		assert.True(t, m.DeletedAt.Valid)
	})

	for name, at := range map[string]*time.Time{"Merged": nil, "MergedChecked": &checked} {
		t.Run(name, func(t *testing.T) {
			m, labels := newCachedLabelPhoto(t, "Quarbeltext", "Manualtext", "Categorytext")
			t.Cleanup(func() { _ = UnscopedDb().Where("photo_id = ?", m.ID).Delete(&PhotoKeyword{}).Error })
			name := Values{"photo_path": "labels", "photo_name": m.PhotoUID}
			optimize(t, loadCheckPhoto(t, m.ID, nil, name), false)

			category := &Category{LabelID: labels[1].ID, CategoryID: labels[2].ID}
			require.NoError(t, UnscopedDb().Create(category).Error)
			t.Cleanup(func() { _ = UnscopedDb().Delete(category).Error })

			merge := createKeywordPhoto(t, "Quarbeltext")
			require.NoError(t, NewPhotoLabel(merge.ID, labels[1].ID, 0, SrcManual).Create())
			require.NoError(t, merge.UpdateLabels())
			setStoredPhoto(t, merge.ID, Values{"photo_path": "labels", "photo_name": m.PhotoUID})

			m = loadCheckPhoto(t, m.ID, at, nil)
			updatedAt := m.UpdatedAt
			_, merged, err := m.Optimize(false, false, false, false)
			require.NoError(t, err)
			require.Len(t, merged, 1)

			// The keywords of the labels are indexed without saving the photo.
			assert.Contains(t, photoKeywordWords(t, m.ID), "manualtext")
			assert.Contains(t, photoKeywordWords(t, m.ID), "categorytext")
			assert.True(t, updatedAt.Equal(FindPhoto(Photo{ID: m.ID}).UpdatedAt))
			expected := map[uint]Src{labels[1].ID: SrcManual}

			// The label of the title that was not merged is removed if the photo needs a refresh.
			if at != nil {
				expected[labels[0].ID] = SrcTitle
			}

			assert.Equal(t, expected, photoLabelSources(t, m.ID))
		})
	}

	t.Run("Failed", func(t *testing.T) {
		id, _ := setup(t)
		m := loadCheckPhoto(t, id, nil, Values{"photo_title": "Vintreltext"})
		require.NoError(t, Db().Callback().Delete().Before("gorm:begin_transaction").Register("test:failed", func(tx *gorm.DB) {
			_ = tx.AddError(errors.New("failed"))
		}))
		updated, _, err := m.Optimize(false, false, false, false)
		require.NoError(t, Db().Callback().Delete().Remove("test:failed"))
		assert.False(t, updated)
		assert.EqualError(t, err, "failed")
		assert.Nil(t, FindPhoto(Photo{ID: id}).CheckedAt)
	})
}

// TestPhoto_OptimizeHidden checks that hidden photos stay as they are until they have a valid primary file again.
func TestPhoto_OptimizeHidden(t *testing.T) {
	checked := Now().Add(-100 * time.Hour)

	for _, tt := range []struct {
		name    string
		file    Values
		visible bool
	}{
		{"Valid", Values{}, true},
		{"Missing", Values{"file_missing": true}, false},
		{"Error", Values{"file_error": "broken"}, false},
		{"Deleted", Values{"deleted_at": Now()}, false},
		{"NoPrimary", Values{"file_primary": false}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			photo := createKeywordPhoto(t, "Hidden")
			file := &File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileName: photo.PhotoUID + ".jpg", FileRoot: RootOriginals, FilePrimary: true}
			require.NoError(t, UnscopedDb().Create(file).Error)
			t.Cleanup(func() { _ = UnscopedDb().Delete(file).Error })

			// The first visit completes the values of the new photo.
			_, _, err := loadCheckPhoto(t, photo.ID, &checked, nil).Optimize(false, false, false, false)
			require.NoError(t, err)

			if len(tt.file) > 0 {
				require.NoError(t, UnscopedDb().Model(&File{}).Where("id = ?", file.ID).UpdateColumns(tt.file).Error)
			}

			for _, at := range []*time.Time{&checked, nil} {
				m := loadCheckPhoto(t, photo.ID, at, Values{"photo_quality": -1})
				updatedAt := m.UpdatedAt
				updated, _, optimizeErr := m.Optimize(false, false, false, false)
				require.NoError(t, optimizeErr)
				assert.Equal(t, tt.visible, updated)

				m = FindPhoto(Photo{ID: photo.ID})
				assert.Equal(t, tt.visible, m.PhotoQuality >= 0)
				assert.Equal(t, !tt.visible, updatedAt.Equal(m.UpdatedAt))
				assert.NotNil(t, m.CheckedAt)
			}
		})
	}
}

func TestPhoto_NeedsRefresh(t *testing.T) {
	assert.True(t, (&Photo{}).NeedsRefresh())
	assert.False(t, (&Photo{CheckedAt: TimeStamp()}).NeedsRefresh())
}

func TestMarkPhotosForRefresh(t *testing.T) {
	checked := Now()

	t.Run("Success", func(t *testing.T) {
		photos := []*Photo{createKeywordPhoto(t, ""), createKeywordPhoto(t, ""), createKeywordPhoto(t, "")}
		updatedAt := make([]time.Time, len(photos))

		for i, photo := range photos {
			updatedAt[i] = loadCheckPhoto(t, photo.ID, &checked, nil).UpdatedAt
		}

		statements := countedStatements(t, func() { require.NoError(t, MarkPhotosForRefresh([]uint{photos[0].ID, photos[2].ID})) })
		assert.Len(t, statements, 1)

		for i, photo := range photos {
			stored := FindPhoto(Photo{ID: photo.ID})
			assert.Equal(t, i != 1, stored.NeedsRefresh())
			assert.True(t, updatedAt[i].Equal(stored.UpdatedAt))
		}
	})
	t.Run("Batches", func(t *testing.T) {
		ids := make([]uint, BatchSize()+1)

		for i := range ids {
			ids[i] = 900000000 + uint(i) //nolint:gosec // Small test values.
		}

		assert.Len(t, countedStatements(t, func() { require.NoError(t, MarkPhotosForRefresh(ids)) }), 2)
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Empty(t, countedStatements(t, func() { require.NoError(t, MarkPhotosForRefresh(nil)) }))
	})
	t.Run("RetryDeadlock", func(t *testing.T) {
		id := loadCheckPhoto(t, createKeywordPhoto(t, "").ID, &checked, nil).ID
		attempts := failFirstWrite(t, "update", Photo{}.TableName())
		require.NoError(t, MarkPhotosForRefresh([]uint{id}))
		assert.Equal(t, 2, *attempts)
		assert.Nil(t, FindPhoto(Photo{ID: id}).CheckedAt)
	})
}

func TestPhoto_Outdated(t *testing.T) {
	m := createKeywordPhoto(t, "")
	checked := Now()

	for _, tt := range []struct {
		name     string
		loaded   *time.Time
		stored   Values
		expected bool
	}{
		{"Unchanged", nil, Values{}, false},
		{"UnchangedChecked", &checked, Values{}, false},
		{"Updated", nil, Values{"updated_at": Now()}, true},
		{"UpdatedChecked", &checked, Values{"updated_at": Now()}, true},
		{"Marked", &checked, Values{"checked_at": nil}, true},
		{"Archived", nil, Values{"deleted_at": Now()}, true},
		{"Private", nil, Values{"photo_private": true}, true},
		{"Favorite", nil, Values{"photo_favorite": true}, true},
		{"Stack", nil, Values{"photo_stack": IsUnstacked}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			loaded := loadCheckPhoto(t, m.ID, tt.loaded, Values{"deleted_at": nil, "photo_private": false, "photo_favorite": false, "photo_stack": IsStackable})

			if len(tt.stored) > 0 {
				setStoredPhoto(t, m.ID, tt.stored)
			}

			outdated, err := loaded.Outdated()
			require.NoError(t, err)
			assert.Equal(t, tt.expected, outdated)
		})
	}

	t.Run("Saved", func(t *testing.T) {
		loaded := loadCheckPhoto(t, m.ID, nil, Values{"deleted_at": nil})
		require.NoError(t, loaded.Save())
		outdated, err := loaded.Outdated()
		require.NoError(t, err)
		assert.False(t, outdated)
	})
	t.Run("NotFound", func(t *testing.T) {
		outdated, err := (&Photo{ID: 999999999}).Outdated()
		require.NoError(t, err)
		assert.True(t, outdated)
	})
}

func TestPhoto_setChecked(t *testing.T) {
	m := createKeywordPhoto(t, "")
	checked, earlier := Now(), Now().Add(-100*time.Hour)

	for _, loaded := range []*time.Time{nil, &earlier} {
		photo := loadCheckPhoto(t, m.ID, loaded, nil)
		require.NoError(t, photo.setChecked(checked))
		stored := FindPhoto(Photo{ID: m.ID})
		require.NotNil(t, stored.CheckedAt)
		assert.True(t, checked.Equal(*stored.CheckedAt))
		assert.NotNil(t, stored.IndexedAt)
	}

	photo := loadCheckPhoto(t, m.ID, &earlier, nil)
	setStoredPhoto(t, m.ID, Values{"checked_at": nil})
	require.NoError(t, photo.setChecked(checked))
	assert.Nil(t, FindPhoto(Photo{ID: m.ID}).CheckedAt)
}
