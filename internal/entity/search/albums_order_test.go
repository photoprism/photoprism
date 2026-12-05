package search

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity/sortby"
	"github.com/photoprism/photoprism/internal/form"
)

// searchAlbumOrder returns the UIDs and sort keys of an album search in result order.
func searchAlbumOrder(t *testing.T, order string, reverse bool, key func(Album) string) (uids, keys []string) {
	t.Helper()

	results, err := Albums(form.SearchAlbums{Order: order, Reverse: reverse, Count: 1000})
	require.NoError(t, err)

	for _, a := range results {
		uids = append(uids, a.AlbumUID)
		keys = append(keys, key(a))
	}

	return uids, keys
}

func TestAlbums_OrderReverse(t *testing.T) {
	cases := []struct {
		name  string
		order string
		key   func(Album) string
	}{
		{"Path", sortby.Path, func(a Album) string { return a.AlbumPath }},
		{"Category", sortby.Category, func(a Album) string { return a.AlbumCategory + "/" + a.AlbumTitle }},
	}

	for _, c := range cases {
		order, key := c.order, c.key

		t.Run(c.name, func(t *testing.T) {
			forward, keys := searchAlbumOrder(t, order, false, key)
			reverse, _ := searchAlbumOrder(t, order, true, key)

			require.Greater(t, len(slices.Compact(slices.Clone(keys))), 2)

			// The album UID ends each order, so the reverse order is the exact mirror image.
			slices.Reverse(reverse)
			assert.Equal(t, forward, reverse)
		})
	}
	t.Run("PathForward", func(t *testing.T) {
		_, keys := searchAlbumOrder(t, sortby.Path, false, func(a Album) string { return a.AlbumPath })
		assert.True(t, slices.IsSorted(keys))
	})
}
