package search

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// allowedFilterPhoto creates a picture with a title and a date taken under the given folder.
func allowedFilterPhoto(t *testing.T, dir, name, title string, taken time.Time) *entity.Photo {
	t.Helper()

	photo := scopeBasePathPhoto(t, dir, name)
	require.NoError(t, entity.Db().Model(photo).UpdateColumns(entity.Values{
		"photo_title": title, "taken_at": taken, "taken_at_local": taken, "photo_year": taken.Year(), "photo_month": int(taken.Month()),
	}).Error)

	return photo
}

// allowedFilterAlbum creates an album and removes it when the test ends.
func allowedFilterAlbum(t *testing.T, title, albumType, filter string, photos ...*entity.Photo) *entity.Album {
	t.Helper()

	album := entity.NewAlbum(title, albumType)
	album.AlbumFilter = filter
	require.NoError(t, album.Create())

	if len(photos) > 0 {
		require.Len(t, album.AddPhotos(entity.Photos(photos)), len(photos))
	}

	t.Cleanup(func() {
		_ = entity.UnscopedDb().Where("album_uid = ?", album.AlbumUID).Delete(&entity.PhotoAlbum{}).Error
		_ = album.DeletePermanently()
		entity.FlushAlbumCache()
	})

	return album
}

// allowedFilterUIDs returns the photo UIDs of the results.
func allowedFilterUIDs(results PhotoResults) []string {
	uids := make([]string, 0, len(results))

	for _, r := range results {
		uids = append(uids, r.PhotoUID)
	}

	return uids
}

// TestLimitPhotoFilters checks which searches apply only the allowed filters.
func TestLimitPhotoFilters(t *testing.T) {
	smart := allowedFilterAlbum(t, "Limit Smart "+rnd.Base36(6), entity.AlbumMoment, "path:limit-"+rnd.Base36(6)+" public:true")
	manual := allowedFilterAlbum(t, "Limit Manual "+rnd.Base36(6), entity.AlbumManual, "")
	admin := entity.SessionFixtures.Pointer("alice")
	visitor := entity.SessionFixtures.Pointer("visitor")

	t.Run("NoSession", func(t *testing.T) {
		limit, album := limitPhotoFilters(smart.AlbumUID, nil, false)
		assert.False(t, limit)
		assert.Empty(t, album.AlbumUID)
	})
	t.Run("Shared", func(t *testing.T) {
		limit, album := limitPhotoFilters(manual.AlbumUID, nil, true)
		assert.True(t, limit)
		assert.Equal(t, manual.AlbumUID, album.AlbumUID)
	})
	t.Run("FullDetailNoScope", func(t *testing.T) {
		limit, album := limitPhotoFilters("", admin, false)
		assert.False(t, limit)
		assert.Empty(t, album.AlbumUID)
	})
	t.Run("FullDetailManualAlbum", func(t *testing.T) {
		limit, album := limitPhotoFilters(manual.AlbumUID, admin, false)
		assert.False(t, limit)
		assert.Equal(t, manual.AlbumUID, album.AlbumUID)
	})
	t.Run("FullDetailStoredFilter", func(t *testing.T) {
		limit, album := limitPhotoFilters(smart.AlbumUID, admin, false)
		assert.True(t, limit)
		assert.Equal(t, smart.AlbumUID, album.AlbumUID)
	})
	t.Run("Visitor", func(t *testing.T) {
		limit, _ := limitPhotoFilters("", visitor, false)
		assert.True(t, limit)
	})
	t.Run("UnknownAlbum", func(t *testing.T) {
		limit, album := limitPhotoFilters(rnd.GenerateUID(entity.AlbumUID), admin, false)
		assert.True(t, limit)
		assert.Empty(t, album.AlbumUID)
	})
	t.Run("InvalidScope", func(t *testing.T) {
		limit, album := limitPhotoFilters("invalid", admin, false)
		assert.False(t, limit)
		assert.Empty(t, album.AlbumUID)
	})
}

// TestScopeAlbum checks that a found album is reused and other UIDs are looked up only when not limited.
func TestScopeAlbum(t *testing.T) {
	album := allowedFilterAlbum(t, "Scope Album "+rnd.Base36(6), entity.AlbumManual, "")

	t.Run("Reuse", func(t *testing.T) {
		found := entity.Album{AlbumUID: album.AlbumUID, AlbumTitle: "Reused"}
		result, err := scopeAlbum(album.AlbumUID, found, true)
		require.NoError(t, err)
		assert.Equal(t, "Reused", result.AlbumTitle)
	})
	t.Run("Lookup", func(t *testing.T) {
		result, err := scopeAlbum(album.AlbumUID, entity.Album{AlbumUID: rnd.GenerateUID(entity.AlbumUID)}, false)
		require.NoError(t, err)
		assert.Equal(t, album.AlbumTitle, result.AlbumTitle)
	})
	t.Run("LimitedNoSecondLookup", func(t *testing.T) {
		_, err := scopeAlbum(album.AlbumUID, entity.Album{}, true)
		assert.ErrorIs(t, err, ErrNotFound)
	})
	t.Run("NotFound", func(t *testing.T) {
		_, err := scopeAlbum(rnd.GenerateUID(entity.AlbumUID), entity.Album{}, false)
		assert.Error(t, err)
	})
}

// TestAllowedFaces checks that only face counts, yes and no are kept.
func TestAllowedFaces(t *testing.T) {
	t.Run("Count", func(t *testing.T) {
		assert.Equal(t, "3", allowedFaces("3"))
	})
	t.Run("YesNo", func(t *testing.T) {
		assert.Equal(t, "yes", allowedFaces("yes"))
		assert.Equal(t, "no", allowedFaces("no"))
	})
	t.Run("Other", func(t *testing.T) {
		assert.Equal(t, "", allowedFaces("new"))
		assert.Equal(t, "", allowedFaces("PN6QO5INYTUSAATOFL43LL2ABAV5ACZG"))
	})
}

// allowedFilterFill returns a copy of the form struct with every field set to a non-zero value.
func allowedFilterFill(t *testing.T, form any) any {
	t.Helper()

	v := reflect.New(reflect.TypeOf(form)).Elem()

	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)

		switch f.Kind() {
		case reflect.String:
			f.SetString("2")
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Int, reflect.Int16, reflect.Int64:
			f.SetInt(2)
		case reflect.Uint32:
			f.SetUint(2)
		case reflect.Float64:
			f.SetFloat(2)
		case reflect.Struct:
			f.Set(reflect.ValueOf(time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC)))
		default:
			t.Fatalf("unsupported field type %s", f.Type())
		}
	}

	return v.Interface()
}

// allowedFilterKept returns the names of the fields that are not zero.
func allowedFilterKept(form any) []string {
	v := reflect.ValueOf(form)
	kept := make([]string, 0, v.NumField())

	for i := 0; i < v.NumField(); i++ {
		if !v.Field(i).IsZero() {
			kept = append(kept, v.Type().Field(i).Name)
		}
	}

	return kept
}

// TestLimitedPhotoFilters checks that a limited search keeps every request field without a detail tag.
func TestLimitedPhotoFilters(t *testing.T) {
	t.Run("Photos", func(t *testing.T) {
		f := allowedFilterFill(t, form.SearchPhotos{}).(form.SearchPhotos)
		form.ClearDetail(&f)
		f.Faces = allowedFaces(f.Faces)
		assert.ElementsMatch(t, allowedFilterUntagged(form.SearchPhotos{}), allowedFilterKept(f))
	})
	t.Run("Geo", func(t *testing.T) {
		f := allowedFilterFill(t, form.SearchPhotosGeo{}).(form.SearchPhotosGeo)
		form.ClearDetail(&f)
		f.Faces = allowedFaces(f.Faces)
		assert.ElementsMatch(t, allowedFilterUntagged(form.SearchPhotosGeo{}), allowedFilterKept(f))
	})
}

// allowedFilterUntagged returns the names of the fields without a detail tag.
func allowedFilterUntagged(v any) []string {
	names := make([]string, 0)

	for name, tag := range form.DetailFields(reflect.TypeOf(v)) {
		if tag == "" {
			names = append(names, name)
		}
	}

	return names
}

// TestLimitsPhotoFilters checks the exported check for a session and scope.
func TestLimitsPhotoFilters(t *testing.T) {
	smart := allowedFilterAlbum(t, "Limits Smart "+rnd.Base36(6), entity.AlbumMoment, "path:limits-"+rnd.Base36(6)+" public:true")
	admin := entity.SessionFixtures.Pointer("alice")

	assert.False(t, LimitsPhotoFilters("", nil))
	assert.False(t, LimitsPhotoFilters("", admin))
	assert.True(t, LimitsPhotoFilters(strings.ToUpper(smart.AlbumUID), admin))
	assert.True(t, LimitsPhotoFilters("", entity.SessionFixtures.Pointer("visitor")))
}

// TestPhotosAllowedFilters checks how request filters apply inside albums and for the share path.
func TestPhotosAllowedFilters(t *testing.T) {
	base := "allowed-" + rnd.Base36(8)
	zebra := allowedFilterPhoto(t, base, "zebra", "Zebra", time.Date(2019, 7, 1, 12, 0, 0, 0, time.UTC))
	lion := allowedFilterPhoto(t, base, "lion", "Lion", time.Date(2020, 7, 1, 12, 0, 0, 0, time.UTC))
	members := []string{zebra.PhotoUID, lion.PhotoUID}

	smart := allowedFilterAlbum(t, "Allowed Smart "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" public:true")
	manual := allowedFilterAlbum(t, "Allowed Manual "+rnd.Base36(6), entity.AlbumManual, "", zebra, lion)
	admin := entity.SessionFixtures.Pointer("alice")

	t.Run("StoredFilterAlbumIgnoresListedOut", func(t *testing.T) {
		results, _, err := UserPhotos(form.SearchPhotos{Scope: smart.AlbumUID, Query: "person:Zebra", Count: 10}, admin)
		require.NoError(t, err)
		assert.ElementsMatch(t, members, allowedFilterUIDs(results))
	})
	t.Run("StoredFilterAlbumAppliesTitle", func(t *testing.T) {
		results, _, err := UserPhotos(form.SearchPhotos{Scope: smart.AlbumUID, Query: "title:Zebra", Count: 10}, admin)
		require.NoError(t, err)
		assert.Equal(t, []string{zebra.PhotoUID}, allowedFilterUIDs(results))
	})
	t.Run("StoredFilterAlbumAppliesAllowed", func(t *testing.T) {
		results, _, err := UserPhotos(form.SearchPhotos{Scope: smart.AlbumUID, Query: "year:2019", Count: 10}, admin)
		require.NoError(t, err)
		assert.Equal(t, []string{zebra.PhotoUID}, allowedFilterUIDs(results))
	})
	t.Run("StoredFilterAlbumDateClick", func(t *testing.T) {
		results, _, err := UserPhotos(form.SearchPhotos{Scope: smart.AlbumUID, Query: "taken:2019-07-01", Count: 10}, admin)
		require.NoError(t, err)
		assert.Equal(t, []string{zebra.PhotoUID}, allowedFilterUIDs(results))
	})
	t.Run("StoredFilterAlbumKeepsAlbumFields", func(t *testing.T) {
		results, _, err := UserPhotos(form.SearchPhotos{Scope: smart.AlbumUID, Query: "path:2002", Count: 10}, admin)
		require.NoError(t, err)
		assert.ElementsMatch(t, members, allowedFilterUIDs(results))
	})
	t.Run("ScopeFromQueryRefused", func(t *testing.T) {
		for _, q := range []string{"s:" + manual.AlbumUID, "filter:\"title:Zebra\""} {
			_, _, err := SharedPhotos(form.SearchPhotos{Scope: smart.AlbumUID, Query: q, Count: 10})
			assert.ErrorIs(t, err, ErrBadRequest, q)
		}
	})
	t.Run("ManualAlbumUnchanged", func(t *testing.T) {
		results, _, err := UserPhotos(form.SearchPhotos{Scope: manual.AlbumUID, Query: "title:Zebra", Count: 10}, admin)
		require.NoError(t, err)
		assert.Equal(t, []string{zebra.PhotoUID}, allowedFilterUIDs(results))
	})
	t.Run("NoScopeUnchanged", func(t *testing.T) {
		results, _, err := UserPhotos(form.SearchPhotos{Query: "title:Zebra path:" + base, Count: 10}, admin)
		require.NoError(t, err)
		assert.Equal(t, []string{zebra.PhotoUID}, allowedFilterUIDs(results))
	})
	t.Run("SharedIgnoresListedOut", func(t *testing.T) {
		for _, q := range []string{"person:Zebra", "subject:Zebra", "unsorted:true", "id:abc", "album:Allowed*"} {
			results, _, err := SharedPhotos(form.SearchPhotos{Scope: manual.AlbumUID, Query: q, Count: 10})
			require.NoError(t, err, q)
			assert.ElementsMatch(t, members, allowedFilterUIDs(results), q)
		}
	})
	t.Run("SharedIgnoresParams", func(t *testing.T) {
		results, _, err := SharedPhotos(form.SearchPhotos{Scope: manual.AlbumUID, Person: "Zebra", Unsorted: true, ID: "abc", Count: 10})
		require.NoError(t, err)
		assert.ElementsMatch(t, members, allowedFilterUIDs(results))
	})
	t.Run("GuestMap", func(t *testing.T) {
		link := entity.NewUserLink(manual.AlbumUID, entity.UserFixtures.Pointer("alice").UserUID)
		require.NoError(t, link.Save())
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(&link).Error })

		user := entity.UserFixtures.Get("guest")
		require.Positive(t, user.RedeemToken(link.LinkToken))
		t.Cleanup(func() {
			_ = entity.UnscopedDb().Where("share_uid = ? AND user_uid = ?", manual.AlbumUID, user.UserUID).Delete(&entity.UserShare{}).Error
		})

		guest := &entity.Session{}
		guest.SetUser(&user)
		require.True(t, guest.HasShare(manual.AlbumUID))
		require.False(t, guest.SeesFullDetail(acl.ResourcePhotos))

		for q, expected := range map[string]int{"": 2, "title:Zebra": 1, "path:2002": 0, "camera:9999": 0, "person:Zebra": 2} {
			results, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: manual.AlbumUID, Query: q, Count: 10}, guest)
			require.NoError(t, err, q)
			assert.Len(t, results, expected, q)
		}

		// The review gate the handler sets on searches without a scope stays in place for a limited search.
		quality := lion.PhotoQuality
		require.NoError(t, entity.Db().Model(lion).UpdateColumn("photo_quality", 1).Error)
		t.Cleanup(func() { _ = entity.Db().Model(lion).UpdateColumn("photo_quality", quality).Error })
		unscoped, err := UserPhotosGeo(form.SearchPhotosGeo{Count: 1000}, guest)
		require.NoError(t, err)
		gated, err := UserPhotosGeo(form.SearchPhotosGeo{Quality: 3, Count: 1000}, guest)
		require.NoError(t, err)
		assert.Contains(t, wordsGeoUIDs(unscoped), lion.PhotoUID)
		assert.NotContains(t, wordsGeoUIDs(gated), lion.PhotoUID)
		assert.Contains(t, wordsGeoUIDs(gated), zebra.PhotoUID)
	})
	t.Run("SharedFacesCountOnly", func(t *testing.T) {
		results, _, err := SharedPhotos(form.SearchPhotos{Scope: manual.AlbumUID, Query: "faces:new", Count: 10})
		require.NoError(t, err)
		assert.ElementsMatch(t, members, allowedFilterUIDs(results))

		geo, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: smart.AlbumUID, Query: "faces:new", Count: 10}, admin)
		require.NoError(t, err)
		assert.Len(t, geo, 2)
	})
	t.Run("SharedAppliesNamesAndTitles", func(t *testing.T) {
		for q, expected := range map[string][]string{"title:Zebra": {zebra.PhotoUID}, "name:zebra": {zebra.PhotoUID}, "path:2002": {}, "path:" + base: members} {
			results, _, err := SharedPhotos(form.SearchPhotos{Scope: manual.AlbumUID, Query: q, Count: 10})
			require.NoError(t, err, q)
			assert.ElementsMatch(t, expected, allowedFilterUIDs(results), q)
		}
	})
	t.Run("SharedAppliesAllowed", func(t *testing.T) {
		results, _, err := SharedPhotos(form.SearchPhotos{Scope: manual.AlbumUID, Query: "year:2020", Count: 10})
		require.NoError(t, err)
		assert.Equal(t, []string{lion.PhotoUID}, allowedFilterUIDs(results))
	})
	t.Run("SharedPagingAndSort", func(t *testing.T) {
		first, _, err := SharedPhotos(form.SearchPhotos{Scope: manual.AlbumUID, Count: 1, Offset: 0, Order: "title", Merged: true})
		require.NoError(t, err)
		second, _, err := SharedPhotos(form.SearchPhotos{Scope: manual.AlbumUID, Count: 1, Offset: 1, Order: "title", Merged: true})
		require.NoError(t, err)
		reversed, _, err := SharedPhotos(form.SearchPhotos{Scope: manual.AlbumUID, Count: 1, Offset: 0, Order: "title", Reverse: true, Merged: true})
		require.NoError(t, err)
		assert.Equal(t, []string{lion.PhotoUID}, allowedFilterUIDs(first))
		assert.Equal(t, []string{zebra.PhotoUID}, allowedFilterUIDs(second))
		assert.Equal(t, []string{zebra.PhotoUID}, allowedFilterUIDs(reversed))
	})
	t.Run("SharedStoredFilterAlbum", func(t *testing.T) {
		results, _, err := SharedPhotos(form.SearchPhotos{Scope: smart.AlbumUID, Query: "person:Zebra", Count: 10})
		require.NoError(t, err)
		assert.ElementsMatch(t, members, allowedFilterUIDs(results))
	})
	t.Run("VisitorSession", func(t *testing.T) {
		var tokens []string

		for _, album := range []*entity.Album{manual, smart} {
			link := entity.NewUserLink(album.AlbumUID, entity.UserFixtures.Pointer("alice").UserUID)
			require.NoError(t, link.Save())
			t.Cleanup(func() { _ = entity.UnscopedDb().Delete(&link).Error })
			tokens = append(tokens, link.LinkToken)
		}

		visitor := *entity.SessionFixtures.Pointer("visitor")
		visitor.SetData(&entity.SessionData{Tokens: tokens})
		require.True(t, visitor.HasShare(smart.AlbumUID))

		for _, scope := range []string{manual.AlbumUID, smart.AlbumUID} {
			results, _, err := UserPhotos(form.SearchPhotos{Scope: scope, Query: "person:Zebra", Unsorted: true, Person: "Zebra", Count: 10}, &visitor)
			require.NoError(t, err, scope)
			assert.ElementsMatch(t, members, allowedFilterUIDs(results), scope)

			results, _, err = UserPhotos(form.SearchPhotos{Scope: scope, Query: "year:2020", Count: 10}, &visitor)
			require.NoError(t, err, scope)
			assert.Equal(t, []string{lion.PhotoUID}, allowedFilterUIDs(results), scope)

			geo, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: scope, Query: "person:Zebra", Count: 10}, &visitor)
			require.NoError(t, err, scope)
			assert.Len(t, geo, 2, scope)

			// The map keeps the filters whose values /photos returns to the visitor.
			geo, err = UserPhotosGeo(form.SearchPhotosGeo{Scope: scope, Query: "camera:9999", Count: 10}, &visitor)
			require.NoError(t, err, scope)
			assert.Empty(t, geo, scope)

			geo, err = UserPhotosGeo(form.SearchPhotosGeo{Scope: scope, Query: "title:Zebra", Count: 10}, &visitor)
			require.NoError(t, err, scope)
			assert.Len(t, geo, 1, scope)
		}
	})
	t.Run("StoredFilterAlbumRouteParams", func(t *testing.T) {
		results, _, err := UserPhotos(form.SearchPhotos{Scope: smart.AlbumUID, Country: "de", Count: 10}, admin)
		require.NoError(t, err)
		assert.Empty(t, results)
	})
	t.Run("AlbumPhotosKeepsAlbumFilter", func(t *testing.T) {
		for _, shared := range []bool{true, false} {
			results, err := AlbumPhotos(*smart, 10, shared)
			require.NoError(t, err)
			assert.ElementsMatch(t, members, allowedFilterUIDs(results))
		}
	})
	t.Run("GeoStoredFilterAlbum", func(t *testing.T) {
		results, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: smart.AlbumUID, Query: "person:Zebra", Count: 10}, admin)
		require.NoError(t, err)
		uids := make([]string, 0, len(results))
		for _, r := range results {
			uids = append(uids, r.PhotoUID)
		}
		assert.ElementsMatch(t, members, uids)
	})
	t.Run("GeoStoredFilterAppliesAllowed", func(t *testing.T) {
		results, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: smart.AlbumUID, Query: "year:2019", Count: 10}, admin)
		require.NoError(t, err)
		require.Len(t, results, 1)
		assert.Equal(t, zebra.PhotoUID, results[0].PhotoUID)
	})
}

// TestClearStoredPhotoGroups checks that request filters of a group the stored filter sets are cleared.
func TestClearStoredPhotoGroups(t *testing.T) {
	typeRequest := func() form.SearchPhotos {
		return form.SearchPhotos{Type: "image", Photo: true, Raw: true, Year: "2020"}
	}
	for _, filter := range []string{"type:video", "photo:true", "image:true", "raw:true", "live:true", "video:true", "animated:true",
		"audio:true", "vector:true", "document:true", "media:true", "videos", "video", "audio", "sounds", "documents", "document",
		"vectors", "vector", "animated", "gifs", "gif", "live", "raws", "raw"} {
		f := typeRequest()
		clearStoredPhotoGroups(&f, filter)
		assert.Equal(t, form.SearchPhotos{Year: "2020"}, f, filter)
	}
	for _, filter := range []string{"portrait:true", "landscape:true", "square:true"} {
		f := form.SearchPhotos{Portrait: true, Landscape: true, Square: true, Year: "2020"}
		clearStoredPhotoGroups(&f, filter)
		assert.Equal(t, form.SearchPhotos{Year: "2020"}, f, filter)
	}
	for _, filter := range []string{"s2:47", "olc:8FWC", "lat:1.5", "lng:1.5", "near:ps6sg6be2lvl0yh7", "latlng:1,2,3,4", "dist:5"} {
		f := form.SearchPhotos{S2: "47", Olc: "8FWC", Near: "ps6sg6be2lvl0yh7", Dist: 50, Lat: 1, Lng: 2, Latlng: "1,2,3,4", Country: "de"}
		clearStoredPhotoGroups(&f, filter)
		assert.Equal(t, form.SearchPhotos{Country: "de"}, f, filter)
	}
	for _, filter := range []string{"mono:true", "chroma:20", "monochrome"} {
		f := form.SearchPhotos{Mono: true, Chroma: 30, Color: "red"}
		clearStoredPhotoGroups(&f, filter)
		assert.Equal(t, form.SearchPhotos{Color: "red"}, f, filter)
	}
	for _, filter := range []string{"stackable:true", "unstacked:true"} {
		f := form.SearchPhotos{Stackable: true, Unstacked: true, Year: "2020"}
		clearStoredPhotoGroups(&f, filter)
		assert.Equal(t, form.SearchPhotos{Year: "2020"}, f, filter)
	}
	for _, filter := range []string{"2019", "Wi"} {
		f := form.SearchPhotos{Title: "Tall", Caption: "true", Description: "x", Year: "2020"}
		clearStoredPhotoGroups(&f, filter)
		assert.Equal(t, form.SearchPhotos{Year: "2020"}, f, filter)
	}
	for _, filter := range []string{"title:Lake", "caption:Lake", "Wi title:Lake", "beach"} {
		f := form.SearchPhotos{Caption: "true", Year: "2020"}
		clearStoredPhotoGroups(&f, filter)
		assert.Equal(t, form.SearchPhotos{Caption: "true", Year: "2020"}, f, filter)
	}
	t.Run("Private", func(t *testing.T) {
		f := form.SearchPhotos{Public: true, Year: "2020"}
		clearStoredPhotoGroups(&f, "private:true")
		assert.Equal(t, form.SearchPhotos{Year: "2020"}, f)
	})
	t.Run("Unrelated", func(t *testing.T) {
		f := form.SearchPhotos{Type: "image", Portrait: true, S2: "47", Mono: true, Public: true, Title: "Tall", Stackable: true}
		clearStoredPhotoGroups(&f, "path:2020 public:true country:de year:2019 beach")
		assert.Equal(t, form.SearchPhotos{Type: "image", Portrait: true, S2: "47", Mono: true, Public: true, Title: "Tall", Stackable: true}, f)
	})
}

// TestClearStoredGeoGroups checks that geo request filters of a group the stored filter sets are cleared.
func TestClearStoredGeoGroups(t *testing.T) {
	request := func() form.SearchPhotosGeo {
		return form.SearchPhotosGeo{Type: "image", Raw: true, Landscape: true, S2: "47", Olc: "8FWC", Dist: 50, Mono: true, Chroma: 30, Public: true, Year: "2020"}
	}
	typeCleared := form.SearchPhotosGeo{Landscape: true, S2: "47", Olc: "8FWC", Dist: 50, Mono: true, Chroma: 30, Public: true, Year: "2020"}
	orientationCleared := form.SearchPhotosGeo{Type: "image", Raw: true, S2: "47", Olc: "8FWC", Dist: 50, Mono: true, Chroma: 30, Public: true, Year: "2020"}
	locationCleared := form.SearchPhotosGeo{Type: "image", Raw: true, Landscape: true, Mono: true, Chroma: 30, Public: true, Year: "2020"}
	chromaCleared := form.SearchPhotosGeo{Type: "image", Raw: true, Landscape: true, S2: "47", Olc: "8FWC", Dist: 50, Public: true, Year: "2020"}
	publicCleared := form.SearchPhotosGeo{Type: "image", Raw: true, Landscape: true, S2: "47", Olc: "8FWC", Dist: 50, Mono: true, Chroma: 30, Year: "2020"}

	for filter, expected := range map[string]form.SearchPhotosGeo{
		"type:video": typeCleared, "photo:true": typeCleared, "image:true": typeCleared, "raw:true": typeCleared,
		"live:true": typeCleared, "video:true": typeCleared, "animated:true": typeCleared, "audio:true": typeCleared,
		"vector:true": typeCleared, "document:true": typeCleared, "media:true": typeCleared, "videos": typeCleared,
		"sounds": typeCleared, "documents": typeCleared, "vectors": typeCleared, "gifs": typeCleared, "live": typeCleared, "raws": typeCleared,
		"portrait:true": orientationCleared, "landscape:true": orientationCleared, "square:true": orientationCleared,
		"s2:47": locationCleared, "olc:8FWC": locationCleared, "lat:1.5": locationCleared, "lng:1.5": locationCleared,
		"near:ps6sg6be2lvl0yh7": locationCleared, "latlng:1,2,3,4": locationCleared, "dist:5": locationCleared,
		"mono:true": chromaCleared, "chroma:20": chromaCleared, "monochrome": chromaCleared, "mono": chromaCleared,
		"private:true": publicCleared, "path:2020 public:true": request(),
	} {
		f := request()
		clearStoredGeoGroups(&f, filter)
		assert.Equal(t, expected, f, filter)
	}
}

// TestPhotosStoredFilterGroups checks that a request filter cannot take precedence over a related stored one.
func TestPhotosStoredFilterGroups(t *testing.T) {
	base := "groups-" + rnd.Base36(8)
	wide := allowedFilterPhoto(t, base, "wide", "Wide", time.Date(2019, 7, 1, 12, 0, 0, 0, time.UTC))
	tall := allowedFilterPhoto(t, base, "tall", "Tall", time.Date(2020, 7, 1, 12, 0, 0, 0, time.UTC))
	require.NoError(t, entity.Db().Model(&entity.File{}).Where("photo_id = ?", wide.ID).UpdateColumns(entity.Values{"file_width": 300, "file_height": 200, "file_aspect_ratio": 1.5, "file_portrait": false}).Error)
	require.NoError(t, entity.Db().Model(&entity.File{}).Where("photo_id = ?", tall.ID).UpdateColumns(entity.Values{"file_width": 200, "file_height": 300, "file_aspect_ratio": 0.67, "file_portrait": true}).Error)
	require.NoError(t, entity.Db().Model(tall).UpdateColumn("photo_private", true).Error)

	admin := entity.SessionFixtures.Pointer("alice")
	videos := allowedFilterAlbum(t, "Stored Video "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" video:true")
	videoWord := allowedFilterAlbum(t, "Stored Video Word "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" video")
	landscape := allowedFilterAlbum(t, "Stored Landscape "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" landscape:true")
	private := allowedFilterAlbum(t, "Stored Private "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" private:true")

	search := func(scope, q string) []string {
		results, _, err := UserPhotos(form.SearchPhotos{Scope: scope, Query: q, Count: 10}, admin)
		require.NoError(t, err, q)
		return allowedFilterUIDs(results)
	}

	t.Run("Type", func(t *testing.T) {
		for _, q := range []string{"type:image", "type:image|raw|video"} {
			assert.Empty(t, search(videos.AlbumUID, q), q)
			assert.Empty(t, search(videoWord.AlbumUID, q), q)
		}
	})
	t.Run("Orientation", func(t *testing.T) {
		assert.Equal(t, []string{wide.PhotoUID}, search(landscape.AlbumUID, "portrait:true"))
	})
	t.Run("Private", func(t *testing.T) {
		assert.Equal(t, []string{tall.PhotoUID}, search(private.AlbumUID, "public:true"))
	})
	t.Run("TitleFallback", func(t *testing.T) {
		fallback := allowedFilterAlbum(t, "Stored Fallback "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" Wi")
		assert.Equal(t, []string{wide.PhotoUID}, search(fallback.AlbumUID, ""))
		for _, q := range []string{"title:Tall", "caption:true", "description:Tall", "description:false"} {
			assert.Equal(t, []string{wide.PhotoUID}, search(fallback.AlbumUID, q), q)
		}

		results, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: fallback.AlbumUID, Query: "title:Tall", Count: 10}, admin)
		require.NoError(t, err)
		require.Len(t, results, 1)
		assert.Equal(t, wide.PhotoUID, results[0].PhotoUID)
	})
	t.Run("Geo", func(t *testing.T) {
		results, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: landscape.AlbumUID, Query: "portrait:true", Count: 10}, admin)
		require.NoError(t, err)
		require.Len(t, results, 1)
		assert.Equal(t, wide.PhotoUID, results[0].PhotoUID)

		results, err = UserPhotosGeo(form.SearchPhotosGeo{Scope: videoWord.AlbumUID, Query: "type:image", Count: 10}, admin)
		require.NoError(t, err)
		assert.Empty(t, results)
	})
}
