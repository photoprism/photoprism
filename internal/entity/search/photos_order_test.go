package search

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/sortby"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/dsn"
)

// photoOrderRow is a file of a photo search result in the order it was returned.
type photoOrderRow struct {
	PhotoID uint
	FileUID string
	Primary bool
}

// searchPhotoOrder returns the files of a photo search in result order, flattening merged results.
func searchPhotoOrder(t *testing.T, order string, reverse, merged bool) (rows []photoOrderRow) {
	t.Helper()

	photos, _, err := Photos(form.SearchPhotos{Order: order, Reverse: reverse, Merged: merged, Count: 1000})
	require.NoError(t, err)
	require.Greater(t, len(photos), 2)

	for _, p := range photos {
		if !merged {
			rows = append(rows, photoOrderRow{PhotoID: p.ID, FileUID: p.FileUID, Primary: p.FilePrimary})
			continue
		}

		for _, f := range p.Files {
			rows = append(rows, photoOrderRow{PhotoID: p.ID, FileUID: f.FileUID, Primary: f.FilePrimary})
		}
	}

	return rows
}

// fileTakenAt returns the taken-at time stored with each file, by file UID.
func fileTakenAt(t *testing.T) map[string]time.Time {
	t.Helper()

	var files []entity.File
	require.NoError(t, entity.UnscopedDb().Select("file_uid, photo_taken_at").Find(&files).Error)

	result := make(map[string]time.Time, len(files))

	for _, f := range files {
		result[f.FileUID] = f.PhotoTakenAt
	}

	return result
}

func TestPhotos_OrderNewestOldest(t *testing.T) {
	takenAt := fileTakenAt(t)

	for name, merged := range map[string]bool{"Unmerged": false, "Merged": true} {
		t.Run(name, func(t *testing.T) {
			newest := searchPhotoOrder(t, sortby.Newest, false, merged)
			oldest := searchPhotoOrder(t, sortby.Oldest, false, merged)
			newestReverse := searchPhotoOrder(t, sortby.Newest, true, merged)
			oldestReverse := searchPhotoOrder(t, sortby.Oldest, true, merged)
			newestDefault := searchPhotoOrder(t, "newest-asc", false, merged)
			newestOther := searchPhotoOrder(t, "newest-desc", false, merged)

			t.Run("NewestForward", func(t *testing.T) {
				for i := 1; i < len(newest); i++ {
					assert.False(t, takenAt[newest[i].FileUID].After(takenAt[newest[i-1].FileUID]), "file %d", i)
				}
			})
			t.Run("OldestForward", func(t *testing.T) {
				for i := 1; i < len(oldest); i++ {
					assert.False(t, takenAt[oldest[i].FileUID].Before(takenAt[oldest[i-1].FileUID]), "file %d", i)
				}
			})
			t.Run("NewestReverse", func(t *testing.T) {
				assert.Equal(t, oldest, newestReverse)
			})
			t.Run("OldestReverse", func(t *testing.T) {
				assert.Equal(t, newest, oldestReverse)
			})
			t.Run("Suffix", func(t *testing.T) {
				assert.Equal(t, newest, newestDefault)
				assert.Equal(t, oldest, newestOther)
			})
			t.Run("PrimaryFirst", func(t *testing.T) {
				for name, rows := range map[string][]photoOrderRow{
					"newest": newest, "oldest": oldest, "newest reverse": newestReverse, "oldest reverse": oldestReverse,
					"newest-asc": newestDefault, "newest-desc": newestOther,
				} {
					first := make(map[uint]photoOrderRow, len(rows))
					primary := make(map[uint]bool, len(rows))
					stacks := make(map[uint]int, len(rows))

					for _, row := range rows {
						if _, ok := first[row.PhotoID]; !ok {
							first[row.PhotoID] = row
						}

						primary[row.PhotoID] = primary[row.PhotoID] || row.Primary
						stacks[row.PhotoID]++
					}

					var checked int

					for photoID, row := range first {
						if primary[photoID] && stacks[photoID] > 1 {
							assert.True(t, row.Primary, "%s: photo %d starts with file %s", name, photoID, row.FileUID)
							checked++
						}
					}

					assert.Positive(t, checked, "%s: no stack with a primary file", name)
				}
			})
		})
	}
}

func TestPhotos_OrderOldestReverseSubSecond(t *testing.T) {
	// Photo56 and Photo57 each have a single primary file.
	a, b := entity.PhotoFixtures.Pointer("Photo56"), entity.PhotoFixtures.Pointer("Photo57")
	uids := a.PhotoUID + "|" + b.PhotoUID

	var photos []entity.Photo
	require.NoError(t, entity.UnscopedDb().Where("id IN (?)", []uint{a.ID, b.ID}).Find(&photos).Error)
	require.Len(t, photos, 2)

	t.Cleanup(func() {
		for _, p := range photos {
			assert.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", p.ID).UpdateColumn("taken_at_local", p.TakenAtLocal).Error)
		}

		entity.RegenerateIndexForPhotoIDs([]uint{a.ID, b.ID})
	})

	// The higher photo ID gets the earlier fraction of the same second. The file index copies the
	// local time, which keeps fractions on SQLite and PostgreSQL, while MariaDB stores whole seconds.
	second := time.Date(2021, 6, 1, 12, 0, 0, 0, time.UTC)
	higher, lower := max(a.ID, b.ID), min(a.ID, b.ID)
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", higher).UpdateColumn("taken_at_local", second.Add(300*time.Millisecond)).Error)
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", lower).UpdateColumn("taken_at_local", second.Add(700*time.Millisecond)).Error)
	entity.RegenerateIndexForPhotoIDs([]uint{a.ID, b.ID})

	if entity.DbDialect() != dsn.DialectMySQL {
		var taken []time.Time
		require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("photo_id IN (?)", []uint{a.ID, b.ID}).Pluck("photo_taken_at", &taken).Error)
		require.Len(t, taken, 2)
		require.NotEqual(t, taken[0], taken[1])
	}

	search := func(order string, reverse bool) (ids []uint) {
		results, _, err := Photos(form.SearchPhotos{UID: uids, Order: order, Reverse: reverse, Count: 10})
		require.NoError(t, err)

		for _, p := range results {
			ids = append(ids, p.ID)
		}

		return ids
	}

	newest := search(sortby.Newest, false)
	require.Len(t, newest, 2)
	assert.Equal(t, []uint{higher, lower}, newest)
	assert.Equal(t, newest, search(sortby.Oldest, true))
	assert.Equal(t, search(sortby.Oldest, false), search(sortby.Newest, true))
}
