package query

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
)

func TestSelectedSubjects_RejectedFaces(t *testing.T) {
	const subjUID = "js6sg6b1qekk9jx8"

	selected := func(t *testing.T) (photoUIDs, filePhotoUIDs []string) {
		photos, err := SelectedPhotos(form.Selection{Subjects: []string{subjUID}})
		require.NoError(t, err)

		for _, p := range photos {
			photoUIDs = append(photoUIDs, p.PhotoUID)
		}

		files, err := SelectedFiles(form.Selection{Subjects: []string{subjUID}}, DownloadSelection(true, true, true))
		require.NoError(t, err)

		for _, f := range files {
			filePhotoUIDs = append(filePhotoUIDs, f.PhotoUID)
		}

		return photoUIDs, filePhotoUIDs
	}

	// The subject's pictures, and the files of the first one, whose markers of the person the test rejects.
	photoUIDs, filePhotoUIDs := selected(t)
	require.NotEmpty(t, photoUIDs)
	require.Contains(t, filePhotoUIDs, photoUIDs[0])

	var photo entity.Photo
	require.NoError(t, entity.UnscopedDb().Where("photo_uid = ?", photoUIDs[0]).First(&photo).Error)

	var markers []entity.Marker
	require.NoError(t, entity.UnscopedDb().Where("subj_uid = ? AND marker_invalid = ? AND file_uid IN (SELECT file_uid FROM files WHERE photo_id = ?)", subjUID, false, photo.ID).Find(&markers).Error)
	require.NotEmpty(t, markers)

	t.Cleanup(func() {
		for _, m := range markers {
			assert.NoError(t, entity.UnscopedDb().Model(&entity.Marker{}).Where("marker_uid = ?", m.MarkerUID).UpdateColumn("marker_invalid", false).Error)
		}
	})

	for _, m := range markers {
		require.NoError(t, entity.UnscopedDb().Model(&entity.Marker{}).Where("marker_uid = ?", m.MarkerUID).UpdateColumn("marker_invalid", true).Error)
	}

	// A picture whose markers of the person were rejected is not selected.
	rejectedPhotos, rejectedFilePhotos := selected(t)
	assert.NotContains(t, rejectedPhotos, photo.PhotoUID)
	assert.NotContains(t, rejectedFilePhotos, photo.PhotoUID)
	assert.Len(t, rejectedPhotos, len(photoUIDs)-1)
}
