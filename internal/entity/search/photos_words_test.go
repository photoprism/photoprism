package search

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// wordsPhoto creates a picture with a title and indexes its keywords.
func wordsPhoto(t *testing.T, dir, name, title string, year int) *entity.Photo {
	t.Helper()

	photo := allowedFilterPhoto(t, dir, name, title, time.Date(year, 7, 1, 12, 0, 0, 0, time.UTC))
	found := entity.FindPhoto(*photo)
	require.NotNil(t, found)
	require.NoError(t, found.IndexKeywords())

	t.Cleanup(func() {
		_ = entity.UnscopedDb().Where("photo_id = ?", photo.ID).Delete(&entity.PhotoKeyword{}).Error
	})

	return photo
}

// wordsGeoUIDs returns the photo UIDs of geo search results.
func wordsGeoUIDs(results GeoResults) []string {
	uids := make([]string, 0, len(results))

	for _, r := range results {
		uids = append(uids, r.PhotoUID)
	}

	return uids
}

// TestPhotosIndexedKeywords checks that a picture is found by its present keywords only, also if one is used again.
func TestPhotosIndexedKeywords(t *testing.T) {
	photo := entity.FindPhoto(*wordsPhoto(t, "words-"+rnd.Base36(8), "again", "Quarbelsearch One", 2019))
	require.NotNil(t, photo)

	search := func(keyword string) []string {
		results, _, err := Photos(form.SearchPhotos{Keywords: keyword, Count: 10})
		require.NoError(t, err)
		return photoUIDs(results)
	}

	found := []string{photo.PhotoUID}

	for _, title := range []string{"Quarbelsearch Two", "Quarbelother", "", "Quarbelsearch One"} {
		photo.PhotoTitle = title
		require.NoError(t, photo.IndexKeywords())
		require.NoError(t, photo.IndexKeywords())

		for _, keyword := range []string{"quarbelsearch", "quarbelother"} {
			if strings.Contains(strings.ToLower(title), keyword) {
				assert.Equal(t, found, search(keyword), "%s %s", title, keyword)
			} else {
				assert.Empty(t, search(keyword), "%s %s", title, keyword)
			}
		}
	}
}

// TestPhotosCountryForm checks that a picture is found by the country set in the edit form, in any letter case.
func TestPhotosCountryForm(t *testing.T) {
	photo := entity.FindPhoto(*wordsPhoto(t, "words-"+rnd.Base36(8), "country", "Quarbelcountry", 2019))
	require.NotNil(t, photo)

	for _, code := range []string{"BY", "by"} {
		frm, err := form.NewPhoto(photo)
		require.NoError(t, err)
		frm.PhotoCountry, frm.PlaceSrc, frm.TitleSrc = code, entity.SrcManual, entity.SrcManual
		frm.PhotoLat, frm.PhotoLng = 0, 0 // The position would determine the country.
		require.NoError(t, entity.SavePhotoForm(photo, frm))

		for _, country := range []string{"by", "BY"} {
			results, _, err := Photos(form.SearchPhotos{Query: "country:" + country + " title:quarbelcountry", Count: 10})
			require.NoError(t, err)
			assert.Equal(t, []string{photo.PhotoUID}, photoUIDs(results), "%s %s", code, country)
		}
	}
}

// TestPhotosStoredFilterWords checks that the user's plain words narrow albums with a stored filter.
func TestPhotosStoredFilterWords(t *testing.T) {
	base := "words-" + rnd.Base36(8)
	zebra := wordsPhoto(t, base, "zebra", "Zebra Crossing", 2019)
	lion := wordsPhoto(t, base, "lion", "Lion Pride", 2019)
	wordsPhoto(t, base+"-other", "zebra", "Zebra Outside", 2019)
	require.NoError(t, entity.Db().Model(zebra).UpdateColumn("photo_favorite", true).Error)
	z, l, members, none := []string{zebra.PhotoUID}, []string{lion.PhotoUID}, []string{zebra.PhotoUID, lion.PhotoUID}, []string{}

	folder := allowedFilterAlbum(t, "Words Folder "+rnd.Base36(6), entity.AlbumFolder, "path:"+base+" public:true")
	require.NoError(t, entity.Db().Model(folder).UpdateColumn("album_path", base).Error)
	entity.FlushAlbumCache()

	moment := allowedFilterAlbum(t, "Words Moment "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" public:true")
	month := allowedFilterAlbum(t, "Words Month "+rnd.Base36(6), entity.AlbumMonth, "path:"+base+" year:2019 month:7 public:true")
	state := allowedFilterAlbum(t, "Words State "+rnd.Base36(6), entity.AlbumState, "path:"+base+" country:zz public:true")
	manual := allowedFilterAlbum(t, "Words Manual "+rnd.Base36(6), entity.AlbumManual, "", zebra, lion)
	words := allowedFilterAlbum(t, "Words Loose "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" zebra public:true")
	favorites := allowedFilterAlbum(t, "Words Favorites "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" favorites public:true")
	hidden := allowedFilterAlbum(t, "Words Hidden "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" public:true")
	require.NoError(t, entity.Db().Create(&entity.PhotoAlbum{PhotoUID: zebra.PhotoUID, AlbumUID: hidden.AlbumUID, Hidden: true}).Error)
	admin := entity.SessionFixtures.Pointer("alice")

	// Each row runs the photo and the map search with the user's words in q.
	for _, c := range []struct {
		album *entity.Album
		q     []string
		want  []string
	}{
		{folder, []string{""}, members},
		{folder, []string{"zebra", "Ze", "favorites"}, z},
		{folder, []string{"zzqqxx", "outside"}, none},
		{moment, []string{""}, members},
		{moment, []string{"zebra", "Ze", "favorites"}, z},
		{moment, []string{"Li"}, l},
		{moment, []string{"zzqqxx"}, none},
		{month, []string{""}, members},
		{month, []string{"zebra"}, z},
		{month, []string{"zzqqxx"}, none},
		{state, []string{""}, members},
		{state, []string{"zebra"}, z},
		{state, []string{"zzqqxx"}, none},
		{manual, []string{"zebra"}, z},
		{manual, []string{"zzqqxx"}, none},
		{words, []string{"", "crossing"}, z},
		{words, []string{"lion"}, none},
		{favorites, []string{"", "zebra"}, z},
		{favorites, []string{"lion"}, none},
		{hidden, []string{"zebra"}, none},
		{hidden, []string{"lion"}, l},
	} {
		for _, q := range c.q {
			photos, _, err := UserPhotos(form.SearchPhotos{Scope: c.album.AlbumUID, Query: q, Count: 10}, admin)
			require.NoError(t, err, q)
			assert.ElementsMatch(t, c.want, allowedFilterUIDs(photos), c.album.AlbumTitle+": "+q)
			geo, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: c.album.AlbumUID, Query: q, Count: 10}, admin)
			require.NoError(t, err, q)
			assert.ElementsMatch(t, c.want, wordsGeoUIDs(geo), "geo "+c.album.AlbumTitle+": "+q)
		}
	}

	t.Run("AlbumOwnWords", func(t *testing.T) {
		// A label named like the album's loose word makes a second pass match label names only.
		label := entity.FirstOrCreateLabel(entity.NewLabel("Ze"+rnd.Base36(4), 0))
		require.NotNil(t, label)
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(label).Error })
		own := allowedFilterAlbum(t, "Words Own "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" Ze public:true")
		require.NoError(t, entity.Db().Model(label).UpdateColumns(entity.Values{"label_name": "Ze", "label_slug": "ze", "custom_slug": "ze"}).Error)
		for _, shared := range []bool{false, true} {
			results, err := AlbumPhotos(*own, 10, shared)
			require.NoError(t, err)
			assert.Equal(t, z, allowedFilterUIDs(results))
		}
		geo, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: own.AlbumUID, Filter: own.AlbumFilter, Count: 10}, admin)
		require.NoError(t, err)
		assert.Equal(t, z, wordsGeoUIDs(geo))
	})
	t.Run("RequestFilterAndSharedPath", func(t *testing.T) {
		results, _, err := UserPhotos(form.SearchPhotos{Scope: moment.AlbumUID, Filter: "lion", Count: 10}, admin)
		require.NoError(t, err)
		assert.Equal(t, l, allowedFilterUIDs(results))
		results, _, err = SharedPhotos(form.SearchPhotos{Scope: moment.AlbumUID, Query: "zebra", Count: 10})
		require.NoError(t, err)
		assert.Equal(t, z, allowedFilterUIDs(results))
	})
}

// TestSearchPhotoWords checks that shortcut terms set their filter and other words stay in the query.
func TestSearchPhotoWords(t *testing.T) {
	t.Run("Shortcut", func(t *testing.T) {
		f := form.SearchPhotos{Query: "beach videos"}
		require.NotNil(t, searchPhotoWords(UnscopedDb().Table("files"), &f))
		assert.True(t, f.Video)
		assert.Equal(t, "beach", strings.TrimSpace(f.Query))
	})
	t.Run("TitleFallback", func(t *testing.T) {
		f := form.SearchPhotos{Query: "Ze"}
		searchPhotoWords(UnscopedDb().Table("files"), &f)
		assert.Equal(t, "Ze*", f.Description)
		assert.Empty(t, f.Query)
	})
	t.Run("Empty", func(t *testing.T) {
		f := form.SearchPhotos{}
		searchPhotoWords(UnscopedDb().Table("files"), &f)
		assert.Equal(t, form.SearchPhotos{}, f)
	})
}

// TestSearchGeoWords checks that shortcut terms set their filter and other words stay in the query.
func TestSearchGeoWords(t *testing.T) {
	t.Run("Shortcut", func(t *testing.T) {
		f := form.SearchPhotosGeo{Query: "beach raws"}
		require.NotNil(t, searchGeoWords(UnscopedDb().Table("photos"), &f))
		assert.True(t, f.Raw)
		assert.Equal(t, "beach", strings.TrimSpace(f.Query))
	})
	t.Run("TitleFallback", func(t *testing.T) {
		f := form.SearchPhotosGeo{Query: "Ze"}
		searchGeoWords(UnscopedDb().Table("photos"), &f)
		assert.Equal(t, "Ze*", f.Description)
	})
}
