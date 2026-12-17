package api

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
)

// TestPhotoUnstack_NothingToUnstack checks that the only original of a photo is not unstacked.
func TestPhotoUnstack_NothingToUnstack(t *testing.T) {
	app, router, conf := NewApiTest()
	PhotoUnstack(router)

	// The primary file of the photo was converted from its only original into the sidecar folder.
	folder, dir := fileTestFolder(t, conf, "unstackonly")
	photo, files := newTestPhoto(t, folder, dir, "raw", "./testdata/london_160x160.jpg", "raw.jpg@sidecar", "raw.dng")
	original := files[1]
	before, err := os.ReadDir(dir)
	require.NoError(t, err)

	for range 2 {
		r := PerformRequest(app, http.MethodPost, "/api/v1/photos/"+photo.PhotoUID+"/files/"+original.FileUID+"/unstack")
		assert.Equal(t, http.StatusBadRequest, r.Code)
	}

	// The original keeps its name and photo, and no photo is added.
	after, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Equal(t, before, after)
	stored := findTestFile(t, original.FileUID)
	assert.Equal(t, photo.PhotoUID, stored.PhotoUID)
	assert.Equal(t, original.FileName, stored.FileName)

	var count int64
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_path = ?", folder).Count(&count).Error)
	assert.Equal(t, int64(1), count)

	// A purged partner does not count as another original.
	partner, partnerFiles := newTestPhoto(t, folder, dir, "lens", "./testdata/london_160x160.jpg", "lens.jpg@sidecar", "lens_00.jpg", "lens_10.jpg")
	require.NoError(t, partnerFiles[2].Purge())
	r := PerformRequest(app, http.MethodPost, "/api/v1/photos/"+partner.PhotoUID+"/files/"+partnerFiles[1].FileUID+"/unstack")
	assert.Equal(t, http.StatusBadRequest, r.Code)
	assert.Equal(t, partner.PhotoUID, findTestFile(t, partnerFiles[1].FileUID).PhotoUID)
}

// TestPhotoUnstack_RemainingPrimaryGone checks the unstack of a file whose photo keeps a primary file that is gone
// from disk but not yet purged.
func TestPhotoUnstack_RemainingPrimaryGone(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	app, router, conf := NewApiTest()
	PhotoUnstack(router)

	folder, dir := fileTestFolder(t, conf, "unstackgone")
	photo, files := newTestPhoto(t, folder, dir, "keep", "./testdata/london_160x160.jpg", "keep.jpg", "move.jpg")
	require.NoError(t, os.Remove(filepath.Join(dir, "keep.jpg")))

	// The file is unstacked; indexing the photo it leaves fails because its primary file is gone.
	r := PerformRequest(app, http.MethodPost, "/api/v1/photos/"+photo.PhotoUID+"/files/"+files[1].FileUID+"/unstack")
	assert.Equal(t, http.StatusInternalServerError, r.Code)
	assert.NotEqual(t, photo.PhotoUID, findTestFile(t, files[1].FileUID).PhotoUID)
}
