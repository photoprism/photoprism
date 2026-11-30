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

// TestPhotosStoredFilterWords checks that the user's plain words narrow albums with a stored filter.
func TestPhotosStoredFilterWords(t *testing.T) {
	base := "words-" + rnd.Base36(8)
	zebra := wordsPhoto(t, base, "zebra", "Zebra Crossing", 2019)
	lion := wordsPhoto(t, base, "lion", "Lion Pride", 2019)
	outside := wordsPhoto(t, base+"-other", "zebra", "Zebra Outside", 2019)
	members := []string{zebra.PhotoUID, lion.PhotoUID}

	folder := allowedFilterAlbum(t, "Words Folder "+rnd.Base36(6), entity.AlbumFolder, "path:"+base+" public:true")
	require.NoError(t, entity.Db().Model(folder).UpdateColumn("album_path", base).Error)
	folder.AlbumPath = base
	entity.FlushAlbumCache()

	moment := allowedFilterAlbum(t, "Words Moment "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" public:true")
	month := allowedFilterAlbum(t, "Words Month "+rnd.Base36(6), entity.AlbumMonth, "path:"+base+" year:2019 month:7 public:true")
	state := allowedFilterAlbum(t, "Words State "+rnd.Base36(6), entity.AlbumState, "path:"+base+" country:zz public:true")
	manual := allowedFilterAlbum(t, "Words Manual "+rnd.Base36(6), entity.AlbumManual, "", zebra, lion)
	admin := entity.SessionFixtures.Pointer("alice")

	search := func(scope, q string) []string {
		results, _, err := UserPhotos(form.SearchPhotos{Scope: scope, Query: q, Count: 10}, admin)
		require.NoError(t, err, q)
		return allowedFilterUIDs(results)
	}

	geo := func(scope, q string) []string {
		results, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: scope, Query: q, Count: 10}, admin)
		require.NoError(t, err, q)
		return wordsGeoUIDs(results)
	}

	for _, album := range []*entity.Album{folder, moment, month, state} {
		t.Run(album.AlbumType, func(t *testing.T) {
			assert.ElementsMatch(t, members, search(album.AlbumUID, ""))
			assert.Equal(t, []string{zebra.PhotoUID}, search(album.AlbumUID, "zebra"))
			assert.Empty(t, search(album.AlbumUID, "zzqqxx"))
			assert.Equal(t, []string{zebra.PhotoUID}, geo(album.AlbumUID, "zebra"))
			assert.Empty(t, geo(album.AlbumUID, "zzqqxx"))
		})
	}
	t.Run("FolderStaysInPath", func(t *testing.T) {
		assert.NotContains(t, search(folder.AlbumUID, "outside"), outside.PhotoUID)
		assert.Empty(t, search(folder.AlbumUID, "outside"))
	})
	t.Run("ManualAlbumUnchanged", func(t *testing.T) {
		assert.Equal(t, []string{zebra.PhotoUID}, search(manual.AlbumUID, "zebra"))
		assert.Empty(t, search(manual.AlbumUID, "zzqqxx"))
	})
	t.Run("AlbumWordsAndUserWords", func(t *testing.T) {
		words := allowedFilterAlbum(t, "Words Loose "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" zebra public:true")
		assert.Equal(t, []string{zebra.PhotoUID}, search(words.AlbumUID, ""))
		assert.Equal(t, []string{zebra.PhotoUID}, search(words.AlbumUID, "crossing"))
		assert.Empty(t, search(words.AlbumUID, "lion"))
		assert.Empty(t, geo(words.AlbumUID, "lion"))
	})
	t.Run("HiddenMember", func(t *testing.T) {
		hidden := allowedFilterAlbum(t, "Words Hidden "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" public:true")
		require.NoError(t, entity.Db().Create(&entity.PhotoAlbum{PhotoUID: zebra.PhotoUID, AlbumUID: hidden.AlbumUID, Hidden: true}).Error)
		assert.Empty(t, search(hidden.AlbumUID, "zebra"))
		assert.Equal(t, []string{lion.PhotoUID}, search(hidden.AlbumUID, "lion"))
	})
	t.Run("UserShortcutKeepsAlbumType", func(t *testing.T) {
		require.NoError(t, entity.Db().Model(lion).UpdateColumn("photo_type", entity.MediaRaw).Error)
		t.Cleanup(func() { _ = entity.Db().Model(lion).UpdateColumn("photo_type", entity.MediaImage).Error })
		videos := allowedFilterAlbum(t, "Words Video "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" video:true")
		raws := allowedFilterAlbum(t, "Words Raw "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" public:true")
		require.Equal(t, []string{lion.PhotoUID}, search(raws.AlbumUID, "raws"))
		assert.Empty(t, search(videos.AlbumUID, "raws"))
		assert.Empty(t, search(videos.AlbumUID, "lion raw"))
		assert.Empty(t, geo(videos.AlbumUID, "raws"))
	})
	t.Run("UserShortcutNarrows", func(t *testing.T) {
		require.NoError(t, entity.Db().Model(zebra).UpdateColumn("photo_favorite", true).Error)
		t.Cleanup(func() { _ = entity.Db().Model(zebra).UpdateColumn("photo_favorite", false).Error })
		assert.Equal(t, []string{zebra.PhotoUID}, search(moment.AlbumUID, "favorites"))
	})
	t.Run("GeoShortcutNarrows", func(t *testing.T) {
		require.NoError(t, entity.Db().Model(zebra).UpdateColumn("photo_favorite", true).Error)
		t.Cleanup(func() { _ = entity.Db().Model(zebra).UpdateColumn("photo_favorite", false).Error })
		assert.Equal(t, []string{zebra.PhotoUID}, geo(moment.AlbumUID, "favorites"))
	})
	t.Run("AlbumShortcutWordKept", func(t *testing.T) {
		require.NoError(t, entity.Db().Model(zebra).UpdateColumn("photo_favorite", true).Error)
		t.Cleanup(func() { _ = entity.Db().Model(zebra).UpdateColumn("photo_favorite", false).Error })
		favorites := allowedFilterAlbum(t, "Words Favorites "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" favorites public:true")
		assert.Equal(t, []string{zebra.PhotoUID}, search(favorites.AlbumUID, ""))
		assert.Equal(t, []string{zebra.PhotoUID}, search(favorites.AlbumUID, "zebra"))
		assert.Empty(t, search(favorites.AlbumUID, "lion"))
		assert.Equal(t, []string{zebra.PhotoUID}, geo(favorites.AlbumUID, "zebra"))
	})
	t.Run("TitleFallback", func(t *testing.T) {
		assert.Equal(t, []string{zebra.PhotoUID}, search(moment.AlbumUID, "Ze"))
		assert.Equal(t, []string{lion.PhotoUID}, search(moment.AlbumUID, "Li"))
	})
	t.Run("AlbumPhotosOwnWords", func(t *testing.T) {
		// A label named like the album's loose word makes a second pass match label names only.
		label := entity.FirstOrCreateLabel(entity.NewLabel("Ze"+rnd.Base36(4), 0))
		require.NotNil(t, label)
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(label).Error })
		own := allowedFilterAlbum(t, "Words Own "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" Ze public:true")
		require.NoError(t, entity.Db().Model(label).UpdateColumns(entity.Values{"label_name": "Ze", "label_slug": "ze", "custom_slug": "ze"}).Error)
		for _, shared := range []bool{false, true} {
			results, err := AlbumPhotos(*own, 10, shared)
			require.NoError(t, err)
			assert.Equal(t, []string{zebra.PhotoUID}, allowedFilterUIDs(results))
		}
	})
	t.Run("RequestFilterWords", func(t *testing.T) {
		results, _, err := UserPhotos(form.SearchPhotos{Scope: moment.AlbumUID, Filter: "lion", Count: 10}, admin)
		require.NoError(t, err)
		assert.Equal(t, []string{lion.PhotoUID}, allowedFilterUIDs(results))
	})
	t.Run("GeoOwnFilterWords", func(t *testing.T) {
		label := entity.FirstOrCreateLabel(entity.NewLabel("Ze"+rnd.Base36(4), 0))
		require.NotNil(t, label)
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(label).Error })
		own := allowedFilterAlbum(t, "Words Geo Own "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" Ze public:true")
		require.NoError(t, entity.Db().Model(label).UpdateColumns(entity.Values{"label_name": "Ze", "label_slug": "ze", "custom_slug": "ze"}).Error)
		results, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: own.AlbumUID, Filter: own.AlbumFilter, Count: 10}, admin)
		require.NoError(t, err)
		assert.Equal(t, []string{zebra.PhotoUID}, wordsGeoUIDs(results))
	})
	t.Run("SharedPath", func(t *testing.T) {
		results, _, err := SharedPhotos(form.SearchPhotos{Scope: moment.AlbumUID, Query: "zebra", Count: 10})
		require.NoError(t, err)
		assert.Equal(t, []string{zebra.PhotoUID}, allowedFilterUIDs(results))
	})
}

// TestApplyUserPhotoTerms checks that shortcut filters from the user's words do not replace the album's.
func TestApplyUserPhotoTerms(t *testing.T) {
	user := form.SearchPhotos{Raw: true, Mono: true, Faces: "true", Favorite: "true", Scan: "true", Description: "ze*", Stack: true, Panorama: true, Fisheye: true}

	t.Run("NoStoredFilters", func(t *testing.T) {
		var f form.SearchPhotos
		applyUserPhotoTerms(&f, user, "path:2020 public:true")
		assert.Equal(t, user, f)
	})
	t.Run("StoredFilters", func(t *testing.T) {
		f := form.SearchPhotos{Video: true, Chroma: 20, Faces: "no", Favorite: "false", Scan: "false", Title: "Lake"}
		applyUserPhotoTerms(&f, user, "video:true chroma:20 faces:no favorite:false scan:false title:Lake")
		assert.Equal(t, form.SearchPhotos{Video: true, Chroma: 20, Faces: "no", Favorite: "false", Scan: "false", Title: "Lake", Stack: true, Panorama: true, Fisheye: true}, f)
	})
	t.Run("StoredWord", func(t *testing.T) {
		f := form.SearchPhotos{Video: true}
		applyUserPhotoTerms(&f, form.SearchPhotos{Raw: true}, "path:2020 video")
		assert.Equal(t, form.SearchPhotos{Video: true}, f)
	})
}

// TestApplyUserGeoTerms checks that shortcut filters from the user's words do not replace the album's.
func TestApplyUserGeoTerms(t *testing.T) {
	user := form.SearchPhotosGeo{Raw: true, Mono: true, Faces: "true", Favorite: "true", Scan: "true", Description: "ze*", Panorama: true, Fisheye: true}

	t.Run("NoStoredFilters", func(t *testing.T) {
		var f form.SearchPhotosGeo
		applyUserGeoTerms(&f, user, "path:2020 public:true")
		assert.Equal(t, user, f)
	})
	t.Run("StoredFilters", func(t *testing.T) {
		f := form.SearchPhotosGeo{Video: true, Mono: true, Faces: "no", Favorite: "false", Scan: "false", Caption: "Lake"}
		applyUserGeoTerms(&f, user, "video:true mono:true faces:no favorite:false scan:false caption:Lake")
		assert.Equal(t, form.SearchPhotosGeo{Video: true, Mono: true, Faces: "no", Favorite: "false", Scan: "false", Caption: "Lake", Panorama: true, Fisheye: true}, f)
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

// TestStoredPhotoGroups checks which filter groups a stored filter sets.
func TestStoredPhotoGroups(t *testing.T) {
	t.Run("Groups", func(t *testing.T) {
		_, g, err := storedPhotoGroups("video:true landscape:true olc:8FWC mono:true private:true")
		require.NoError(t, err)
		assert.Equal(t, storedGroups{types: true, orientation: true, location: true, chroma: true, private: true}, g)
	})
	t.Run("TextAndStack", func(t *testing.T) {
		_, g, err := storedPhotoGroups("2019 unstacked:true")
		require.NoError(t, err)
		assert.Equal(t, storedGroups{text: true, stack: true}, g)
	})
	t.Run("Words", func(t *testing.T) {
		_, g, err := storedPhotoGroups("path:2020 raw monochrome")
		require.NoError(t, err)
		assert.Equal(t, storedGroups{types: true, chroma: true}, g)
	})
	t.Run("None", func(t *testing.T) {
		stored, g, err := storedPhotoGroups("path:2020 public:true")
		require.NoError(t, err)
		assert.Equal(t, storedGroups{}, g)
		assert.True(t, stored.Public)
	})
}

// TestStoredGeoGroups checks which filter groups a stored filter sets for a geo search.
func TestStoredGeoGroups(t *testing.T) {
	t.Run("Groups", func(t *testing.T) {
		_, g, err := storedGeoGroups("type:raw square:true lat:1.5 chroma:20 private:true")
		require.NoError(t, err)
		assert.Equal(t, storedGroups{types: true, orientation: true, location: true, chroma: true, private: true}, g)
	})
	t.Run("None", func(t *testing.T) {
		_, g, err := storedGeoGroups("path:2020")
		require.NoError(t, err)
		assert.Equal(t, storedGroups{}, g)
	})
}

// TestStoredFilterErrors checks that an unusable stored filter changes nothing.
func TestStoredFilterErrors(t *testing.T) {
	_, _, err := storedPhotoGroups("foo:bar")
	assert.Error(t, err)
	_, _, err = storedGeoGroups("foo:bar")
	assert.Error(t, err)

	photo := form.SearchPhotos{Type: "image", Mono: true}
	clearStoredPhotoGroups(&photo, "video:true mono:true foo:bar")
	applyUserPhotoTerms(&photo, form.SearchPhotos{Raw: true}, "foo:bar")
	assert.Equal(t, form.SearchPhotos{Type: "image", Mono: true}, photo)

	geo := form.SearchPhotosGeo{Type: "image", Mono: true}
	clearStoredGeoGroups(&geo, "video:true mono:true foo:bar")
	applyUserGeoTerms(&geo, form.SearchPhotosGeo{Raw: true}, "foo:bar")
	assert.Equal(t, form.SearchPhotosGeo{Type: "image", Mono: true}, geo)
}
