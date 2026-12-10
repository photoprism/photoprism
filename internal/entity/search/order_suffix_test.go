package search

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
)

// orderPair names two order strings with reverse flags that must list results in the same order.
type orderPair struct {
	order   string
	reverse bool
	same    string
	sameRev bool
}

// photoOrderPairs covers the direction suffixes, the legacy aliases and the reverse flag.
var photoOrderPairs = []orderPair{
	{"newest", false, "newest-asc", false},
	{"newest", true, "newest-desc", false},
	{"oldest", false, "newest-desc", false},
	{"oldest", true, "newest-asc", false},
	{"newest-asc", true, "newest", false},
	{"newest-desc", true, "oldest", false},
	{"added", false, "added-asc", false},
	{"added", true, "added-desc", false},
	{"title", false, "title-asc", false},
	{"title", true, "title-desc", false},
	{"name", true, "name-desc", false},
	{"size", true, "size-asc", false},
	{"duration", false, "duration-desc", false},
	{"edited", true, "edited-desc", false},
	{"relevance", true, "relevance-asc", false},
	{"", false, "added-asc", false},
}

func TestPhotos_OrderSuffix(t *testing.T) {
	for _, p := range photoOrderPairs {
		t.Run(p.order+"/"+p.same, func(t *testing.T) {
			want := searchPhotoOrder(t, p.order, p.reverse, false)
			got := searchPhotoOrder(t, p.same, p.sameRev, false)
			assert.Equal(t, want, got)
		})
	}
	t.Run("KeyFilters", func(t *testing.T) {
		// Filters that depend on the key, e.g. primary files only for similar, ignore the suffix.
		for _, key := range []string{"similar", "random", "size", "archived", "edited"} {
			for _, suffix := range []string{"-asc", "-desc"} {
				want, got := searchPhotoOrder(t, key, false, false), searchPhotoOrder(t, key+suffix, false, false)
				assert.ElementsMatch(t, want, got, key+suffix)
			}
		}
	})
	t.Run("DirectionsDiffer", func(t *testing.T) {
		assert.NotEqual(t, searchPhotoOrder(t, "newest-asc", false, false), searchPhotoOrder(t, "newest-desc", false, false))
		assert.NotEqual(t, searchPhotoOrder(t, "title-asc", false, false), searchPhotoOrder(t, "title-desc", false, false))
		assert.NotEqual(t, searchPhotoOrder(t, "relevance-asc", false, false), searchPhotoOrder(t, "relevance-desc", false, false))
	})
	t.Run("RelevanceWithLabel", func(t *testing.T) {
		// A label filter adds the label uncertainty to the relevance order; the default lists the best quality first.
		quality := func(order string) (result []int) {
			photos, _, err := Photos(form.SearchPhotos{Label: "landscape", Order: order, Count: 1000})
			require.NoError(t, err)

			for _, p := range photos {
				result = append(result, p.PhotoQuality)
			}

			return result
		}

		natural, reversed := quality("relevance"), quality("relevance-asc")
		require.Greater(t, len(slices.Compact(slices.Sorted(slices.Values(natural)))), 1)
		assert.True(t, slices.IsSortedFunc(natural, func(a, b int) int { return b - a }), "%v", natural)
		assert.True(t, slices.IsSorted(reversed), "%v", reversed)
		assert.Equal(t, natural, quality("relevance-desc"))
	})
}

func TestPhotos_OrderAlbumFilter(t *testing.T) {
	album := entity.AlbumFixtures.Get("christmas2030")
	require.NotEmpty(t, album.AlbumUID)

	search := func(order string) []string {
		photos, _, err := Photos(form.SearchPhotos{Album: album.AlbumUID, Order: order, Count: 1000})
		require.NoError(t, err)
		require.NotEmpty(t, photos)

		uids := make([]string, len(photos))

		for i, p := range photos {
			uids[i] = p.PhotoUID + "/" + p.FileUID
		}

		return uids
	}

	for legacy, canonical := range map[string]string{
		"": "added-asc", "newest": "newest-asc", "oldest": "newest-desc", "added": "added-asc",
		"title": "title-asc", "name": "name-asc", "size": "size-desc", "duration": "duration-desc",
		"relevance": "relevance-desc",
	} {
		t.Run(legacy+"/"+canonical, func(t *testing.T) {
			assert.Equal(t, search(legacy), search(canonical))
		})
	}
}

func TestAlbums_OrderSuffix(t *testing.T) {
	titles := func(albumType, order string, reverse bool) []string {
		results, err := Albums(form.SearchAlbums{Type: albumType, Order: order, Reverse: reverse, Count: 1000})
		require.NoError(t, err)

		var keys []string

		for _, a := range results {
			keys = append(keys, a.AlbumUID)
		}

		return keys
	}

	pairs := []orderPair{
		{"oldest", false, "newest-desc", false},
		{"oldest", true, "newest-asc", false},
		{"newest", true, "newest-desc", false},
		{"name", false, "name-asc", false},
		{"name", true, "name-desc", false},
		{"favorites", true, "favorites-asc", false},
		{"place", true, "place-desc", false},
		{"added", true, "added-desc", false},
		{"edited", false, "edited-asc", false},
		{"count", true, "count-asc", false},
		{"name-asc", true, "name", false},
	}

	for _, albumType := range []string{entity.AlbumManual, entity.AlbumFolder, entity.AlbumMoment, entity.AlbumState, entity.AlbumMonth} {
		for _, p := range pairs {
			t.Run(albumType+"/"+p.order+"/"+p.same, func(t *testing.T) {
				want := titles(albumType, p.order, p.reverse)
				require.NotEmpty(t, want)
				assert.Equal(t, want, titles(albumType, p.same, p.sameRev))
			})
		}
	}
	t.Run("NameReverse", func(t *testing.T) {
		names := func(order string) (keys []string) {
			results, err := Albums(form.SearchAlbums{Type: entity.AlbumManual, Order: order, Count: 1000})
			require.NoError(t, err)

			for _, a := range results {
				keys = append(keys, a.AlbumTitle)
			}

			return keys
		}

		assert.Equal(t, names("name_reverse"), names("name-desc"))
		assert.NotEqual(t, names("name-asc"), names("name-desc"))
	})
}

func TestLabels_OrderSuffix(t *testing.T) {
	slugs := func(order string, reverse bool) (keys []string) {
		results, err := Labels(form.SearchLabels{Order: order, Reverse: reverse, Count: 1000})
		require.NoError(t, err)

		for _, l := range results {
			keys = append(keys, l.LabelUID)
		}

		return keys
	}

	for _, p := range []orderPair{
		{"slug", false, "slug-asc", false},
		{"slug", true, "slug-desc", false},
		{"count", true, "count-asc", false},
		{"relevance", true, "relevance-asc", false},
		{"slug-desc", true, "slug", true},
	} {
		t.Run(p.order+"/"+p.same, func(t *testing.T) {
			want := slugs(p.order, p.reverse)
			require.NotEmpty(t, want)
			assert.Equal(t, want, slugs(p.same, p.sameRev))
		})
	}
	t.Run("DirectionsDiffer", func(t *testing.T) {
		assert.NotEqual(t, slugs("slug-asc", false), slugs("slug-desc", false))
		assert.NotEqual(t, slugs("relevance-asc", false), slugs("relevance-desc", false))
	})
}
