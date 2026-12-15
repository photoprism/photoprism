package get

import (
	"fmt"
	"path/filepath"
	"strings"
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

// FlushFolderLists removes the cached folder lists of a root and its subfolders, recursive or not, and with
// and without private content.
func FlushFolderLists(rootName string) {
	cache := FolderCache()
	root := filepath.Join(rootName, "")
	// Keys start with the root, followed by the options or a subfolder, see FolderCacheKey.
	rootKey, subKey := "folder:"+root+":", "folder:"+strings.TrimSuffix(root, "/")+"/"

	for key := range cache.Items() {
		if strings.HasPrefix(key, rootKey) || strings.HasPrefix(key, subKey) {
			cache.Delete(key)
		}
	}
}
