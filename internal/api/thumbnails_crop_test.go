package api

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/thumb"
)

// setTestCropThumb sets the thumb of a fixture row to a crop name and returns a function that restores it,
// which also runs when the test ends.
func setTestCropThumb(t *testing.T, model any, uidColumn, uid, name string) (restore func()) {
	t.Helper()

	var prev sql.NullString
	require.NoError(t, entity.UnscopedDb().Model(model).Where(uidColumn+" = ?", uid).Select("thumb").Row().Scan(&prev))
	require.NoError(t, entity.UnscopedDb().Model(model).Where(uidColumn+" = ?", uid).UpdateColumn("thumb", name).Error)

	restore = func() {
		_ = entity.UnscopedDb().Model(model).Where(uidColumn+" = ?", uid).UpdateColumn("thumb", prev).Error
	}

	t.Cleanup(restore)

	return restore
}

// setTestMarkerCrop makes a crop name known through the thumb of a fixture marker.
func setTestMarkerCrop(t *testing.T, name string) (restore func()) {
	return setTestCropThumb(t, &entity.Marker{}, "marker_uid", entity.MarkerFixtures.Get("1000003-1").MarkerUID, name)
}

func TestGetThumb_Crop(t *testing.T) {
	const fileHash = "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"

	app, router, conf := NewApiTest()
	GetThumb(router)

	// request sends a thumbnail request without using the thumbnail cache of earlier requests.
	request := func(t *testing.T, thumbName, size string) *httptest.ResponseRecorder {
		get.ThumbCache().Delete(CacheKey("thumbs", thumbName, size))
		t.Cleanup(func() { get.ThumbCache().Delete(CacheKey("thumbs", thumbName, size)) })
		return PerformRequest(app, http.MethodGet, "/api/v1/t/"+thumbName+"/"+conf.PreviewToken()+"/"+size)
	}

	// crops returns the cached crop files of the file hash.
	crops := func(t *testing.T, cachePath string) []string {
		files, err := filepath.Glob(filepath.Join(cachePath, "2", "c", "a", fileHash+"_*_crop_*"))
		require.NoError(t, err)
		return files
	}

	// setup creates the original and a cached fit thumbnail that crops are cut from.
	setup := func(t *testing.T) string {
		CreateTestFileOriginal(t, fileHash)
		SetTestThumbUncached(t, true)
		cachePath := setTestCachePath(t)
		require.Equal(t, "image/jpeg", request(t, fileHash, string(thumb.Fit720)).Header().Get("Content-Type"))
		return cachePath
	}

	t.Run("UnknownArea", func(t *testing.T) {
		cachePath := setup(t)

		r := request(t, fileHash+"-016014058037", "tile_160")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, brokenIconSvg, r.Body.Bytes())
		assert.Empty(t, crops(t, cachePath))
	})
	t.Run("MarkerArea", func(t *testing.T) {
		cachePath := setup(t)
		setTestMarkerCrop(t, fileHash+"-016014058037")

		for _, size := range []string{"tile_160", "tile_320"} {
			assert.Equal(t, "image/jpeg", request(t, fileHash+"-016014058037", size).Header().Get("Content-Type"), size)
		}

		assert.Len(t, crops(t, cachePath), 2)
	})
	t.Run("SubjectArea", func(t *testing.T) {
		cachePath := setup(t)
		setTestCropThumb(t, &entity.Subject{}, "subj_uid", entity.SubjectFixtures.Get("john-doe").SubjUID, fileHash+"-0c80c8190190")

		assert.Equal(t, "image/jpeg", request(t, fileHash+"-0c80c8190190", "tile_160").Header().Get("Content-Type"))
		assert.Len(t, crops(t, cachePath), 1)
	})
	t.Run("Variants", func(t *testing.T) {
		cachePath := setup(t)
		setTestMarkerCrop(t, fileHash+"-0c80c8190190")

		for _, name := range []string{fileHash + "-0C80C8190190", fileHash + "-0c80c8190-90", fileHash + "-0c80c81901900"} {
			r := request(t, name, "tile_160")
			assert.Equal(t, brokenIconSvg, r.Body.Bytes(), name)
		}

		assert.Empty(t, crops(t, cachePath))
	})
	t.Run("StoredVariant", func(t *testing.T) {
		cachePath := setup(t)

		// A name a source holds in another form than crop names take is not rendered.
		setTestMarkerCrop(t, fileHash+"-0C80C8190190")
		r := request(t, fileHash+"-0C80C8190190", "tile_160")
		assert.Equal(t, brokenIconSvg, r.Body.Bytes())
		assert.Empty(t, crops(t, cachePath))
	})
	t.Run("CachedCrop", func(t *testing.T) {
		cachePath := setup(t)
		restore := setTestMarkerCrop(t, fileHash+"-016014058037")
		require.Equal(t, "image/jpeg", request(t, fileHash+"-016014058037", "tile_160").Header().Get("Content-Type"))
		require.Len(t, crops(t, cachePath), 1)

		// A cached crop is served without looking up its name, so it stays available once no source holds it.
		restore()
		assert.Equal(t, "image/jpeg", request(t, fileHash+"-016014058037", "tile_160").Header().Get("Content-Type"))
	})
	t.Run("Download", func(t *testing.T) {
		setup(t)
		setTestMarkerCrop(t, fileHash+"-016014058037")

		r := PerformRequest(app, http.MethodGet, "/api/v1/t/"+fileHash+"-0c80c8190190/"+conf.PreviewToken()+"/tile_160?download=1")
		assert.Equal(t, http.StatusNotFound, r.Code)

		r = PerformRequest(app, http.MethodGet, "/api/v1/t/"+fileHash+"-016014058037/"+conf.PreviewToken()+"/tile_160?download=1")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.True(t, strings.HasPrefix(r.Header().Get("Content-Disposition"), "attachment;"))
	})
	t.Run("CacheFolder", func(t *testing.T) {
		// Nothing is created for a crop that no source holds, even when its hash has no cached thumbnails.
		cachePath := setTestCachePath(t)
		r := request(t, "fffe9168fa6acc5c5c2965ddf6ec465ca42fd818-016014058037", "tile_160")
		assert.Equal(t, brokenIconSvg, r.Body.Bytes())

		entries, err := os.ReadDir(cachePath)
		if !os.IsNotExist(err) {
			require.NoError(t, err)
			assert.Empty(t, entries)
		}
	})
}
