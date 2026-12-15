package places

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"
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
	t.Run("InvalidCoordinates", func(t *testing.T) {
		var requests atomic.Int32

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			_, _ = w.Write([]byte(`{"id":"s2:47a85a63f"}`))
		}))
		t.Cleanup(server.Close)

		prevUrls, prevRetries := ReverseServiceUrls, Retries
		t.Cleanup(func() { ReverseServiceUrls, Retries = prevUrls, prevRetries })
		ReverseServiceUrls, Retries = []string{server.URL + "/v1/reverse"}, 1

		for _, c := range [][2]float64{{91, 10}, {-91, 10}, {10, 400}, {10, -400}} {
			_, err := LatLng(c[0], c[1], "en")
			assert.ErrorIs(t, err, ErrInvalidCoordinates, c)
		}

		assert.Equal(t, int32(0), requests.Load())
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

func TestLogReverseError(t *testing.T) {
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)

	prevLog, prevSometimes := log, ReverseErrorThrottle
	t.Cleanup(func() { log, ReverseErrorThrottle = prevLog, prevSometimes })
	log, ReverseErrorThrottle = logger, &rate.Sometimes{Interval: time.Hour}

	// levels returns the levels of the captured entries at debug level and above.
	levels := func() (result []logrus.Level) {
		for _, entry := range hook.AllEntries() {
			if entry.Level <= logrus.DebugLevel {
				result = append(result, entry.Level)
			}
		}

		return result
	}

	// coords returns random coordinates, since the location cache outlives the test.
	coords := func() (float64, float64) {
		return 10 + rand.Float64()*40, 10 + rand.Float64()*40
	}

	t.Run("ErrorOncePerInterval", func(t *testing.T) {
		logReverseError("places: location request to %s failed (%s)", "example.com", "timeout")
		logReverseError("places: location request to %s failed (%s)", "example.com", "timeout")

		entries := hook.AllEntries()
		require.Len(t, entries, 2)
		assert.Equal(t, logrus.ErrorLevel, entries[0].Level)
		assert.Equal(t, logrus.DebugLevel, entries[1].Level)
		assert.Equal(t, "places: location request to example.com failed (timeout)", entries[1].Message)
	})
	t.Run("FailedRequest", func(t *testing.T) {
		hook.Reset()
		ReverseErrorThrottle = &rate.Sometimes{Interval: time.Hour}

		prevUrls, prevRetries, prevDelay := ReverseServiceUrls, Retries, RetryDelay
		t.Cleanup(func() { ReverseServiceUrls, Retries, RetryDelay = prevUrls, prevRetries, prevDelay })
		ReverseServiceUrls, Retries, RetryDelay = []string{"https://127.0.0.1:1/v1/reverse"}, 1, 0

		for range 2 {
			lat, lng := coords()
			_, err := LatLng(lat, lng, "en")
			require.Error(t, err)
		}

		assert.Equal(t, []logrus.Level{logrus.ErrorLevel, logrus.DebugLevel}, levels())
		assert.Contains(t, hook.LastEntry().Message, "places: location request to 127.0.0.1:1 failed")
	})
	t.Run("SeparateFromSearch", func(t *testing.T) {
		hook.Reset()
		ReverseErrorThrottle = &rate.Sometimes{Interval: time.Hour}

		prevSearch := SearchErrorThrottle
		t.Cleanup(func() { SearchErrorThrottle = prevSearch })
		SearchErrorThrottle = &rate.Sometimes{Interval: time.Hour}
		SearchErrorThrottle.Do(func() {})

		logReverseError("places: location request to %s failed (%s)", "example.com", "timeout")

		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.ErrorLevel, hook.LastEntry().Level)
	})
	t.Run("Decode", func(t *testing.T) {
		hook.Reset()
		ReverseErrorThrottle = &rate.Sometimes{Interval: time.Hour}

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"id":1}`))
		}))
		t.Cleanup(server.Close)

		prevUrls, prevRetries := ReverseServiceUrls, Retries
		t.Cleanup(func() { ReverseServiceUrls, Retries = prevUrls, prevRetries })
		ReverseServiceUrls, Retries = []string{server.URL + "/v1/reverse"}, 1

		for range 2 {
			lat, lng := coords()
			_, err := LatLng(lat, lng, "en")
			require.Error(t, err)
		}

		assert.Equal(t, []logrus.Level{logrus.ErrorLevel, logrus.DebugLevel}, levels())
		assert.Contains(t, hook.LastEntry().Message, "(decode location result)")
	})
}
