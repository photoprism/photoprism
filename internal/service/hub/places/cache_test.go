package places

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	gc "github.com/patrickmn/go-cache"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// flushCaches removes all cached locations and search results.
func flushCaches() {
	clientCache.Flush()
	searchCache.Flush()
}

// useSearchCache replaces the search cache with an empty one for at most maxItems entries until the test ends.
func useSearchCache(t *testing.T, maxItems int) {
	t.Helper()

	prev := searchCache
	t.Cleanup(func() { searchCache = prev })
	searchCache = newCache(maxItems)
}

func TestNewCache(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		c := newCache(5)
		assert.Equal(t, 5, c.maxItems)
		assert.Equal(t, 0, c.Len())
	})
	t.Run("InvalidLimit", func(t *testing.T) {
		assert.Equal(t, 1, newCache(0).maxItems)
		assert.Equal(t, 1, newCache(-1).maxItems)
	})
	t.Run("Defaults", func(t *testing.T) {
		assert.Equal(t, LocationCacheMaxItems, clientCache.maxItems)
		assert.Equal(t, SearchCacheMaxItems, searchCache.maxItems)
	})
}

func TestCache_SetDefault(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		c := newCache(3)
		c.SetDefault("a", 1)
		v, ok := c.Get("a")
		assert.True(t, ok)
		assert.Equal(t, 1, v)
		_, ok = c.Get("b")
		assert.False(t, ok)
	})
	t.Run("Bounded", func(t *testing.T) {
		c := newCache(20)

		for i := range 100 {
			c.SetDefault(fmt.Sprintf("k%d", i), i)
			assert.LessOrEqual(t, c.Len(), 20)
		}

		v, ok := c.Get("k99")
		assert.True(t, ok)
		assert.Equal(t, 99, v)
		_, ok = c.Get("k0")
		assert.False(t, ok)
	})
	t.Run("EvictsOldest", func(t *testing.T) {
		c := newCache(10)

		for i := range 10 {
			c.SetDefault(fmt.Sprintf("k%d", i), i)
			time.Sleep(time.Millisecond)
		}

		c.SetDefault("new", 10)
		assert.Equal(t, 10, c.Len())

		_, ok := c.Get("k0")
		assert.False(t, ok)

		for i := 1; i < 10; i++ {
			_, ok = c.Get(fmt.Sprintf("k%d", i))
			assert.True(t, ok, i)
		}

		_, ok = c.Get("new")
		assert.True(t, ok)
	})
	t.Run("ReplaceWhenFull", func(t *testing.T) {
		c := newCache(3)
		c.SetDefault("a", 1)
		time.Sleep(time.Millisecond)
		c.SetDefault("b", 2)
		c.SetDefault("c", 3)
		c.SetDefault("b", 4)
		assert.Equal(t, 3, c.Len())
		v, ok := c.Get("b")
		assert.True(t, ok)
		assert.Equal(t, 4, v)
		_, ok = c.Get("a")
		assert.True(t, ok)
	})
	t.Run("Concurrent", func(t *testing.T) {
		c := newCache(50)
		var wg sync.WaitGroup

		for w := range 8 {
			wg.Go(func() {
				for i := range 100 {
					c.SetDefault(fmt.Sprintf("w%d-%d", w, i), i)
				}
			})
		}

		wg.Wait()
		assert.LessOrEqual(t, c.Len(), 50)
	})
	t.Run("RemovesExpiredFirst", func(t *testing.T) {
		c := &cache{items: gc.New(time.Hour, 0), maxItems: 10}

		for i := range 9 {
			c.items.Set(fmt.Sprintf("old%d", i), i, time.Millisecond)
		}

		c.SetDefault("keep", 1)
		time.Sleep(5 * time.Millisecond)
		c.SetDefault("new", 2)

		assert.Equal(t, 2, c.Len())
		_, ok := c.Get("keep")
		assert.True(t, ok)
		_, ok = c.Get("new")
		assert.True(t, ok)
	})
}

func TestCache_Get(t *testing.T) {
	t.Run("Found", func(t *testing.T) {
		c := newCache(3)
		c.SetDefault("a", SearchResults{{Id: "s2:a"}})
		v, ok := c.Get("a")
		require.True(t, ok)
		assert.Equal(t, SearchResults{{Id: "s2:a"}}, v)
	})
	t.Run("NotFound", func(t *testing.T) {
		v, ok := newCache(3).Get("a")
		assert.False(t, ok)
		assert.Nil(t, v)
	})
	t.Run("Expired", func(t *testing.T) {
		c := &cache{items: gc.New(time.Hour, 0), maxItems: 3}
		c.items.Set("a", 1, time.Millisecond)
		time.Sleep(5 * time.Millisecond)
		_, ok := c.Get("a")
		assert.False(t, ok)
	})
}

func TestCache_Flush(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		c := newCache(3)
		c.SetDefault("a", 1)
		c.Flush()
		assert.Equal(t, 0, c.Len())
	})
}

func TestCache_Len(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		c := newCache(3)
		assert.Equal(t, 0, c.Len())
		c.SetDefault("a", 1)
		c.SetDefault("b", 2)
		assert.Equal(t, 2, c.Len())
	})
}

func TestCache_Evict(t *testing.T) {
	t.Run("NotFull", func(t *testing.T) {
		c := newCache(10)
		c.items.SetDefault("a", 1)
		c.evict()
		assert.Equal(t, 1, c.Len())
	})
	t.Run("Full", func(t *testing.T) {
		c := newCache(30)

		for i := range 30 {
			c.items.SetDefault(fmt.Sprintf("k%d", i), i)
			time.Sleep(time.Microsecond)
		}

		c.evict()
		assert.Equal(t, 27, c.Len())

		for i := range 30 {
			_, ok := c.Get(fmt.Sprintf("k%d", i))
			assert.Equal(t, i >= 3, ok, i)
		}
	})
	t.Run("OverFull", func(t *testing.T) {
		c := newCache(10)

		for i := range 15 {
			c.items.SetDefault(fmt.Sprintf("k%d", i), i)
		}

		c.evict()
		assert.Equal(t, 9, c.Len())
	})
}

func TestSearch_CacheLimit(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}

	requests := func(q string) int {
		mu.Lock()
		defer mu.Unlock()
		return hits[q]
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		mu.Lock()
		hits[q]++
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(SearchResults{{Id: "s2:" + q, Name: q}})
	}))
	t.Cleanup(server.Close)

	prevUrls, prevRetries := SearchServiceUrls, Retries
	t.Cleanup(func() { SearchServiceUrls, Retries = prevUrls, prevRetries })
	SearchServiceUrls = []string{server.URL + "/v1/search"}
	Retries = 1

	useSearchCache(t, 10)
	locations := clientCache.Len()

	search := func(q string) {
		t.Helper()
		results, err := Search(q, "en", 1)
		require.NoError(t, err)
		require.Len(t, results, 1)
		assert.Equal(t, q, results[0].Name)
		assert.Equal(t, "s2:"+q, results[0].Id)
	}

	for i := range 25 {
		search(fmt.Sprintf("place%d", i))
		assert.LessOrEqual(t, searchCache.Len(), 10)
		time.Sleep(time.Millisecond)
	}

	assert.Equal(t, locations, clientCache.Len())

	t.Run("CachedEntry", func(t *testing.T) {
		search("place24")
		assert.Equal(t, 1, requests("place24"))
	})
	t.Run("EvictedEntry", func(t *testing.T) {
		search("place0")
		assert.Equal(t, 2, requests("place0"))
		search("place0")
		assert.Equal(t, 2, requests("place0"))
	})
}
