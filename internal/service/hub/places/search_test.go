package places

import (
	"fmt"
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

	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestSearch(t *testing.T) {
	lat, lng := 52.5108869, 13.398947

	// The map data is updated regularly, so the center of a city may move slightly.
	const delta = 0.05

	t.Run("Success", func(t *testing.T) {
		l, err := Search("Berlin", "de", 10)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, l, 1)

		if len(l) > 0 {
			assert.Equal(t, "Berlin", l[0].City)
			assert.Equal(t, "de", l[0].Country)
			assert.InDelta(t, lat, l[0].Lat, delta)
			assert.InDelta(t, lng, l[0].Lng, delta)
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
			assert.InDelta(t, lat, l[0].Lat, delta)
			assert.InDelta(t, lng, l[0].Lng, delta)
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
	t.Run("NotFound", func(t *testing.T) {
		server, conns := newConnCountServer(t, http.StatusNotFound, `[]`)
		prevUrls := SearchServiceUrls
		t.Cleanup(func() { SearchServiceUrls = prevUrls })
		SearchServiceUrls = []string{server.URL + "/v1/search"}

		for _, q := range []string{"Berlin", "Munich"} {
			results, err := Search(q, "en", 1)
			require.NoError(t, err)
			assert.NotNil(t, results)
			assert.Empty(t, results)
		}

		assert.Equal(t, int32(1), conns.Load())
	})
	for name, status := range map[string]int{"Redirect": http.StatusTemporaryRedirect, "ServerError": http.StatusInternalServerError} {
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

func TestSearch_NotFound(t *testing.T) {
	var requests atomic.Int32

	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	prevLog := log
	t.Cleanup(func() { log = prevLog })
	log = logger

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("[]"))
	}))
	t.Cleanup(server.Close)

	prevUrls, prevRetries := SearchServiceUrls, Retries
	t.Cleanup(func() { SearchServiceUrls, Retries = prevUrls, prevRetries })
	SearchServiceUrls, Retries = []string{server.URL + "/v1/search"}, 1

	t.Run("EmptyResults", func(t *testing.T) {
		results, err := Search(rnd.UUID(), "en", 10)
		require.NoError(t, err)
		require.NotNil(t, results)
		assert.Empty(t, results)
	})
	t.Run("Cached", func(t *testing.T) {
		q := rnd.UUID()
		before := requests.Load()

		for i := 0; i < 2; i++ {
			results, err := Search(q, "en", 10)
			require.NoError(t, err)
			assert.Empty(t, results)
		}

		assert.Equal(t, before+1, requests.Load())
	})
	t.Run("NoLogAboveTrace", func(t *testing.T) {
		hook.Reset()

		_, err := Search(rnd.UUID(), "en", 10)
		require.NoError(t, err)
		require.NotEmpty(t, hook.AllEntries())

		for _, entry := range hook.AllEntries() {
			assert.Equal(t, logrus.TraceLevel, entry.Level, entry.Message)
		}
	})
}

func TestSearch_NotFoundBody(t *testing.T) {
	logger, _ := test.NewNullLogger()
	prevLog, prevThrottle := log, SearchErrorThrottle
	t.Cleanup(func() { log, SearchErrorThrottle = prevLog, prevThrottle })
	log, SearchErrorThrottle = logger, &rate.Sometimes{Interval: time.Hour}

	for name, body := range map[string]string{"Html": "<html>Not Found</html>", "Object": `{"error":"not found"}`} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(body))
			}))
			t.Cleanup(server.Close)

			prevUrls, prevRetries := SearchServiceUrls, Retries
			t.Cleanup(func() { SearchServiceUrls, Retries = prevUrls, prevRetries })
			SearchServiceUrls, Retries = []string{server.URL + "/v1/search"}, 1

			q := rnd.UUID()

			for i := 0; i < 2; i++ {
				_, err := Search(q, "en", 10)
				require.Error(t, err, i)
			}
		})
	}
	t.Run("Null", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("null"))
		}))
		t.Cleanup(server.Close)

		prevUrls, prevRetries := SearchServiceUrls, Retries
		t.Cleanup(func() { SearchServiceUrls, Retries = prevUrls, prevRetries })
		SearchServiceUrls, Retries = []string{server.URL + "/v1/search"}, 1

		results, err := Search(rnd.UUID(), "en", 10)
		require.NoError(t, err)
		require.NotNil(t, results)
		assert.Empty(t, results)
	})
}

func TestLogSearchError(t *testing.T) {
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)

	prevLog, prevSometimes := log, SearchErrorThrottle
	t.Cleanup(func() { log, SearchErrorThrottle = prevLog, prevSometimes })
	log, SearchErrorThrottle = logger, &rate.Sometimes{Interval: time.Hour}

	t.Run("ErrorOncePerInterval", func(t *testing.T) {
		logSearchError("places: search request to %s failed (%s)", "example.com", "timeout")
		logSearchError("places: search request to %s failed (%s)", "example.com", "timeout")

		entries := hook.AllEntries()
		require.Len(t, entries, 2)
		assert.Equal(t, logrus.ErrorLevel, entries[0].Level)
		assert.Equal(t, logrus.DebugLevel, entries[1].Level)
		assert.Equal(t, "places: search request to example.com failed (timeout)", entries[1].Message)
	})
	t.Run("FailedRequest", func(t *testing.T) {
		hook.Reset()
		SearchErrorThrottle = &rate.Sometimes{Interval: time.Hour}

		prevUrls, prevRetries, prevDelay := SearchServiceUrls, Retries, RetryDelay
		t.Cleanup(func() { SearchServiceUrls, Retries, RetryDelay = prevUrls, prevRetries, prevDelay })
		SearchServiceUrls, Retries, RetryDelay = []string{"https://127.0.0.1:1/v1/search"}, 1, 0

		for _, q := range []string{rnd.UUID(), rnd.UUID()} {
			_, err := Search(q, "en", 10)
			require.Error(t, err)
		}

		var levels []logrus.Level

		for _, entry := range hook.AllEntries() {
			if entry.Level <= logrus.DebugLevel {
				levels = append(levels, entry.Level)
			}
		}

		assert.Equal(t, []logrus.Level{logrus.ErrorLevel, logrus.DebugLevel}, levels)
	})
	for name, response := range map[string]struct {
		status int
		body   string
	}{"Decode": {http.StatusOK, `{"error":1}`}, "Status": {http.StatusServiceUnavailable, "[]"}} {
		t.Run(name, func(t *testing.T) {
			hook.Reset()
			SearchErrorThrottle = &rate.Sometimes{Interval: time.Hour}

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(response.status)
				_, _ = w.Write([]byte(response.body))
			}))
			t.Cleanup(server.Close)

			prevUrls, prevRetries := SearchServiceUrls, Retries
			t.Cleanup(func() { SearchServiceUrls, Retries = prevUrls, prevRetries })
			SearchServiceUrls, Retries = []string{server.URL + "/v1/search"}, 1

			for _, q := range []string{rnd.UUID(), rnd.UUID()} {
				_, err := Search(q, "en", 10)
				require.Error(t, err)
			}

			var levels []logrus.Level

			for _, entry := range hook.AllEntries() {
				if entry.Level <= logrus.DebugLevel {
					levels = append(levels, entry.Level)
				}
			}

			assert.Equal(t, []logrus.Level{logrus.ErrorLevel, logrus.DebugLevel}, levels)
		})
	}
}
