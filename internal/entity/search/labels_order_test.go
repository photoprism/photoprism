package search

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity/sortby"
	"github.com/photoprism/photoprism/internal/form"
)

// labelOrderKeys returns the sort keys of a label search in result order.
func labelOrderKeys(t *testing.T, order string, reverse bool) (keys []string) {
	t.Helper()

	results, err := Labels(form.SearchLabels{Order: order, Reverse: reverse, Count: 1000})
	require.NoError(t, err)

	for _, l := range results {
		keys = append(keys, fmt.Sprintf("%t/%d/%d/%s", l.LabelFavorite, l.LabelPriority, l.PhotoCount, l.CustomSlug))
	}

	return keys
}

func TestLabels_OrderReverse(t *testing.T) {
	cases := []struct {
		name  string
		order string
	}{
		{"Default", ""},
		{"Count", sortby.Count},
		{"Slug", sortby.Slug},
	}

	for _, c := range cases {
		order := c.order

		t.Run(c.name, func(t *testing.T) {
			forward := labelOrderKeys(t, order, false)
			reverse := labelOrderKeys(t, order, true)

			require.Greater(t, len(forward), 2)
			assert.NotEqual(t, forward, reverse)

			slices.Reverse(reverse)
			assert.Equal(t, forward, reverse)
		})
	}
	t.Run("Forward", func(t *testing.T) {
		search := func(order string) []Label {
			results, err := Labels(form.SearchLabels{Order: order, Count: 1000})
			require.NoError(t, err)
			require.Greater(t, len(results), 2)
			return results
		}

		assert.True(t, slices.IsSortedFunc(search(sortby.Slug), func(a, b Label) int { return strings.Compare(a.CustomSlug, b.CustomSlug) }))
		assert.True(t, slices.IsSortedFunc(search(sortby.Count), func(a, b Label) int { return b.PhotoCount - a.PhotoCount }))
		assert.True(t, slices.IsSortedFunc(search(""), func(a, b Label) int {
			if a.LabelFavorite == b.LabelFavorite {
				return b.LabelPriority - a.LabelPriority
			}

			if a.LabelFavorite {
				return -1
			}

			return 1
		}))
	})
}
