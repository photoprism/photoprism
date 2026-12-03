package places

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLatLng(t *testing.T) {
	lat := 52.5208
	lng := 13.40953

	t.Run("Local", func(t *testing.T) {
		l, err := LatLng(lat, lng, LocalLocale)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, LocalLocale, l.Locale)
		assert.Equal(t, "Berliner Fernsehturm", l.Name())
		assert.Equal(t, "Berlin", l.City())
		assert.Equal(t, "de", l.CountryCode())
	})
	t.Run("Englisb", func(t *testing.T) {
		l, err := LatLng(lat, lng, "en")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "en", l.Locale)
		assert.Equal(t, "Fernsehturm Berlin", l.Name())
		assert.Equal(t, "Berlin", l.City())
		assert.Equal(t, "de", l.CountryCode())
	})
	t.Run("MissingLng", func(t *testing.T) {
		l, err := LatLng(1, 0, LocalLocale)
		assert.Error(t, err, "places: skipping lat 0.000000, lng 0.000000")
		t.Log(l)
	})
	t.Run("MissingLat", func(t *testing.T) {
		l, err := LatLng(0, 1, LocalLocale)
		assert.Error(t, err, "places: skipping lat 0.000000, lng 0.000000")
		t.Log(l)
	})
	t.Run("Cached", func(t *testing.T) {
		location := Location{
			ID:          "1e95998417cc",
			LocLat:      52.51961810676184,
			LocLng:      13.40806264572578,
			LocName:     "TestLocation",
			LocStreet:   "",
			LocPostcode: "",
			LocCategory: "test",
			Place:       Place{PlaceID: "1"},
			Cached:      true,
		}

		_, err := LatLng(location.LocLat, location.LocLng, LocalLocale)

		if err != nil {
			t.Fatal(err)
		}

		cachedLoc, cacheErr := LatLng(location.LocLat, location.LocLng, LocalLocale)

		if cacheErr != nil {
			t.Fatal(cacheErr)
		}
		assert.Equal(t, true, cachedLoc.Cached)
	})
}

func TestLatLng_CloseResponse(t *testing.T) {
	coords := [][2]float64{{48.137154, 11.576124}, {50.110924, 8.682127}}

	t.Run("Success", func(t *testing.T) {
		server, conns := newConnCountServer(t, http.StatusOK, `{"id":"s2:47a85a63f","place":{"label":"Test"}}`)
		prevUrls := ReverseServiceUrls
		t.Cleanup(func() { ReverseServiceUrls = prevUrls })
		ReverseServiceUrls = []string{server.URL + "/v1/reverse"}

		for _, c := range coords {
			l, err := LatLng(c[0], c[1], "en")
			require.NoError(t, err)
			assert.Equal(t, "s2:47a85a63f", l.ID)
		}

		assert.Equal(t, int32(1), conns.Load())
	})
	for name, status := range map[string]int{"Redirect": http.StatusTemporaryRedirect, "NotFound": http.StatusNotFound, "ServerError": http.StatusInternalServerError} {
		t.Run(name, func(t *testing.T) {
			server, conns := newConnCountServer(t, status, `{"error":"failed"}`)
			prevUrls := ReverseServiceUrls
			t.Cleanup(func() { ReverseServiceUrls = prevUrls })
			ReverseServiceUrls = []string{server.URL + "/v1/reverse"}

			for _, c := range coords {
				_, err := LatLng(c[0], c[1], "en")
				require.Error(t, err)
				assert.ErrorContains(t, err, fmt.Sprintf("failed with code %d", status))
			}

			assert.Equal(t, int32(1), conns.Load())
		})
	}
}

func TestLatLng_Redirect(t *testing.T) {
	serverUrl, hits := newRedirectServer(t)
	prevUrls := ReverseServiceUrls
	t.Cleanup(func() { ReverseServiceUrls = prevUrls })
	ReverseServiceUrls = []string{serverUrl + "/v1/reverse"}

	_, err := LatLng(48.137154, 11.576124, "en")
	require.Error(t, err)
	assert.ErrorContains(t, err, fmt.Sprintf("failed with code %d", http.StatusTemporaryRedirect))
	assert.Equal(t, int32(0), hits.Load())
}
