package header

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAllowCORS(t *testing.T) {
	t.Run("CSS", func(t *testing.T) {
		assert.False(t, AllowCORS(""))
		assert.False(t, AllowCORS("."))
		assert.False(t, AllowCORS(" "))
		assert.False(t, AllowCORS(".css"))
		assert.False(t, AllowCORS(" .css"))
		assert.True(t, AllowCORS("a.css"))
		assert.True(t, AllowCORS("static/files/styles.css"))
		assert.True(t, AllowCORS("/static/files/styles.css"))
		assert.True(t, AllowCORS("/static/files/a.css"))
		assert.False(t, AllowCORS("/static/files/styles/.css"))
		assert.False(t, AllowCORS("/.css"))
		assert.False(t, AllowCORS(".css"))
		assert.False(t, AllowCORS("css"))
	})
	t.Run("Scripts", func(t *testing.T) {
		assert.True(t, AllowCORS("/static/build/app.c95b33ae.js"))
		// The pdf.js worker is emitted as .mjs, and a CDN-hosted bundle can only load it
		// through a cross-origin import, which needs the CORS header.
		assert.True(t, AllowCORS("/static/build/6d70933f83589315b6d9.mjs"))
		assert.False(t, AllowCORS("/static/build/.mjs"))
		assert.False(t, AllowCORS("mjs"))
	})
	t.Run("Images", func(t *testing.T) {
		assert.True(t, AllowCORS("/static/img/sky/stars.avif"))
		assert.False(t, AllowCORS("/static/img/sky/.avif"))
		assert.False(t, AllowCORS("/static/img/404.jpg"))
	})
	t.Run("NotAllowed", func(t *testing.T) {
		assert.False(t, AllowCORS("/static/build/sw.map"))
		assert.False(t, AllowCORS("/originals/photo.jpg"))
	})
}

// TestCorsDefaults checks that the defaults allow request headers on preflights and expose response headers
// separately, and that the methods stay limited to reading.
func TestCorsDefaults(t *testing.T) {
	assert.Equal(t, "", DefaultAccessControlAllowOrigin)
	assert.Equal(t, "Accept, Range", DefaultAccessControlAllowHeaders)
	assert.Equal(t, "Accept-Ranges, Content-Disposition, Content-Encoding, Content-Range, Location", DefaultAccessControlExposeHeaders)
	assert.Equal(t, "GET, HEAD, OPTIONS", DefaultAccessControlAllowMethods)
	assert.Equal(t, "3600", DefaultAccessControlMaxAge)
	assert.Equal(t, "Access-Control-Expose-Headers", AccessControlExposeHeaders)
	assert.Equal(t, "Access-Control-Allow-Credentials", AccessControlAllowCredentials)
	assert.Equal(t, "Access-Control-Request-Method", AccessControlRequestMethod)

	for _, h := range CorsExposeHeaders {
		assert.NotContains(t, []string{"*", "X-Preview-Token", "X-Download-Token", "X-Auth-Token", "Authorization"}, h)
	}
}
