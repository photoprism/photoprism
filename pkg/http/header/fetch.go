package header

import (
	"net/http"
	"strings"
)

// Sec-Fetch-Site, Sec-Fetch-Mode and Sec-Fetch-Dest values.
const (
	FetchSiteCrossSite  = "cross-site"
	FetchSiteSameSite   = "same-site"
	FetchSiteSameOrigin = "same-origin"
	FetchSiteNone       = "none"
	FetchModeNavigate   = "navigate"
	FetchDestDocument   = "document"
	FetchDestEmpty      = "empty"
)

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

// NotDocumentNavigation reports whether the browser states that the request is not the navigation of a top-level
// document, such as an image, a script or a frame; a header the request does not have, e.g. from an app, does not count.
func NotDocumentNavigation(r *http.Request) bool {
	if r == nil {
		return false
	}

	mode := strings.TrimSpace(r.Header.Get(FetchMode))
	dest := strings.TrimSpace(r.Header.Get(FetchDest))

	return mode != "" && !strings.EqualFold(mode, FetchModeNavigate) || dest != "" && !strings.EqualFold(dest, FetchDestDocument)
}

// SubresourceRequest reports whether the browser states that the request loads a subresource, such as an image,
// a script, a style sheet or a frame, rather than a document or a fetch from a script; a request without the
// header, e.g. from an app, does not count.
func SubresourceRequest(r *http.Request) bool {
	if r == nil {
		return false
	}

	dest := strings.TrimSpace(r.Header.Get(FetchDest))

	return dest != "" && !strings.EqualFold(dest, FetchDestDocument) && !strings.EqualFold(dest, FetchDestEmpty)
}

// FetchSiteValue returns the Sec-Fetch-Site value the browser sent, in lower case, if it is one the
// specification defines (cross-site, same-site, same-origin or none), and an empty string otherwise.
func FetchSiteValue(r *http.Request) string {
	if r == nil {
		return ""
	}

	switch site := strings.ToLower(strings.TrimSpace(r.Header.Get(FetchSite))); site {
	case FetchSiteCrossSite, FetchSiteSameSite, FetchSiteSameOrigin, FetchSiteNone:
		return site
	default:
		return ""
	}
}
