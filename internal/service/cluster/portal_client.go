package cluster

import (
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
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

// RedactedConfiguredUrl renders a configured URL like redactedUrl if masking its userinfo keeps the host it parses
// to. Any other value keeps its spelling, with the userinfo and the query masked and without the fragment.
func RedactedConfiguredUrl(s string) string {
	masked := RedactedUserinfo(s)

	if u, err := url.Parse(s); err == nil && u.Host != "" {
		if m, maskedErr := url.Parse(masked); maskedErr == nil && m.Host == u.Host {
			return redactedUrl(m)
		}
	}

	masked, _, _ = strings.Cut(masked, "#")

	if base, query, _ := strings.Cut(masked, "?"); query != "" {
		return base + "?" + clean.UriRedactedValue
	}

	return masked
}

// RedactedOptionUrl renders the URL of a config option without credentials, keeping the user name, the other query
// parameters and the spelling where possible, so an operator can correct a malformed value.
func RedactedOptionUrl(s string) string {
	masked := RedactedUserinfo(strings.TrimSpace(s))

	// Only a query needs to be parsed, which may change the spelling.
	if !strings.Contains(masked, "?") {
		return masked
	} else if redacted := clean.UriRedacted(masked); redacted != "" {
		return redacted
	}

	return RedactedConfiguredUrl(masked)
}

// httpUrlPrefix matches the start of an HTTP URL up to its authority, also with a mistyped separator.
var httpUrlPrefix = regexp.MustCompile(`(?i)^(?:https?[:;]?/+|:?//+)`)

// RedactedUserinfo masks the userinfo of a URL textually, so it also applies to a value no parser accepts. A
// password may hold any character, so it extends from the first colon to the last at sign, except that the port of
// a URL which parses with a token as userinfo is kept. Without a password, only the authority is searched.
func RedactedUserinfo(s string) string {
	prefix := httpUrlPrefix.FindString(s)
	rest := s[len(prefix):]
	end := strings.LastIndex(rest, "@")

	if end <= 0 {
		return s
	}

	u, err := url.Parse(s)
	parsed := err == nil && u.Host != ""
	authority := rest

	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		authority = rest[:i]
	}

	at, colon := strings.LastIndex(authority, "@"), userinfoColon(rest)
	port := parsed && at > 0 && at < colon && colon < len(authority) && isPort(authority[colon+1:])

	if colon < 0 || colon > end || port {
		if at <= 0 {
			return s
		}

		return prefix + clean.UriRedactedValue + rest[at:]
	}

	name, start := rest[:colon+1], colon+1
	inQuery := strings.ContainsAny(name, "?#")

	// A name with an empty password may be a token, and one with an at sign a token and a host, so both are masked.
	if strings.Contains(name, "@") || colon+1 == at || colon+1 == end {
		name, start = "", 0
	}

	masked := prefix + name + clean.UriRedactedValue

	// The last at sign may be part of a query or fragment, in which case no host follows it.
	if i := strings.IndexAny(rest[start:end], "?#"); inQuery || i >= 0 && (parsed || hasQueryParams(rest[start+i+1:])) {
		return masked
	}

	return masked + rest[end:]
}

// hasQueryParams reports whether s, up to its first question mark, reads as the parameters of a query.
func hasQueryParams(s string) bool {
	s, _, _ = strings.Cut(s, "?")

	return strings.ContainsAny(s, "=&")
}

// userinfoColon returns the index of the first colon in s that may start a password, or -1 if there is none.
// The colons of a bracketed IP address at the start of s are not counted.
func userinfoColon(s string) int {
	start := 0

	if i := strings.IndexByte(s, ']'); i > 0 && s[0] == '[' {
		if _, err := netip.ParseAddr(s[1:i]); err == nil {
			start = i + 1
		}
	}

	if i := strings.IndexByte(s[start:], ':'); i >= 0 {
		return start + i
	}

	return -1
}

// isPort reports whether s is a port number.
func isPort(s string) bool {
	_, err := strconv.ParseUint(s, 10, 16)

	return err == nil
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
