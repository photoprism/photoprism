package api

import (
	"image"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCoverSize(t *testing.T) {
	t.Run("Fit", func(t *testing.T) {
		assert.Equal(t, thumb.Fit720, coverSize(thumb.Sizes[thumb.Fit15360]).Name)
		assert.Equal(t, thumb.Fit720, coverSize(thumb.Sizes[thumb.Fit1920]).Name)
		assert.Equal(t, thumb.Fit720, coverSize(thumb.Sizes[thumb.Fit720]).Name)
	})
	t.Run("Tile", func(t *testing.T) {
		// A square request must stay square rather than turn into a fitted image.
		assert.Equal(t, thumb.Tile500, coverSize(thumb.Sizes[thumb.Tile1080]).Name)
		assert.Equal(t, thumb.Tile500, coverSize(thumb.Sizes[thumb.Tile500]).Name)
		assert.Equal(t, thumb.Tile224, coverSize(thumb.Sizes[thumb.Tile224]).Name)
	})
	t.Run("Cover", func(t *testing.T) {
		// The label and folder endpoints cap the cover size like any other cropped size.
		assert.Equal(t, thumb.Tile500, coverSize(thumb.SizeCover).Name)
	})
	t.Run("NeverUncached", func(t *testing.T) {
		// The cap relies on the pre-cached size never being configurable below fit_720.
		cached, onDemand := thumb.SizeCached, thumb.SizeOnDemand
		thumb.SizeCached, thumb.SizeOnDemand = thumb.SizeFit720.Width, thumb.SizeFit720.Width
		t.Cleanup(func() { thumb.SizeCached, thumb.SizeOnDemand = cached, onDemand })

		for name, size := range thumb.Sizes {
			assert.False(t, coverSize(size).Uncached(), "%s", name)
			assert.False(t, coverSize(size).ExceedsLimit(), "%s", name)
		}
	})
}

// TestAlbumCover checks cover responses, cache headers, and fixture restoration.
func TestAlbumCover(t *testing.T) {
	t.Run("InvalidType", func(t *testing.T) {
		app, router, conf := NewApiTest()
		AlbumCover(router)
		r := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba7/t/"+conf.PreviewToken()+"/xxx")

		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("AlbumContainsNoPhotosBecauseIsNotExisting", func(t *testing.T) {
		app, router, conf := NewApiTest()
		AlbumCover(router)
		r := PerformRequest(app, "GET", "/api/v1/albums/987-986435/t/"+conf.PreviewToken()+"/tile_500")
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("AlbumCouldNotFindOriginal", func(t *testing.T) {
		app, router, conf := NewApiTest()
		// Cleared so that the request reaches the cover query, since a cover file assigned by
		// another test would answer with the generic icon before it gets there.
		SetTestCoverFile(t, &entity.Album{}, "album_uid = ?", "as6sg6bxpogaaba9", "")
		AlbumCover(router)
		r := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba9/t/"+conf.PreviewToken()+"/tile_500")
		assert.Equal(t, http.StatusOK, r.Code)
		testentity.CleanupTestSaveFiles(t, "bridge2.jpg")
		assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"))
		// An icon returned because something was missing must not be cached, unlike the one an
		// assigned cover file returns.
		assert.Empty(t, r.Header().Get("Cache-Control"))
	})
	t.Run("InvalidToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)
		AlbumCover(router)
		r := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba8/t/xxx/tile_500")
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("SizeExceedsLimit", func(t *testing.T) {
		app, router, conf := NewApiTest()
		SetTestThumbUncached(t, true)
		SetTestCoverFile(t, &entity.Album{}, "album_uid = ?", "as6sg6bxpogaaba8", "")
		original := CreateTestAlbumCover(t, "as6sg6bxpogaaba8", "2023/11/IMG_57.jpg")
		AlbumCover(router)
		r := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba8/t/"+conf.PreviewToken()+"/fit_15360")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"))
		assert.NotEqual(t, original, r.Body.Bytes())
	})
	t.Run("SizeExceedsLimitAtDefaults", func(t *testing.T) {
		// Matches a stock install, where on-demand rendering is disabled and the cover is
		// therefore served from the thumbnail that indexing pre-generated.
		app, router, conf := NewApiTest()
		SetTestCoverFile(t, &entity.Album{}, "album_uid = ?", "as6sg6bxpogaaba8", "")
		original := CreateTestAlbumCover(t, "as6sg6bxpogaaba8", "2023/11/IMG_57.jpg")
		f, err := query.AlbumCoverByUID("as6sg6bxpogaaba8", conf.Settings().Features.Private)
		if err != nil {
			t.Fatal(err)
		}
		CreateTestThumb(t, photoprism.FileName(f.FileRoot, f.FileName), f.FileHash, thumb.SizeFit720)
		AlbumCover(router)
		r := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba8/t/"+conf.PreviewToken()+"/fit_15360")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"))
		assert.NotEqual(t, original, r.Body.Bytes())
	})
	t.Run("LimitsSize", func(t *testing.T) {
		app, router, conf := NewApiTest()
		SetTestThumbUncached(t, true)
		SetTestCoverFile(t, &entity.Album{}, "album_uid = ?", "as6sg6bxpogaaba8", "")
		CreateTestAlbumCover(t, "as6sg6bxpogaaba8", "2023/11/IMG_57.jpg")
		AlbumCover(router)
		small := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba8/t/"+conf.PreviewToken()+"/fit_720")
		for _, size := range []string{"fit_1280", "fit_1920"} {
			large := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba8/t/"+conf.PreviewToken()+"/"+size)
			assert.Equal(t, http.StatusOK, large.Code)
			assert.Equal(t, "image/jpeg", large.Header().Get("Content-Type"))
			assert.Equal(t, small.Body.Bytes(), large.Body.Bytes(), size)
		}
	})
	t.Run("ServedInline", func(t *testing.T) {
		// Cover responses are always inline.
		app, router, conf := NewApiTest()
		SetTestThumbUncached(t, true)
		SetTestCoverFile(t, &entity.Album{}, "album_uid = ?", "as6sg6bxpogaaba8", "")
		CreateTestAlbumCover(t, "as6sg6bxpogaaba8", "2023/11/IMG_57.jpg")
		AlbumCover(router)
		// Repeated so that the cache hit is covered as well as the render path.
		for range 2 {
			r := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba8/t/"+conf.PreviewToken()+"/tile_500?download=1&name=original")
			assert.Equal(t, http.StatusOK, r.Code)
			assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"))
			assert.Empty(t, r.Header().Get("Content-Disposition"))
		}
	})
	t.Run("HasCoverFile", func(t *testing.T) {
		app, router, conf := NewApiTest()
		SetTestThumbUncached(t, true)
		original := CreateTestAlbumCover(t, "as6sg6bxpogaaba8", "2023/11/IMG_57.jpg")
		// The flag requires the cover file to still resolve, and another test may have flagged
		// that fixture as missing on its way out.
		CreateTestFileOriginal(t, "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818")
		SetTestCoverFile(t, &entity.Album{}, "album_uid = ?", "as6sg6bxpogaaba8", "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818")
		AlbumCover(router)
		r := PerformRequest(app, "GET", "/api/v1/albums/as6sg6bxpogaaba8/t/"+conf.PreviewToken()+"/tile_500")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"))
		// The one icon response clients may cache, since it is chosen from the index rather than
		// returned because something was missing.
		assert.Equal(t, "private, max-age=3600", r.Header().Get("Cache-Control"))
		assert.NotEqual(t, original, r.Body.Bytes())
	})
	t.Run("NullCoverFileRestored", func(t *testing.T) {
		album := entity.NewAlbum("Null Cover "+rnd.Base36(6), entity.AlbumManual)
		if err := album.Create(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = entity.UnscopedDb().Unscoped().Delete(album).Error })
		if err := entity.Db().Exec("UPDATE albums SET thumb = NULL WHERE album_uid = ?", album.AlbumUID).Error; err != nil {
			t.Fatal(err)
		}
		var count int64
		if err := entity.Db().Model(&entity.Album{}).
			Where("album_uid = ? AND thumb IS NULL", album.AlbumUID).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		assert.EqualValues(t, 1, count)

		const hash = "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"
		t.Run("SetAndRestore", func(t *testing.T) {
			SetTestCoverFile(t, &entity.Album{}, "album_uid = ?", album.AlbumUID, hash)
			var updated entity.Album
			if err := entity.Db().Where("album_uid = ?", album.AlbumUID).First(&updated).Error; err != nil {
				t.Fatal(err)
			}
			assert.Equal(t, hash, updated.Thumb)
		})

		count = 0
		if err := entity.Db().Model(&entity.Album{}).
			Where("album_uid = ? AND thumb IS NULL", album.AlbumUID).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		assert.EqualValues(t, 1, count)
	})
}

// TestAlbumCover_Cover checks the cover size for albums without a cover file, its placeholder, and that the
// other sizes are still capped.
func TestAlbumCover_Cover(t *testing.T) {
	const uid = "as6sg6bxpogaaba8"

	app, router, conf := NewApiTest()
	AlbumCover(router)
	url := "/api/v1/albums/" + uid + "/t/" + conf.PreviewToken() + "/"
	SetTestThumbSizes(t, thumb.SizeFit1920.Width, thumb.SizeFit7680.Width)
	SetTestCoverFile(t, &entity.Album{}, "album_uid = ?", uid, "")
	original := CreateTestAlbumCover(t, uid, "2023/11/IMG_57.jpg")
	f, err := query.AlbumCoverByUID(uid, conf.Settings().Features.Private)
	require.NoError(t, err)
	// The fixture is stored as a portrait (orientation 6), which its 1024 x 768 original then shows.
	SetTestFileBounds(t, f.FileHash, 768, 1024)
	fileName := photoprism.FileName(f.FileRoot, f.FileName)

	t.Run("FromOriginal", func(t *testing.T) {
		setTestCachePath(t)
		SetTestThumbUncached(t, true)
		get.CoverCache().Flush()

		// Repeated so that the cache hit is covered as well as the render path.
		for range 2 {
			r := PerformRequest(app, http.MethodGet, url+"cover")
			assert.Equal(t, image.Rect(0, 0, 768, 256), decodeTestCover(t, r))
			assert.NotEqual(t, original, r.Body.Bytes())
			assert.Equal(t, "private, max-age=3600", r.Header().Get("Cache-Control"))
		}
	})
	t.Run("UncachedDisabled", func(t *testing.T) {
		setTestCachePath(t)
		SetTestThumbUncached(t, false)
		get.CoverCache().Flush()
		CreateTestThumb(t, fileName, f.FileHash, thumb.SizeFit720)

		assert.Equal(t, image.Rect(0, 0, 720, 240), decodeTestCover(t, PerformRequest(app, http.MethodGet, url+"cover")))
	})
	t.Run("OtherSizesUnchanged", func(t *testing.T) {
		cachePath := setTestCachePath(t)
		SetTestThumbUncached(t, false)
		get.CoverCache().Flush()
		CreateTestThumb(t, fileName, f.FileHash, thumb.SizeFit720)
		CreateTestThumb(t, fileName, f.FileHash, thumb.SizeTile500)

		for _, size := range []thumb.Size{thumb.SizeTile500, thumb.SizeFit720} {
			cached, err := size.FromCache(fileName, f.FileHash, cachePath)
			require.NoError(t, err)
			data, err := os.ReadFile(cached) //nolint:gosec // test cache file
			require.NoError(t, err)

			r := PerformRequest(app, http.MethodGet, url+size.Name.String())
			assert.Equal(t, http.StatusOK, r.Code)
			assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"))
			assert.Equal(t, data, r.Body.Bytes(), size.Name)
		}

		// Larger and optional sizes are still capped.
		for capped, sizes := range map[thumb.Name][]string{thumb.Fit720: {"fit_1280", "fit_1600"}, thumb.Tile500: {"tile_1080"}} {
			expected := PerformRequest(app, http.MethodGet, url+capped.String())
			for _, size := range sizes {
				r := PerformRequest(app, http.MethodGet, url+size)
				assert.Equal(t, "image/jpeg", r.Header().Get("Content-Type"), size)
				assert.Equal(t, expected.Body.Bytes(), r.Body.Bytes(), size)
			}
		}
	})
	t.Run("HasCoverFile", func(t *testing.T) {
		SetTestThumbUncached(t, true)
		CreateTestFileOriginal(t, "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818")
		SetTestCoverFile(t, &entity.Album{}, "album_uid = ?", uid, "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818")

		r := PerformRequest(app, http.MethodGet, url+"cover")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "image/svg+xml", r.Header().Get("Content-Type"))
		assert.Equal(t, coverIconSvg, r.Body.Bytes())
	})
	t.Run("NoPictures", func(t *testing.T) {
		r := PerformRequest(app, http.MethodGet, "/api/v1/albums/987-986435/t/"+conf.PreviewToken()+"/cover")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, coverIconSvg, r.Body.Bytes())

		r = PerformRequest(app, http.MethodGet, "/api/v1/albums/987-986435/t/"+conf.PreviewToken()+"/tile_500")
		assert.Equal(t, albumIconSvg, r.Body.Bytes())
	})
	t.Run("InvalidToken", func(t *testing.T) {
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		r := PerformRequest(app, http.MethodGet, "/api/v1/albums/"+uid+"/t/xxx/cover")
		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.Equal(t, coverIconSvg, r.Body.Bytes())
	})
	t.Run("NotCached", func(t *testing.T) {
		setTestCachePath(t)
		SetTestThumbUncached(t, false)
		get.CoverCache().Flush()

		r := PerformRequest(app, http.MethodGet, url+"cover")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, coverIconSvg, r.Body.Bytes())
	})
	t.Run("CachedFileMissing", func(t *testing.T) {
		get.CoverCache().Flush()
		get.CoverCache().SetDefault(CacheKey(albumCover, uid, string(thumb.Cover)), ThumbCache{FileName: filepath.Join(t.TempDir(), "missing.webp")})
		t.Cleanup(get.CoverCache().Flush)

		r := PerformRequest(app, http.MethodGet, url+"cover")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, coverIconSvg, r.Body.Bytes())
	})
	t.Run("RenderFailed", func(t *testing.T) {
		setTestCachePath(t)
		SetTestThumbUncached(t, true)
		get.CoverCache().Flush()
		data, err := os.ReadFile(fileName) //nolint:gosec // test original
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(fileName, []byte("not an image"), fs.ModeFile))
		t.Cleanup(func() { _ = os.WriteFile(fileName, data, fs.ModeFile) }) //nolint:gosec // test original

		r := PerformRequest(app, http.MethodGet, url+"cover")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, coverIconSvg, r.Body.Bytes())
	})
	t.Run("OriginalMissing", func(t *testing.T) {
		get.CoverCache().Flush()
		data, err := os.ReadFile(fileName) //nolint:gosec // test original
		require.NoError(t, err)
		require.NoError(t, os.Remove(fileName))
		t.Cleanup(func() {
			_ = os.WriteFile(fileName, data, fs.ModeFile) //nolint:gosec // test original
			_ = entity.UnscopedDb().Model(&entity.File{}).Where("file_hash = ?", f.FileHash).Update("file_missing", false).Error
		})

		r := PerformRequest(app, http.MethodGet, url+"cover")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, coverIconSvg, r.Body.Bytes())
	})
}
