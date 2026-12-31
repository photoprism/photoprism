package entity

import (
	"errors"
	"fmt"
	"time"

	gc "github.com/patrickmn/go-cache"
	"gorm.io/gorm"
)

// Keyword cache expiration times and cleanup interval.
const (
	keywordCacheDefaultExpiration = 15 * time.Minute
	keywordCacheErrorExpiration   = 5 * time.Minute
	keywordCacheCleanupInterval   = 10 * time.Minute
)

// Cache Keyword entities for faster indexing.
var keywordCache = gc.New(keywordCacheDefaultExpiration, keywordCacheCleanupInterval)

// FlushKeywordCache removes all cached Keyword entities from the cache.
func FlushKeywordCache() {
	keywordCache.Flush()
}

// FlushCachedKeyword deletes a cached Keyword entity from the cache.
func FlushCachedKeyword(m *Keyword) {
	if m == nil {
		return
	} else if m.HasID() {
		keywordCache.Delete(m.Keyword)
	}
}

// FindKeyword resolves a keyword by its normalized name, optionally consulting
// the in-memory cache before hitting the database.
func FindKeyword(keyword string, cached bool) (*Keyword, error) {
	if keyword == "" {
		return &Keyword{}, errors.New("missing keyword name")
	}

	// Return cached keyword, if found.
	if cached {
		if cacheData, ok := keywordCache.Get(keyword); ok {
			log.Tracef("keyword: cache hit for %s", keyword)

			// Get cached data.
			if result := cacheData.(*Keyword); result.HasID() {
				// Return cached entity.
				return result, nil
			} else {
				// Return cached "not found" error.
				return &Keyword{}, fmt.Errorf("keyword not found")
			}
		}
	}

	// Fetch and cache keyword.
	result := &Keyword{}

	if find := Db().First(result, "keyword = ?", keyword); errors.Is(find.Error, gorm.ErrRecordNotFound) {
		keywordCache.Set(keyword, result, keywordCacheErrorExpiration)
		return result, fmt.Errorf("keyword not found")
	} else if find.Error != nil {
		keywordCache.Set(keyword, result, keywordCacheErrorExpiration)
		return result, find.Error
	} else {
		keywordCache.SetDefault(result.Keyword, result)
	}

	return result, nil
}
