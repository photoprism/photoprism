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
	"github.com/photoprism/photoprism/pkg/dsn"
)

// albumPhotoOrderKeys lists the orders the album and settings forms offer (albumPhotoOptions in common/sort.js),
// with the sort key of a result row, whether larger keys come first in the order the option describes, and whether
// the key is a text column whose collation only SQLite compares like Go (bytewise).
var albumPhotoOrderKeys = []struct {
	order string
	desc  bool
	text  bool
	key   func(Photo) string
}{
	// Offsets the Unix time, so taken-at times before 1970 sort as strings too.
	{sortby.Newest, true, false, func(p Photo) string { return fmt.Sprintf("%020d", p.TakenAt.Unix()+1e15) }},
	{sortby.Added, true, false, func(p Photo) string { return fmt.Sprintf("%020d", p.ID) }},
	{sortby.Title, false, true, func(p Photo) string { return p.PhotoTitle }},
	{sortby.Name, false, false, func(p Photo) string { return p.PhotoPath + "\x00" + p.PhotoName }},
	{sortby.Size, true, false, func(p Photo) string { return fmt.Sprintf("%020d", p.FileSize) }},
	{sortby.Duration, true, false, func(p Photo) string { return fmt.Sprintf("%020d", p.PhotoDuration) }},
	{sortby.Relevance, true, false, func(p Photo) string { return fmt.Sprintf("%020d", p.PhotoQuality) }},
}

// comparesLikeGo reports whether the test database sorts a column of the given kind like slices.Sort: binary
// columns (VARBINARY, or COLLATE "C" on PostgreSQL) everywhere, text columns on SQLite only.
func comparesLikeGo(text bool) bool {
	return !text || testDialect() == dsn.DialectSQLite
}

// albumScopes returns the UIDs of the albums of a type, adding a month album for November 2016, since no month
// fixture has two pictures.
func albumScopes(t *testing.T, albumType string) (uids []string) {
	t.Helper()

	var albums []entity.Album
	require.NoError(t, entity.UnscopedDb().Where("album_type = ? AND deleted_at IS NULL", albumType).Find(&albums).Error)

	for _, a := range albums {
		uids = append(uids, a.AlbumUID)
	}

	if albumType == entity.AlbumMonth {
		m := entity.NewMonthAlbum("November 2016", "2016-11", 2016, 11)
		require.NoError(t, m.Create())
		t.Cleanup(func() { _ = m.DeletePermanently() })
		uids = append(uids, m.AlbumUID)
	}

	return uids
}

// photoIDs returns the distinct photo IDs of search results in ascending order.
func photoIDs(photos PhotoResults) []uint {
	ids := make([]uint, 0, len(photos))

	for _, p := range photos {
		ids = append(ids, p.ID)
	}

	slices.Sort(ids)

	return slices.Compact(ids)
}

func TestPhotos_AlbumOrderMatrix(t *testing.T) {
	for _, albumType := range []string{entity.AlbumManual, entity.AlbumFolder, entity.AlbumMoment, entity.AlbumState, entity.AlbumMonth} {
		scopes := albumScopes(t, albumType)

		for _, o := range albumPhotoOrderKeys {
			t.Run(albumType+"/"+o.order, func(t *testing.T) {
				// search lists the pictures of an album, one row per file unless merged as on the album page.
				search := func(uid, order string, merged bool) PhotoResults {
					photos, _, err := Photos(form.SearchPhotos{Scope: uid, Order: order, Merged: merged, Count: 1000})
					require.NoError(t, err, "%s %s", uid, order)
					return photos
				}

				// keysOf returns the sort keys of result rows.
				keysOf := func(photos PhotoResults) []string {
					result := make([]string, len(photos))

					for i, p := range photos {
						result[i] = o.key(p)
					}

					return result
				}

				// Uses the album whose pictures have the most distinct keys for this order.
				var uid string
				var distinct int

				for _, s := range scopes {
					keys := keysOf(search(s, o.order, false))
					slices.Sort(keys)

					if n := len(slices.Compact(keys)); n > distinct {
						uid, distinct = s, n
					}
				}

				if distinct < 2 {
					t.Skipf("no %s album has pictures with distinct %s keys; the order does not depend on the album type", albumType, o.order)
				}

				// keys returns the sort keys of an order and checks the merged request of the album page.
				keys := func(order string) []string {
					photos := search(uid, order, false)
					merged := search(uid, order, true)
					assert.Equal(t, photoIDs(photos), photoIDs(merged), "%s merged lists the same pictures", order)

					// Sorting by file size lists the files of a picture apart if another file's size is between theirs.
					if o.order != sortby.Size {
						assert.Len(t, merged, len(photoIDs(merged)), "%s merged lists each picture once", order)
					}

					return keysOf(photos)
				}

				natural := keys(o.order)
				other := sortby.Canonical(o.order, true)

				// A key without a direction keeps its order with a suffix.
				if sortby.NaturalSuffix(o.order) == "" {
					other = o.order + "-" + sortby.SuffixAsc
				}

				reversed := keys(other)

				// Size leaves out files in the sidecar folder, but no picture of the album.
				if o.order == sortby.Size {
					assert.Equal(t, photoIDs(search(uid, sortby.Newest, false)), photoIDs(search(uid, o.order, false)))
				}

				// The order the option describes, ascending or descending by its key.
				if comparesLikeGo(o.text) {
					sorted := slices.Clone(natural)
					slices.Sort(sorted)

					if o.desc {
						slices.Reverse(sorted)
					}

					assert.Equal(t, sorted, natural, "%s %s", albumType, o.order)
				}

				// The reverse lists the same keys mirrored, or the same order for a key without a direction.
				if sortby.NaturalSuffix(o.order) == "" {
					assert.Equal(t, natural, reversed, "%s %s has no direction", albumType, o.order)
				} else {
					slices.Reverse(reversed)
					assert.Equal(t, natural, reversed, "%s %s reversed", albumType, o.order)
				}
			})
		}
	}
}
