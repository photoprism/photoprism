package api

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/service/hub/places"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/rnd"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// failPlacesRequests points the places service at an address that refuses connections for the duration of the test.
func failPlacesRequests(t *testing.T) {
	t.Helper()

	reverse, search, retries, delay := places.ReverseServiceUrls, places.SearchServiceUrls, places.Retries, places.RetryDelay
	places.ReverseServiceUrls = []string{"https://127.0.0.1:1/v1/reverse"}
	places.SearchServiceUrls = []string{"https://127.0.0.1:1/v1/search"}
	places.Retries, places.RetryDelay = 1, 0

	t.Cleanup(func() {
		places.ReverseServiceUrls, places.SearchServiceUrls, places.Retries, places.RetryDelay = reverse, search, retries, delay
	})
}

// resetPlacesSearchErrors starts a new log interval for failed place searches for the duration of the test.
func resetPlacesSearchErrors(t *testing.T) {
	t.Helper()

	client, handler := places.SearchErrorThrottle, placesLookupError
	places.SearchErrorThrottle = &rate.Sometimes{Interval: time.Hour}
	placesLookupError = &rate.Sometimes{Interval: time.Hour}

	t.Cleanup(func() { places.SearchErrorThrottle, placesLookupError = client, handler })
}

// servePlaces points the places service at a local server that answers every request with status and body for the
// duration of the test, and returns the number of requests it received.
func servePlaces(t *testing.T, status int, body string) *atomic.Int32 {
	t.Helper()

	requests := &atomic.Int32{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)

	reverse, search, retries := places.ReverseServiceUrls, places.SearchServiceUrls, places.Retries
	places.ReverseServiceUrls, places.SearchServiceUrls = []string{server.URL + "/v1/reverse"}, []string{server.URL + "/v1/search"}
	places.Retries = 1

	t.Cleanup(func() { places.ReverseServiceUrls, places.SearchServiceUrls, places.Retries = reverse, search, retries })

	return requests
}

// resetPlacesReverseErrors starts a new log interval for failed reverse lookups for the duration of the test.
func resetPlacesReverseErrors(t *testing.T) {
	t.Helper()

	client, handler := places.ReverseErrorThrottle, placesReverseError
	places.ReverseErrorThrottle = &rate.Sometimes{Interval: time.Hour}
	placesReverseError = &rate.Sometimes{Interval: time.Hour}

	t.Cleanup(func() { places.ReverseErrorThrottle, placesReverseError = client, handler })
}

// browserLog runs fn and returns the messages it published on the log channel that browsers receive.
func browserLog(t *testing.T, fn func()) (messages []string) {
	t.Helper()

	event.Info("force activate event system") // Force the event system to be in a working state so messages will be captured.
	sub := event.Subscribe("log.*")
	t.Cleanup(func() { event.Unsubscribe(sub) })

	fn()

	for {
		select {
		case msg := <-sub.Receiver:
			text, _ := msg.Fields["message"].(string)
			messages = append(messages, text)
		default:
			return messages
		}
	}
}

func TestGetPlacesReverse(t *testing.T) {
	t.Run("PublicMode", func(t *testing.T) {
		app, router, _ := NewApiTest()

		GetPlacesReverse(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/places/reverse?lat=52.5108869&lng=13.398947")

		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "Berlin", gjson.Get(r.Body.String(), "name").String())
	})
	t.Run("Unauthorized", func(t *testing.T) {
		app, router, conf := NewApiTest()

		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		GetPlacesReverse(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/places/reverse?lat=52.5108869&lng=13.398947")

		assert.Equal(t, http.StatusUnauthorized, r.Code)
	})
	t.Run("FeatureDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()

		conf.Options().DisablePlaces = true

		GetPlacesReverse(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/places/reverse?lat=52.5108869&lng=13.398947")

		assert.Equal(t, http.StatusForbidden, r.Code)

		conf.Options().DisablePlaces = false
	})
	t.Run("ServiceError", func(t *testing.T) {
		// A failed request is answered with a generic error.
		app, router, _ := NewApiTest()
		failPlacesRequests(t)
		resetPlacesReverseErrors(t)
		appLog, sysLog := captureLog(t), captureSystemLog(t)

		GetPlacesReverse(router)

		var r *httptest.ResponseRecorder
		browser := browserLog(t, func() {
			r = PerformRequest(app, http.MethodGet, "/api/v1/places/reverse?lat=48.1371079&lng=11.5753822")
		})

		assert.Equal(t, http.StatusInternalServerError, r.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrUnexpected), gjson.Get(r.Body.String(), "error").String())
		assert.NotContains(t, r.Body.String(), "127.0.0.1")
		assert.NotContains(t, r.Body.String(), "48.1371079")

		// The handler logs the query to the system log, not the package logger, and without the request URL.
		for _, entry := range appLog.AllEntries() {
			assert.NotContains(t, entry.Message, "48.1371079")
		}

		require.NotEmpty(t, sysLog.AllEntries())
		assert.Contains(t, sysLog.LastEntry().Message, "48.1371079")
		assert.NotContains(t, sysLog.LastEntry().Message, "127.0.0.1:1/v1")

		// The places client reports the failure on the browser log channel by host only.
		require.NotEmpty(t, browser)
		for _, msg := range browser {
			assert.NotContains(t, msg, "48.1371079")
			assert.Contains(t, msg, "dial tcp")
		}
	})
	t.Run("LatitudeMissing", func(t *testing.T) {
		app, router, _ := NewApiTest()

		GetPlacesReverse(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/places/reverse?lng=13.398947")

		assert.Equal(t, http.StatusBadRequest, r.Code)

	})
	t.Run("LongitudeMissing", func(t *testing.T) {
		app, router, _ := NewApiTest()

		GetPlacesReverse(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/places/reverse?lat=52.5108869")

		assert.Equal(t, http.StatusBadRequest, r.Code)

	})
	t.Run("RateLimited", func(t *testing.T) {
		app, router, _ := NewApiTest()
		requests := servePlaces(t, http.StatusOK, `{"id":"s2:47a85a63f"}`)

		prevLimit := limiter.Places
		limiter.Places = limiter.NewLimit(rate.Every(24*time.Hour), 3)
		t.Cleanup(func() { limiter.Places = prevLimit })

		GetPlacesReverse(router)

		// Random coordinates, since the location cache outlives the test.
		lat, lng := 10+rand.Float64()*40, 10+rand.Float64()*40
		uri := func(lat, lng float64) string {
			return fmt.Sprintf("/api/v1/places/reverse?lat=%f&lng=%f&locale=de", lat, lng)
		}

		// Cached results are charged as well.
		for i := 0; i < 3; i++ {
			r := PerformRequest(app, http.MethodGet, uri(lat, lng))
			assert.Equal(t, http.StatusOK, r.Code, i)
		}

		r := PerformRequest(app, http.MethodGet, uri(lat, lng))
		assert.Equal(t, http.StatusTooManyRequests, r.Code)

		r = PerformRequest(app, http.MethodGet, uri(lat+0.01, lng+0.01))
		assert.Equal(t, http.StatusTooManyRequests, r.Code)
		assert.Equal(t, int32(1), requests.Load())
	})
	t.Run("ZeroCoordinates", func(t *testing.T) {
		// A missing or invalid coordinate is refused before the rate limit, without a log line.
		app, router, _ := NewApiTest()
		requests := servePlaces(t, http.StatusOK, `{"id":"s2:47a85a63f"}`)

		prevLimit := limiter.Places
		limiter.Places = limiter.NewLimit(rate.Every(24*time.Hour), 1)
		t.Cleanup(func() { limiter.Places = prevLimit })

		resetPlacesReverseErrors(t)
		sysLog := captureSystemLog(t)

		GetPlacesReverse(router)

		for query, msg := range map[string]string{
			"lat=0&lng=13.398947":            "missing latitude",
			"lat=0.000&lng=13.398947":        "missing latitude",
			"lat=-&lng=13.398947":            "missing latitude",
			"lat=abc&lng=13.398947":          "missing latitude",
			"lat=52.5108869&lng=0":           "missing longitude",
			"lat=52.5108869&lng=-":           "missing longitude",
			"lat=52.5108869&lon=0":           "missing longitude",
			"lat=52.5108869&lng=abc&lon=0.0": "missing longitude",
			"lat=52.5108869&lng=360":         "missing longitude",
			"lat=52.5108869&lng=-360":        "missing longitude",
			"lat=52.5108869&lng=720":         "missing longitude",
			"lat=91&lng=13.398947":           "invalid latitude",
			"lat=-91&lng=13.398947":          "invalid latitude",
			"lat=9e9&lng=13.398947":          "invalid latitude",
		} {
			r := PerformRequest(app, http.MethodGet, "/api/v1/places/reverse?"+query)
			assert.Equal(t, http.StatusBadRequest, r.Code, query)
			assert.Equal(t, msg, gjson.Get(r.Body.String(), "error").String(), query)
		}

		assert.Empty(t, sysLog.AllEntries())

		// The refused requests, at least three per check, did not use up the minimum burst of the rate limit.
		r := PerformRequest(app, http.MethodGet, fmt.Sprintf("/api/v1/places/reverse?lat=%f&lng=%f", 10+rand.Float64()*40, -10-rand.Float64()*40))
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, int32(1), requests.Load())
	})
	t.Run("CachedLocation", func(t *testing.T) {
		// A location is returned from the service and then from the cache.
		app, router, _ := NewApiTest()
		requests := servePlaces(t, http.StatusOK, `{"id":"s2:47a85a63f","name":"Fernsehturm","place":{"id":"de:abc","label":"Berlin, Germany"}}`)

		GetPlacesReverse(router)

		// Random coordinates, since the location cache outlives the test.
		uri := fmt.Sprintf("/api/v1/places/reverse?lat=%f&lng=%f", -10-rand.Float64()*40, -10-rand.Float64()*40)

		for i := 0; i < 2; i++ {
			r := PerformRequest(app, http.MethodGet, uri)
			assert.Equal(t, http.StatusOK, r.Code, i)
			assert.Equal(t, "Fernsehturm", gjson.Get(r.Body.String(), "name").String(), i)
			assert.Equal(t, "Berlin, Germany", gjson.Get(r.Body.String(), "place.label").String(), i)
		}

		assert.Equal(t, int32(1), requests.Load())
	})
	t.Run("RepeatedServiceError", func(t *testing.T) {
		// Repeated failures are logged as an error once per interval and at debug level otherwise.
		app, router, _ := NewApiTest()
		failPlacesRequests(t)
		resetPlacesReverseErrors(t)
		sysLog := captureSystemLog(t)

		GetPlacesReverse(router)

		for i := 0; i < 3; i++ {
			uri := fmt.Sprintf("/api/v1/places/reverse?lat=%f&lng=%f", 10+rand.Float64()*40, 10+rand.Float64()*40)
			r := PerformRequest(app, http.MethodGet, uri)
			assert.Equal(t, http.StatusInternalServerError, r.Code)
		}

		var levels []logrus.Level

		for _, entry := range sysLog.AllEntries() {
			levels = append(levels, entry.Level)
			assert.Contains(t, entry.Message, "resolve location at lat")
		}

		assert.Equal(t, []logrus.Level{logrus.ErrorLevel, logrus.DebugLevel, logrus.DebugLevel}, levels)
	})
	t.Run("SeparateThrottles", func(t *testing.T) {
		// A failed reverse lookup is logged as an error after the place search throttles were used up.
		app, router, _ := NewApiTest()
		failPlacesRequests(t)
		resetPlacesSearchErrors(t)
		resetPlacesReverseErrors(t)
		placesLookupError.Do(func() {})
		places.SearchErrorThrottle.Do(func() {})
		sysLog := captureSystemLog(t)

		GetPlacesReverse(router)

		r := PerformRequest(app, http.MethodGet, fmt.Sprintf("/api/v1/places/reverse?lat=%f&lng=%f", 10+rand.Float64()*40, 10+rand.Float64()*40))
		assert.Equal(t, http.StatusInternalServerError, r.Code)

		require.Len(t, sysLog.AllEntries(), 1)
		assert.Equal(t, logrus.ErrorLevel, sysLog.LastEntry().Level)
	})
	t.Run("ServiceRefusal", func(t *testing.T) {
		// A request the service refuses answers a generic error, logged like a failure.
		app, router, _ := NewApiTest()
		servePlaces(t, http.StatusBadRequest, `{"error":"invalid s2 cell id"}`)

		resetPlacesReverseErrors(t)
		sysLog := captureSystemLog(t)

		GetPlacesReverse(router)

		for i := 0; i < 2; i++ {
			r := PerformRequest(app, http.MethodGet, fmt.Sprintf("/api/v1/places/reverse?lat=%f&lng=%f", 10+rand.Float64()*40, 10+rand.Float64()*40))
			assert.Equal(t, http.StatusInternalServerError, r.Code)
			assert.Equal(t, i18n.Msg(i18n.ErrUnexpected), gjson.Get(r.Body.String(), "error").String())
		}

		require.Len(t, sysLog.AllEntries(), 2)
		assert.Equal(t, logrus.ErrorLevel, sysLog.AllEntries()[0].Level)
		assert.Equal(t, logrus.DebugLevel, sysLog.AllEntries()[1].Level)
	})
	t.Run("CoordinateRange", func(t *testing.T) {
		// Longitudes are wrapped into -180..180 before the lookup, and latitudes beyond -90..90 are refused.
		app, router, _ := NewApiTest()
		var sent [][2]string
		var mu sync.Mutex

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			sent = append(sent, [2]string{r.URL.Query().Get("lat"), r.URL.Query().Get("lng")})
			mu.Unlock()
			_, _ = w.Write([]byte(`{"id":"s2:47a85a63f"}`))
		}))
		t.Cleanup(server.Close)

		reverse, retries := places.ReverseServiceUrls, places.Retries
		places.ReverseServiceUrls, places.Retries = []string{server.URL + "/v1/reverse"}, 1
		t.Cleanup(func() { places.ReverseServiceUrls, places.Retries = reverse, retries })

		prevLimit := limiter.Places
		limiter.Places = limiter.NewLimit(rate.Every(time.Millisecond), 100)
		t.Cleanup(func() { limiter.Places = prevLimit })

		GetPlacesReverse(router)

		// A random locale gives each run its own cache entries, since the location cache outlives the test.
		letter := func() byte { return byte('a' + rand.IntN(26)) }
		locale := string([]byte{letter(), letter(), '-', letter() - 32, letter() - 32})

		for _, c := range []struct {
			lat, lng string
			code     int
			sentLat  string
			sentLng  string
			err      string
		}{
			{lat: "%f", lng: "13.4", code: http.StatusOK, sentLng: "13.400000"},
			{lat: "%f", lng: "190", code: http.StatusOK, sentLng: "-170.000000"},
			{lat: "%f", lng: "-190", code: http.StatusOK, sentLng: "170.000000"},
			{lat: "%f", lng: "540", code: http.StatusOK, sentLng: "-180.000000"},
			{lat: "%f", lng: "180", code: http.StatusOK, sentLng: "-180.000000"},
			{lat: "%f", lng: "-180", code: http.StatusOK, sentLng: "-180.000000"},
			// Each pole is one cell, so one request per pole reaches the service.
			{lat: "90", lng: "190", code: http.StatusOK, sentLat: "90.000000", sentLng: "-170.000000"},
			{lat: "-90", lng: "-190", code: http.StatusOK, sentLat: "-90.000000", sentLng: "170.000000"},
			{lat: "-89.5", lng: "-370", code: http.StatusOK, sentLat: "-89.500000", sentLng: "-10.000000"},
			{lat: "%f", lng: "360", code: http.StatusBadRequest, err: "missing longitude"},
			{lat: "90.0001", lng: "13.4", code: http.StatusBadRequest, err: "invalid latitude"},
			{lat: "-91", lng: "13.4", code: http.StatusBadRequest, err: "invalid latitude"},
			{lat: "9e9", lng: "13.4", code: http.StatusBadRequest, err: "invalid latitude"},
			{lat: "1.2.3", lng: "13.4", code: http.StatusBadRequest, err: "invalid latitude"},
		} {
			// Random coordinates where the case leaves them open.
			lat, lng := c.lat, c.lng

			if lat == "%f" {
				lat = fmt.Sprintf("%f", -40+rand.Float64()*80)
			}

			if lng == "%f" {
				lng = fmt.Sprintf("%f", -170+rand.Float64()*340)
			}

			mu.Lock()
			sent = nil
			mu.Unlock()

			r := PerformRequest(app, http.MethodGet, "/api/v1/places/reverse?lat="+lat+"&lng="+lng+"&locale="+locale)
			assert.Equal(t, c.code, r.Code, lat, lng)

			mu.Lock()
			requests := sent
			mu.Unlock()

			if c.code == http.StatusOK {
				require.Len(t, requests, 1, lat, lng)

				if c.sentLat != "" {
					assert.Equal(t, c.sentLat, requests[0][0], lat)
				}

				if c.sentLng != "" {
					assert.Equal(t, c.sentLng, requests[0][1], lng)
				}
			} else {
				assert.Empty(t, requests, lat, lng)
				assert.Equal(t, c.err, gjson.Get(r.Body.String(), "error").String(), lat, lng)
			}
		}

		// A wrapped longitude is looked up in the cache like the longitude it wraps to.
		lat := fmt.Sprintf("%f", -40+rand.Float64()*80)

		mu.Lock()
		sent = nil
		mu.Unlock()

		for _, lng := range []string{"200.5", "-159.5"} {
			r := PerformRequest(app, http.MethodGet, "/api/v1/places/reverse?lat="+lat+"&lng="+lng+"&locale="+locale)
			assert.Equal(t, http.StatusOK, r.Code, lng)
		}

		mu.Lock()
		require.Len(t, sent, 1)
		assert.Equal(t, "-159.500000", sent[0][1])
		mu.Unlock()
	})
}

func TestGetPlacesSearch(t *testing.T) {
	t.Run("PublicMode", func(t *testing.T) {
		app, router, _ := NewApiTest()

		GetPlacesSearch(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/places/search?q=Berlin&locale=en")

		assert.Equal(t, http.StatusOK, r.Code)
		assert.LessOrEqual(t, 1, int(gjson.Get(r.Body.String(), "#").Int()))
	})
	t.Run("Unauthorized", func(t *testing.T) {
		app, router, conf := NewApiTest()

		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		GetPlacesSearch(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/places/search?q=Berlin&locale=en")

		assert.Equal(t, http.StatusUnauthorized, r.Code)
	})
	t.Run("FeatureDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()

		conf.Options().DisablePlaces = true

		GetPlacesSearch(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/places/search?q=Berlin&locale=en")

		assert.Equal(t, http.StatusForbidden, r.Code)

		conf.Options().DisablePlaces = false
	})
	t.Run("ServiceError", func(t *testing.T) {
		// A failed request is answered with a generic error.
		app, router, _ := NewApiTest()
		failPlacesRequests(t)
		resetPlacesSearchErrors(t)
		appLog, sysLog := captureLog(t), captureSystemLog(t)

		GetPlacesSearch(router)

		var r *httptest.ResponseRecorder
		browser := browserLog(t, func() {
			r = PerformRequest(app, http.MethodGet, "/api/v1/places/search?q=Neuschwanstein%20Castle&locale=en")
		})

		assert.Equal(t, http.StatusInternalServerError, r.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrUnexpected), gjson.Get(r.Body.String(), "error").String())
		assert.NotContains(t, r.Body.String(), "127.0.0.1")
		assert.NotContains(t, r.Body.String(), "Neuschwanstein")

		// The handler logs the query to the system log, not the package logger, and without the request URL.
		for _, entry := range appLog.AllEntries() {
			assert.NotContains(t, entry.Message, "Neuschwanstein")
		}

		require.NotEmpty(t, sysLog.AllEntries())
		assert.Contains(t, sysLog.LastEntry().Message, "Neuschwanstein")
		assert.NotContains(t, sysLog.LastEntry().Message, "127.0.0.1:1/v1")

		// The places client reports the failure on the browser log channel by host only.
		require.NotEmpty(t, browser)
		for _, msg := range browser {
			assert.NotContains(t, msg, "Neuschwanstein")
			assert.Contains(t, msg, "dial tcp")
		}
	})
	t.Run("RepeatedServiceError", func(t *testing.T) {
		// Repeated failures are logged as an error once per interval and at debug level otherwise.
		app, router, _ := NewApiTest()
		failPlacesRequests(t)
		resetPlacesSearchErrors(t)
		sysLog := captureSystemLog(t)

		GetPlacesSearch(router)

		for _, q := range []string{rnd.UUID(), rnd.UUID(), rnd.UUID()} {
			r := PerformRequest(app, http.MethodGet, "/api/v1/places/search?q="+q)
			assert.Equal(t, http.StatusInternalServerError, r.Code)
		}

		var levels []logrus.Level

		for _, entry := range sysLog.AllEntries() {
			levels = append(levels, entry.Level)
		}

		assert.Equal(t, []logrus.Level{logrus.ErrorLevel, logrus.DebugLevel, logrus.DebugLevel}, levels)
	})
	t.Run("NoResults", func(t *testing.T) {
		// A query without matches is answered with an empty list and logs no error.
		app, router, _ := NewApiTest()
		var requests atomic.Int32

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("[]"))
		}))
		t.Cleanup(server.Close)

		search, retries := places.SearchServiceUrls, places.Retries
		places.SearchServiceUrls, places.Retries = []string{server.URL + "/v1/search"}, 1
		t.Cleanup(func() { places.SearchServiceUrls, places.Retries = search, retries })

		resetPlacesSearchErrors(t)
		sysLog := captureSystemLog(t)

		GetPlacesSearch(router)

		q := rnd.UUID()

		for i := 0; i < 2; i++ {
			r := PerformRequest(app, http.MethodGet, "/api/v1/places/search?q="+q+"&locale=en")
			assert.Equal(t, http.StatusOK, r.Code, i)
			assert.JSONEq(t, "[]", r.Body.String(), i)
		}

		assert.Equal(t, int32(1), requests.Load())
		assert.Empty(t, sysLog.AllEntries())
	})
	t.Run("RateLimited", func(t *testing.T) {
		app, router, _ := NewApiTest()
		var requests atomic.Int32

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			_, _ = w.Write([]byte("[]"))
		}))
		t.Cleanup(server.Close)

		search, retries, prevLimit := places.SearchServiceUrls, places.Retries, limiter.Places
		places.SearchServiceUrls, places.Retries = []string{server.URL + "/v1/search"}, 1
		limiter.Places = limiter.NewLimit(rate.Every(24*time.Hour), 3)
		t.Cleanup(func() { places.SearchServiceUrls, places.Retries, limiter.Places = search, retries, prevLimit })

		GetPlacesSearch(router)

		// Cached results are charged as well.
		q := rnd.UUID()

		for i := 0; i < 3; i++ {
			r := PerformRequest(app, http.MethodGet, "/api/v1/places/search?q="+q)
			assert.Equal(t, http.StatusOK, r.Code, i)
		}

		r := PerformRequest(app, http.MethodGet, "/api/v1/places/search?q="+q)
		assert.Equal(t, http.StatusTooManyRequests, r.Code)
		assert.Equal(t, int32(1), requests.Load())

		r = PerformRequest(app, http.MethodGet, "/api/v1/places/search?q="+rnd.UUID())
		assert.Equal(t, http.StatusTooManyRequests, r.Code)
		assert.Equal(t, int32(1), requests.Load())
	})
	t.Run("EmptyQuery", func(t *testing.T) {
		app, router, _ := NewApiTest()

		GetPlacesSearch(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/places/search?q=&locale=en")

		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("Locale", func(t *testing.T) {
		// Requests without a valid locale use the configured places locale, like reverse lookups.
		app, router, conf := NewApiTest()
		var got []string

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = append(got, r.Header.Get("Accept-Language"))
			_, _ = w.Write([]byte("[]"))
		}))
		t.Cleanup(server.Close)

		search, retries := places.SearchServiceUrls, places.Retries
		places.SearchServiceUrls, places.Retries = []string{server.URL + "/v1/search"}, 1
		t.Cleanup(func() { places.SearchServiceUrls, places.Retries = search, retries })

		GetPlacesSearch(router)
		require.Equal(t, places.LocalLocale, conf.PlacesLocale())

		for query, expected := range map[string]string{
			"":              conf.PlacesLocale(),
			"&locale=x":     conf.PlacesLocale(),
			"&locale=de":    "de",
			"&locale=pt_BR": "pt-BR",
		} {
			got = nil
			r := PerformRequest(app, http.MethodGet, "/api/v1/places/search?q="+rnd.UUID()+query)
			assert.Equal(t, http.StatusOK, r.Code, query)
			require.Len(t, got, 1, query)
			assert.Equal(t, expected, got[0], query)
		}
	})
}
