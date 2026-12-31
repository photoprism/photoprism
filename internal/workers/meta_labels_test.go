package workers

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism/batch"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// newTextPhoto creates a photo whose title is generated from its place and labels.
func newTextPhoto(t *testing.T) *entity.Photo {
	t.Helper()

	uid := rnd.GenerateUID(entity.PhotoUID)
	taken := time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)
	photo := &entity.Photo{
		PhotoUID:     uid,
		PhotoType:    entity.MediaImage,
		PhotoStack:   entity.IsUnstacked,
		PhotoPath:    "2026/10",
		PhotoName:    uid,
		PhotoQuality: 3,
		TakenAt:      taken,
		TakenAtLocal: taken,
		TakenSrc:     entity.SrcMeta,
		PlaceID:      entity.PlaceFixtures.Get("mexico").ID,
		PlaceSrc:     entity.SrcManual,
		CellID:       entity.UnknownLocation.ID,
	}
	require.NoError(t, entity.Db().Create(photo).Error)

	return photo
}

// batchEdit changes the photos like a batch edit in the web interface and returns how many have other new values
// than their labels.
func batchEdit(t *testing.T, photos []*entity.Photo, values *batch.PhotosForm) int {
	t.Helper()

	selection := make(search.PhotoResults, len(photos))

	for i, photo := range photos {
		selection[i] = search.Photo{PhotoUID: photo.PhotoUID}
	}

	result, err := batch.PrepareAndSavePhotos(selection, nil, values, "")
	require.NoError(t, err)

	return result.UpdatedCount
}

// agePhotos makes the photos look as if they were last updated an hour ago.
func agePhotos(t *testing.T) {
	t.Helper()
	require.NoError(t, entity.Db().Model(&entity.Photo{}).Where("1 = 1").UpdateColumn("updated_at", time.Now().Add(-time.Hour)).Error)
}

// labelNames returns the sources of the stored photo labels by label name.
func labelNames(t *testing.T, photo *entity.Photo) map[string]string {
	t.Helper()

	stored := entity.FindPhoto(entity.Photo{ID: photo.ID})
	require.NotNil(t, stored)
	result := make(map[string]string, len(stored.Labels))

	for _, l := range stored.Labels {
		require.NotNil(t, l.Label)
		result[l.Label.LabelName] = l.LabelSrc
	}

	return result
}

// keywordNames returns the stored keywords of the photo.
func keywordNames(t *testing.T, photo *entity.Photo) (result []string) {
	t.Helper()

	for _, keyword := range photo.PreloadKeywords().Keywords {
		result = append(result, keyword.Keyword)
	}

	return result
}

// TestMeta_Start_BatchEdit checks that one run updates the labels, keywords, and titles of photos edited in a batch.
func TestMeta_Start_BatchEdit(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	conf := config.NewMinimalTestConfigWithDb("workers-meta-batch", t.TempDir())

	// Only the photos created here are checked by the worker.
	setup := func(t *testing.T, count int) (photos []*entity.Photo) {
		t.Helper()
		entity.FlushCaches()
		require.NoError(t, entity.Db().Model(&entity.Photo{}).Where("1 = 1").UpdateColumn("checked_at", time.Now()).Error)

		for _, name := range []string{"Quarbeltext", "Vintreltext", "Winterltext", "Modeltext", "Manualtext"} {
			require.NotNil(t, entity.FirstOrCreateLabel(entity.NewLabel(name, 0)))
		}

		for range count {
			photo := newTextPhoto(t)
			photos = append(photos, photo)

			// Labels of a model and those rejected by a user do not depend on a text.
			for name, src := range map[string]string{"Modeltext": entity.SrcImage, "Manualtext": entity.SrcManual} {
				label, err := entity.FindLabel(name, true)
				require.NoError(t, err)
				require.NoError(t, entity.NewPhotoLabel(photo.ID, label.ID, 100, src).Create())
			}
		}

		return photos
	}

	run := func(t *testing.T) []string {
		t.Helper()
		agePhotos(t)
		sub := subscribePhotoEvents(t, event.EntityUpdated)
		runMetaScheduled(t, conf)

		return receivePhotoUids(t, sub)
	}

	update := func(value string) batch.String { return batch.String{Value: value, Action: batch.ActionUpdate} }
	other := func(names map[string]string) map[string]string {
		names["Modeltext"], names["Manualtext"] = entity.SrcImage, entity.SrcManual
		return names
	}

	t.Run("Success", func(t *testing.T) {
		photos := setup(t, 3)
		batchEdit(t, photos, &batch.PhotosForm{PhotoTitle: update("A Quarbeltext"), PhotoCaption: update("Winterltext")})
		uids := run(t)

		for _, photo := range photos {
			assert.Contains(t, uids, photo.PhotoUID)
			assert.Equal(t, other(map[string]string{"Quarbeltext": entity.SrcTitle, "Winterltext": entity.SrcCaption}), labelNames(t, photo))
			assert.Contains(t, keywordNames(t, photo), "quarbeltext")
		}

		// A label added in the batch edit stays, and the others follow their text.
		batchEdit(t, photos, &batch.PhotosForm{
			PhotoTitle:   update("A Vintreltext"),
			PhotoCaption: batch.String{Action: batch.ActionRemove},
			Labels:       batch.Items{Items: []batch.Item{{Title: "Batchtext", Action: batch.ActionAdd}}, Action: batch.ActionUpdate},
		})
		uids = run(t)

		for _, photo := range photos {
			assert.Contains(t, uids, photo.PhotoUID)
			assert.Equal(t, other(map[string]string{"Vintreltext": entity.SrcTitle, "Batchtext": entity.SrcBatch}), labelNames(t, photo))
			words := keywordNames(t, photo)
			assert.Contains(t, words, "vintreltext")
			assert.Contains(t, words, "batchtext")
			assert.NotContains(t, words, "quarbeltext")
			assert.NotContains(t, words, "winterltext")
		}

		// Nothing is left to do.
		assert.Empty(t, run(t))
	})
	t.Run("GeneratedTitle", func(t *testing.T) {
		photos := setup(t, 2)
		batchEdit(t, photos, &batch.PhotosForm{PhotoCaption: update("Quarbeltext")})
		run(t)

		for _, photo := range photos {
			assert.Contains(t, entity.FindPhoto(*photo).PhotoTitle, "Quarbeltext")
		}

		batchEdit(t, photos, &batch.PhotosForm{PhotoCaption: batch.String{Action: batch.ActionRemove}})
		run(t)

		for _, photo := range photos {
			title := entity.FindPhoto(*photo).PhotoTitle
			assert.NotEmpty(t, title)
			assert.NotContains(t, title, "Quarbeltext")
			assert.Equal(t, other(map[string]string{}), labelNames(t, photo))
			assert.NotContains(t, keywordNames(t, photo), "quarbeltext")
		}
	})
	t.Run("LabelsOnly", func(t *testing.T) {
		photos := setup(t, 2)
		run(t)

		for _, action := range []batch.Action{batch.ActionAdd, batch.ActionRemove} {
			label, err := entity.FindLabel("Quarbeltext", true)
			require.NoError(t, err)

			assert.Zero(t, batchEdit(t, photos, &batch.PhotosForm{
				Labels: batch.Items{Items: []batch.Item{{Value: label.LabelUID, Action: action}}, Action: batch.ActionUpdate},
			}))
			uids := run(t)

			for _, photo := range photos {
				assert.Contains(t, uids, photo.PhotoUID)
				assert.Equal(t, action == batch.ActionAdd, strings.Contains(entity.FindPhoto(*photo).PhotoTitle, "Quarbeltext"))
				assert.Equal(t, action == batch.ActionAdd, slices.Contains(keywordNames(t, photo), "quarbeltext"))
			}
		}
	})
	t.Run("Canceled", func(t *testing.T) {
		photos := setup(t, 3)
		batchEdit(t, photos, &batch.PhotosForm{PhotoTitle: update("Quarbeltext")})
		agePhotos(t)

		// The next batch edit is saved while the worker updates the labels of the first photo.
		const name = "test:batch-edit"
		edited := false

		require.NoError(t, entity.Db().Callback().Create().After("gorm:commit_or_rollback_transaction").Register(name, func(tx *gorm.DB) {
			if !edited && tx.Statement.Table == (entity.PhotoLabel{}).TableName() {
				edited = true
				batchEdit(t, photos, &batch.PhotosForm{PhotoTitle: update("Vintreltext")})
			}
		}))
		t.Cleanup(func() { _ = entity.Db().Callback().Create().Remove(name) })

		assert.EqualError(t, NewMeta(conf).Start(time.Minute, entity.MetadataUpdateInterval, false), "index: metadata worker canceled")
		require.True(t, edited)

		for _, photo := range photos {
			stored := entity.FindPhoto(*photo)
			assert.Equal(t, "Vintreltext", stored.PhotoTitle)
			assert.Nil(t, stored.CheckedAt)
		}

		run(t)

		for _, photo := range photos {
			assert.Equal(t, other(map[string]string{"Vintreltext": entity.SrcTitle}), labelNames(t, photo))
			assert.NotContains(t, keywordNames(t, photo), "quarbeltext")
		}
	})
	t.Run("EditedSinceLoaded", func(t *testing.T) {
		photos := setup(t, 2)
		batchEdit(t, photos, &batch.PhotosForm{PhotoTitle: update("Quarbeltext")})
		agePhotos(t)

		// The second photo is saved after the worker has loaded both, which does not cancel the run.
		const name = "test:edit"
		edited := false

		require.NoError(t, entity.Db().Callback().Create().After("gorm:commit_or_rollback_transaction").Register(name, func(tx *gorm.DB) {
			if !edited && tx.Statement.Table == (entity.PhotoLabel{}).TableName() {
				edited = true
				photo := entity.FindPhoto(*photos[1])
				photo.PhotoTitle = "Vintreltext"
				require.NoError(t, photo.UpdateLabels())
				require.NoError(t, photo.Save())
			}
		}))
		t.Cleanup(func() { _ = entity.Db().Callback().Create().Remove(name) })

		runMetaScheduled(t, conf)
		require.True(t, edited)
		assert.Equal(t, other(map[string]string{"Quarbeltext": entity.SrcTitle}), labelNames(t, photos[0]))

		for range 2 {
			assert.Equal(t, "Vintreltext", entity.FindPhoto(*photos[1]).PhotoTitle)
			assert.Equal(t, other(map[string]string{"Vintreltext": entity.SrcTitle}), labelNames(t, photos[1]))
			run(t)
		}
	})
}

// TestMeta_Start_HiddenPhotos checks that a hidden photo is only saved and published when its file is back.
func TestMeta_Start_HiddenPhotos(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	conf := config.NewMinimalTestConfigWithDb("workers-meta-hidden", t.TempDir())
	require.NoError(t, entity.Db().Model(&entity.Photo{}).Where("1 = 1").UpdateColumn("checked_at", time.Now()).Error)

	photo := newTextPhoto(t)
	file := entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileName: photo.PhotoName + ".jpg", FileRoot: entity.RootOriginals, FileType: "jpg", MediaType: "image", FilePrimary: true}
	require.NoError(t, entity.Db().Create(&file).Error)

	visit := func() (stored *entity.Photo, published bool) {
		require.NoError(t, entity.Db().Model(photo).UpdateColumn("checked_at", time.Now().Add(-100*time.Hour)).Error)
		agePhotos(t)
		sub := subscribePhotoEvents(t, event.EntityUpdated)
		runMetaScheduled(t, conf)

		return entity.FindPhoto(*photo), slices.Contains(receivePhotoUids(t, sub), photo.PhotoUID)
	}

	_, _ = visit()

	// The photo is hidden because its file is missing.
	require.NoError(t, file.Update("FileMissing", true))
	require.NoError(t, query.FlagHiddenPhotos())

	for range 2 {
		stored, published := visit()
		assert.Equal(t, -1, stored.PhotoQuality)
		assert.False(t, published)
		assert.True(t, stored.UpdatedAt.Before(time.Now().Add(-time.Minute)))
	}

	// It is shown again with its next visit after the file is back.
	require.NoError(t, file.Update("FileMissing", false))
	stored, published := visit()
	assert.Equal(t, stored.QualityScore(), stored.PhotoQuality)
	assert.True(t, published)

	_, published = visit()
	assert.False(t, published)
}

// TestMeta_Start_LabelCategories checks that the keywords of label categories are kept, and are added once if missing.
func TestMeta_Start_LabelCategories(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	conf := config.NewMinimalTestConfigWithDb("workers-meta-categories", t.TempDir())
	require.NoError(t, entity.Db().Model(&entity.Photo{}).Where("1 = 1").UpdateColumn("checked_at", time.Now()).Error)

	label := entity.FirstOrCreateLabel(entity.NewLabel("Quarbeldog", 0))
	category := entity.FirstOrCreateLabel(entity.NewLabel("Quarbelanimal", 0))
	deleted := entity.FirstOrCreateLabel(entity.NewLabel("Quarbeldeleted", 0))

	for _, c := range []*entity.Label{category, deleted} {
		require.NoError(t, entity.Db().Create(&entity.Category{LabelID: label.ID, CategoryID: c.ID}).Error)
	}

	require.NoError(t, entity.UnscopedDb().Model(deleted).UpdateColumn("deleted_at", time.Now()).Error)

	photo := newTextPhoto(t)
	require.NoError(t, entity.NewPhotoLabel(photo.ID, label.ID, 10, entity.SrcImage).Create())

	visit := func() (published bool) {
		require.NoError(t, entity.Db().Model(photo).UpdateColumn("checked_at", time.Now().Add(-100*time.Hour)).Error)
		agePhotos(t)
		sub := subscribePhotoEvents(t, event.EntityUpdated)
		runMetaScheduled(t, conf)

		return slices.Contains(receivePhotoUids(t, sub), photo.PhotoUID)
	}

	check := func() {
		t.Helper()
		words := keywordNames(t, photo)
		assert.Contains(t, words, "quarbeldog")
		assert.Contains(t, words, "quarbelanimal")
		assert.NotContains(t, words, "quarbeldeleted")
	}

	_ = visit()
	check()

	// Photos without the keyword get it back once, without being saved.
	keyword := entity.FirstOrCreateKeyword(entity.NewKeyword("quarbelanimal"))
	require.NoError(t, entity.NewPhotoKeyword(photo.ID, keyword.ID).Delete())

	for _, expected := range []bool{true, false, false} {
		assert.Equal(t, expected, visit())
		assert.True(t, entity.FindPhoto(*photo).UpdatedAt.Before(time.Now().Add(-time.Minute)))
		check()
	}

	// The edit form and label changes of a single photo keep it, so the worker has nothing to change.
	m, err := query.PhotoByUID(photo.PhotoUID)
	require.NoError(t, err)
	frm, err := form.NewPhoto(m)
	require.NoError(t, err)
	require.NoError(t, entity.SavePhotoForm(&m, frm))
	entity.WaitForAsyncJobs()
	check()
	assert.False(t, visit())

	m, err = query.PhotoPreloadByUID(photo.PhotoUID)
	require.NoError(t, err)
	require.NoError(t, m.SaveLabels())
	entity.WaitForAsyncJobs()
	check()
	assert.False(t, visit())
}
