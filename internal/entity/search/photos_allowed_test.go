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

// TestLimitPhotoFilters checks which searches drop the request filters tagged with a detail level.
func TestLimitPhotoFilters(t *testing.T) {
	smart := allowedFilterAlbum(t, "Limit Smart "+rnd.Base36(6), entity.AlbumMoment, "path:limit-"+rnd.Base36(6)+" public:true")
	manual := allowedFilterAlbum(t, "Limit Manual "+rnd.Base36(6), entity.AlbumManual, "")
	admin := entity.SessionFixtures.Pointer("alice")
	unknown := rnd.GenerateUID(entity.AlbumUID)

	for _, c := range []struct {
		name, scope string
		sess        *entity.Session
		shared      bool
		limit       bool
		album       string
	}{
		{"NoSession", smart.AlbumUID, nil, false, false, ""},
		{"Shared", manual.AlbumUID, nil, true, true, manual.AlbumUID},
		{"FullDetailNoScope", "", admin, false, false, ""},
		{"FullDetailManualAlbum", manual.AlbumUID, admin, false, false, manual.AlbumUID},
		{"FullDetailStoredFilter", smart.AlbumUID, admin, false, true, smart.AlbumUID},
		{"Visitor", "", entity.SessionFixtures.Pointer("visitor"), false, true, ""},
		{"UnknownAlbum", unknown, admin, false, true, ""},
		{"InvalidScope", "invalid", admin, false, false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			limit, album := limitPhotoFilters(c.scope, c.sess, c.shared)
			assert.Equal(t, c.limit, limit)
			assert.Equal(t, c.album, album.AlbumUID)
		})
	}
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
	for in, out := range map[string]string{"3": "3", "yes": "yes", "no": "no", "new": "", "PN6QO5INYTUSAATOFL43LL2ABAV5ACZG": ""} {
		assert.Equal(t, out, allowedFaces(in), in)
	}
}

// TestAlbumTextFallback checks when an album's loose words match titles and captions.
func TestAlbumTextFallback(t *testing.T) {
	for filter, expected := range map[string]bool{
		"path:2020 Wi": true, "2019": true, "foo:bar": true,
		"path:2020 public:true": false, "Wi title:Lake": false, "Wi caption:Lake": false, "Wi description:Lake": false, "path:2020 video": false,
	} {
		assert.Equal(t, expected, albumTextFallback(filter), filter)
	}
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

// TestPhotosAllowedFilters checks which request filters apply inside albums and on the share path.
func TestPhotosAllowedFilters(t *testing.T) {
	base := "allowed-" + rnd.Base36(8)
	zebra := allowedFilterPhoto(t, base, "zebra", "Zebra", time.Date(2019, 7, 1, 12, 0, 0, 0, time.UTC))
	lion := allowedFilterPhoto(t, base, "lion", "Lion", time.Date(2020, 7, 1, 12, 0, 0, 0, time.UTC))
	members := []string{zebra.PhotoUID, lion.PhotoUID}
	z, l, none := []string{zebra.PhotoUID}, []string{lion.PhotoUID}, []string{}

	smart := allowedFilterAlbum(t, "Allowed Smart "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" public:true")
	manual := allowedFilterAlbum(t, "Allowed Manual "+rnd.Base36(6), entity.AlbumManual, "", zebra, lion)
	admin := entity.SessionFixtures.Pointer("alice")

	// A visitor with links to both albums, and a guest who redeemed a link to the manual album.
	var tokens []string
	for _, album := range []*entity.Album{manual, smart} {
		link := entity.NewUserLink(album.AlbumUID, entity.UserFixtures.Pointer("alice").UserUID)
		require.NoError(t, link.Save())
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(&link).Error })
		tokens = append(tokens, link.LinkToken)
	}
	visitor := *entity.SessionFixtures.Pointer("visitor")
	visitor.SetData(&entity.SessionData{Tokens: tokens})
	user := entity.UserFixtures.Get("guest")
	require.Positive(t, user.RedeemToken(tokens[0]))
	t.Cleanup(func() {
		_ = entity.UnscopedDb().Where("share_uid = ? AND user_uid = ?", manual.AlbumUID, user.UserUID).Delete(&entity.UserShare{}).Error
	})
	guest := &entity.Session{}
	guest.SetUser(&user)
	require.False(t, guest.SeesFullDetail(acl.ResourcePhotos))

	// Rows without a session use the share path, which has no map search.
	for _, c := range []struct {
		sess  *entity.Session
		scope string
		q     []string
		want  []string
	}{
		{admin, smart.AlbumUID, []string{"person:Zebra", "faces:new", "path:2002"}, members},
		{admin, smart.AlbumUID, []string{"title:Zebra", "year:2019", "taken:2019-07-01"}, z},
		{admin, manual.AlbumUID, []string{"title:Zebra"}, z},
		{admin, "", []string{"title:Zebra path:" + base}, z},
		{nil, manual.AlbumUID, []string{"person:Zebra", "subject:Zebra", "unsorted:true", "id:abc", "album:Allowed*", "faces:new", "path:" + base}, members},
		{nil, manual.AlbumUID, []string{"title:Zebra", "name:zebra"}, z},
		{nil, manual.AlbumUID, []string{"year:2020"}, l},
		{nil, manual.AlbumUID, []string{"path:2002"}, none},
		{nil, smart.AlbumUID, []string{"person:Zebra"}, members},
		{&visitor, manual.AlbumUID, []string{"person:Zebra"}, members},
		{&visitor, smart.AlbumUID, []string{"person:Zebra"}, members},
		{&visitor, manual.AlbumUID, []string{"title:Zebra"}, z},
		{&visitor, smart.AlbumUID, []string{"year:2020"}, l},
		{&visitor, smart.AlbumUID, []string{"camera:9999"}, none},
		{guest, manual.AlbumUID, []string{"", "person:Zebra"}, members},
		{guest, manual.AlbumUID, []string{"title:Zebra"}, z},
		{guest, manual.AlbumUID, []string{"path:2002", "camera:9999"}, none},
	} {
		for _, q := range c.q {
			var photos PhotoResults
			var err error

			if c.sess == nil {
				photos, _, err = SharedPhotos(form.SearchPhotos{Scope: c.scope, Query: q, Count: 10})
			} else {
				photos, _, err = UserPhotos(form.SearchPhotos{Scope: c.scope, Query: q, Count: 10}, c.sess)
			}

			require.NoError(t, err, q)
			assert.ElementsMatch(t, c.want, allowedFilterUIDs(photos), q)

			if c.sess != nil {
				geo, geoErr := UserPhotosGeo(form.SearchPhotosGeo{Scope: c.scope, Query: q, Count: 10}, c.sess)
				require.NoError(t, geoErr, q)
				assert.ElementsMatch(t, c.want, wordsGeoUIDs(geo), "geo "+q)
			}
		}
	}

	t.Run("ScopeFromQueryRefused", func(t *testing.T) {
		for _, q := range []string{"s:" + manual.AlbumUID, "filter:\"title:Zebra\""} {
			_, _, err := SharedPhotos(form.SearchPhotos{Scope: smart.AlbumUID, Query: q, Count: 10})
			var filterErr *form.FilterError
			assert.ErrorAs(t, err, &filterErr, q)
		}
	})
	t.Run("Params", func(t *testing.T) {
		results, _, err := SharedPhotos(form.SearchPhotos{Scope: manual.AlbumUID, Person: "Zebra", Unsorted: true, ID: "abc", Count: 10})
		require.NoError(t, err)
		assert.ElementsMatch(t, members, allowedFilterUIDs(results))
		results, _, err = UserPhotos(form.SearchPhotos{Scope: smart.AlbumUID, Country: "de", Count: 10}, admin)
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
}

// TestPhotosAlbumFields checks that the reset keeps an album's private field and that request text filters
// cannot replace its title fallback.
func TestPhotosAlbumFields(t *testing.T) {
	base := "fields-" + rnd.Base36(8)
	wide := allowedFilterPhoto(t, base, "wide", "Wide", time.Date(2019, 7, 1, 12, 0, 0, 0, time.UTC))
	tall := allowedFilterPhoto(t, base, "tall", "Tall", time.Date(2020, 7, 1, 12, 0, 0, 0, time.UTC))
	require.NoError(t, entity.Db().Model(tall).UpdateColumn("photo_private", true).Error)

	admin := entity.SessionFixtures.Pointer("alice")
	fallback := allowedFilterAlbum(t, "Fields Fallback "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" Wi")
	plain := allowedFilterAlbum(t, "Fields Plain "+rnd.Base36(6), entity.AlbumMoment, "path:"+base)
	private := allowedFilterAlbum(t, "Fields Private "+rnd.Base36(6), entity.AlbumMoment, "path:"+base+" private:true")

	for _, c := range []struct {
		album *entity.Album
		q     []string
		want  string
	}{
		{fallback, []string{"", "title:Tall", "caption:true", "description:Tall", "description:false"}, wide.PhotoUID},
		{plain, []string{"title:Tall", "description:Tall"}, tall.PhotoUID},
		{private, []string{""}, tall.PhotoUID},
	} {
		for _, q := range c.q {
			photos, _, err := UserPhotos(form.SearchPhotos{Scope: c.album.AlbumUID, Query: q, Count: 10}, admin)
			require.NoError(t, err, q)
			assert.Equal(t, []string{c.want}, allowedFilterUIDs(photos), q)
			geo, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: c.album.AlbumUID, Query: q, Count: 10}, admin)
			require.NoError(t, err, q)
			assert.Equal(t, []string{c.want}, wordsGeoUIDs(geo), "geo "+q)
		}
	}
}

func TestScopeDenied(t *testing.T) {
	album, err := entity.CachedAlbumByUID("as6sg6bxpogaaba8")
	require.NoError(t, err)

	t.Run("NoSession", func(t *testing.T) {
		assert.False(t, scopeDenied(nil, acl.ResourcePhotos, nil))
		assert.False(t, scopeDenied(nil, acl.ResourcePhotos, &album))
	})
	t.Run("LibraryAccess", func(t *testing.T) {
		admin := entity.SessionFixtures.Pointer("alice")
		assert.False(t, scopeDenied(admin, acl.ResourcePhotos, nil))
		assert.False(t, scopeDenied(admin, acl.ResourcePlaces, &album))
	})
	t.Run("Restricted", func(t *testing.T) {
		assert.True(t, scopeDenied(scopeSession("guest"), acl.ResourcePhotos, nil))
		assert.True(t, scopeDenied(scopeSession("guest"), acl.ResourcePhotos, &album))
		assert.True(t, scopeDenied(scopeVisitorWithShares(), acl.ResourcePlaces, &album))
	})
	t.Run("Shared", func(t *testing.T) {
		visitor := scopeVisitorWithShares(scopeAlbumShareToken)
		assert.False(t, scopeDenied(visitor, acl.ResourcePhotos, &album))
		assert.False(t, scopeDenied(visitor, acl.ResourcePlaces, &album))
		assert.True(t, scopeDenied(visitor, acl.ResourcePhotos, nil))
	})
}

func TestHasScope(t *testing.T) {
	assert.True(t, hasScope("as6sg6bxpogaaba8"))
	assert.True(t, hasScope("as6sg6bxpogaaba8\xff"))

	for _, s := range []string{"", " ", "0", "-1", "null", "nil", "none", "null\xff", "0\x00", "none\xff", "-1\x00", "\xffn\x00ull", "\xff"} {
		assert.False(t, hasScope(s), "%q", s)

	}

	// The answer does not change when the searches parse the form.
	for _, s := range []string{"as6sg6bxpogaaba8\xff", "null\xff", "0\x00", "\xff"} {
		photos, geo := form.SearchPhotos{Scope: s}, form.SearchPhotosGeo{Scope: s}
		_, _ = photos.ParseQueryString(), geo.ParseQueryString()
		assert.Equal(t, hasScope(s), hasScope(photos.Scope), "%q", s)
		assert.Equal(t, hasScope(s), hasScope(geo.Scope), "%q", s)
	}
}

// TestEmptyScope checks that the searches run unscoped for a scope value that counts as empty.
func TestEmptyScope(t *testing.T) {
	sess := entity.SessionFixtures.Pointer("alice")

	for _, scope := range []string{"null", "0", "null\xff", "0\x00"} {
		photos, _, err := UserPhotos(form.SearchPhotos{Scope: scope, Count: 10}, sess)
		require.NoError(t, err, scope)
		assert.NotEmpty(t, photos, scope)

		geo, err := UserPhotosGeo(form.SearchPhotosGeo{Scope: scope, Count: 10}, sess)
		require.NoError(t, err, scope)
		assert.NotEmpty(t, geo, scope)
	}
}
