package hub

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// flakyServer records the request bodies it receives and, for as many requests as failures specifies,
// closes the connection after reading the body, so the client sees a failed attempt.
type flakyServer struct {
	mu       sync.Mutex
	failures int
	bodies   []string
}

// ServeHTTP records the body and either closes the connection or answers with an empty JSON object.
func (s *flakyServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)

	s.mu.Lock()
	s.bodies = append(s.bodies, string(body))
	fail := len(s.bodies) <= s.failures
	s.mu.Unlock()

	if hijacker, ok := w.(http.Hijacker); fail && ok {
		if conn, _, err := hijacker.Hijack(); err == nil {
			_ = conn.Close()
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{}`))
}

// Bodies returns the request bodies received so far.
func (s *flakyServer) Bodies() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.bodies...)
}

// dialError returns the error of a connection that could not be established, naming the attempt.
func dialError(attempt int) error {
	return &net.OpError{Op: "dial", Net: "tcp", Err: fmt.Errorf("attempt %d failed", attempt)}
}

// attemptTransport records the request bodies and fails the first failures round trips with a dial error
// that names the attempt. Later round trips go to next.
type attemptTransport struct {
	failures int
	next     http.RoundTripper
	bodies   []string
}

// RoundTrip records the request body and fails it with a dial error or passes it to next.
func (a *attemptTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()
	a.bodies = append(a.bodies, string(body))

	if len(a.bodies) <= a.failures || a.next == nil {
		return nil, dialError(len(a.bodies))
	}

	req.Body = io.NopCloser(bytes.NewReader(body))
	return a.next.RoundTrip(req)
}

// countingTransport counts the round trips it passes to next.
type countingTransport struct {
	next  http.RoundTripper
	count int
}

// RoundTrip counts the request and passes it to the next transport.
func (c *countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c.count++
	return c.next.RoundTrip(req)
}

func TestSendRequest(t *testing.T) {
	payload := `{"ClientVersion":"test","ApiToken":"` + strings.Repeat("x", 512) + `"}`

	newRequest := func(t *testing.T, method, url string) *http.Request {
		t.Helper()
		req, err := http.NewRequest(method, url, bytes.NewReader([]byte(payload)))
		require.NoError(t, err)
		return req
	}

	for name, method := range map[string]string{"Post": http.MethodPost, "Put": http.MethodPut} {
		t.Run(name, func(t *testing.T) {
			t.Run("RetrySendsFullBody", func(t *testing.T) {
				flaky := &flakyServer{}
				server := httptest.NewServer(flaky)
				defer server.Close()

				transport := &attemptTransport{failures: 1, next: http.DefaultTransport}
				r, err := sendRequest(&http.Client{Transport: transport}, newRequest(t, method, server.URL))
				require.NoError(t, err)
				_ = r.Body.Close()

				assert.Equal(t, http.StatusOK, r.StatusCode)
				assert.Equal(t, []string{payload, payload}, transport.bodies)
				assert.Equal(t, []string{payload}, flaky.Bodies())
			})
			t.Run("FirstErrorReported", func(t *testing.T) {
				transport := &attemptTransport{failures: requestAttempts}

				_, err := sendRequest(&http.Client{Transport: transport}, newRequest(t, method, "https://example.com/v1/hello"))
				require.Error(t, err)
				assert.ErrorContains(t, err, "attempt 1 failed")
				assert.Equal(t, []string{payload, payload, payload}, transport.bodies)
			})
			t.Run("SentOnce", func(t *testing.T) {
				flaky := &flakyServer{failures: requestAttempts}
				server := httptest.NewServer(flaky)
				defer server.Close()

				r, err := sendRequest(&http.Client{}, newRequest(t, method, server.URL))
				require.Error(t, err)
				assert.Nil(t, r)
				assert.NotContains(t, err.Error(), "ContentLength")
				assert.Equal(t, []string{payload}, flaky.Bodies())
			})
		})
	}

	t.Run("RetriedWhenRefused", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		addr := l.Addr().String()
		require.NoError(t, l.Close())

		counter := &countingTransport{next: http.DefaultTransport}
		_, err = sendRequest(&http.Client{Transport: counter}, newRequest(t, http.MethodPost, "http://"+addr))
		require.Error(t, err)
		assert.Equal(t, requestAttempts, counter.count)
	})
	t.Run("WithoutGetBody", func(t *testing.T) {
		transport := &attemptTransport{failures: requestAttempts}

		req, err := http.NewRequest(http.MethodPut, "https://example.com/v1/hello", io.NopCloser(strings.NewReader(payload)))
		require.NoError(t, err)
		require.Nil(t, req.GetBody)

		_, err = sendRequest(&http.Client{Transport: transport}, req)
		require.Error(t, err)
		assert.Equal(t, []string{payload}, transport.bodies)
	})
	t.Run("GetBodyError", func(t *testing.T) {
		transport := &attemptTransport{failures: requestAttempts}
		req := newRequest(t, http.MethodPut, "https://example.com/v1/hello")
		req.GetBody = func() (io.ReadCloser, error) { return nil, errors.New("body unavailable") }

		_, err := sendRequest(&http.Client{Transport: transport}, req)
		require.Error(t, err)
		assert.ErrorContains(t, err, "attempt 1 failed")
		assert.Equal(t, []string{payload}, transport.bodies)
	})
}

func TestRetryable(t *testing.T) {
	wrap := func(err error) error {
		return &url.Error{Op: "Post", URL: "https://example.com", Err: err}
	}

	assert.True(t, retryable(wrap(&net.OpError{Op: "dial", Err: errors.New("refused")})))
	assert.True(t, retryable(wrap(&net.OpError{Op: "proxyconnect", Err: errors.New("refused")})))
	assert.True(t, retryable(wrap(&net.DNSError{Err: "no such host"})))
	assert.False(t, retryable(wrap(&net.OpError{Op: "read", Err: errors.New("reset")})))
	assert.False(t, retryable(wrap(errors.New("EOF"))))
	assert.False(t, retryable(nil))
}
