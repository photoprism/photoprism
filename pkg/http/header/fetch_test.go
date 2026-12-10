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
