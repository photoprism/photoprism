package api

import (
	"bytes"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/thumb"
)

// TestGetThumb checks thumbnail responses and missing-original handling.
func TestGetThumb(t *testing.T) {
	t.Cleanup(func() { entity.FlushCaches() })
	t.Run("CachedFileMissing", func(t *testing.T) {
		const fileHash = "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"

		f, err := query.FileByHash(fileHash)
		require.NoError(t, err)

		cacheKey := CacheKey("thumbs", fileHash, string(thumb.Tile500))
		get.ThumbCache().SetDefault(cacheKey, ThumbCache{FileName: filepath.Join(t.TempDir(), fileHash+"_500x500_center.jpg")})
		t.Cleanup(func() { get.ThumbCache().Delete(cacheKey) })

		hook := captureLog(t)

		s := event.Subscribe("system.log.warning")
		defer event.Unsubscribe(s)

		app, router, conf := NewApiTest()
		GetThumb(router)
		r := PerformRequest(app, "GET", "/api/v1/t/"+fileHash+"/"+conf.PreviewToken()+"/tile_500")

		assert.Equal(t, http.StatusOK, r.Code)

		select {
		case msg := <-s.Receiver:
			assert.Contains(t, msg.Fields["message"], fileHash+"_500x500_center.jpg is missing")
		case <-time.After(time.Second):
			t.Fatal("no system log event was published")
		}

		require.NotNil(t, hook.LastEntry())
		assert.Equal(t, logrus.ErrorLevel, hook.LastEntry().Level)
		assert.Equal(t, "thumb: cached tile_500 of "+f.FileName+" is missing", hook.LastEntry().Message)
		assert.NotContains(t, hook.LastEntry().Message, fileHash)

		_, cached := get.ThumbCache().Get(cacheKey)
		assert.False(t, cached, "stale cache entry must be removed")
	})
	t.Run("InvalidType", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetThumb(router)
		r := PerformRequest(app, "GET", "/api/v1/t/1/"+conf.PreviewToken()+"/xxx")

		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("WrongHash", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetThumb(router)
		r := PerformRequest(app, "GET", "/api/v1/t/1/"+conf.PreviewToken()+"/tile_500")

		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("WrongFile", func(t *testing.T) {
		var photo entity.Photo
		require.NoError(t, entity.UnscopedDb().Where("photo_uid = ?", "ps6sg6be2lvl0yh7").First(&photo).Error)
		var files []entity.File
		require.NoError(t, entity.UnscopedDb().Where("photo_id = ?", photo.ID).Find(&files).Error)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).
				Updates(entity.Values{"deleted_at": photo.DeletedAt, "photo_quality": photo.PhotoQuality}).Error)
			for _, file := range files {
				require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("id = ?", file.ID).
					Updates(entity.Values{"deleted_at": file.DeletedAt, "file_missing": file.FileMissing}).Error)
			}
			entity.RegenerateIndexForPhotoIDs([]uint{photo.ID})
		})
		app, router, conf := NewApiTest()
		GetThumb(router)
		r := PerformRequest(app, "GET", "/api/v1/t/2cad9168fa6acc5c5c2965ddf6ec465ca42fd818/"+conf.PreviewToken()+"/fit_7680")
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("WrongToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)
		GetThumb(router)
		r := PerformRequest(app, "GET", "/api/v1/t/2cad9168fa6acc5c5c2965ddf6ec465ca42fd818/xxx/tile_500")
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("NoJPEG", func(t *testing.T) {
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Save(entity.FileFixtures.Pointer("bridge2.jpg")).Error)
			entity.RegenerateIndexForPhotoIDs([]uint{1000003})
		})
		app, router, conf := NewApiTest()
		GetThumb(router)
		r := PerformRequest(app, "GET", "/api/v1/t/pcad9168fa6acc5c5ba965adf6ec465ca42fd819/"+conf.PreviewToken()+"/fit_7680")
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("FileError", func(t *testing.T) {
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Save(entity.FileFixtures.Pointer("Video.jpg")).Error)
			entity.RegenerateIndexForPhotoIDs([]uint{1000010})
		})
		app, router, conf := NewApiTest()
		GetThumb(router)
		r := PerformRequest(app, "GET", "/api/v1/t/acad9168fa6acc5c5c2965ddf6ec465ca42fd832/"+conf.PreviewToken()+"/fit_7680")
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("NotFound", func(t *testing.T) {
		app, router, conf := NewApiTest()
		GetThumb(router)
		r := PerformRequest(app, "GET", "/api/v1/t/46f5b5c0c027f0c1b15136644f404c57210bf20c-016014058037/"+conf.PreviewToken()+"/tile_160")

		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("SizeExceedsLimit", func(t *testing.T) {
		app, router, conf := NewApiTest()
		SetTestThumbUncached(t, true)
		original := CreateTestFileOriginal(t, "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818")
		GetThumb(router)
		r := PerformRequest(app, "GET", "/api/v1/t/2cad9168fa6acc5c5c2965ddf6ec465ca42fd818/"+conf.PreviewToken()+"/fit_15360")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"))
		assert.NotEqual(t, original, r.Body.Bytes())
	})
	t.Run("SizeExceedsLimitAtDefaults", func(t *testing.T) {
		// Matches a stock install, where on-demand rendering is disabled and an oversized request
		// is answered from the largest size indexing pre-generates. Asserting on the content of
		// that size is what separates it from the on-demand limit, which is higher.
		app, router, conf := NewApiTest()
		SetTestThumbSizes(t, thumb.SizeFit1920.Width, thumb.SizeFit7680.Width)
		fileHash := "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"
		original := CreateTestFileOriginal(t, fileHash)
		_, precached := thumb.Find(conf.ThumbSizePrecached())
		require.Equal(t, thumb.Fit1920, precached.Name)
		cached := WriteTestThumb(t, fileHash, precached)

		GetThumb(router)
		r := PerformRequest(app, "GET", "/api/v1/t/"+fileHash+"/"+conf.PreviewToken()+"/fit_15360")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"))
		assert.Equal(t, cached, r.Body.Bytes(), "the pre-generated size must be served unchanged")
		assert.NotEqual(t, original, r.Body.Bytes())
	})
	t.Run("SizeExceedsLimitDownload", func(t *testing.T) {
		// Unlike the cover endpoints, this one honors ?download=, and the attachment must be the
		// reduced size rather than the original. The attachment path skips the cached entry and
		// the shortcut that serves an existing rendition, so it resolves the indexed file instead.
		app, router, conf := NewApiTest()
		SetTestThumbSizes(t, thumb.SizeFit1920.Width, thumb.SizeFit7680.Width)
		fileHash := "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"
		original := CreateTestFileOriginal(t, fileHash)
		_, precached := thumb.Find(conf.ThumbSizePrecached())
		require.Equal(t, thumb.Fit1920, precached.Name)
		cached := WriteTestThumb(t, fileHash, precached)
		t.Cleanup(func() { get.ThumbCache().Flush() })

		GetThumb(router)
		r := PerformRequest(app, "GET", "/api/v1/t/"+fileHash+"/"+conf.PreviewToken()+"/fit_15360?download=1")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"))
		assert.Contains(t, r.Header().Get("Content-Disposition"), "attachment")
		assert.Equal(t, cached, r.Body.Bytes(), "the pre-generated size must be served unchanged")
		assert.NotEqual(t, original, r.Body.Bytes())
	})
	t.Run("SmallerOriginalFitsLargerSize", func(t *testing.T) {
		// FitSizes is neither square nor a superset of the fit sizes, so the smallest
		// fitting size can resolve above the limit.
		app, router, conf := NewApiTest()
		SetTestThumbUncached(t, true)
		SetTestThumbSizes(t, thumb.SizeFit2048.Width, thumb.SizeFit2048.Width)

		fileHash := "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"
		original := CreateTestFileOriginal(t, fileHash)
		SetTestFileBounds(t, fileHash, 2000, 2000)

		GetThumb(router)
		r := PerformRequest(app, "GET", "/api/v1/t/"+fileHash+"/"+conf.PreviewToken()+"/fit_2048")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"))
		assert.NotEqual(t, original, r.Body.Bytes())
	})
}

func TestThumbLogName(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		f, err := query.FileByHash("2cad9168fa6acc5c5c2965ddf6ec465ca42fd818")
		require.NoError(t, err)
		assert.Equal(t, f.FileName, thumbLogName(f.FileHash))
	})
	t.Run("UnknownHash", func(t *testing.T) {
		assert.Equal(t, "unknown file", thumbLogName("0000000000000000000000000000000000000000"))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "unknown file", thumbLogName(""))
	})
}

// TestGetThumbLabelSizes verifies UI tiles and registered side crops remain servable.
func TestGetThumbLabelSizes(t *testing.T) {
	for _, name := range []thumb.Name{thumb.Tile224, thumb.Left224, thumb.Right224} {
		t.Run(string(name), func(t *testing.T) {
			app, router, conf := NewApiTest()
			SetTestThumbUncached(t, true)
			hash := "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"
			CreateTestFileOriginal(t, hash)
			GetThumb(router)
			response := PerformRequest(app, "GET", "/api/v1/t/"+hash+"/"+conf.PreviewToken()+"/"+string(name))
			require.Equal(t, http.StatusOK, response.Code)
			require.Equal(t, "image/jpeg", response.Header().Get("Content-Type"))
			pixels, err := jpeg.Decode(bytes.NewReader(response.Body.Bytes()))
			require.NoError(t, err)
			assert.Equal(t, 224, pixels.Bounds().Dx())
			assert.Equal(t, 224, pixels.Bounds().Dy())
			SetTestThumbUncached(t, false)
			cached := PerformRequest(app, "GET", "/api/v1/t/"+hash+"/"+conf.PreviewToken()+"/"+string(name))
			require.Equal(t, http.StatusOK, cached.Code)
			assert.Equal(t, response.Body.Bytes(), cached.Body.Bytes())
		})
	}
}

// setTestCachePath points the cache path to a new empty folder and restores it afterwards.
func setTestCachePath(t *testing.T) string {
	t.Helper()

	opt := get.Config().Options()
	orig := opt.CachePath
	opt.CachePath = t.TempDir()
	t.Cleanup(func() { opt.CachePath = orig })

	return get.Config().ThumbCachePath()
}

// TestGetThumb_CacheFolders checks that thumbnail requests create cache folders only for thumbnails they write.
func TestGetThumb_CacheFolders(t *testing.T) {
	const fileHash = "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"

	app, router, conf := NewApiTest()
	GetThumb(router)

	// request sends a thumbnail request without using the thumbnail cache of earlier requests.
	request := func(t *testing.T, hash, size string) *httptest.ResponseRecorder {
		get.ThumbCache().Delete(CacheKey("thumbs", hash, size))
		t.Cleanup(func() { get.ThumbCache().Delete(CacheKey("thumbs", hash, size)) })
		return PerformRequest(app, http.MethodGet, "/api/v1/t/"+hash+"/"+conf.PreviewToken()+"/"+size)
	}

	t.Run("UnknownHash", func(t *testing.T) {
		cachePath := setTestCachePath(t)

		// Each request passes the token and size checks and gets the placeholder icon.
		for _, hash := range []string{"no-such-file_x", "fffe9168fa6acc5c5c2965ddf6ec465ca42fd818", "abcd"} {
			r := request(t, hash, string(thumb.Tile50))
			assert.Equal(t, http.StatusOK, r.Code)
			assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"))
		}

		entries, err := os.ReadDir(cachePath)
		if !os.IsNotExist(err) {
			require.NoError(t, err)
			assert.Empty(t, entries)
		}
	})
	t.Run("UnknownCropHash", func(t *testing.T) {
		cachePath := setTestCachePath(t)

		// A crop of a hash without cached thumbnails gets the placeholder and leaves the cache unchanged.
		for _, hash := range []string{"fffe9168fa6acc5c5c2965ddf6ec465ca42fd818-016014058037", "eeee9168fa6acc5c5c2965ddf6ec465ca42fd818-0c80c8190190"} {
			r := request(t, hash, "tile_160")
			assert.Equal(t, http.StatusOK, r.Code)
			assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"))
			assert.Equal(t, brokenIconSvg, r.Body.Bytes())
		}

		entries, err := os.ReadDir(cachePath)
		if !os.IsNotExist(err) {
			require.NoError(t, err)
			assert.Empty(t, entries)
		}
	})
	t.Run("FirstThumbnail", func(t *testing.T) {
		// Thumbnails are generated on request, so the cache folders of the hash do not exist yet.
		CreateTestFileOriginal(t, fileHash)
		SetTestThumbUncached(t, true)
		cachePath := setTestCachePath(t)

		for _, name := range []thumb.Name{thumb.Tile50, thumb.Tile500, thumb.Fit720} {
			require.Equal(t, "image/jpeg", request(t, fileHash, string(name)).Header().Get("Content-Type"))
			size := thumb.Sizes[name]
			fileName, err := thumb.CacheName(fileHash, cachePath, size.Width, size.Height, size.Options...)
			require.NoError(t, err)
			assert.FileExists(t, fileName)
		}

		// A crop is cut from a cached fit thumbnail and stored next to it.
		setTestMarkerCrop(t, fileHash+"-016014058037")
		require.Equal(t, "image/jpeg", request(t, fileHash+"-016014058037", "tile_160").Header().Get("Content-Type"))
		crops, err := filepath.Glob(filepath.Join(cachePath, "2", "c", "a", fileHash+"_160x160_crop_016014058037*"))
		require.NoError(t, err)
		assert.Len(t, crops, 1)
	})
}
