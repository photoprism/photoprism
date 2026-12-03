package places

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestGetRequest(t *testing.T) {
	t.Run("RejectUnsupportedScheme", func(t *testing.T) {
		if _, err := GetRequest("file:///tmp/location.json", "en"); err == nil {
			t.Fatal("expected error for unsupported scheme")
		}
	})
	t.Run("Success", func(t *testing.T) {
		prevRetries := Retries
		prevDelay := RetryDelay
		prevAgent := UserAgent
		prevKey := Key
		prevSecret := Secret
		defer func() {
			Retries = prevRetries
			RetryDelay = prevDelay
			UserAgent = prevAgent
			Key = prevKey
			Secret = prevSecret
		}()

		Retries = 1
		RetryDelay = 0
		UserAgent = "PhotoPrism/TestSuite"
		Key = ""
		Secret = ""

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("Accept-Language"); got != "de" {
				t.Fatalf("expected locale header 'de', got %q", got)
			}

			if got := r.Header.Get("User-Agent"); got != UserAgent {
				t.Fatalf("expected user agent %q, got %q", UserAgent, got)
			}

			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		resp, err := GetRequest(server.URL+"/v1/location/test", "de")
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if resp == nil {
			t.Fatal("expected response")
		}
		_ = resp.Body.Close()
	})
	t.Run("InvalidURL", func(t *testing.T) {
		prevRetries := Retries
		prevDelay := RetryDelay
		defer func() {
			Retries = prevRetries
			RetryDelay = prevDelay
		}()

		Retries = 1
		RetryDelay = 10 * time.Millisecond
		if _, err := GetRequest("://invalid", "en"); err == nil {
			t.Fatal("expected URL parse error")
		}
	})
	t.Run("RetryOnConnectionError", func(t *testing.T) {
		prevRetries := Retries
		prevDelay := RetryDelay
		prevAgent := UserAgent
		prevKey := Key
		prevSecret := Secret
		defer func() {
			Retries = prevRetries
			RetryDelay = prevDelay
			UserAgent = prevAgent
			Key = prevKey
			Secret = prevSecret
		}()

		Retries = 3
		RetryDelay = 0
		UserAgent = "PhotoPrism/TestSuite"
		Key = ""
		Secret = ""

		var attempts int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Drop the connection on the first attempt to simulate a transient
			// connection-level failure, then answer normally on the retry.
			if atomic.AddInt32(&attempts, 1) == 1 {
				if hj, ok := w.(http.Hijacker); ok {
					if conn, _, hjErr := hj.Hijack(); hjErr == nil {
						_ = conn.Close()
						return
					}
				}
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		resp, err := GetRequest(server.URL+"/v1/reverse", "en")
		if err != nil {
			t.Fatalf("expected success after retry, got %v", err)
		}
		if resp == nil {
			t.Fatal("expected response")
		}
		_ = resp.Body.Close()
		if got := atomic.LoadInt32(&attempts); got < 2 {
			t.Fatalf("expected at least 2 attempts (a retry), got %d", got)
		}
	})
}

// TestServiceHost verifies host extraction and query stripping for log safety.
func TestServiceHost(t *testing.T) {
	t.Run("WithQuery", func(t *testing.T) {
		if got := serviceHost("https://places.photoprism.app/v1/reverse?lat=52.520000&lng=13.405000"); got != "places.photoprism.app" {
			t.Fatalf("expected host without query, got %q", got)
		}
	})
	t.Run("PathOnly", func(t *testing.T) {
		if got := serviceHost("https://places.photoprism.xyz/v1/location/1e95998417cc"); got != "places.photoprism.xyz" {
			t.Fatalf("expected host, got %q", got)
		}
	})
	t.Run("HostlessStripsQuery", func(t *testing.T) {
		// No host to extract, but the query (coordinates) must still be dropped.
		if got := serviceHost("/v1/reverse?lat=52.520000&lng=13.405000"); got != "/v1/reverse" {
			t.Fatalf("expected query stripped, got %q", got)
		}
	})
	t.Run("Unparseable", func(t *testing.T) {
		if got := serviceHost("://nope"); got != "://nope" {
			t.Fatalf("expected raw fallback, got %q", got)
		}
	})
}

// TestSafeError verifies that a *url.Error's embedded request URL is dropped.
func TestSafeError(t *testing.T) {
	t.Run("StripsURLError", func(t *testing.T) {
		err := &url.Error{Op: "Get", URL: "https://places.photoprism.app/v1/reverse?lat=52.520000&lng=13.405000", Err: errors.New("tls: EOF")}
		got := safeError(err)
		if got != "tls: EOF" {
			t.Fatalf("expected underlying error only, got %q", got)
		}
		if strings.Contains(got, "lat=") || strings.Contains(got, "reverse") {
			t.Fatalf("coordinates leaked into log message: %q", got)
		}
	})
	t.Run("PlainError", func(t *testing.T) {
		if got := safeError(errors.New("boom")); got != "boom" {
			t.Fatalf("expected passthrough, got %q", got)
		}
	})
	t.Run("Nil", func(t *testing.T) {
		if got := safeError(nil); got != "" {
			t.Fatalf("expected empty string, got %q", got)
		}
	})
}

func TestNewTransport(t *testing.T) {
	tr := newTransport()
	if tr == nil {
		t.Fatal("expected transport")
	}
	if tr.MaxIdleConnsPerHost != 16 {
		t.Fatalf("expected MaxIdleConnsPerHost 16, got %d", tr.MaxIdleConnsPerHost)
	}
	if tr.MaxIdleConns != 64 {
		t.Fatalf("expected MaxIdleConns 64, got %d", tr.MaxIdleConns)
	}
	if tr.IdleConnTimeout != 90*time.Second {
		t.Fatalf("expected IdleConnTimeout 90s, got %s", tr.IdleConnTimeout)
	}
}

// newConnCountServer starts a test server that answers with status and body and counts the connections it accepts.
// The body is followed by whitespace that a JSON decoder leaves unread, so a reused connection shows it was drained.
func newConnCountServer(t *testing.T, status int, body string) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	conns := &atomic.Int32{}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body + strings.Repeat(" ", 16<<10)))
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			conns.Add(1)
		}
	}
	server.Start()
	t.Cleanup(server.Close)

	prevRetries, prevDelay := Retries, RetryDelay
	t.Cleanup(func() {
		Retries, RetryDelay = prevRetries, prevDelay
		clientCache.Flush()
	})

	Retries = 1
	RetryDelay = 0
	clientCache.Flush()

	return server, conns
}

// testBody records how many bytes were read from it and whether it was closed.
type testBody struct {
	r      io.Reader
	read   int64
	closed bool
}

func (b *testBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.read += int64(n)
	return n, err
}

func (b *testBody) Close() error {
	b.closed = true
	return nil
}

func TestCloseResponse(t *testing.T) {
	t.Run("Drained", func(t *testing.T) {
		body := &testBody{r: strings.NewReader("remaining")}
		closeResponse(&http.Response{Body: body})
		assert.Equal(t, int64(9), body.read)
		assert.True(t, body.closed)
	})
	t.Run("Bounded", func(t *testing.T) {
		body := &testBody{r: strings.NewReader(strings.Repeat("x", maxDrainBytes+100))}
		closeResponse(&http.Response{Body: body})
		assert.Equal(t, int64(maxDrainBytes), body.read)
		assert.True(t, body.closed)
	})
	t.Run("Nil", func(t *testing.T) {
		closeResponse(nil)
		closeResponse(&http.Response{})
	})
}
