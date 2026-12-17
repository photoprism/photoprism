package search

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/geo"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// Center of the distance tests, about 420 m north of the fixture pictures at 48.519234, 9.057997.
const distTestLat, distTestLng = 48.523, 9.058

// TestPhotosSearchDist verifies that a distance that is not a positive finite number
// gets the default distance, and that other distances are capped at the limit.
func TestPhotosSearchDist(t *testing.T) {
	admin := entity.SessionFixtures.Pointer("alice")

	photos := func(t *testing.T, f form.SearchPhotos) []string {
		f.Count = 1000
		results, _, err := UserPhotos(f, admin)
		require.NoError(t, err)
		return allowedFilterUIDs(results)
	}
	geoPhotos := func(t *testing.T, f form.SearchPhotosGeo) []string {
		f.Count = 1000
		results, err := UserPhotosGeo(f, admin)
		require.NoError(t, err)
		return wordsGeoUIDs(results)
	}
	unset := []float64{math.NaN(), math.Inf(1), math.Inf(-1), 0, -1}

	t.Run("Photos", func(t *testing.T) {
		want := photos(t, form.SearchPhotos{Lat: distTestLat, Lng: distTestLng, Dist: geo.DefaultDist})
		require.NotEmpty(t, want)
		require.Empty(t, photos(t, form.SearchPhotos{Lat: distTestLat, Lng: distTestLng, Dist: 0.1}), "pictures beyond 0.1 km are not found")
		for _, dist := range unset {
			assert.ElementsMatch(t, want, photos(t, form.SearchPhotos{Lat: distTestLat, Lng: distTestLng, Dist: dist}), dist)
		}
		atLimit := photos(t, form.SearchPhotos{Lat: distTestLat, Lng: distTestLng, Dist: geo.DistLimit})
		assert.ElementsMatch(t, atLimit, photos(t, form.SearchPhotos{Lat: distTestLat, Lng: distTestLng, Dist: geo.DistLimit * 2}))
	})
	t.Run("Geo", func(t *testing.T) {
		want := geoPhotos(t, form.SearchPhotosGeo{Lat: distTestLat, Lng: distTestLng, Dist: geo.DefaultDist})
		require.NotEmpty(t, want)
		require.Empty(t, geoPhotos(t, form.SearchPhotosGeo{Lat: distTestLat, Lng: distTestLng, Dist: 0.1}))
		for _, dist := range unset {
			assert.ElementsMatch(t, want, geoPhotos(t, form.SearchPhotosGeo{Lat: distTestLat, Lng: distTestLng, Dist: dist}), dist)
		}
		assert.ElementsMatch(t, geoPhotos(t, form.SearchPhotosGeo{Lat: distTestLat, Lng: distTestLng, Dist: geo.DistLimit}),
			geoPhotos(t, form.SearchPhotosGeo{Lat: distTestLat, Lng: distTestLng, Dist: geo.DistLimit * 2}))
	})
	t.Run("Scope", func(t *testing.T) {
		center := "lat:48.523 lng:9.058"
		want := allowedFilterAlbum(t, "Dist Default "+rnd.Base36(6), entity.AlbumMoment, center+" dist:2")
		notFinite := allowedFilterAlbum(t, "Dist NaN "+rnd.Base36(6), entity.AlbumMoment, center+" dist:NaN")
		wantUIDs := photos(t, form.SearchPhotos{Scope: want.AlbumUID})
		require.NotEmpty(t, wantUIDs)
		assert.ElementsMatch(t, wantUIDs, photos(t, form.SearchPhotos{Scope: notFinite.AlbumUID}))
		assert.ElementsMatch(t, wantUIDs, photos(t, form.SearchPhotos{Scope: notFinite.AlbumUID, Dist: math.NaN()}))
		wantGeo := geoPhotos(t, form.SearchPhotosGeo{Scope: want.AlbumUID})
		require.NotEmpty(t, wantGeo)
		assert.ElementsMatch(t, wantGeo, geoPhotos(t, form.SearchPhotosGeo{Scope: notFinite.AlbumUID}))

		// A distance stored in the album is limited to geo.ScopeDistLimit, which 200 km would exceed.
		far := allowedFilterAlbum(t, "Dist Far "+rnd.Base36(6), entity.AlbumMoment, center+" dist:200")
		limit := allowedFilterAlbum(t, "Dist Limit "+rnd.Base36(6), entity.AlbumMoment, center+" dist:50")
		atLimit := photos(t, form.SearchPhotos{Scope: limit.AlbumUID})
		require.Greater(t, len(photos(t, form.SearchPhotos{Lat: distTestLat, Lng: distTestLng, Dist: 200})), len(atLimit), "200 km reach more pictures")
		assert.ElementsMatch(t, atLimit, photos(t, form.SearchPhotos{Scope: far.AlbumUID}))
		atLimitGeo := geoPhotos(t, form.SearchPhotosGeo{Scope: limit.AlbumUID})
		require.Greater(t, len(geoPhotos(t, form.SearchPhotosGeo{Lat: distTestLat, Lng: distTestLng, Dist: 200})), len(atLimitGeo))
		assert.ElementsMatch(t, atLimitGeo, geoPhotos(t, form.SearchPhotosGeo{Scope: far.AlbumUID}))
	})
}
