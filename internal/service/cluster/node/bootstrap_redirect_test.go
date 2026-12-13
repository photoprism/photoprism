package node

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/service/cluster"
)

const (
	tokenPath    = "/api/v1/oauth/token" //nolint:gosec // endpoint path, not a credential
	registerPath = "/api/v1/cluster/nodes/register"
	themePath    = "/api/v1/cluster/theme"
)

// redirectShapes are the redirects a Portal or its proxy commonly answers with.
var redirectShapes = []string{"OtherPort", "Https", "TrailingSlash"}

// redirectingPortal is a test Portal that redirects some paths, and records what reaches the target.
type redirectingPortal struct {
	URL        *url.URL
	Redirected atomic.Int32
	Reached    atomic.Int32
}

// servePortal answers like a Portal, so a followed redirect would succeed.
func servePortal(w http.ResponseWriter, r *http.Request) {
	switch strings.TrimRight(r.URL.Path, "/") {
	case tokenPath:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"oauth-node-token","token_type":"Bearer"}`))
	case registerPath:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(cluster.RegisterResponse{Node: cluster.Node{Name: "pp-node-01"}})
	default:
		http.NotFound(w, r)
	}
}

// newRedirectingPortal starts a Portal that redirects the given paths in the given shape: to the same
// host on another port, to https, or to the path with a trailing slash.
func newRedirectingPortal(t *testing.T, shape string, paths ...string) *redirectingPortal {
	t.Helper()

	p := &redirectingPortal{}

	// record counts a request that reaches the redirect target.
	record := func(*http.Request) {
		p.Reached.Add(1)
	}

	var location func(r *http.Request) string
	status := http.StatusTemporaryRedirect

	switch shape {
	case "OtherPort":
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			record(r)
			servePortal(w, r)
		}))
		t.Cleanup(target.Close)
		location = func(r *http.Request) string { return target.URL + r.URL.Path }
	case "Https":
		// The certificate is not trusted by the client, so a connection is what reaches the target.
		target := httptest.NewUnstartedServer(http.HandlerFunc(servePortal))
		target.Config.ConnState = func(_ net.Conn, state http.ConnState) {
			if state == http.StateNew {
				p.Reached.Add(1)
			}
		}
		target.StartTLS()
		t.Cleanup(target.Close)
		location = func(r *http.Request) string { return target.URL + r.URL.Path }
		status = http.StatusMovedPermanently
	case "TrailingSlash":
		location = func(r *http.Request) string { return r.URL.Path + "/" }
		status = http.StatusPermanentRedirect
	default:
		t.Fatalf("unknown redirect shape %s", shape)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			record(r)
			servePortal(w, r)
			return
		}

		if slices.Contains(paths, r.URL.Path) {
			p.Redirected.Add(1)
			http.Redirect(w, r, location(r), status)
			return
		}

		servePortal(w, r)
	}))
	t.Cleanup(srv.Close)

	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	p.URL = u

	return p
}

// assertPortalRedirect checks that err reports the redirect with the configured Portal URL.
func assertPortalRedirect(t *testing.T, err error, p *redirectingPortal) {
	t.Helper()

	assert.Equal(t, int32(0), p.Reached.Load(), "no request may reach the redirect target")
	assert.Equal(t, int32(1), p.Redirected.Load(), "the redirected request must not be repeated")

	var redirectErr *cluster.PortalRedirectError

	require.True(t, errors.As(err, &redirectErr), "expected a portal redirect error, got %v", err)
	assert.Equal(t, p.URL.String(), redirectErr.PortalUrl)
	assert.NotEmpty(t, redirectErr.Location)
	assert.ErrorContains(t, err, "configure the URL the portal serves")
}

func TestRequestAccessToken_Redirect(t *testing.T) {
	for _, shape := range redirectShapes {
		t.Run(shape, func(t *testing.T) {
			p := newRedirectingPortal(t, shape, tokenPath)

			token, retry, err := requestAccessToken(p.URL, cluster.ExampleClientID, cluster.ExampleClientSecret, OAuthScope)

			assert.Empty(t, token)
			assert.False(t, retry)
			assertPortalRedirect(t, err, p)
		})
	}
}

func TestRegisterWithPortal_Redirect(t *testing.T) {
	for _, shape := range redirectShapes {
		t.Run(shape+"JoinToken", func(t *testing.T) {
			setBootstrapRetryPolicy(t, 6, time.Millisecond)
			p := newRedirectingPortal(t, shape, registerPath)

			c := newBootstrapTestConfig(t, "bootstrap-redirect-join")
			c.Options().PortalUrl = p.URL.String()
			c.Options().JoinToken = cluster.ExampleJoinToken

			resp, err := registerWithPortal(c, p.URL, cluster.ExampleJoinToken)

			assert.Nil(t, resp)
			assertPortalRedirect(t, err, p)
		})
		t.Run(shape+"NodeCredentials", func(t *testing.T) {
			setBootstrapRetryPolicy(t, 6, time.Millisecond)
			p := newRedirectingPortal(t, shape, registerPath)
			c := newJoinedTestConfig(t, "bootstrap-redirect-node", p.URL.String())

			resp, err := registerWithPortal(c, p.URL, "")

			assert.Nil(t, resp)
			assertPortalRedirect(t, err, p)
		})
		t.Run(shape+"AccessToken", func(t *testing.T) {
			setBootstrapRetryPolicy(t, 6, time.Millisecond)
			p := newRedirectingPortal(t, shape, tokenPath)
			c := newJoinedTestConfig(t, "bootstrap-redirect-token", p.URL.String())

			resp, err := registerWithPortal(c, p.URL, "")

			assert.Nil(t, resp)
			assertPortalRedirect(t, err, p)
		})
	}
}

func TestSyncNodeTheme_Redirect(t *testing.T) {
	for _, shape := range redirectShapes {
		t.Run(shape, func(t *testing.T) {
			p := newRedirectingPortal(t, shape, themePath)
			c := newJoinedTestConfig(t, "bootstrap-redirect-theme", p.URL.String())

			err := syncNodeTheme(c, p.URL, &cluster.RegisterResponse{Theme: "theme-v1"})

			assertPortalRedirect(t, err, p)

			var installErr *themeInstallError
			require.True(t, errors.As(err, &installErr), "expected a theme install error, got %v", err)
			assert.Equal(t, "theme-v1", installErr.Version)
		})
	}
}

func TestBootstrapClusterNode_Redirect(t *testing.T) {
	t.Run("Join", func(t *testing.T) {
		setBootstrapRetryPolicy(t, 6, time.Millisecond)
		p := newRedirectingPortal(t, "Https", tokenPath, registerPath)
		c := newJoinedTestConfig(t, "bootstrap-redirect", p.URL.String())
		out := captureBootstrapLog(t)

		bootstrapClusterNode(c)

		logged := out.String()
		assert.Equal(t, 1, strings.Count(logged, "failed to join the configured cluster"), logged)
		assert.Contains(t, logged, "portal URL "+p.URL.String()+" redirects to https://")
		assert.Equal(t, int32(1), p.Redirected.Load(), "the redirected request must not be repeated")
		assert.Equal(t, int32(0), p.Reached.Load(), "no request may reach the redirect target")
	})
	t.Run("JoinAndTheme", func(t *testing.T) {
		setBootstrapRetryPolicy(t, 6, time.Millisecond)
		cluster.BootstrapAutoThemeEnabled = true
		p := newRedirectingPortal(t, "OtherPort", tokenPath, registerPath, themePath)
		c := newJoinedTestConfig(t, "bootstrap-redirect-theme-probe", p.URL.String())
		out := captureBootstrapLog(t)

		bootstrapClusterNode(c)

		// The theme probe after the failed join requests a token once more, and is refused the same way.
		logged := out.String()
		assert.Equal(t, 1, strings.Count(logged, "failed to join the configured cluster"), logged)
		assert.Equal(t, int32(2), p.Redirected.Load())
		assert.Equal(t, int32(0), p.Reached.Load(), "no request may reach the redirect target")
	})
}
