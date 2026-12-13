package cluster

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/clean"
)

func TestNewPortalClient(t *testing.T) {
	t.Run("ReturnsRedirect", func(t *testing.T) {
		var targetHits atomic.Int32

		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			targetHits.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer target.Close()

		// The target shares the host name with the Portal.
		portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+r.URL.Path, http.StatusTemporaryRedirect) //nolint:gosec // test server
		}))
		defer portal.Close()

		req, err := http.NewRequest(http.MethodPost, portal.URL+"/api/v1/oauth/token", nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer secret")

		resp, err := NewPortalClient(5 * time.Second).Do(req)
		require.NoError(t, err)
		_ = resp.Body.Close()

		assert.Equal(t, http.StatusTemporaryRedirect, resp.StatusCode)
		assert.Equal(t, int32(0), targetHits.Load())
	})
	t.Run("Timeout", func(t *testing.T) {
		assert.Equal(t, 3*time.Second, NewPortalClient(3*time.Second).Timeout)
	})
}

func TestPortalRedirect(t *testing.T) {
	request := func(rawUrl string) *http.Request {
		u, err := url.Parse(rawUrl)
		require.NoError(t, err)
		return &http.Request{URL: u}
	}

	t.Run("NotRedirect", func(t *testing.T) {
		assert.NoError(t, PortalRedirect("https://portal.example.com", nil))

		for _, status := range []int{http.StatusOK, http.StatusCreated, http.StatusBadRequest, http.StatusNotFound, http.StatusInternalServerError} {
			assert.NoError(t, PortalRedirect("https://portal.example.com", &http.Response{StatusCode: status}))
		}
	})
	t.Run("AbsoluteLocation", func(t *testing.T) {
		resp := &http.Response{
			StatusCode: http.StatusMovedPermanently,
			Status:     "301 Moved Permanently",
			Header:     http.Header{"Location": {"https://portal.example.com/api/v1/oauth/token"}},
			Request:    request("http://portal.example.com/api/v1/oauth/token"),
		}

		err := PortalRedirect("http://portal.example.com", resp)

		var redirectErr *PortalRedirectError
		require.True(t, errors.As(err, &redirectErr))
		assert.Equal(t, "http://portal.example.com", redirectErr.PortalUrl)
		assert.Equal(t, "https://portal.example.com/api/v1/oauth/token", redirectErr.Location)
		assert.Equal(t, "portal URL http://portal.example.com redirects to https://portal.example.com/api/v1/oauth/token (status 301), configure the URL the portal serves", err.Error())
	})
	t.Run("RelativeLocation", func(t *testing.T) {
		resp := &http.Response{
			StatusCode: http.StatusPermanentRedirect,
			Status:     "308 Permanent Redirect",
			Header:     http.Header{"Location": {"/portal/api/v1/cluster/theme"}},
			Request:    request("https://example.com/api/v1/cluster/theme"),
		}

		var redirectErr *PortalRedirectError
		require.True(t, errors.As(PortalRedirect("https://example.com", resp), &redirectErr))
		assert.Equal(t, "https://example.com/portal/api/v1/cluster/theme", redirectErr.Location)
	})
	t.Run("SpaceInQuery", func(t *testing.T) {
		resp := &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": {"https://other.example.com/login?a=1 token=abc123"}},
			Request:    request("https://portal.example.com/api/v1/oauth/token"),
		}

		err := PortalRedirect("https://portal.example.com", resp)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "abc123")
	})
	t.Run("UnparsablePortalUrl", func(t *testing.T) {
		var redirectErr *PortalRedirectError
		require.True(t, errors.As(PortalRedirect("https://admin:secret@portal example.com/?key=xyz789", &http.Response{StatusCode: http.StatusFound}), &redirectErr))
		assert.NotContains(t, redirectErr.PortalUrl, "secret")
		assert.NotContains(t, redirectErr.PortalUrl, "xyz789")
	})
	t.Run("NoLocation", func(t *testing.T) {
		resp := &http.Response{StatusCode: http.StatusNotModified, Status: "304 Not Modified", Header: http.Header{}}

		err := PortalRedirect("https://portal.example.com", resp)

		var redirectErr *PortalRedirectError
		require.True(t, errors.As(err, &redirectErr))
		assert.Empty(t, redirectErr.Location)
		assert.Equal(t, "portal URL https://portal.example.com answers with a redirect (status 304), configure the URL the portal serves", err.Error())
	})
	t.Run("RedactsCredentials", func(t *testing.T) {
		resp := &http.Response{
			StatusCode: http.StatusFound,
			Status:     "302 Found",
			Header:     http.Header{"Location": {"https://user:pass@other.example.com/login?state=abc123&code=def456#access_token=ghi789"}},
			Request:    request("https://portal.example.com/api/v1/cluster/nodes/register"),
		}

		err := PortalRedirect("https://admin:secret@portal.example.com/?access_token=xyz789", resp)
		require.Error(t, err)

		var redirectErr *PortalRedirectError
		require.True(t, errors.As(err, &redirectErr))

		assert.Equal(t, "https://portal.example.com/?***", redirectErr.PortalUrl)
		assert.Equal(t, "https://other.example.com/login?***", redirectErr.Location)

		msg := err.Error()

		for _, secret := range []string{"admin", "secret", "xyz789", "user", "pass", "abc123", "def456", "ghi789"} {
			assert.NotContains(t, msg, secret)
		}

		assert.Contains(t, msg, "other.example.com/login")
		assert.Contains(t, msg, "portal.example.com")
	})
}

func TestPortalRedirectError_Error(t *testing.T) {
	t.Run("RedactsFields", func(t *testing.T) {
		err := &PortalRedirectError{ //nolint:gosec // test URL
			PortalUrl:  "https://admin:secret@portal.example.com",
			Location:   "https://portal.example.com/login?token=abc123",
			StatusCode: http.StatusFound,
		}

		msg := err.Error()
		assert.NotContains(t, msg, "secret")
		assert.NotContains(t, msg, "abc123")
		assert.Contains(t, msg, "portal.example.com/login")
		assert.Contains(t, msg, "(status 302)")
	})
	t.Run("NoLocation", func(t *testing.T) {
		err := &PortalRedirectError{PortalUrl: "https://portal.example.com", StatusCode: http.StatusMultipleChoices}
		assert.Equal(t, "portal URL https://portal.example.com answers with a redirect (status 300), configure the URL the portal serves", err.Error())
	})
}

func TestRedactedUrl(t *testing.T) {
	t.Run("Plain", func(t *testing.T) {
		u, err := url.Parse("https://portal.example.com:8443/portal/api/v1/cluster/theme")
		require.NoError(t, err)
		assert.Equal(t, "https://portal.example.com:8443/portal/api/v1/cluster/theme", redactedUrl(u))
	})
	t.Run("Credentials", func(t *testing.T) {
		u, err := url.Parse("http://user:pass@portal.example.com/?#frag")
		require.NoError(t, err)
		assert.Equal(t, "http://portal.example.com/?***", redactedUrl(u))
	})
}

func TestRedactedConfiguredUrl(t *testing.T) {
	t.Run("Parsed", func(t *testing.T) {
		assert.Equal(t, "https://portal.example.com/base", redactedConfiguredUrl("https://admin:secret@portal.example.com/base#x"))
	})
	t.Run("Unparsable", func(t *testing.T) {
		s := redactedConfiguredUrl("https://admin:secret@portal example.com/?key=xyz789")
		assert.NotContains(t, s, "secret")
		assert.NotContains(t, s, "xyz789")
	})
}

func TestRedirectFrom(t *testing.T) {
	t.Run("Range", func(t *testing.T) {
		for status, want := range map[int]bool{
			http.StatusOK:                  false,
			http.StatusIMUsed:              false,
			http.StatusMultipleChoices:     true,
			http.StatusFound:               true,
			http.StatusNotModified:         true,
			http.StatusPermanentRedirect:   true,
			399:                            true,
			http.StatusBadRequest:          false,
			http.StatusInternalServerError: false,
		} {
			_, ok := redirectFrom(&http.Response{StatusCode: status, Header: http.Header{}})
			assert.Equal(t, want, ok, "status %d", status)
		}
	})
	t.Run("Nil", func(t *testing.T) {
		_, ok := redirectFrom(nil)
		assert.False(t, ok)
	})
	t.Run("LongLocation", func(t *testing.T) {
		location, ok := redirectFrom(&http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": {"https://other.example.com/" + strings.Repeat("a", clean.LengthLimit)}},
		})

		assert.True(t, ok)
		assert.Empty(t, location)
	})
	t.Run("Location", func(t *testing.T) {
		u, err := url.Parse("https://portal.example.com/api/v1/oauth/token")
		require.NoError(t, err)

		location, ok := redirectFrom(&http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": {"/login?token=abc123"}},
			Request:    &http.Request{URL: u},
		})

		assert.True(t, ok)
		assert.Equal(t, "https://portal.example.com/login?***", location)
	})
}
