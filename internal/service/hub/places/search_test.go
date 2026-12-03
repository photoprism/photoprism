package places

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestSearch(t *testing.T) {
	lat, lng := 52.5108869, 13.398947

	t.Run("Success", func(t *testing.T) {
		l, err := Search("Berlin", "de", 10)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, l, 1)

		if len(l) > 0 {
			assert.Equal(t, "Berlin", l[0].City)
			assert.Equal(t, "de", l[0].Country)
			assert.Equal(t, lat, l[0].Lat)
			assert.Equal(t, lng, l[0].Lng)
		}
	})
	t.Run("MissingQuery", func(t *testing.T) {
		l, err := Search("", "", 10)
		assert.Len(t, l, 0)
		assert.Error(t, err, "places: invalid location id ")
	})
	t.Run("Cached", func(t *testing.T) {
		l, err := Search("Berlin, Deutschland", "de", 10)
		if err != nil {
			t.Fatal(err)
		}
		assert.Len(t, l, 1)

		if len(l) > 0 {
			assert.Equal(t, "Berlin", l[0].City)
			assert.Equal(t, "de", l[0].Country)
			assert.Equal(t, lat, l[0].Lat)
			assert.Equal(t, lng, l[0].Lng)
		}

		l, err = Search("Berlin, Deutschland", "de", 10)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, l, 1)

		if len(l) > 0 {
			assert.Equal(t, "Berlin", l[0].City)
			assert.Equal(t, "de", l[0].Country)
		}
	})
}

func TestSearch_Locale(t *testing.T) {
	var got []string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Accept-Language"))
		_, _ = w.Write([]byte("[]"))
	}))
	defer server.Close()

	prevUrls, prevRetries, prevDefault := SearchServiceUrls, Retries, DefaultLocale
	t.Cleanup(func() {
		SearchServiceUrls, Retries, DefaultLocale = prevUrls, prevRetries, prevDefault
	})

	SearchServiceUrls = []string{server.URL + "/v1/search"}
	Retries = 1

	search := func(t *testing.T, q, locale string) []string {
		got = nil
		_, err := Search(q, locale, 1)
		require.NoError(t, err)
		return got
	}

	t.Run("Default", func(t *testing.T) {
		DefaultLocale = LocalLocale
		assert.Equal(t, []string{"local"}, search(t, rnd.UUID(), ""))
		assert.Equal(t, []string{"local"}, search(t, rnd.UUID(), "local"))
		DefaultLocale = "de"
		assert.Equal(t, []string{"de"}, search(t, rnd.UUID(), ""))
		DefaultLocale = LocalLocale
	})
	t.Run("Explicit", func(t *testing.T) {
		assert.Equal(t, []string{"en"}, search(t, rnd.UUID(), "en"))
		assert.Equal(t, []string{"de"}, search(t, rnd.UUID(), "de"))
		assert.Equal(t, []string{"pt-BR"}, search(t, rnd.UUID(), "pt_BR"))
		assert.Equal(t, []string{"zh-TW"}, search(t, rnd.UUID(), "zh-tw"))
	})
	t.Run("Invalid", func(t *testing.T) {
		DefaultLocale = LocalLocale
		for _, s := range []string{"x", "e n", "../de", "en\r\nX: y", "und"} {
			assert.Equal(t, []string{"local"}, search(t, rnd.UUID(), s), s)
		}
	})
	t.Run("CacheKey", func(t *testing.T) {
		q := rnd.UUID()
		assert.Equal(t, []string{"de"}, search(t, q, "de"))
		assert.Equal(t, []string{"en"}, search(t, q, "en"))
		assert.Empty(t, search(t, q, "de"))
		assert.Empty(t, search(t, q, "DE"))
	})
}

func TestSearch_CloseResponse(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		server, conns := newConnCountServer(t, http.StatusOK, `[{"id":"s2:47a85a63f","name":"Berlin"}]`)
		prevUrls := SearchServiceUrls
		t.Cleanup(func() { SearchServiceUrls = prevUrls })
		SearchServiceUrls = []string{server.URL + "/v1/search"}

		for _, q := range []string{"Berlin", "Munich"} {
			results, err := Search(q, "en", 1)
			require.NoError(t, err)
			require.Len(t, results, 1)
			assert.Equal(t, "Berlin", results[0].Name)
		}

		assert.Equal(t, int32(1), conns.Load())
	})
	for name, status := range map[string]int{"Redirect": http.StatusTemporaryRedirect, "NotFound": http.StatusNotFound, "ServerError": http.StatusInternalServerError} {
		t.Run(name, func(t *testing.T) {
			server, conns := newConnCountServer(t, status, `{"error":"failed"}`)
			prevUrls := SearchServiceUrls
			t.Cleanup(func() { SearchServiceUrls = prevUrls })
			SearchServiceUrls = []string{server.URL + "/v1/search"}

			for _, q := range []string{"Berlin", "Munich"} {
				_, err := Search(q, "en", 1)
				require.Error(t, err)
				assert.ErrorContains(t, err, fmt.Sprintf("failed with code %d", status))
			}

			assert.Equal(t, int32(1), conns.Load())
		})
	}
}

func TestSearch_Redirect(t *testing.T) {
	serverUrl, hits := newRedirectServer(t)
	prevUrls := SearchServiceUrls
	t.Cleanup(func() { SearchServiceUrls = prevUrls })
	SearchServiceUrls = []string{serverUrl + "/v1/search"}

	_, err := Search("Berlin", "en", 1)
	require.Error(t, err)
	assert.ErrorContains(t, err, fmt.Sprintf("failed with code %d", http.StatusTemporaryRedirect))
	assert.Equal(t, int32(0), hits.Load())
}
