package header

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCrossSiteNotAllowed(t *testing.T) {
	// request returns a request with the specified Sec-Fetch-Site and Origin headers, if not empty.
	request := func(site, origin string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/session", nil)

		if site != "" {
			r.Header.Set(FetchSite, site)
		}

		if origin != "" {
			r.Header.Set(Origin, origin)
		}

		return r
	}

	t.Run("NoHeader", func(t *testing.T) {
		assert.False(t, CrossSiteNotAllowed(request("", "https://other.example"), ""))
	})
	t.Run("OtherValues", func(t *testing.T) {
		for _, site := range []string{"same-origin", "same-site", "none"} {
			assert.False(t, CrossSiteNotAllowed(request(site, "https://other.example"), ""), site)
		}
	})
	t.Run("CrossSite", func(t *testing.T) {
		assert.True(t, CrossSiteNotAllowed(request("cross-site", "https://other.example"), ""))
		assert.True(t, CrossSiteNotAllowed(request(" Cross-Site ", ""), ""))
	})
	t.Run("CorsOriginExact", func(t *testing.T) {
		assert.False(t, CrossSiteNotAllowed(request("cross-site", "https://app.example.com"), "https://app.example.com"))
	})
	t.Run("CorsOriginOther", func(t *testing.T) {
		for _, origin := range []string{"https://other.example", "", "null", "https://app.example.com.other.example",
			"https://app.example.com:8443", "https://APP.example.com", "http://app.example.com"} {
			assert.True(t, CrossSiteNotAllowed(request("cross-site", origin), "https://app.example.com"), origin)
		}
	})
	t.Run("CorsOriginSpaces", func(t *testing.T) {
		assert.False(t, CrossSiteNotAllowed(request("cross-site", "https://app.example.com"), " https://app.example.com "))
	})
	t.Run("CorsOriginAll", func(t *testing.T) {
		assert.False(t, CrossSiteNotAllowed(request("cross-site", "https://other.example"), "*"))
	})
	t.Run("NilRequest", func(t *testing.T) {
		assert.False(t, CrossSiteNotAllowed(nil, ""))
	})
}

func TestNotDocumentNavigation(t *testing.T) {
	// request returns a request with the specified Sec-Fetch-Mode and Sec-Fetch-Dest headers, if not empty.
	request := func(mode, dest string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/oidc/redirect", nil)

		if mode != "" {
			r.Header.Set(FetchMode, mode)
		}

		if dest != "" {
			r.Header.Set(FetchDest, dest)
		}

		return r
	}

	t.Run("ProviderRedirect", func(t *testing.T) {
		assert.False(t, NotDocumentNavigation(request("navigate", "document")))
		assert.False(t, NotDocumentNavigation(request(" Navigate ", " Document ")))
	})
	t.Run("NoHeaders", func(t *testing.T) {
		assert.False(t, NotDocumentNavigation(request("", "")))
		assert.False(t, NotDocumentNavigation(request("navigate", "")))
		assert.False(t, NotDocumentNavigation(request("", "document")))
		assert.False(t, NotDocumentNavigation(nil))
	})
	t.Run("Frames", func(t *testing.T) {
		for _, dest := range []string{"iframe", "frame", "object", "embed"} {
			assert.True(t, NotDocumentNavigation(request("navigate", dest)), dest)
		}
	})
	t.Run("OtherModes", func(t *testing.T) {
		for _, mode := range []string{"no-cors", "cors", "same-origin", "websocket"} {
			assert.True(t, NotDocumentNavigation(request(mode, "")), mode)
		}

		assert.True(t, NotDocumentNavigation(request("no-cors", "image")))
	})
}

// TestSubresourceRequest checks which Sec-Fetch-Dest values count as subresource loads.
func TestSubresourceRequest(t *testing.T) {
	request := func(dest string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/albums/x/dl", nil)
		if dest != "" {
			r.Header.Set(FetchDest, dest)
		}
		return r
	}
	t.Run("Subresource", func(t *testing.T) {
		for _, dest := range []string{"image", "Script", "style", "iframe", "video", "font"} {
			assert.True(t, SubresourceRequest(request(dest)), dest)
		}
	})
	t.Run("DocumentOrFetch", func(t *testing.T) {
		assert.False(t, SubresourceRequest(request("document")))
		assert.False(t, SubresourceRequest(request(" Empty ")))
	})
	t.Run("NoHeader", func(t *testing.T) {
		assert.False(t, SubresourceRequest(request("")))
		assert.False(t, SubresourceRequest(nil))
	})
}

// TestFetchSiteValue checks that only the Sec-Fetch-Site values the specification defines are returned.
func TestFetchSiteValue(t *testing.T) {
	request := func(site string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/dl/x", nil)
		if site != "" {
			r.Header.Set(FetchSite, site)
		}
		return r
	}
	t.Run("Known", func(t *testing.T) {
		assert.Equal(t, "cross-site", FetchSiteValue(request("Cross-Site")))
		assert.Equal(t, "same-site", FetchSiteValue(request("same-site")))
		assert.Equal(t, "same-origin", FetchSiteValue(request(" same-origin ")))
		assert.Equal(t, "none", FetchSiteValue(request("none")))
	})
	t.Run("Unknown", func(t *testing.T) {
		assert.Empty(t, FetchSiteValue(request("cross-site › same-origin")))
		assert.Empty(t, FetchSiteValue(request("")))
		assert.Empty(t, FetchSiteValue(nil))
	})
}
