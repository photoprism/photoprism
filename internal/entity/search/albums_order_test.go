package search

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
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

// overviewOrder describes an option of an overview's sort menu: the primary sort key of an album, whether larger
// keys come first, and which albums stay last in both directions.
type overviewOrder struct {
	order string
	desc  bool
	text  bool
	key   func(Album) string
	last  func(Album) bool
}

// albumOverviewOrders lists the options of each overview's sort menu, as albumOptions in common/sort.js offers them.
var albumOverviewOrders = map[string][]overviewOrder{}

func init() {
	name := overviewOrder{sortby.Name, false, true, func(a Album) string { return a.AlbumTitle }, nil}
	path := overviewOrder{sortby.Name, false, false, func(a Album) string { return a.AlbumPath }, nil}
	favorites := overviewOrder{sortby.Favorites, true, false, func(a Album) string { return fmt.Sprint(a.AlbumFavorite) }, nil}
	newest := overviewOrder{sortby.Newest, true, false, func(a Album) string {
		return fmt.Sprintf("%04d%02d%02d", a.AlbumYear, a.AlbumMonth, a.AlbumDay)
	}, func(a Album) bool { return a.AlbumYear == 0 }}
	place := overviewOrder{sortby.Place, false, true, func(a Album) string { return a.AlbumLocation }, func(a Album) bool { return a.AlbumLocation == "" }}
	added := overviewOrder{sortby.Added, true, false, func(a Album) string { return a.AlbumUID }, nil}
	edited := overviewOrder{sortby.Edited, true, false, func(a Album) string { return fmt.Sprintf("%020d", a.UpdatedAt.UnixNano()) }, nil}

	albumOverviewOrders[entity.AlbumManual] = []overviewOrder{name, favorites, place, added, edited}
	albumOverviewOrders[entity.AlbumFolder] = []overviewOrder{path, favorites, newest, place, added}
	albumOverviewOrders[entity.AlbumState] = []overviewOrder{name, favorites, place, added}
	albumOverviewOrders[entity.AlbumMoment] = []overviewOrder{name, favorites, newest, place, added}
	albumOverviewOrders[entity.AlbumMonth] = []overviewOrder{name, favorites, newest, place, added}
}

// createdOverviewAlbums holds the albums addOverviewAlbums created, by type.
var createdOverviewAlbums = map[string][]Album{}

// addOverviewAlbums creates two albums of a type with distinct titles, paths, dates, locations and favorite flags,
// so every overview order has keys to compare, and removes them when the test ends.
func addOverviewAlbums(t *testing.T, albumType string) {
	t.Helper()

	for i, v := range []struct {
		title, path, location string
		year, month, day      int
		favorite              bool
	}{
		{"Zz Overview Order", "zz-overview-order", "Aachen", 1999, 3, 4, true},
		{"Aa Overview Order", "aa-overview-order", "Zwickau", 2031, 9, 1, false},
	} {
		a := entity.NewAlbum(v.title, albumType)
		a.AlbumPath = fmt.Sprintf("%s-%d", v.path, i)

		// The folder overview lists only folders that contain pictures.
		if albumType == entity.AlbumFolder {
			a.AlbumPath = []string{"2016/11", "2018/11"}[i]
		}
		a.AlbumLocation = v.location
		a.AlbumYear, a.AlbumMonth, a.AlbumDay = v.year, v.month, v.day
		a.AlbumFavorite = v.favorite
		a.AlbumFilter = "public:true"
		require.NoError(t, a.Create())
		t.Cleanup(func() { _ = a.DeletePermanently() })
		createdOverviewAlbums[albumType] = append(createdOverviewAlbums[albumType], Album{AlbumUID: a.AlbumUID, AlbumTitle: a.AlbumTitle, AlbumPath: a.AlbumPath, AlbumLocation: a.AlbumLocation})
	}
}

func TestAlbums_OverviewOrderMatrix(t *testing.T) {
	t.Cleanup(func() { clear(createdOverviewAlbums) })

	for _, albumType := range []string{entity.AlbumManual, entity.AlbumFolder, entity.AlbumState, entity.AlbumMoment, entity.AlbumMonth} {
		addOverviewAlbums(t, albumType)

		for _, o := range albumOverviewOrders[albumType] {
			t.Run(albumType+"/"+o.order, func(t *testing.T) {
				// keys returns the primary keys of the albums in result order, and the UIDs that stay last.
				keys := func(order string) (result []string, last []string) {
					albums, err := Albums(form.SearchAlbums{Type: albumType, Order: order, Count: 1000})
					require.NoError(t, err, order)
					require.Greater(t, len(albums), 1, order)

					for _, a := range albums {
						if o.last != nil && o.last(a) {
							last = append(last, a.AlbumUID)
						} else {
							require.Empty(t, last, "%s: albums that stay last come after all others", order)
							result = append(result, o.key(a))
						}
					}

					return result, last
				}

				natural, naturalLast := keys(o.order)
				reversed, reversedLast := keys(sortby.Canonical(o.order, true))

				require.NotEmpty(t, natural)
				assert.ElementsMatch(t, naturalLast, reversedLast)

				// The order the option describes, ascending or descending by its primary key.
				if comparesLikeGo(o.text) {
					sorted := slices.Clone(natural)
					slices.Sort(sorted)

					if o.desc {
						slices.Reverse(sorted)
					}

					assert.Equal(t, sorted, natural, "%s %s", albumType, o.order)
				}

				// The reverse lists the same primary keys mirrored.
				slices.Reverse(reversed)
				assert.Equal(t, natural, reversed, "%s %s reversed", albumType, o.order)

				// The created albums sort the same in every collation, so their order is checked everywhere; the mirror check covers the reverse.
				if o.text {
					first, second := o.key(createdOverviewAlbums[albumType][0]), o.key(createdOverviewAlbums[albumType][1])
					if first > second {
						first, second = second, first
					}
					assert.Less(t, slices.Index(natural, first), slices.Index(natural, second), "%s %s created albums", albumType, o.order)
				}
			})
		}
	}
}
