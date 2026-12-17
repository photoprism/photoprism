package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/fs/disk"
)

// setTestInsufficientStorage makes the storage check report low free space until the test ends.
func setTestInsufficientStorage(t *testing.T, conf *config.Config) {
	t.Helper()

	prevDisable, prevPct := config.DisableStorageCheck.Load(), disk.StorageLowPct
	config.DisableStorageCheck.Store(false)
	disk.StorageLowPct = 1.0
	disk.FlushFree()
	disk.SetFree(conf.StoragePath(), 1*disk.MB, 1000*disk.MB)
	t.Cleanup(func() {
		config.DisableStorageCheck.Store(prevDisable)
		disk.StorageLowPct = prevPct
		disk.FlushFree()
	})

	require.True(t, conf.InsufficientStorage())
}

// cachedFiles returns the regular files in the thumbnail cache folder.
func cachedFiles(t *testing.T, cachePath string) (files []string) {
	t.Helper()

	err := filepath.WalkDir(cachePath, func(name string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, name)
		}

		return nil
	})

	require.NoError(t, err)

	return files
}

// assertNoCacheEntries checks that the thumbnail cache folder holds no files or folders.
func assertNoCacheEntries(t *testing.T, cachePath string) {
	t.Helper()

	entries, err := os.ReadDir(cachePath)

	if !os.IsNotExist(err) {
		require.NoError(t, err)
		assert.Empty(t, entries)
	}
}

// assertNotCachedDebug checks that a missing thumbnail was logged, and nothing at warning level or above.
func assertNotCachedDebug(t *testing.T, hook *test.Hook) {
	t.Helper()

	found := false

	for _, entry := range hook.AllEntries() {
		assert.Greater(t, entry.Level, logrus.WarnLevel, entry.Message)
		found = found || strings.Contains(entry.Message, "not cached")
	}

	assert.True(t, found, "a missing thumbnail is logged at debug level")
}

func TestThumbFile(t *testing.T) {
	const fileHash = "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"

	conf := get.Config()
	CreateTestFileOriginal(t, fileHash)
	f, err := query.FileByHash(fileHash)
	require.NoError(t, err)
	fileName := photoprism.FileName(f.FileRoot, f.FileName)
	size := thumb.Sizes[thumb.Fit720]

	t.Run("Render", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		name, err := thumbFile(conf, true, fileName, f.FileHash, size, f.FileOrientation)
		require.NoError(t, err)
		assert.FileExists(t, name)
		assert.Len(t, cachedFiles(t, cachePath), 1)
	})
	t.Run("NoRender", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		_, err := thumbFile(conf, false, fileName, f.FileHash, size, f.FileOrientation)
		assert.True(t, errors.Is(err, thumb.ErrNotCached))
		assertNoCacheEntries(t, cachePath)
	})
	t.Run("InsufficientStorage", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		setTestInsufficientStorage(t, conf)
		_, err := thumbFile(conf, true, fileName, f.FileHash, size, f.FileOrientation)
		assert.True(t, errors.Is(err, thumb.ErrNotCached))
		assertNoCacheEntries(t, cachePath)
	})
	t.Run("CachedWithInsufficientStorage", func(t *testing.T) {
		setTestCachePath(t)
		cached, err := thumbFile(conf, true, fileName, f.FileHash, size, f.FileOrientation)
		require.NoError(t, err)
		setTestInsufficientStorage(t, conf)
		name, err := thumbFile(conf, true, fileName, f.FileHash, size, f.FileOrientation)
		require.NoError(t, err)
		assert.Equal(t, cached, name)
	})
}

// TestGetThumb_InsufficientStorage checks that thumbnails are served from the cache only while storage is insufficient.
func TestGetThumb_InsufficientStorage(t *testing.T) {
	const fileHash = "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"
	const cropName = fileHash + "-016014058037"

	app, router, conf := NewApiTest()
	GetThumb(router)
	CreateTestFileOriginal(t, fileHash)
	SetTestThumbUncached(t, true)

	// request sends a thumbnail request without using the thumbnail cache of earlier requests.
	request := func(t *testing.T, thumbName, size string) *httptest.ResponseRecorder {
		get.ThumbCache().Delete(CacheKey("thumbs", thumbName, size))
		t.Cleanup(func() { get.ThumbCache().Delete(CacheKey("thumbs", thumbName, size)) })
		return PerformRequest(app, http.MethodGet, "/api/v1/t/"+thumbName+"/"+conf.PreviewToken()+"/"+size)
	}

	t.Run("Uncached", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		setTestInsufficientStorage(t, conf)
		r := request(t, fileHash, string(thumb.Fit720))
		assert.Equal(t, brokenIconSvg, r.Body.Bytes())
		assertNoCacheEntries(t, cachePath)
	})
	t.Run("NotCachedLogLevel", func(t *testing.T) {
		// A size that is not cached is answered with the placeholder and logged at debug level only.
		setTestCachePath(t)
		setTestInsufficientStorage(t, conf)
		hook := captureLog(t)
		r := request(t, fileHash, string(thumb.Tile1080))
		assert.Equal(t, brokenIconSvg, r.Body.Bytes())
		assertNotCachedDebug(t, hook)
	})
	t.Run("PrecachedFallback", func(t *testing.T) {
		// A size rendered on demand falls back to the largest pre-generated size, which is not cached for it.
		SetTestThumbSizes(t, 1280, 3840)
		cachePath := setTestCachePath(t)
		require.Equal(t, "image/jpeg", request(t, fileHash, string(thumb.Fit1280)).Header().Get("Content-Type"))
		cached := cachedFiles(t, cachePath)

		t.Run("InsufficientStorage", func(t *testing.T) {
			setTestInsufficientStorage(t, conf)
			r := PerformRequest(app, http.MethodGet, "/api/v1/t/"+fileHash+"/"+conf.PreviewToken()+"/"+string(thumb.Fit1920))
			assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"))
			assert.Equal(t, "no-store", r.Header().Get("Cache-Control"))
			assert.Equal(t, cached, cachedFiles(t, cachePath))
		})

		// The fallback was not cached for the requested size, so it is rendered once storage is sufficient.
		get.ThumbCache().Delete(CacheKey("thumbs", fileHash, string(thumb.Fit1920)))
		t.Cleanup(func() { get.ThumbCache().Delete(CacheKey("thumbs", fileHash, string(thumb.Fit1920))) })
		t.Run("Fallback", func(t *testing.T) {
			setTestInsufficientStorage(t, conf)
			r := PerformRequest(app, http.MethodGet, "/api/v1/t/"+fileHash+"/"+conf.PreviewToken()+"/"+string(thumb.Fit1920))
			require.Equal(t, "image/jpeg", r.Header().Get("Content-Type"))
		})
		r := PerformRequest(app, http.MethodGet, "/api/v1/t/"+fileHash+"/"+conf.PreviewToken()+"/"+string(thumb.Fit1920))
		assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"))
		assert.Contains(t, r.Header().Get("Cache-Control"), "immutable")
		assert.Len(t, cachedFiles(t, cachePath), len(cached)+1)
	})
	t.Run("Cached", func(t *testing.T) {
		setTestCachePath(t)
		require.Equal(t, "image/jpeg", request(t, fileHash, string(thumb.Fit720)).Header().Get("Content-Type"))
		setTestInsufficientStorage(t, conf)
		assert.Equal(t, "image/jpeg", request(t, fileHash, string(thumb.Fit720)).Header().Get("Content-Type"))
	})
	t.Run("Crop", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		setTestMarkerCrop(t, cropName)
		require.Equal(t, "image/jpeg", request(t, fileHash, string(thumb.Fit720)).Header().Get("Content-Type"))
		cached := len(cachedFiles(t, cachePath))

		setTestInsufficientStorage(t, conf)
		r := request(t, cropName, "tile_160")
		assert.Equal(t, brokenIconSvg, r.Body.Bytes())
		assert.Len(t, cachedFiles(t, cachePath), cached)
	})
	t.Run("CachedCrop", func(t *testing.T) {
		setTestCachePath(t)
		setTestMarkerCrop(t, cropName)
		require.Equal(t, "image/jpeg", request(t, fileHash, string(thumb.Fit720)).Header().Get("Content-Type"))
		require.Equal(t, "image/jpeg", request(t, cropName, "tile_160").Header().Get("Content-Type"))

		setTestInsufficientStorage(t, conf)
		assert.Equal(t, "image/jpeg", request(t, cropName, "tile_160").Header().Get("Content-Type"))
	})
}

// TestAlbumCover_InsufficientStorage checks that a cover is not rendered while storage is insufficient.
func TestAlbumCover_InsufficientStorage(t *testing.T) {
	app, router, conf := NewApiTest()
	SetTestThumbUncached(t, true)
	SetTestCoverFile(t, &entity.Album{}, "album_uid = ?", "as6sg6bxpogaaba8", "")
	CreateTestAlbumCover(t, "as6sg6bxpogaaba8", "2023/11/IMG_57.jpg")
	AlbumCover(router)
	url := "/api/v1/albums/as6sg6bxpogaaba8/t/" + conf.PreviewToken() + "/tile_500"

	t.Run("InsufficientStorage", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		setTestInsufficientStorage(t, conf)
		get.CoverCache().Flush()
		hook := captureLog(t)
		r := PerformRequest(app, http.MethodGet, url)
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"))
		assertNoCacheEntries(t, cachePath)
		assertNotCachedDebug(t, hook)
	})
	t.Run("SufficientStorage", func(t *testing.T) {
		setTestCachePath(t)
		get.CoverCache().Flush()
		r := PerformRequest(app, http.MethodGet, url)
		assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"))
	})
}

// TestSharePreview_InsufficientStorage checks that a share preview is not created while storage is insufficient.
func TestSharePreview_InsufficientStorage(t *testing.T) {
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	SharePreview(router)

	previewOriginal(t, conf, "exampleFileName.jpg", true)
	albumUID, token := sharedPreviewAlbum(t, "Share Preview Insufficient Storage", "ps6sg6be2lvl0yh7")
	url := "/api/v1/" + token + "/" + albumUID + "/preview"

	t.Run("NotCreated", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		setTestInsufficientStorage(t, conf)
		r := PerformRequest(app, http.MethodGet, url)
		assert.Equal(t, http.StatusTemporaryRedirect, r.Code)
		assert.Equal(t, conf.SitePreview(), r.Header().Get("Location"))
		assertNoCacheEntries(t, cachePath)
	})
	t.Run("CachedPreview", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		require.Equal(t, http.StatusOK, PerformRequest(app, http.MethodGet, url).Code)
		require.FileExists(t, filepath.Join(path.Join(cachePath, "share"), albumUID+fs.ExtJpeg))

		setTestInsufficientStorage(t, conf)
		assert.Equal(t, http.StatusOK, PerformRequest(app, http.MethodGet, url).Code)
	})
}

// TestLabelFolderCover_InsufficientStorage checks that label and folder covers are not rendered while storage is
// insufficient.
func TestLabelFolderCover_InsufficientStorage(t *testing.T) {
	app, router, conf := NewApiTest()
	SetTestThumbUncached(t, true)
	SetTestCoverFile(t, &entity.Label{}, "label_uid = ?", "ls6sg6b1wowuy3c2", "")
	CreateTestLabelCover(t, "ls6sg6b1wowuy3c2", "2007/12/PhotoWithEditedAt.jpg")
	CreateTestFolderCover(t, "dqo63pn35k2d495z", "1990/Photo16.jpg")
	LabelCover(router)
	FolderCover(router)

	urls := []string{
		"/api/v1/labels/ls6sg6b1wowuy3c2/t/" + conf.PreviewToken() + "/tile_500",
		"/api/v1/folders/t/dqo63pn35k2d495z/" + conf.PreviewToken() + "/tile_500",
	}

	t.Run("InsufficientStorage", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		setTestInsufficientStorage(t, conf)
		for _, url := range urls {
			get.CoverCache().Flush()
			hook := captureLog(t)
			r := PerformRequest(app, http.MethodGet, url)
			assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"), url)
			assertNotCachedDebug(t, hook)
		}
		assertNoCacheEntries(t, cachePath)
	})
	t.Run("SufficientStorage", func(t *testing.T) {
		setTestCachePath(t)
		for _, url := range urls {
			get.CoverCache().Flush()
			r := PerformRequest(app, http.MethodGet, url)
			assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"), url)
		}
	})
}
