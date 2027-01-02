package search

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestAlbumPhotos(t *testing.T) {
	t.Run("SearchWithString", func(t *testing.T) {
		results, err := AlbumPhotos(entity.AlbumFixtures.Get("april-1990"), 2, true)

		if err != nil {
			t.Fatal(err)
		}

		if len(results) < 2 {
			t.Errorf("at least 2 results expected: %d", len(results))
		}
	})
}

func TestUserAlbums(t *testing.T) {
	t.Run("Alice", func(t *testing.T) {
		query := form.NewAlbumSearch("christmas")
		query.Type = entity.AlbumManual
		result, err := UserAlbums(query, entity.SessionFixtures.Pointer("alice"))

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "Christmas 2030", result[0].AlbumTitle)
	})
	t.Run("Visitor", func(t *testing.T) {
		query := form.NewAlbumSearch("christmas")
		query.Type = entity.AlbumFolder
		_, err := UserAlbums(query, entity.SessionFixtures.Pointer("unauthorized"))

		assert.Error(t, err)
		assert.Equal(t, err.Error(), "Permission denied")
	})
	t.Run("GuestAppPassword", func(t *testing.T) {
		query := form.NewAlbumSearch("france")
		query.Type = entity.AlbumMoment
		result, err := UserAlbums(query, entity.SessionFixtures.Pointer("gandalf_app_password_full_access"))

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, 0, len(result))
	})
	t.Run("SearchByUidWithoutType", func(t *testing.T) {
		// Regression for the share-link "Permission denied" error: a lookup by album UID without
		// a type must not be denied for a non-admin role — the default branch uses ResourceAlbums.
		query := form.SearchAlbums{UID: "as6sg6bxpogaaba8", Count: 1}
		_, err := UserAlbums(query, entity.SessionFixtures.Pointer("visitor"))

		assert.NoError(t, err)
	})
	t.Run("SearchWithoutTypeOrUidDeniesNonAdmin", func(t *testing.T) {
		// Without a type and without a UID filter, the check falls back to ResourceDefault, so a
		// non-admin role is denied. This keeps a broad type-less listing admin-only.
		query := form.SearchAlbums{Count: 100}
		_, err := UserAlbums(query, entity.SessionFixtures.Pointer("visitor"))

		assert.ErrorIs(t, err, ErrForbidden)
	})
	t.Run("SearchWithoutTypeOrUidAllowsAdmin", func(t *testing.T) {
		// An admin has full access to ResourceDefault, so a type-less listing is permitted.
		query := form.SearchAlbums{Count: 100}
		_, err := UserAlbums(query, entity.SessionFixtures.Pointer("alice"))

		assert.NoError(t, err)
	})
	t.Run("NoMatchDeniesNonAdmin", func(t *testing.T) {
		// A value that can match nothing does not skip the check.
		_, err := UserAlbums(form.SearchAlbums{Query: "\xff ", Count: 100}, entity.SessionFixtures.Pointer("visitor"))
		assert.ErrorIs(t, err, ErrForbidden)

		results, err := UserAlbums(form.SearchAlbums{Query: "\xff ", Count: 100}, entity.SessionFixtures.Pointer("alice"))
		require.NoError(t, err)
		assert.NotNil(t, results)
		assert.Empty(t, results)
	})
	t.Run("InvalidUidWithoutTypeDeniesNonAdmin", func(t *testing.T) {
		// A UID filter that contains no valid album UID must not unlock the ResourceAlbums path;
		// the check still falls back to ResourceDefault and denies the non-admin role.
		query := form.SearchAlbums{UID: "not-a-real-uid", Count: 1}
		_, err := UserAlbums(query, entity.SessionFixtures.Pointer("visitor"))

		assert.ErrorIs(t, err, ErrForbidden)
	})
}

func TestAlbums(t *testing.T) {
	t.Run("SearchWithString", func(t *testing.T) {
		query := form.NewAlbumSearch("chr")
		result, err := Albums(query)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "Christmas 2030", result[0].AlbumTitle)
	})
	t.Run("SearchWithSlug", func(t *testing.T) {
		query := form.NewAlbumSearch("slug:holiday")
		query.Type = entity.AlbumManual
		result, err := Albums(query)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "Holiday 2030", result[0].AlbumTitle)
	})
	t.Run("SearchWithCountry", func(t *testing.T) {
		query := form.NewAlbumSearch("country:ca")
		result, err := Albums(query)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "April 1990", result[0].AlbumTitle)
	})
	t.Run("FavoritesTrue", func(t *testing.T) {
		query := form.NewAlbumSearch("favorite:true")
		query.Count = 100000
		query.Type = entity.AlbumManual

		result, err := Albums(query)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "Holiday 2030", result[0].AlbumTitle)
	})
	t.Run("EmptyQuery", func(t *testing.T) {
		query := form.NewAlbumSearch("")

		results, err := Albums(query)

		if err != nil {
			t.Fatal(err)
		}

		if len(results) < 3 {
			t.Errorf("at least 3 results expected: %d", len(results))
		}
	})
	t.Run("SearchWithInvalidQueryString", func(t *testing.T) {
		query := form.NewAlbumSearch("xxx:bla")
		result, err := Albums(query)
		assert.Error(t, err, "unknown filter")
		t.Log(result)
	})
	t.Run("SearchWithInvalidQueryString", func(t *testing.T) {
		query := form.NewAlbumSearch("xxx:bla")
		result, err := Albums(query)
		assert.Error(t, err, "unknown filter")
		t.Log(result)
	})
	t.Run("SearchForExistingID", func(t *testing.T) {
		f := form.SearchAlbums{
			Query:    "",
			UID:      "as6sg6bxpogaaba7",
			Slug:     "",
			Title:    "",
			Favorite: false,
			Count:    0,
			Offset:   0,
			Order:    "",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, 1, len(result))
		assert.Equal(t, "christmas-2030", result[0].AlbumSlug)
	})
	t.Run("SearchWithMultipleFilters", func(t *testing.T) {
		f := form.SearchAlbums{
			Query:    "",
			Type:     "moment",
			Category: "Fun",
			Location: "Favorite Park",
			Title:    "Empty Moment",
			Count:    0,
			Offset:   0,
			Order:    "",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, 1, len(result))
		assert.Equal(t, "Empty Moment", result[0].AlbumTitle)
	})
	t.Run("SearchForYearMonthDay", func(t *testing.T) {
		f := form.SearchAlbums{
			Year:   "2021",
			Month:  "10",
			Day:    "3",
			Count:  0,
			Offset: 0,
			Order:  "",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, 0, len(result))
	})
	t.Run("SearchAlbumForYear", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:   entity.AlbumManual,
			Year:   "2018",
			Month:  "",
			Day:    "",
			Count:  10,
			Offset: 0,
			Order:  "added",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, 3, len(result))
	})
	t.Run("Folders", func(t *testing.T) {
		query := form.NewAlbumSearch("19")
		result, err := Albums(query)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "April 1990", result[0].AlbumTitle)
	})
	t.Run("California", func(t *testing.T) {
		query := form.NewAlbumSearch("california")
		result, err := Albums(query)

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("albums: %#v", result)

		assert.GreaterOrEqual(t, 3, len(result))
	})
	t.Run("Blue", func(t *testing.T) {
		query := form.NewAlbumSearch("blue")
		result, err := Albums(query)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, 2, len(result))
	})
	t.Run("FolderSortNameReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumFolder,
			Count:   10,
			Offset:  0,
			Order:   "name",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "Holiday", result[0].AlbumPath)
		assert.Equal(t, "Holiday", result[0].AlbumTitle)
		assert.Equal(t, "2015/11", result[1].AlbumPath)
		assert.Equal(t, "November 2015", result[1].AlbumTitle)
	})
	t.Run("FolderSortName", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:   entity.AlbumFolder,
			Count:  10,
			Offset: 0,
			Order:  "name",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "1990/04", result[0].AlbumPath)
		assert.Equal(t, "April 1990", result[0].AlbumTitle)
		assert.Equal(t, "2015/11", result[1].AlbumPath)
		assert.Equal(t, "November 2015", result[1].AlbumTitle)
	})
	t.Run("AlbumSortNameReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumManual,
			Count:   100,
			Offset:  0,
			Order:   "name",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		// MySQL/MariaDB sort case-insensitively, SQLite compares byte values.
		if testDialect() == dsn.DialectSQLite {
			assert.Equal(t, "sale%", result[0].AlbumTitle)
			assert.Equal(t, "Yoga***", result[1].AlbumTitle)
		} else {
			assert.Equal(t, "Yoga***", result[0].AlbumTitle)
			assert.Equal(t, "sale%", result[1].AlbumTitle)
		}
	})
	t.Run("AlbumSortName", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:   entity.AlbumManual,
			Count:  100,
			Offset: 0,
			Order:  "name",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		// MySQL/MariaDB sort case-insensitively, SQLite compares byte values.
		if testDialect() == dsn.DialectSQLite {
			assert.Equal(t, "%gold", result[0].AlbumTitle)
			assert.Equal(t, "'Family", result[1].AlbumTitle)
		} else {
			assert.Equal(t, "'Family", result[0].AlbumTitle)
			assert.Equal(t, "*Forrest", result[1].AlbumTitle)
		}
	})
	t.Run("SortByCount", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:   entity.AlbumManual,
			Count:  100,
			Offset: 0,
			Order:  "count",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.GreaterOrEqual(t, result[0].PhotoCount, result[1].PhotoCount)
	})
	t.Run("SortByCountReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumManual,
			Count:   100,
			Offset:  0,
			Order:   "count",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.GreaterOrEqual(t, result[1].PhotoCount, result[0].PhotoCount)
	})
	t.Run("AlbumSortByNewest", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:   entity.AlbumManual,
			Count:  100,
			Offset: 0,
			Order:  "newest",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.GreaterOrEqual(t, result[0].AlbumUID, result[1].AlbumUID)
	})
	t.Run("AlbumSortByNewestReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumManual,
			Count:   100,
			Offset:  0,
			Order:   "newest",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.GreaterOrEqual(t, result[1].AlbumUID, result[0].AlbumUID)
	})
	t.Run("MomentSortByNewest", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumMoment,
			Count:   100,
			Order:   "newest",
			Reverse: false,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assertAlbumYears(t, result, false, true)
	})
	t.Run("MomentSortByNewestReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumMoment,
			Count:   100,
			Order:   "newest",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assertAlbumYears(t, result, true, true)
	})
	t.Run("FolderSortByNewest", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumFolder,
			Count:   100,
			Order:   "newest",
			Reverse: false,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assertAlbumYears(t, result, false, false)
	})
	t.Run("FolderSortByNewestReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumFolder,
			Count:   100,
			Order:   "newest",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assertAlbumYears(t, result, true, false)
	})
	t.Run("AlbumSortByOldest", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:   entity.AlbumManual,
			Count:  100,
			Offset: 0,
			Order:  "oldest",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.GreaterOrEqual(t, result[1].AlbumUID, result[0].AlbumUID)
	})
	t.Run("AlbumSortByOldestReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumManual,
			Count:   100,
			Offset:  0,
			Order:   "oldest",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.GreaterOrEqual(t, result[0].AlbumUID, result[1].AlbumUID)
	})
	t.Run("MomentSortByOldest", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumMoment,
			Count:   100,
			Order:   "oldest",
			Reverse: false,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assertAlbumYears(t, result, true, true)
	})
	t.Run("MomentSortByOldestReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumMoment,
			Count:   100,
			Order:   "oldest",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assertAlbumYears(t, result, false, true)
	})
	t.Run("FolderSortByOldest", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumFolder,
			Count:   100,
			Order:   "oldest",
			Reverse: false,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assertAlbumYears(t, result, true, false)
	})
	t.Run("FolderSortByOldestReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumFolder,
			Count:   100,
			Order:   "oldest",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assertAlbumYears(t, result, false, false)
	})
	t.Run("FolderSortByDateWithoutYear", func(t *testing.T) {
		dated, err := Albums(form.SearchAlbums{Type: entity.AlbumFolder, Count: 1, Order: "newest"})
		require.NoError(t, err)
		require.Len(t, dated, 1)
		folder := dated[0]
		require.NotZero(t, folder.AlbumYear)

		// Clear the year of an existing folder, since folders are listed only if they contain pictures.
		require.NoError(t, entity.Db().Model(&entity.Album{}).Where("album_uid = ?", folder.AlbumUID).UpdateColumn("album_year", 0).Error)
		t.Cleanup(func() {
			_ = entity.Db().Model(&entity.Album{}).Where("album_uid = ?", folder.AlbumUID).UpdateColumn("album_year", folder.AlbumYear).Error
		})

		for _, order := range []string{"newest", "oldest"} {
			for _, reverse := range []bool{false, true} {
				result, err := Albums(form.SearchAlbums{Type: entity.AlbumFolder, Count: 100, Order: order, Reverse: reverse})

				if err != nil {
					t.Fatal(err)
				}

				assertAlbumYears(t, result, (order == "oldest") != reverse, true)
				assert.Equal(t, folder.AlbumUID, result[len(result)-1].AlbumUID, "order=%s reverse=%v", order, reverse)
			}
		}
	})
	t.Run("MomentSortByEdited", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:   entity.AlbumMoment,
			Count:  100,
			Offset: 0,
			Order:  "edited",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.GreaterOrEqual(t, result[0].UpdatedAt, result[1].UpdatedAt)
	})
	t.Run("MomentSortByEditedReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumMoment,
			Count:   100,
			Offset:  0,
			Order:   "edited",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.GreaterOrEqual(t, result[0].UpdatedAt, result[1].UpdatedAt)
	})
	t.Run("MomentSortByPlace", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:   entity.AlbumMoment,
			Count:  100,
			Offset: 0,
			Order:  "place",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "Favorite Park", result[0].AlbumLocation)
		assert.Equal(t, "France", result[1].AlbumLocation)
	})
	t.Run("MomentSortByPlaceReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumMoment,
			Count:   100,
			Offset:  0,
			Order:   "place",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		require.Greater(t, len(result), 2)
		assert.NotEmpty(t, result[0].AlbumLocation)
		assert.Empty(t, result[len(result)-1].AlbumLocation)

		// Locations are in reverse order, and albums without a location stay last.
		for i := 1; i < len(result); i++ {
			if result[i].AlbumLocation != "" {
				assert.GreaterOrEqual(t, result[i-1].AlbumLocation, result[i].AlbumLocation, result[i].AlbumTitle)
			}
		}
	})
	t.Run("FolderSortByPath", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:   entity.AlbumFolder,
			Count:  100,
			Offset: 0,
			Order:  "path",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "1990/04", result[0].AlbumPath)
		assert.Equal(t, "2015/11", result[1].AlbumPath)
	})
	t.Run("FolderSortBySlug", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:   entity.AlbumFolder,
			Count:  100,
			Offset: 0,
			Order:  "slug",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "april-1990", result[0].AlbumSlug)
		assert.Equal(t, "holiday", result[1].AlbumSlug)
	})
	t.Run("FolderSortBySlugReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumFolder,
			Count:   100,
			Offset:  0,
			Order:   "slug",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "november-2015", result[0].AlbumSlug)
		assert.Equal(t, "holiday", result[1].AlbumSlug)
	})
	t.Run("FolderSortByFavorites", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:   entity.AlbumFolder,
			Count:  100,
			Offset: 0,
			Order:  "favorites",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, true, result[0].AlbumFavorite)
	})
	t.Run("FolderSortByFavoritesReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumFolder,
			Count:   100,
			Offset:  0,
			Order:   "favorites",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, false, result[0].AlbumFavorite)
	})
	t.Run("MomentSortByFavorites", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:   entity.AlbumMoment,
			Count:  100,
			Offset: 0,
			Order:  "favorites",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, true, result[0].AlbumFavorite)
	})
	t.Run("MomentSortByFavoritesReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumMoment,
			Count:   100,
			Offset:  0,
			Order:   "favorites",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, false, result[0].AlbumFavorite)
	})
	t.Run("AlbumSortByFavorites", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:   entity.AlbumManual,
			Count:  100,
			Offset: 0,
			Order:  "favorites",
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, true, result[0].AlbumFavorite)
	})
	t.Run("AlbumSortByFavoritesReverse", func(t *testing.T) {
		f := form.SearchAlbums{
			Type:    entity.AlbumManual,
			Count:   100,
			Offset:  0,
			Order:   "favorites",
			Reverse: true,
		}

		result, err := Albums(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, false, result[0].AlbumFavorite)
	})
}

func TestAlbumPhotoCount(t *testing.T) {
	t.Run("EmptyFilter", func(t *testing.T) {
		count, err := AlbumPhotoCount(entity.Album{AlbumUID: "as6sg6bxpogaaba7"})

		require.NoError(t, err)
		assert.Equal(t, 0, count)
	})
	t.Run("FolderAlbum", func(t *testing.T) {
		album := entity.AlbumFixtures.Get("april-1990")
		count, err := AlbumPhotoCount(album)

		require.NoError(t, err)
		assert.Equal(t, 4, count)
	})
	t.Run("NoMatch", func(t *testing.T) {
		count, err := AlbumPhotoCount(entity.Album{AlbumUID: "as6sg6bipogaaba1", AlbumFilter: "\x00"})

		require.NoError(t, err)
		assert.Equal(t, 0, count)
	})
	t.Run("InvalidFilter", func(t *testing.T) {
		count, err := AlbumPhotoCount(entity.Album{AlbumUID: "as6sg6bipogaaba1", AlbumFilter: "xxx:bla"})

		assert.ErrorContains(t, err, "unknown filter: xxx")
		assert.Equal(t, 0, count)
	})
}

func TestAlbums_SmartAlbumPhotoCounts(t *testing.T) {
	t.Run("Folder", func(t *testing.T) {
		result, err := Albums(form.SearchAlbums{UID: "as6sg6bipogaaba1", Count: 10})

		require.NoError(t, err)
		require.Len(t, result, 1)
		assert.Equal(t, 4, result[0].PhotoCount)
	})
	t.Run("Moment", func(t *testing.T) {
		result, err := Albums(form.SearchAlbums{UID: "as6sg6bipotaajfa", Count: 10})

		require.NoError(t, err)
		require.Len(t, result, 1)
		assert.Equal(t, 3, result[0].PhotoCount)
	})
	t.Run("State", func(t *testing.T) {
		result, err := Albums(form.SearchAlbums{UID: "as6sg6bipogaab11", Count: 10})

		require.NoError(t, err)
		require.Len(t, result, 1)
		assert.Equal(t, 4, result[0].PhotoCount)
	})
	t.Run("Month", func(t *testing.T) {
		albumUID := rnd.GenerateUID(entity.AlbumUID)
		album := entity.Album{
			AlbumUID:    albumUID,
			AlbumSlug:   "april-1990-month",
			AlbumType:   entity.AlbumMonth,
			AlbumTitle:  "April 1990 Month",
			AlbumFilter: "public:true year:1990 month:4",
			AlbumYear:   1990,
			AlbumMonth:  4,
		}

		require.NoError(t, entity.Db().Create(&album).Error)
		defer entity.UnscopedDb().Delete(&entity.Album{}, "album_uid = ?", albumUID)

		result, err := Albums(form.SearchAlbums{Type: entity.AlbumMonth, UID: albumUID, Count: 10})

		require.NoError(t, err)
		require.Len(t, result, 1)
		assert.Equal(t, 1, result[0].PhotoCount)
	})
	t.Run("MomentSortByCount", func(t *testing.T) {
		result, err := Albums(form.SearchAlbums{Type: entity.AlbumMoment, Count: 100, Order: "count"})

		require.NoError(t, err)
		require.NotEmpty(t, result)
		assert.Greater(t, result[0].PhotoCount, 0)

		for i := 1; i < len(result); i++ {
			assert.GreaterOrEqual(t, result[i-1].PhotoCount, result[i].PhotoCount)
		}
	})
	t.Run("MomentSortByCountReverse", func(t *testing.T) {
		result, err := Albums(form.SearchAlbums{Type: entity.AlbumMoment, Count: 100, Order: "count", Reverse: true})

		require.NoError(t, err)
		require.NotEmpty(t, result)

		for i := 1; i < len(result); i++ {
			assert.LessOrEqual(t, result[i-1].PhotoCount, result[i].PhotoCount)
		}
	})
}

func TestUserAlbums_FolderCaseInsensitivePath(t *testing.T) {
	// Regression #5724: form.Unserialize lowercases the search term, but album_path is VARBINARY and
	// compared byte-exact (case-sensitive) on MySQL, so an uppercase folder path stopped matching a
	// lowercased query. The child folder below can be found ONLY via album_path (its title does not
	// contain the term), so this fails on MySQL without the case-insensitive path match.
	const albumUID = "as724caseinsens0"
	const photoUID = "ps724caseinsens0"
	const folderPath = "QAUPPER/CHILD"

	photo := entity.Photo{
		PhotoUID:     photoUID,
		PhotoName:    "qa-5724",
		PhotoPath:    folderPath,
		PhotoType:    entity.MediaImage,
		PhotoQuality: 3,
		TakenAt:      entity.Now(),
		TakenAtLocal: entity.Now(),
	}
	if err := entity.Db().Create(&photo).Error; err != nil {
		t.Fatal(err)
	}
	defer entity.UnscopedDb().Delete(&entity.Photo{}, "photo_uid = ?", photoUID)

	album := entity.Album{
		AlbumUID:   albumUID,
		AlbumType:  entity.AlbumFolder,
		AlbumSlug:  "qaupper-child-5724",
		AlbumPath:  folderPath,
		AlbumTitle: "CHILD",
	}
	if err := entity.Db().Create(&album).Error; err != nil {
		t.Fatal(err)
	}
	defer entity.UnscopedDb().Delete(&entity.Album{}, "album_uid = ?", albumUID)

	// "QAUPPER" is lowercased to "qaupper" by the query parser before it reaches album_path.
	result, err := Albums(form.SearchAlbums{Query: "QAUPPER", Type: entity.AlbumFolder, Count: 100})
	assert.NoError(t, err)

	found := false
	for i := range result {
		if result[i].AlbumUID == albumUID {
			found = true
		}
	}

	assert.True(t, found, "folder with uppercase album_path must be found by a lowercased query")
}

// assertAlbumYears checks that albums are sorted by year in the given direction, with those without a year last.
func assertAlbumYears(t *testing.T, result AlbumResults, ascending, undated bool) {
	t.Helper()

	require.Greater(t, len(result), 2)
	assert.NotZero(t, result[0].AlbumYear)

	if undated {
		assert.Zero(t, result[len(result)-1].AlbumYear)
	}

	for i := 1; i < len(result); i++ {
		prev, year := result[i-1].AlbumYear, result[i].AlbumYear

		if year == 0 {
			continue
		}

		assert.NotZero(t, prev, "album %s without a year before %s", result[i-1].AlbumUID, result[i].AlbumUID)

		if ascending {
			assert.LessOrEqual(t, prev, year)
		} else {
			assert.GreaterOrEqual(t, prev, year)
		}
	}
}
