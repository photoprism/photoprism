package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// corsTestOrigin is the origin the CORS tests allow.
const corsTestOrigin = "https://app.example.com"

// newCorsTestConfig returns a config with the default CORS headers and methods and the given origin.
func newCorsTestConfig(t *testing.T, origin string) *config.Config {
	t.Helper()

	conf := config.NewMinimalTestConfig(t.TempDir())
	conf.Options().CORSOrigin = origin
	conf.Options().CORSHeaders = header.DefaultAccessControlAllowHeaders
	conf.Options().CORSExpose = header.DefaultAccessControlExposeHeaders
	conf.Options().CORSMethods = header.DefaultAccessControlAllowMethods

	return conf
}

// corsTestRequest performs a request with an Origin header and returns the recorded response.
func corsTestRequest(r http.Handler, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set(header.Origin, corsTestOrigin)

	if method == http.MethodOptions {
		req.Header.Set(header.AccessControlRequestMethod, http.MethodGet)
	}

	r.ServeHTTP(w, req)

	return w
}

// assertNoCorsHeaders checks that the response carries none of the CORS headers.
func assertNoCorsHeaders(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()

	for _, h := range []string{header.AccessControlAllowOrigin, header.AccessControlAllowHeaders, header.AccessControlAllowMethods,
		header.AccessControlExposeHeaders, header.AccessControlMaxAge, header.AccessControlAllowCredentials} {
		assert.Empty(t, w.Header().Get(h), h)
	}
}

// TestAPIMiddleware_CORS checks the CORS headers of API responses and preflights.
func TestAPIMiddleware_CORS(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// newRouter returns a router with a GET and an OPTIONS route behind the API middleware.
	newRouter := func(conf *config.Config) *gin.Engine {
		r := gin.New()
		api := r.Group("/api/v1", APIMiddleware(conf))
		api.GET("/status", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
		api.OPTIONS("/*any", func(c *gin.Context) { c.Status(http.StatusNoContent) })
		return r
	}

	t.Run("OriginUnset", func(t *testing.T) {
		r := newRouter(newCorsTestConfig(t, ""))

		w := corsTestRequest(r, http.MethodGet, "/api/v1/status")
		assert.Equal(t, http.StatusOK, w.Code)
		assertNoCorsHeaders(t, w)

		w = corsTestRequest(r, http.MethodOptions, "/api/v1/status")
		assert.Equal(t, http.StatusNoContent, w.Code)
		assertNoCorsHeaders(t, w)
	})
	t.Run("Get", func(t *testing.T) {
		w := corsTestRequest(newRouter(newCorsTestConfig(t, corsTestOrigin)), http.MethodGet, "/api/v1/status")
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Equal(t, corsTestOrigin, w.Header().Get(header.AccessControlAllowOrigin))
		assert.Equal(t, "Accept-Ranges, Content-Disposition, Content-Encoding, Content-Range, Location", w.Header().Get(header.AccessControlExposeHeaders))
		assert.Empty(t, w.Header().Get(header.AccessControlAllowHeaders))
		assert.Empty(t, w.Header().Get(header.AccessControlAllowMethods))
		assert.Empty(t, w.Header().Get(header.AccessControlAllowCredentials))
	})
	t.Run("Preflight", func(t *testing.T) {
		w := corsTestRequest(newRouter(newCorsTestConfig(t, corsTestOrigin)), http.MethodOptions, "/api/v1/status")
		assert.Equal(t, http.StatusNoContent, w.Code)
		assert.Equal(t, corsTestOrigin, w.Header().Get(header.AccessControlAllowOrigin))
		assert.Equal(t, "Accept, Range", w.Header().Get(header.AccessControlAllowHeaders))
		assert.Equal(t, "GET, HEAD, OPTIONS", w.Header().Get(header.AccessControlAllowMethods))
		assert.Equal(t, header.DefaultAccessControlMaxAge, w.Header().Get(header.AccessControlMaxAge))
		assert.Empty(t, w.Header().Get(header.AccessControlExposeHeaders))
		assert.Empty(t, w.Header().Get(header.AccessControlAllowCredentials))
	})
	t.Run("CustomHeaders", func(t *testing.T) {
		conf := newCorsTestConfig(t, "*")
		conf.Options().CORSHeaders = "Accept, Authorization, Content-Type, X-Auth-Token"
		conf.Options().CORSExpose = "X-Count, X-Limit, X-Offset"
		r := newRouter(conf)

		w := corsTestRequest(r, http.MethodOptions, "/api/v1/status")
		assert.Equal(t, "*", w.Header().Get(header.AccessControlAllowOrigin))
		assert.Equal(t, "Accept, Authorization, Content-Type, X-Auth-Token", w.Header().Get(header.AccessControlAllowHeaders))

		w = corsTestRequest(r, http.MethodGet, "/api/v1/status")
		assert.Equal(t, "X-Count, X-Limit, X-Offset", w.Header().Get(header.AccessControlExposeHeaders))
	})
	t.Run("EmptyExpose", func(t *testing.T) {
		conf := newCorsTestConfig(t, corsTestOrigin)
		conf.Options().CORSExpose = ""

		w := corsTestRequest(newRouter(conf), http.MethodGet, "/api/v1/status")
		assert.Equal(t, corsTestOrigin, w.Header().Get(header.AccessControlAllowOrigin))
		_, found := w.Header()[header.AccessControlExposeHeaders]
		assert.False(t, found)
	})
}
