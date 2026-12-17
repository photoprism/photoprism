package api

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
)

func TestGetFolderCover(t *testing.T) {
	t.Run("NoCover", func(t *testing.T) {
		app, router, conf := NewApiTest()
		FolderCover(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("id = ?", 1000042).UpdateColumn("file_missing", false).Error)
		})
		r := PerformRequest(app, "GET", "/api/v1/folders/t/dqo63pn35k2d495z/"+conf.PreviewToken()+"/tile_500")
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("InvalidType", func(t *testing.T) {
		app, router, conf := NewApiTest()
		FolderCover(router)
		r := PerformRequest(app, "GET", "/api/v1/folders/t/dqo63pn35k2d495z/"+conf.PreviewToken()+"/xxx")
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("InvalidToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		FolderCover(router)
		r := PerformRequest(app, "GET", "/api/v1/folders/t/dqo63pn35k2d495z/xxx/tile_500")
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("NotFound", func(t *testing.T) {
		app, router, conf := NewApiTest()
		FolderCover(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("id = ?", 1000020).UpdateColumn("file_missing", false).Error)
		})
		r := PerformRequest(app, "GET", "/api/v1/folders/t/dqo63pn2f87f02oi/"+conf.PreviewToken()+"/fit_7680")
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("LimitsSize", func(t *testing.T) {
		app, router, conf := NewApiTest()
		SetTestThumbUncached(t, true)
		CreateTestFolderCover(t, "dqo63pn35k2d495z", "1990/Photo16.jpg")
		FolderCover(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("id = ?", 1000042).UpdateColumn("file_missing", false).Error)
		})
		small := PerformRequest(app, "GET", "/api/v1/folders/t/dqo63pn35k2d495z/"+conf.PreviewToken()+"/fit_720")
		large := PerformRequest(app, "GET", "/api/v1/folders/t/dqo63pn35k2d495z/"+conf.PreviewToken()+"/fit_1920")
		assert.Equal(t, http.StatusOK, large.Code)
		assert.Equal(t, "image/jpeg", large.Header().Get("Content-Type"))
		assert.Equal(t, small.Body.Bytes(), large.Body.Bytes())
	})
	t.Run("ServedInline", func(t *testing.T) {
		// Cover responses are always inline.
		app, router, conf := NewApiTest()
		SetTestThumbUncached(t, true)
		CreateTestFolderCover(t, "dqo63pn35k2d495z", "1990/Photo16.jpg")
		FolderCover(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("id = ?", 1000042).UpdateColumn("file_missing", false).Error)
		})
		// Repeated so that the cache hit is covered as well as the render path.
		for i := 0; i < 2; i++ {
			r := PerformRequest(app, "GET", "/api/v1/folders/t/dqo63pn35k2d495z/"+conf.PreviewToken()+"/tile_500?download=1&name=original")
			assert.Equal(t, http.StatusOK, r.Code)
			assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"))
			assert.Empty(t, r.Header().Get("Content-Disposition"))
		}
	})
	t.Run("InvalidUID", func(t *testing.T) {
		app, router, conf := NewApiTest()
		FolderCover(router)
		r := PerformRequest(app, "GET", "/api/v1/folders/t/xxx/"+conf.PreviewToken()+"/tile_500")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"))
	})
	t.Run("SizeExceedsLimit", func(t *testing.T) {
		app, router, conf := NewApiTest()
		SetTestThumbUncached(t, true)
		original := CreateTestFolderCover(t, "dqo63pn35k2d495z", "1990/Photo16.jpg")
		FolderCover(router)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("id = ?", 1000042).UpdateColumn("file_missing", false).Error)
		})
		r := PerformRequest(app, "GET", "/api/v1/folders/t/dqo63pn35k2d495z/"+conf.PreviewToken()+"/fit_15360")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"))
		assert.NotEqual(t, original, r.Body.Bytes())
	})
}
