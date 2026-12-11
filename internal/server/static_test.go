package server

import (
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// TestStatic_CORS checks the CORS headers of static asset responses.
func TestStatic_CORS(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// newRouter returns a router that serves static paths behind the Static middleware.
	newRouter := func(conf *config.Config) *gin.Engine {
		r := gin.New()
		static := r.Group("/static", Static(conf))
		static.GET("/*filepath", func(c *gin.Context) { c.String(http.StatusOK, "body") })
		return r
	}

	t.Run("OriginUnset", func(t *testing.T) {
		w := corsTestRequest(newRouter(newCorsTestConfig(t, "")), http.MethodGet, "/static/build/app.css")
		assert.Equal(t, http.StatusOK, w.Code)
		assertNoCorsHeaders(t, w)
	})
	t.Run("CdnFontWithoutOrigin", func(t *testing.T) {
		conf := newCorsTestConfig(t, "")
		conf.Options().CdnUrl = "https://cdn.example.com/"
		r := newRouter(conf)

		w := corsTestRequest(r, http.MethodGet, "/static/fonts/icons.woff2")
		assert.Equal(t, header.Any, w.Header().Get(header.AccessControlAllowOrigin))
		assert.Empty(t, w.Header().Get(header.AccessControlExposeHeaders))

		w = corsTestRequest(r, http.MethodGet, "/static/img/logo.png")
		assertNoCorsHeaders(t, w)
	})
	t.Run("Origin", func(t *testing.T) {
		w := corsTestRequest(newRouter(newCorsTestConfig(t, corsTestOrigin)), http.MethodGet, "/static/build/app.css")
		assert.Equal(t, corsTestOrigin, w.Header().Get(header.AccessControlAllowOrigin))
		assert.Equal(t, header.DefaultAccessControlExposeHeaders, w.Header().Get(header.AccessControlExposeHeaders))
		assert.Empty(t, w.Header().Get(header.AccessControlAllowHeaders))
		assert.Empty(t, w.Header().Get(header.AccessControlAllowCredentials))
	})
}
