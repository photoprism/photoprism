package workers

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
)

func TestVisionReset(t *testing.T) {
	conf := newVisionTestConfig(t, "workers-vision-reset")

	worker := NewVision(conf)
	fixture := entity.PhotoFixtures.Get("VisionResetTarget")
	require.NotEmpty(t, fixture.PhotoUID)

	landscape := entity.LabelFixtures.Get("landscape")

	photo := entity.FindPhoto(fixture)
	require.NotNil(t, photo)

	targetID := photo.ID
	targetUID := photo.PhotoUID

	t.Cleanup(func() {
		entity.FlushPhotoLabelCache()
	})

	require.NotNil(t, entity.FirstOrCreatePhotoLabel(entity.NewPhotoLabel(targetID, landscape.ID, 20, entity.SrcOllama)))

	require.NoError(t, entity.Db().Model(&entity.Photo{}).Where("id = ?", targetID).Updates(entity.Values{
		"PhotoCaption": "Reset caption",
		"CaptionSrc":   entity.SrcOllama,
	}).Error)

	entity.FlushPhotoLabelCache()

	filter := "uid:" + targetUID

	err := worker.Reset(filter, 10, []string{vision.ModelTypeCaption, vision.ModelTypeLabels}, entity.SrcOllama)
	require.NoError(t, err)

	refreshed := entity.FindPhoto(fixture)
	require.NotNil(t, refreshed)

	assert.Equal(t, "", refreshed.PhotoCaption)
	assert.Equal(t, "", refreshed.CaptionSrc)

	var labelCount int64
	require.NoError(t, entity.Db().Model(&entity.PhotoLabel{}).Where("photo_id = ? AND label_src = ?", targetID, entity.SrcOllama).Count(&labelCount).Error)
	assert.Zero(t, labelCount)
}

func TestVisionReset_Pages(t *testing.T) {
	conf := newVisionTestConfig(t, "workers-vision-reset-pages")
	setVisionPageSize(t, 1)

	t.Cleanup(func() {
		entity.FlushPhotoLabelCache()
	})

	cake := entity.LabelFixtures.Get("cake")

	var ids []uint
	var uids []string

	for _, name := range []string{"VisionResetTarget", "Photo02"} {
		photo := entity.FindPhoto(entity.PhotoFixtures.Get(name))
		require.NotNil(t, photo)
		require.NoError(t, entity.Db().Where("photo_id = ? AND label_id = ?", photo.ID, cake.ID).Delete(&entity.PhotoLabel{}).Error)
		require.NotNil(t, entity.FirstOrCreatePhotoLabel(entity.NewPhotoLabel(photo.ID, cake.ID, 20, entity.SrcOllama)))
		ids = append(ids, photo.ID)
		uids = append(uids, photo.PhotoUID)
	}

	entity.FlushPhotoLabelCache()

	// countLabels returns the number of cake labels from Ollama on both pictures.
	countLabels := func() (n int64) {
		require.NoError(t, entity.Db().Model(&entity.PhotoLabel{}).Where("photo_id IN (?) AND label_id = ? AND label_src = ?", ids, cake.ID, entity.SrcOllama).Count(&n).Error)
		return n
	}

	require.Equal(t, int64(2), countLabels())

	// Each picture stops matching the label filter once its label is removed.
	filter := visionFileFilter(t, uids) + " label:cake"
	pictures, findErr := findVisionPictures(form.SearchPhotos{Query: filter}, 0)
	require.NoError(t, findErr)
	require.ElementsMatch(t, uids, visionPictureUIDs(pictures))

	require.NoError(t, NewVision(conf).Reset(filter, 0, []string{vision.ModelTypeLabels}, entity.SrcOllama))
	assert.Zero(t, countLabels())
}
