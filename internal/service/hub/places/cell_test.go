package places

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/geo/s2"
)

func TestCell(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		lat := 52.51961810676184
		lng := 13.40806264572578
		id := s2.Token(lat, lng)

		l, err := Cell(id, DefaultLocale)

		if err != nil {
			t.Fatal(err)
		}

		assert.False(t, l.Cached)
		assert.Equal(t, "Berlin", l.City())
		assert.Equal(t, "de", l.CountryCode())
	})
	t.Run("MissingId", func(t *testing.T) {
		l, err := Cell("", DefaultLocale)
		assert.Error(t, err, "places: invalid location id ")
		t.Log(l)
	})
	t.Run("WrongId", func(t *testing.T) {
		l, err := Cell("2", DefaultLocale)
		assert.Error(t, err, "places: skipping lat 0.000000, lng 0.000000")
		t.Log(l)
	})
	t.Run("ShortId", func(t *testing.T) {
		l, err := Cell("ab", DefaultLocale)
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

		l, err := Cell(location.ID, DefaultLocale)
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, false, l.Cached)
		l2, err2 := Cell("1e95998417cc", DefaultLocale)

		if err2 != nil {
			t.Fatal(err2)
		}
		assert.Equal(t, true, l2.Cached)
	})
}

func TestCell_CloseResponse(t *testing.T) {
	ids := []string{s2.Token(48.137154, 11.576124), s2.Token(50.110924, 8.682127)}

	t.Run("Success", func(t *testing.T) {
		server, conns := newConnCountServer(t, http.StatusOK, `{"id":"s2:47a85a63f","place":{"label":"Test"}}`)
		prevUrls := LocationServiceUrls
		t.Cleanup(func() { LocationServiceUrls = prevUrls })
		LocationServiceUrls = []string{server.URL + "/v1/location/%s"}

		for _, id := range ids {
			l, err := Cell(id, "en")
			require.NoError(t, err)
			assert.Equal(t, "s2:47a85a63f", l.ID)
		}

		assert.Equal(t, int32(1), conns.Load())
	})
	for name, status := range map[string]int{"Redirect": http.StatusTemporaryRedirect, "NotFound": http.StatusNotFound, "ServerError": http.StatusInternalServerError} {
		t.Run(name, func(t *testing.T) {
			server, conns := newConnCountServer(t, status, `{"error":"failed"}`)
			prevUrls := LocationServiceUrls
			t.Cleanup(func() { LocationServiceUrls = prevUrls })
			LocationServiceUrls = []string{server.URL + "/v1/location/%s"}

			for _, id := range ids {
				_, err := Cell(id, "en")
				require.Error(t, err)
				assert.ErrorContains(t, err, fmt.Sprintf("failed with code %d", status))
			}

			assert.Equal(t, int32(1), conns.Load())
		})
	}
}

func TestCell_Redirect(t *testing.T) {
	serverUrl, hits := newRedirectServer(t)
	prevUrls := LocationServiceUrls
	t.Cleanup(func() { LocationServiceUrls = prevUrls })
	LocationServiceUrls = []string{serverUrl + "/v1/location/%s"}

	_, err := Cell(s2.Token(48.137154, 11.576124), "en")
	require.Error(t, err)
	assert.ErrorContains(t, err, fmt.Sprintf("failed with code %d", http.StatusTemporaryRedirect))
	assert.Equal(t, int32(0), hits.Load())
}
