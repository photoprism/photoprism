package oidc

import (
	"net/http"
	"time"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/service/cluster"
	httpclient "github.com/photoprism/photoprism/pkg/http/client"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// HttpClient returns an HTTP client tailored for OIDC requests. When debug is true, it wraps the
// default transport with a LoggingRoundTripper and keeps a 30s timeout.
func HttpClient(debug bool) *http.Client {
	if debug {
		return &http.Client{
			Transport: LoggingRoundTripper{http.DefaultTransport},
			Timeout:   time.Second * 30,
		}
	}

	return &http.Client{Timeout: 30 * time.Second}
}

// PortalHttpClient returns an HTTP client like HttpClient for a Portal issuer, which reports a redirect
// response as a *cluster.PortalRedirectError instead of following it.
func PortalHttpClient(debug bool) *http.Client {
	c := HttpClient(debug)

	base := c.Transport

	if base == nil {
		base = http.DefaultTransport
	}

	c.Transport = portalTransport{base: base}

	return c
}

// portalTransport is an http.RoundTripper that reports every redirect response as an error, so requests
// to a Portal issuer reach only the URLs it serves.
type portalTransport struct {
	base http.RoundTripper
}

// RoundTrip performs the request and returns a redirect response as an error naming the requested URL.
func (t portalTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)

	if err != nil {
		return resp, err
	}

	if redirectErr := cluster.PortalRedirect(req.URL.String(), resp); redirectErr != nil {
		httpclient.DrainAndClose(resp)
		return nil, redirectErr
	}

	return resp, nil
}

// LoggingRoundTripper wraps an http.RoundTripper and emits audit logs for OIDC requests.
type LoggingRoundTripper struct {
	proxy http.RoundTripper
}

// RoundTrip logs the request method, URL and error, if any.
func (lrt LoggingRoundTripper) RoundTrip(req *http.Request) (res *http.Response, err error) {
	// Perform HTTP request.
	res, err = lrt.proxy.RoundTrip(req)

	// Log the request method, URL and error, if any.
	if err != nil {
		event.AuditErr([]string{"oidc", "provider", "request", "%s %s", status.Error(err)}, req.Method, req.URL.String())
	} else {
		event.AuditDebug([]string{"oidc", "provider", "request", "%s %s", "%s"}, req.Method, req.URL.String(), res.Status)
	}

	return res, err
}
