package api

import (
	"net/http/httptest"
	"os"
	"path"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestAddVideoCacheHeader(t *testing.T) {
	t.Run("Public", func(t *testing.T) {
		r := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(r)
		AddVideoCacheHeader(c, true)
		h := r.Header()
		s := h[header.CacheControl][0]
		assert.Equal(t, "public, max-age=21600, immutable", s)
	})
	t.Run("Private", func(t *testing.T) {
		r := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(r)
		AddVideoCacheHeader(c, false)
		h := r.Header()
		s := h[header.CacheControl][0]
		assert.Equal(t, "private, max-age=21600, immutable", s)
	})
	t.Run("PreviewSessionRequired", func(t *testing.T) {
		prev := entity.PreviewSessionRequired
		t.Cleanup(func() { entity.PreviewSessionRequired = prev })
		entity.PreviewSessionRequired = true

		r := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(r)
		AddVideoCacheHeader(c, true)
		assert.Equal(t, "private, max-age=21600, immutable", r.Header().Get(header.CacheControl))
	})
}

// TestCoverThumbName pins the name the cover-file flag is keyed under. The flag and the cached
// cover files share one key space per namespace and uid, so a size of this name would have the two
// resolve to the same entry.
func TestCoverThumbName(t *testing.T) {
	_, ok := thumb.Sizes[thumb.Name(coverThumbName)]
	assert.False(t, ok, "no thumbnail size may be named %s", coverThumbName)
}

func TestCachedCoverHasThumb(t *testing.T) {
	t.Run("Cached", func(t *testing.T) {
		cache := get.CoverCache()
		cache.Flush()
		calls := 0
		hasThumb := func(string) bool {
			calls++
			return true
		}
		assert.True(t, CachedCoverHasThumb(albumCover, "as6sg6bxpogaaba7", hasThumb))
		assert.True(t, CachedCoverHasThumb(albumCover, "as6sg6bxpogaaba7", hasThumb))
		assert.Equal(t, 1, calls)
	})
	t.Run("NoThumbIsNotCached", func(t *testing.T) {
		// An unknown UID must not create a cache entry, so only a positive result is cached.
		cache := get.CoverCache()
		cache.Flush()
		assert.False(t, CachedCoverHasThumb(labelCover, "ls6sg6b1wowuy3c2", func(string) bool { return false }))
		_, hit := cache.Get(CacheKey(labelCover, "ls6sg6b1wowuy3c2", coverThumbName))
		assert.False(t, hit)
		assert.True(t, CachedCoverHasThumb(labelCover, "ls6sg6b1wowuy3c2", func(string) bool { return true }))
	})
	t.Run("Invalidated", func(t *testing.T) {
		cache := get.CoverCache()
		cache.Flush()
		assert.True(t, CachedCoverHasThumb(labelCover, "ls6sg6b1wowuy3c2", func(string) bool { return true }))
		RemoveFromLabelCoverCache("ls6sg6b1wowuy3c2")
		assert.False(t, CachedCoverHasThumb(labelCover, "ls6sg6b1wowuy3c2", func(string) bool { return false }))
	})
}

func TestRemoveFromFolderCache(t *testing.T) {
	t.Run("Search", func(t *testing.T) {
		app, router, conf := NewApiTest()
		require.NoError(t, conf.CreateDirectories())
		SearchFoldersOriginals(router)
		cache := get.FolderCache()
		cache.Flush()
		t.Cleanup(cache.Flush)

		// The recursive folder list the Index page requests, with and without private content.
		for _, target := range []string{"/api/v1/folders/originals?recursive=true&public=false", "/api/v1/folders/originals/?recursive=true", "/api/v1/folders/originals?recursive=true&public=true"} {
			r := PerformRequest(app, "GET", target)
			require.Equal(t, 200, r.Code)
		}
		require.Equal(t, 2, cache.ItemCount())

		// A folder list of a subfolder is kept.
		cache.SetDefault(folderCacheKey(entity.RootOriginals, "2021", true, false, false), FoldersResponse{Root: entity.RootOriginals})

		RemoveFromFolderCache(entity.RootOriginals)

		assert.Equal(t, 1, cache.ItemCount())
		_, kept := cache.Get(folderCacheKey(entity.RootOriginals, "2021", true, false, false))
		assert.True(t, kept)
	})
	t.Run("OtherRoot", func(t *testing.T) {
		cache := get.FolderCache()
		cache.Flush()
		t.Cleanup(cache.Flush)
		key := folderCacheKey(entity.RootImport, "", true, false, false)
		cache.SetDefault(key, FoldersResponse{Root: entity.RootImport})
		RemoveFromFolderCache(entity.RootOriginals)
		_, kept := cache.Get(key)
		assert.True(t, kept)
	})
}

func TestFolderCacheKey(t *testing.T) {
	t.Run("Root", func(t *testing.T) {
		assert.Equal(t, "folder:/:true:false:false", folderCacheKey(entity.RootOriginals, "", true, false, false))
	})
	t.Run("Subfolder", func(t *testing.T) {
		assert.Equal(t, "folder:import/2021/05:false:true:true", folderCacheKey(entity.RootImport, "2021/05", false, true, true))
	})
}

func TestRemoveFromAlbumCoverCache(t *testing.T) {
	cache := get.CoverCache()
	cache.Flush()

	var album entity.Album
	if err := query.Db().Where("album_type = ? AND thumb_src = ?", entity.AlbumManual, entity.SrcAuto).First(&album).Error; err != nil {
		t.Skipf("no auto-managed manual album available: %v", err)
	}

	uid := album.AlbumUID

	for thumbName := range thumb.Sizes {
		key := CacheKey(albumCover, uid, string(thumbName))
		cache.SetDefault(key, ThumbCache{FileName: "cached-file"})
	}

	conf := get.Config()
	shareDir := path.Join(conf.ThumbCachePath(), "share")

	if err := fs.MkdirAll(shareDir); err != nil {
		t.Fatalf("mkdir %s: %v", shareDir, err)
	}

	sharePreview := path.Join(shareDir, uid+fs.ExtJpeg)

	if err := os.WriteFile(sharePreview, []byte("preview"), fs.ModeFile); err != nil {
		t.Fatalf("write %s: %v", sharePreview, err)
	}

	origThumb := album.Thumb
	origThumbSrc := album.ThumbSrc

	t.Cleanup(func() {
		_ = entity.UpdateAlbum(uid, entity.Values{"thumb": origThumb, "thumb_src": origThumbSrc})
	})

	require.NoError(t, entity.UpdateAlbum(uid, entity.Values{"thumb": "", "thumb_src": entity.SrcAuto}))

	RemoveFromAlbumCoverCache(uid)

	for thumbName := range thumb.Sizes {
		key := CacheKey(albumCover, uid, string(thumbName))
		_, ok := cache.Get(key)
		assert.False(t, ok)
	}

	_, err := os.Stat(sharePreview)
	assert.True(t, os.IsNotExist(err))

	entity.FlushAlbumCache()

	refreshed, err := query.AlbumByUID(uid)
	require.NoError(t, err)
	assert.NotEmpty(t, refreshed.Thumb)
}

func TestRemoveFromAlbumCoverCacheInvalidUID(t *testing.T) {
	cache := get.CoverCache()
	cache.Flush()

	uid := "" // empty string fails rnd.IsAlnum
	key := CacheKey(albumCover, uid, thumb.Tile500.String())
	cache.SetDefault(key, ThumbCache{FileName: "file"})

	RemoveFromAlbumCoverCache(uid)

	_, ok := cache.Get(key)
	assert.True(t, ok)
}

func TestRemoveFromAlbumCoverCacheUnknownAlbum(t *testing.T) {
	hook := photoLabelErrorLog(t)
	uid := rnd.GenerateUID(entity.AlbumUID)

	RemoveFromAlbumCoverCache(uid)

	var errs []string

	for _, entry := range hook.AllEntries() {
		if entry.Level <= logrus.ErrorLevel {
			errs = append(errs, entry.Message)
		}
	}

	assert.Equal(t, []string{"covers: album not found (find album " + uid + ")"}, errs)
}

func TestRemoveFromLabelCoverCache(t *testing.T) {
	cache := get.CoverCache()
	cache.Flush()

	uid := rnd.GenerateUID(entity.LabelUID)

	for thumbName := range thumb.Sizes {
		key := CacheKey(labelCover, uid, string(thumbName))
		cache.SetDefault(key, ThumbCache{FileName: "cached-file"})
	}

	RemoveFromLabelCoverCache(uid)

	for thumbName := range thumb.Sizes {
		key := CacheKey(labelCover, uid, string(thumbName))
		_, ok := cache.Get(key)
		assert.False(t, ok)
	}
}

func TestRemoveFromLabelCoverCacheInvalidUID(t *testing.T) {
	cache := get.CoverCache()
	cache.Flush()

	uid := ""
	key := CacheKey(labelCover, uid, thumb.Tile500.String())
	cache.SetDefault(key, ThumbCache{FileName: "file"})

	RemoveFromLabelCoverCache(uid)

	_, ok := cache.Get(key)
	assert.True(t, ok)
}
