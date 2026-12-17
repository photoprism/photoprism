package places

import (
	"cmp"
	"slices"
	"sync"
	"time"

	gc "github.com/patrickmn/go-cache"
)

// Cache expiration and size limits.
const (
	CacheExpiration       = 4 * time.Hour
	CacheCleanupInterval  = 10 * time.Minute
	LocationCacheMaxItems = 10000
	SearchCacheMaxItems   = 1000
)

var (
	clientCache = newCache(LocationCacheMaxItems)
	searchCache = newCache(SearchCacheMaxItems)
)

// cache is an expiring in-memory cache that holds at most maxItems entries.
type cache struct {
	items    *gc.Cache
	mu       sync.Mutex
	maxItems int
}

// newCache returns a cache for at most maxItems entries that expire after CacheExpiration.
func newCache(maxItems int) *cache {
	return &cache{
		items:    gc.New(CacheExpiration, CacheCleanupInterval),
		maxItems: max(maxItems, 1),
	}
}

// Get returns the cached value for key and whether it was found and has not expired.
func (c *cache) Get(key string) (any, bool) {
	return c.items.Get(key)
}

// SetDefault caches value for key until CacheExpiration, evicting entries first if the cache is full.
func (c *cache) SetDefault(key string, value any) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, found := c.items.Get(key); !found && c.items.ItemCount() >= c.maxItems {
		c.evict()
	}

	c.items.SetDefault(key, value)
}

// Len returns the number of cached entries, including expired entries that have not been removed yet.
func (c *cache) Len() int {
	return c.items.ItemCount()
}

// Flush removes all entries.
func (c *cache) Flush() {
	c.items.Flush()
}

// evict removes the expired entries and, if the cache is still full, the oldest entries down to nine tenths of
// its capacity. All entries share the same lifetime, so the earliest expiring ones are the oldest. The caller holds mu.
func (c *cache) evict() {
	c.items.DeleteExpired()

	count := c.items.ItemCount()

	if count < c.maxItems {
		return
	}

	type entry struct {
		key     string
		expires int64
	}

	items := c.items.Items()
	entries := make([]entry, 0, len(items))

	for key, item := range items {
		entries = append(entries, entry{key: key, expires: item.Expiration})
	}

	slices.SortFunc(entries, func(a, b entry) int {
		return cmp.Compare(a.expires, b.expires)
	})

	n := min(count-c.maxItems+max(c.maxItems/10, 1), len(entries))

	for _, e := range entries[:n] {
		c.items.Delete(e.key)
	}
}
