package get

import (
	"fmt"
	"path/filepath"
	"sync"

	gc "github.com/patrickmn/go-cache"

	"github.com/photoprism/photoprism/internal/config/ttl"
)

var onceFolderCache sync.Once

func initFolderCache() {
	services.FolderCache = gc.New(ttl.CacheCollection.Duration(), ttl.CacheCollectionCleanup.Duration())
}

// FolderCache returns the shared folder listing cache instance.
func FolderCache() *gc.Cache {
	onceFolderCache.Do(initFolderCache)

	return services.FolderCache
}

// FolderCacheKey returns the folder cache key of a folder search for the specified root, path and options.
func FolderCacheKey(rootName, path string, recursive, files, public bool) string {
	return fmt.Sprintf("folder:%s:%t:%t:%t", filepath.Join(rootName, path), recursive, files, public)
}

// FlushFolderLists removes the cached recursive folder lists of a root, with and without private content.
func FlushFolderLists(rootName string) {
	cache := FolderCache()

	for _, public := range []bool{false, true} {
		cache.Delete(FolderCacheKey(rootName, "", true, false, public))
	}
}
