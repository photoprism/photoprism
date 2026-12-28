package header

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// serveEndpoint sends a request from 192.0.2.10 to a server that trusts the proxies, and calls f with its context.
func serveEndpoint(t *testing.T, proxies []string, forwarded []string, f func(c *gin.Context)) {
	t.Helper()

	app := gin.New()
	require.NoError(t, app.SetTrustedProxies(proxies))
	app.GET("/api/v1/dl/:hash", f)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/dl/secret?t=token", nil)
	req.RemoteAddr = "192.0.2.10:1234"

	for _, v := range forwarded {
		req.Header.Add(XForwardedFor, v)
	}

	app.ServeHTTP(httptest.NewRecorder(), req)
}

func TestEndpoint(t *testing.T) {
	serveEndpoint(t, nil, nil, func(c *gin.Context) {
		assert.Equal(t, "GET /api/v1/dl/:hash", Endpoint(c))
	})
	assert.Empty(t, Endpoint(nil))
	assert.Empty(t, Endpoint(&gin.Context{}))
}

func TestRemoteIP(t *testing.T) {
	serveEndpoint(t, []string{"192.0.2.0/24"}, []string{"198.51.100.7"}, func(c *gin.Context) {
		assert.Equal(t, "192.0.2.10", RemoteIP(c))
		assert.Equal(t, "198.51.100.7", ClientIP(c))
	})
	assert.Empty(t, RemoteIP(nil))
	assert.Empty(t, RemoteIP(&gin.Context{}))
}

func TestUnverifiedForwardedFor(t *testing.T) {
	t.Run("UntrustedPeer", func(t *testing.T) {
		serveEndpoint(t, nil, []string{"198.51.100.7, 198.51.100.8", "198.51.100.9"}, func(c *gin.Context) {
			assert.Equal(t, "192.0.2.10", ClientIP(c))
			assert.Equal(t, "198.51.100.7, 198.51.100.8, 198.51.100.9", UnverifiedForwardedFor(c))
		})
	})
	t.Run("TrustedPeer", func(t *testing.T) {
		serveEndpoint(t, []string{"192.0.2.0/24"}, []string{"198.51.100.7"}, func(c *gin.Context) {
			assert.Empty(t, UnverifiedForwardedFor(c))
		})
	})
	t.Run("None", func(t *testing.T) {
		serveEndpoint(t, nil, nil, func(c *gin.Context) {
			assert.Empty(t, UnverifiedForwardedFor(c))
		})
		assert.Empty(t, UnverifiedForwardedFor(nil))
	})
}
