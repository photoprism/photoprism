package header

import (
	"net/http"
	"strings"
)

// FetchSiteCrossSite is the Sec-Fetch-Site value of a request that a page on another site initiated.
const FetchSiteCrossSite = "cross-site"

// CrossSiteNotAllowed reports whether the browser marked the request as cross-site and its origin is not the one
// the CORS setting allows, either exactly or with "*".
func CrossSiteNotAllowed(r *http.Request, corsOrigin string) bool {
	if r == nil || !strings.EqualFold(strings.TrimSpace(r.Header.Get(FetchSite)), FetchSiteCrossSite) {
		return false
	}

	switch corsOrigin = strings.TrimSpace(corsOrigin); corsOrigin {
	case "":
		return true
	case "*":
		return false
	default:
		return r.Header.Get(Origin) != corsOrigin
	}
}
