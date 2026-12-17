package api

import (
	"bytes"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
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
		t.Cleanup(func() { event.Unsubscribe(s) })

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
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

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

// decodeTestCover checks that a response is a WebP cover and returns its dimensions.
func decodeTestCover(t *testing.T, r *httptest.ResponseRecorder) image.Rectangle {
	t.Helper()

	require.Equal(t, http.StatusOK, r.Code)
	require.Equal(t, "image/webp", r.Header().Get("Content-Type"))
	cfg, format, err := image.DecodeConfig(bytes.NewReader(r.Body.Bytes()))
	require.NoError(t, err)
	require.Equal(t, "webp", format)

	return image.Rect(0, 0, cfg.Width, cfg.Height)
}

// TestGetThumb_Cover checks that the cover size is cropped to the picture, rendered from the original only with
// thumb-uncached, and never replaced by another size.
func TestGetThumb_Cover(t *testing.T) {
	const fileHash = "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"

	app, router, conf := NewApiTest()
	GetThumb(router)
	SetTestThumbSizes(t, thumb.SizeFit1920.Width, thumb.SizeFit7680.Width)
	original := CreateTestFileOriginal(t, fileHash)
	f, err := query.FileByHash(fileHash)
	require.NoError(t, err)
	fileName := photoprism.FileName(f.FileRoot, f.FileName)

	// request sends a cover request without using the thumbnail cache of earlier requests.
	request := func(t *testing.T, query string) *httptest.ResponseRecorder {
		get.ThumbCache().Delete(CacheKey("thumbs", fileHash, string(thumb.Cover)))
		t.Cleanup(func() { get.ThumbCache().Delete(CacheKey("thumbs", fileHash, string(thumb.Cover))) })
		return PerformRequest(app, http.MethodGet, "/api/v1/t/"+fileHash+"/"+conf.PreviewToken()+"/cover"+query)
	}

	t.Run("FromOriginal", func(t *testing.T) {
		setTestCachePath(t)
		SetTestThumbUncached(t, true)
		SetTestFileBounds(t, fileHash, 1024, 768)

		r := request(t, "")
		assert.Equal(t, image.Rect(0, 0, 1024, 341), decodeTestCover(t, r))
		assert.NotEqual(t, original, r.Body.Bytes())
		assert.NotEmpty(t, r.Header().Get("Cache-Control"))
	})
	t.Run("CachedWithOriginalMissing", func(t *testing.T) {
		// While the original is unavailable, a cached cover is served and the file stays unflagged,
		// whatever the cover was rendered from.
		cases := []struct {
			name     string
			uncached bool
			w, h     int
			fit720   bool
			rendered bool
			expected image.Rectangle
		}{
			{"FromOriginal", true, 1024, 768, false, true, image.Rect(0, 0, 1024, 341)},
			{"StaleDimensions", true, 3648, 2736, false, true, image.Rect(0, 0, 1024, 341)},
			{"FromCachedThumb", false, 1024, 768, true, true, image.Rect(0, 0, 720, 240)},
			{"NeverRendered", false, 1024, 768, true, false, image.Rect(0, 0, 720, 240)},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				setTestCachePath(t)
				SetTestThumbUncached(t, tc.uncached)
				SetTestFileBounds(t, fileHash, tc.w, tc.h)
				if tc.fit720 {
					CreateTestThumb(t, fileName, fileHash, thumb.SizeFit720)
				}
				var rendered *httptest.ResponseRecorder
				if tc.rendered {
					rendered = request(t, "")
					assert.Equal(t, tc.expected, decodeTestCover(t, rendered))
				}
				require.NoError(t, os.Remove(fileName))
				t.Cleanup(func() { _ = os.WriteFile(fileName, original, fs.ModeFile) }) //nolint:gosec // test original

				// With thumb-uncached on, the stored size would now look for a larger cover from the original.
				SetTestThumbUncached(t, true)
				get.ThumbCache().Delete(CacheKey("thumbs", fileHash, string(thumb.Cover)))
				r := PerformRequest(app, http.MethodGet, "/api/v1/t/"+fileHash+"/"+conf.PreviewToken()+"/cover")
				assert.Equal(t, tc.expected, decodeTestCover(t, r))
				if rendered != nil {
					assert.Equal(t, rendered.Body.Bytes(), r.Body.Bytes())
				}
				assert.Equal(t, header.CacheControlNoStore, r.Header().Get(header.CacheControl))
				_, cached := get.ThumbCache().Get(CacheKey("thumbs", fileHash, string(thumb.Cover)))
				assert.False(t, cached, "a cover served without its original must not be remembered")
				missing, err := query.FileByHash(fileHash)
				require.NoError(t, err)
				assert.False(t, missing.FileMissing)
				require.NoError(t, os.WriteFile(fileName, original, fs.ModeFile)) //nolint:gosec // test original
			})
		}
	})
	t.Run("StaleDimensions", func(t *testing.T) {
		// The fixture stores 3648 x 2736, while the original is 1024 x 768.
		setTestCachePath(t)
		SetTestThumbUncached(t, true)

		assert.Equal(t, image.Rect(0, 0, 1024, 341), decodeTestCover(t, request(t, "")))
	})
	t.Run("ThumbSizeLow", func(t *testing.T) {
		setTestCachePath(t)
		SetTestThumbUncached(t, true)
		SetTestThumbSizes(t, thumb.SizeFit720.Width, thumb.SizeFit720.Width)
		SetTestFileBounds(t, fileHash, 1024, 768)
		CreateTestThumb(t, fileName, fileHash, thumb.SizeFit720)

		// Both limits at 720 bound the cover, which the cached fit_720 then covers. It must be
		// neither clamped to nor cached as a fit size.
		r := request(t, "?download=1")
		assert.Equal(t, image.Rect(0, 0, 720, 240), decodeTestCover(t, r))
		assert.Contains(t, r.Header().Get("Content-Disposition"), "_cover.webp")
		assert.Equal(t, image.Rect(0, 0, 720, 240), decodeTestCover(t, request(t, "")))
		assert.Equal(t, "image/jpeg", PerformRequest(app, http.MethodGet, "/api/v1/t/"+fileHash+"/"+conf.PreviewToken()+"/fit_720").Header().Get("Content-Type"))

		// With a pre-generated size limit below the cover, it comes from the original.
		SetTestThumbSizes(t, thumb.SizeFit1280.Width, thumb.SizeFit7680.Width)
		get.ThumbCache().Flush()
		assert.Equal(t, image.Rect(0, 0, 1024, 341), decodeTestCover(t, request(t, "")))
	})
	t.Run("UncachedDisabled", func(t *testing.T) {
		// The fit_720 of the 1024 x 768 original is 720 x 540, which bounds the cover. With a
		// pre-generated size limit below the cover, it must not be replaced by a pre-generated size.
		setTestCachePath(t)
		SetTestThumbUncached(t, false)
		SetTestThumbSizes(t, thumb.SizeFit1280.Width, thumb.SizeFit7680.Width)
		SetTestFileBounds(t, fileHash, 1024, 768)
		CreateTestThumb(t, fileName, fileHash, thumb.SizeFit720)

		r := request(t, "?download=1")
		assert.Equal(t, image.Rect(0, 0, 720, 240), decodeTestCover(t, r))
		assert.Contains(t, r.Header().Get("Content-Disposition"), "_cover.webp")
		assert.Equal(t, image.Rect(0, 0, 720, 240), decodeTestCover(t, request(t, "")))
		fit1280 := PerformRequest(app, http.MethodGet, "/api/v1/t/"+fileHash+"/"+conf.PreviewToken()+"/fit_1280")
		assert.NotEqual(t, "image/webp", fit1280.Header().Get("Content-Type"))
	})
	t.Run("UncachedDisabledNothingCached", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		SetTestThumbUncached(t, false)

		r := request(t, "")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"))
		assert.Empty(t, cachedFiles(t, cachePath))

		r = request(t, "?download=1")
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
	t.Run("Download", func(t *testing.T) {
		setTestCachePath(t)
		SetTestThumbUncached(t, true)
		SetTestFileBounds(t, fileHash, 1024, 768)

		r := request(t, "?download=1")
		assert.Equal(t, image.Rect(0, 0, 1024, 341), decodeTestCover(t, r))
		assert.Contains(t, r.Header().Get("Content-Disposition"), "_cover.webp")
	})
	t.Run("InsufficientStorage", func(t *testing.T) {
		// A pre-generated size limit below the cover makes the fallback to the largest
		// pre-generated size reachable, which thumb.Find(720) resolves to tile_500.
		cachePath := setTestCachePath(t)
		SetTestThumbUncached(t, true)
		SetTestThumbSizes(t, thumb.SizeFit720.Width, thumb.SizeFit7680.Width)
		CreateTestThumb(t, fileName, fileHash, thumb.SizeFit720)
		CreateTestThumb(t, fileName, fileHash, thumb.SizeTile500)
		files := cachedFiles(t, cachePath)
		setTestInsufficientStorage(t, conf)

		r := request(t, "")
		assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"))
		assert.Equal(t, files, cachedFiles(t, cachePath))
	})
}

// TestCoverFile checks that a missing cover is rendered only while storage is sufficient.
func TestCoverFile(t *testing.T) {
	const fileHash = "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"

	conf := get.Config()
	CreateTestFileOriginal(t, fileHash)
	SetTestThumbUncached(t, true)
	SetTestThumbSizes(t, thumb.SizeFit1920.Width, thumb.SizeFit7680.Width)
	f, err := query.FileByHash(fileHash)
	require.NoError(t, err)
	f.FileWidth, f.FileHeight = 1024, 768
	fileName := photoprism.FileName(f.FileRoot, f.FileName)

	t.Run("Render", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		name, err := coverFile(conf, fileName, f)
		require.NoError(t, err)
		assert.True(t, strings.HasSuffix(name, fileHash+"_1024x341_focus.webp"))
		assert.Len(t, cachedFiles(t, cachePath), 1)
	})
	t.Run("InsufficientStorage", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		setTestInsufficientStorage(t, conf)
		_, err := coverFile(conf, fileName, f)
		assert.ErrorIs(t, err, thumb.ErrNotCached)
		assertNoCacheEntries(t, cachePath)
	})
	t.Run("CachedWithInsufficientStorage", func(t *testing.T) {
		setTestCachePath(t)
		cached, err := coverFile(conf, fileName, f)
		require.NoError(t, err)
		setTestInsufficientStorage(t, conf)
		name, err := coverFile(conf, fileName, f)
		require.NoError(t, err)
		assert.Equal(t, cached, name)
	})
	t.Run("SmallerCachedWithInsufficientStorage", func(t *testing.T) {
		// Without thumb-uncached, the cover is limited by the cached fit_720 and named after its own size.
		setTestCachePath(t)
		SetTestThumbUncached(t, false)
		CreateTestThumb(t, fileName, fileHash, thumb.SizeFit720)
		cached, err := coverFile(conf, fileName, f)
		require.NoError(t, err)
		assert.True(t, strings.HasSuffix(cached, "_720x240_focus.webp"))
		setTestInsufficientStorage(t, conf)
		name, err := coverFile(conf, fileName, f)
		require.NoError(t, err)
		assert.Equal(t, cached, name)
	})
}

// TestGetThumb_CoverPlaceholder checks that every placeholder for the cover size is the 3:1 cover placeholder, with
// the status codes of other sizes, while other sizes keep their icons.
func TestGetThumb_CoverPlaceholder(t *testing.T) {
	const fileHash = "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"

	app, router, conf := NewApiTest()
	GetThumb(router)
	SetTestThumbSizes(t, thumb.SizeFit1920.Width, thumb.SizeFit7680.Width)

	// request sends a thumbnail request without using the thumbnail cache of earlier requests.
	request := func(t *testing.T, hash, token, size, query string) *httptest.ResponseRecorder {
		get.ThumbCache().Delete(CacheKey("thumbs", hash, size))
		t.Cleanup(func() { get.ThumbCache().Delete(CacheKey("thumbs", hash, size)) })
		return PerformRequest(app, http.MethodGet, "/api/v1/t/"+hash+"/"+token+"/"+size+query)
	}

	// assertPlaceholder checks the cover placeholder and the status code with and without download.
	assertPlaceholder := func(t *testing.T, hash, token string, code int, other []byte) {
		t.Helper()
		for _, query := range []string{"", "?download=1"} {
			r := request(t, hash, token, "cover", query)
			assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"), query)
			assert.Equal(t, coverIconSvg, r.Body.Bytes(), query)
			assert.Empty(t, r.Header().Get("Cache-Control"), "a placeholder must not be cached")
			if query == "" && code != http.StatusForbidden {
				assert.Equal(t, http.StatusOK, r.Code, query)
			} else {
				assert.Equal(t, code, r.Code, query)
			}
		}
		if other != nil {
			assert.Equal(t, other, request(t, hash, token, "tile_500", "?download=1").Body.Bytes(), "other sizes keep their icons")
		}
	}

	t.Run("Forbidden", func(t *testing.T) {
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		assertPlaceholder(t, fileHash, "xxx", http.StatusForbidden, brokenIconSvg)
	})
	t.Run("CropBadRequest", func(t *testing.T) {
		assertPlaceholder(t, fileHash+"-016014058037", conf.PreviewToken(), http.StatusBadRequest, nil)
	})
	t.Run("UnknownHash", func(t *testing.T) {
		assertPlaceholder(t, "1234567890abcdef1234567890abcdef12345678", conf.PreviewToken(), http.StatusNotFound, photoIconSvg)
	})
	t.Run("FileError", func(t *testing.T) {
		assertPlaceholder(t, "acad9168fa6acc5c5c2965ddf6ec465ca42fd818", conf.PreviewToken(), http.StatusNotFound, brokenIconSvg)
	})
	t.Run("NoPreviewImage", func(t *testing.T) {
		// A video whose picture has no primary image file.
		video := entity.File{
			FileUID:  rnd.GenerateUID(entity.FileUID),
			PhotoUID: rnd.GenerateUID(entity.PhotoUID),
			FileHash: "c0be7a9e1f2d3c4b5a6978877665544332211001",
			FileName: "cover-placeholder/video.mp4",
			FileRoot: entity.RootOriginals,
			FileType: "mp4",
			FileMime: "video/mp4",
		}
		require.NoError(t, entity.Db().Create(&video).Error)
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(&video).Error })
		assertPlaceholder(t, video.FileHash, conf.PreviewToken(), http.StatusNotFound, fileIconSvg)
	})
	t.Run("NotCached", func(t *testing.T) {
		setTestCachePath(t)
		SetTestThumbUncached(t, false)
		CreateTestFileOriginal(t, fileHash)
		assertPlaceholder(t, fileHash, conf.PreviewToken(), http.StatusNotFound, brokenIconSvg)
	})
	t.Run("RenderFailed", func(t *testing.T) {
		setTestCachePath(t)
		SetTestThumbUncached(t, true)
		CreateTestFileOriginal(t, fileHash)
		f, err := query.FileByHash(fileHash)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(photoprism.FileName(f.FileRoot, f.FileName), []byte("not an image"), fs.ModeFile))
		assertPlaceholder(t, fileHash, conf.PreviewToken(), http.StatusInternalServerError, brokenIconSvg)
	})
	t.Run("OriginalMissing", func(t *testing.T) {
		// The request flags the file as missing and may delete its picture, so both are restored.
		// The cache is empty, so no cover can be rendered without the original.
		setTestCachePath(t)
		var photo entity.Photo
		require.NoError(t, entity.UnscopedDb().Where("photo_uid = ?", "ps6sg6be2lvl0yh7").First(&photo).Error)
		var files []entity.File
		require.NoError(t, entity.UnscopedDb().Where("photo_id = ?", photo.ID).Find(&files).Error)
		restore := func() {
			require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", photo.ID).
				Updates(entity.Values{"deleted_at": photo.DeletedAt, "photo_quality": photo.PhotoQuality}).Error)
			for _, file := range files {
				require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("id = ?", file.ID).
					Updates(entity.Values{"deleted_at": file.DeletedAt, "file_missing": file.FileMissing}).Error)
			}
			entity.RegenerateIndexForPhotoIDs([]uint{photo.ID})
		}
		t.Cleanup(restore)
		f, err := query.FileByHash(fileHash)
		require.NoError(t, err)
		require.NoFileExists(t, photoprism.FileName(f.FileRoot, f.FileName))

		// Restored between the requests, so that both reach the missing original.
		for _, q := range []string{"", "?download=1"} {
			restore()
			r := request(t, fileHash, conf.PreviewToken(), "cover", q)
			assert.Equal(t, coverIconSvg, r.Body.Bytes(), q)
			assert.Equal(t, map[string]int{"": http.StatusOK, "?download=1": http.StatusNotFound}[q], r.Code, q)
		}
	})
	t.Run("CachedFileMissing", func(t *testing.T) {
		cacheKey := CacheKey("thumbs", fileHash, string(thumb.Cover))
		get.ThumbCache().SetDefault(cacheKey, ThumbCache{FileName: filepath.Join(t.TempDir(), fileHash+"_1500x500_focus.webp")})
		t.Cleanup(func() { get.ThumbCache().Delete(cacheKey) })
		r := PerformRequest(app, http.MethodGet, "/api/v1/t/"+fileHash+"/"+conf.PreviewToken()+"/cover")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, coverIconSvg, r.Body.Bytes())
	})
}

// TestCoverWithoutOriginal checks the cover served while the original is unavailable.
func TestCoverWithoutOriginal(t *testing.T) {
	const fileHash = "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"

	conf := get.Config()
	CreateTestFileOriginal(t, fileHash)
	SetTestThumbSizes(t, thumb.SizeFit1920.Width, thumb.SizeFit7680.Width)
	f, err := query.FileByHash(fileHash)
	require.NoError(t, err)
	f.FileWidth, f.FileHeight = 1024, 768
	fileName := photoprism.FileName(f.FileRoot, f.FileName)
	missing := filepath.Join(t.TempDir(), "missing.jpg")

	t.Run("LargestCached", func(t *testing.T) {
		setTestCachePath(t)
		SetTestThumbUncached(t, true)
		CreateTestThumb(t, fileName, fileHash, thumb.SizeFit720)
		small, err := thumb.CoverFromFile(fileName, fileHash, conf.ThumbCachePath(), 1024, 768, 0, false, true)
		require.NoError(t, err)
		large, err := coverFile(conf, fileName, f)
		require.NoError(t, err)
		require.NotEqual(t, small, large)

		// A render from the stored size would now yield the smaller cover from fit_720.
		stale := *f
		stale.FileWidth, stale.FileHeight = 3648, 2736
		name, err := coverWithoutOriginal(conf, missing, &stale)
		require.NoError(t, err)
		assert.Equal(t, large, name)
	})
	t.Run("FromCachedThumb", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		CreateTestThumb(t, fileName, fileHash, thumb.SizeFit720)

		name, err := coverWithoutOriginal(conf, missing, f)
		require.NoError(t, err)
		assert.True(t, strings.HasSuffix(name, "_720x240_focus.webp"), name)
		assert.Len(t, cachedFiles(t, cachePath), 2)

		again, err := coverWithoutOriginal(conf, missing, f)
		require.NoError(t, err)
		assert.Equal(t, name, again)
		assert.Len(t, cachedFiles(t, cachePath), 2)
	})
	t.Run("InsufficientStorage", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		CreateTestThumb(t, fileName, fileHash, thumb.SizeFit720)
		setTestInsufficientStorage(t, conf)

		_, err := coverWithoutOriginal(conf, missing, f)
		assert.ErrorIs(t, err, thumb.ErrNotCached)
		assert.Len(t, cachedFiles(t, cachePath), 1)
	})
	t.Run("NothingCached", func(t *testing.T) {
		setTestCachePath(t)

		_, err := coverWithoutOriginal(conf, missing, f)
		assert.ErrorIs(t, err, thumb.ErrNotCached)
	})
}

// TestInvalidSizeLog checks that requests for unknown thumbnail and cover sizes are logged as a warning at most once
// per interval and at debug level otherwise, without the requested size.
func TestInvalidSizeLog(t *testing.T) {
	orig := invalidSizeWarning
	require.Equal(t, event.RateLimitWarnInterval, orig.Interval)
	invalidSizeWarning = &rate.Sometimes{Interval: time.Hour}
	t.Cleanup(func() { invalidSizeWarning = orig })

	app, router, conf := NewApiTest()
	GetThumb(router)
	AlbumCover(router)
	LabelCover(router)
	FolderCover(router)

	hook := captureLog(t)
	token := conf.PreviewToken()

	for _, route := range []string{
		"/api/v1/t/2cad9168fa6acc5c5c2965ddf6ec465ca42fd818/" + token + "/xxxsize",
		"/api/v1/t/2cad9168fa6acc5c5c2965ddf6ec465ca42fd818-016014058037/" + token + "/xxxsize",
		"/api/v1/albums/as6sg6bxpogaaba7/t/" + token + "/xxxsize",
		"/api/v1/labels/ls6sg6b1wowuy3c2/t/" + token + "/xxxsize",
		"/api/v1/folders/t/dqo63pn35k2d495z/" + token + "/xxxsize",
	} {
		PerformRequest(app, http.MethodGet, route)
	}

	var levels []logrus.Level
	var prefixes []string

	for _, e := range hook.AllEntries() {
		assert.NotContains(t, e.Message, "xxxsize")

		if prefix, ok := strings.CutSuffix(e.Message, ": invalid size"); ok {
			levels = append(levels, e.Level)
			prefixes = append(prefixes, prefix)
		}
	}

	assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.DebugLevel, logrus.DebugLevel, logrus.DebugLevel, logrus.DebugLevel}, levels)
	assert.Equal(t, []string{"thumb", "thumb", albumCover, labelCover, folderCover}, prefixes)

	// The responses are unchanged: a placeholder with status 200, or 400 when downloaded.
	r := PerformRequest(app, http.MethodGet, "/api/v1/t/2cad9168fa6acc5c5c2965ddf6ec465ca42fd818/"+token+"/xxxsize")
	assert.Equal(t, http.StatusOK, r.Code)
	assert.Equal(t, photoIconSvg, r.Body.Bytes())
	r = PerformRequest(app, http.MethodGet, "/api/v1/t/2cad9168fa6acc5c5c2965ddf6ec465ca42fd818/"+token+"/xxxsize?download=1")
	assert.Equal(t, http.StatusBadRequest, r.Code)

	// A valid size is not logged as invalid; the hash matches no file, so no file is marked missing.
	hook.Reset()
	r = PerformRequest(app, http.MethodGet, "/api/v1/t/ffff9168fa6acc5c5c2965ddf6ec465ca42fd818/"+token+"/tile_500?download=1")
	assert.Equal(t, http.StatusNotFound, r.Code)

	for _, e := range hook.AllEntries() {
		assert.NotContains(t, e.Message, "invalid size")
	}
}
