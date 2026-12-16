package cluster

import (
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/photoprism/photoprism/pkg/clean"
	httpclient "github.com/photoprism/photoprism/pkg/http/client"
)

// NewPortalClient returns an HTTP client for requests to a Portal, which returns a redirect
// response to the caller instead of following it.
func NewPortalClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: httpclient.NoRedirect}
}

// PortalRedirectError reports a redirect the configured Portal URL answered with. The URLs it
// holds are redacted.
type PortalRedirectError struct {
	PortalUrl  string
	Location   string
	StatusCode int
}

// Error names the configured Portal URL and the redirect target, so the operator can correct the setting.
func (e *PortalRedirectError) Error() string {
	if e.Location == "" {
		return fmt.Sprintf("portal URL %s answers with a redirect (status %d), configure the URL the portal serves",
			clean.LogUri(e.PortalUrl), e.StatusCode)
	}

	return fmt.Sprintf("portal URL %s redirects to %s (status %d), configure the URL the portal serves",
		clean.LogUri(e.PortalUrl), clean.LogUri(e.Location), e.StatusCode)
}

// PortalRedirect returns a *PortalRedirectError if resp has a 3xx status, and nil otherwise.
func PortalRedirect(portalUrl string, resp *http.Response) error {
	location, ok := redirectFrom(resp)

	if !ok {
		return nil
	}

	return &PortalRedirectError{PortalUrl: RedactedConfiguredUrl(portalUrl), Location: location, StatusCode: resp.StatusCode}
}

// redirectFrom reports whether resp has a 3xx status, and returns its redacted Location, if any. A Location
// longer than clean.LengthLimit is omitted.
func redirectFrom(resp *http.Response) (location string, ok bool) {
	if resp == nil || resp.StatusCode < http.StatusMultipleChoices || resp.StatusCode >= http.StatusBadRequest {
		return "", false
	}

	if len(resp.Header.Get("Location")) > clean.LengthLimit {
		return "", true
	}

	if loc, err := resp.Location(); err == nil {
		location = redactedUrl(loc)
	}

	return location, true
}

// RedactedConfiguredUrl renders a configured URL like redactedUrl, masking every query of a value that does not parse.
func RedactedConfiguredUrl(s string) string {
	if u, err := url.Parse(s); err == nil {
		return redactedUrl(u)
	}

	return clean.UriQueriesRedacted(clean.UriRedactedText(s))
}

// redactedUrl renders a URL without its userinfo and fragment, and with its query masked, since the
// scheme, host and path are what an operator needs to correct the setting.
func redactedUrl(u *url.URL) string {
	r := *u
	r.User = nil
	r.Fragment, r.RawFragment = "", ""

	if r.RawQuery != "" || r.ForceQuery {
		r.RawQuery, r.ForceQuery = clean.UriRedactedValue, false
	}

	return r.String()
}
