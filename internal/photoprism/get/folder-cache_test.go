package get

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/internal/entity"
)

func TestFolderCacheKey(t *testing.T) {
	t.Run("Root", func(t *testing.T) {
		assert.Equal(t, "folder:/:true:false:false", FolderCacheKey(entity.RootOriginals, "", true, false, false))
	})
	t.Run("Subfolder", func(t *testing.T) {
		assert.Equal(t, "folder:import/2021/05:false:true:true", FolderCacheKey(entity.RootImport, "2021/05", false, true, true))
	})
	t.Run("TrailingSlash", func(t *testing.T) {
		assert.Equal(t, FolderCacheKey(entity.RootOriginals, "", true, false, false), FolderCacheKey(entity.RootOriginals, "/", true, false, false))
	})
}

func TestFlushFolderLists(t *testing.T) {
	cache := FolderCache()
	removed := []string{FolderCacheKey(entity.RootOriginals, "", true, false, false), FolderCacheKey(entity.RootOriginals, "", true, false, true)}
	kept := []string{FolderCacheKey(entity.RootOriginals, "2021", true, false, false), FolderCacheKey(entity.RootImport, "", true, false, false), FolderCacheKey(entity.RootOriginals, "", false, false, false)}
	for _, key := range append(removed, kept...) {
		cache.SetDefault(key, true)
	}
	t.Cleanup(func() {
		for _, key := range append(removed, kept...) {
			cache.Delete(key)
		}
	})

	FlushFolderLists(entity.RootOriginals)

	for _, key := range removed {
		_, found := cache.Get(key)
		assert.False(t, found, key)
	}
	for _, key := range kept {
		_, found := cache.Get(key)
		assert.True(t, found, key)
	}
}
