package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/service/cluster"
)

const (
	portalTokenPath    = "/api/v1/oauth/token" //nolint:gosec // endpoint path, not a credential
	portalRegisterPath = "/api/v1/cluster/nodes/register"
	portalThemePath    = "/api/v1/cluster/theme"
)

// portalRedirectShapes are the redirects a Portal or its proxy commonly answers with.
var portalRedirectShapes = []string{"OtherPort", "Https", "TrailingSlash"}

// redirectingPortal is a test Portal that redirects some paths, and counts what reaches the target.
type redirectingPortal struct {
	URL        string
	Redirected atomic.Int32
	Reached    atomic.Int32
}

// servePortalRequest answers the token and register requests like a Portal.
func servePortalRequest(w http.ResponseWriter, r *http.Request) {
	switch strings.TrimRight(r.URL.Path, "/") {
	case portalTokenPath:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"tok","token_type":"Bearer"}`))
	case portalRegisterPath:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(cluster.RegisterResponse{
			Node:    cluster.Node{ClientID: cluster.ExampleClientID, Name: "pp-node-01"},
			Secrets: &cluster.RegisterSecrets{ClientSecret: cluster.ExampleClientSecret},
		})
	default:
		http.NotFound(w, r)
	}
}

// newRedirectingPortal starts a Portal that redirects the given paths to the same host on another
// port, to https, or to the path with a trailing slash.
func newRedirectingPortal(t *testing.T, shape string, paths ...string) *redirectingPortal {
	t.Helper()

	p := &redirectingPortal{}

	var location func(r *http.Request) string
	status := http.StatusTemporaryRedirect

	switch shape {
	case "OtherPort":
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p.Reached.Add(1)
			servePortalRequest(w, r)
		}))
		t.Cleanup(target.Close)
		location = func(r *http.Request) string { return target.URL + r.URL.Path }
	case "Https":
		// The certificate is not trusted by the client, so a connection is what reaches the target.
		target := httptest.NewUnstartedServer(http.HandlerFunc(servePortalRequest))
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
		switch {
		case strings.HasSuffix(r.URL.Path, "/"):
			p.Reached.Add(1)
			servePortalRequest(w, r)
		case slices.Contains(paths, r.URL.Path):
			p.Redirected.Add(1)
			http.Redirect(w, r, location(r), status)
		default:
			servePortalRequest(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	p.URL = srv.URL

	return p
}

// assertPortalRedirect checks that err reports the redirect with the configured Portal URL, and that
// the redirected request was sent once without reaching the target.
func assertPortalRedirect(t *testing.T, err error, p *redirectingPortal) {
	t.Helper()

	assert.Equal(t, int32(0), p.Reached.Load(), "no request may reach the redirect target")
	assert.Equal(t, int32(1), p.Redirected.Load(), "the redirected request must not be repeated")

	var redirectErr *cluster.PortalRedirectError

	require.True(t, errors.As(err, &redirectErr), "expected a portal redirect error, got %v", err)
	assert.Equal(t, p.URL, redirectErr.PortalUrl)
	assert.NotEmpty(t, redirectErr.Location)
}

func TestObtainOAuthToken_Redirect(t *testing.T) {
	for _, shape := range portalRedirectShapes {
		t.Run(shape, func(t *testing.T) {
			p := newRedirectingPortal(t, shape, portalTokenPath)

			token, err := obtainOAuthToken(p.URL, cluster.ExampleClientID, cluster.ExampleClientSecret)

			assert.Empty(t, token)
			assertPortalRedirect(t, err, p)
		})
	}
}

func TestObtainClientCredentialsViaRegister_Redirect(t *testing.T) {
	conf := get.Config()

	for _, shape := range portalRedirectShapes {
		t.Run(shape, func(t *testing.T) {
			p := newRedirectingPortal(t, shape, portalRegisterPath)

			id, secret, err := obtainClientCredentialsViaRegister(conf, p.URL, cluster.ExampleJoinToken)

			assert.Empty(t, id)
			assert.Empty(t, secret)
			assertPortalRedirect(t, err, p)
		})
	}
}

func TestPostWithBackoff_Redirect(t *testing.T) {
	for _, shape := range portalRedirectShapes {
		t.Run(shape, func(t *testing.T) {
			p := newRedirectingPortal(t, shape, portalRegisterPath)

			var out cluster.RegisterResponse
			err := postWithBackoff(p.URL, p.URL+portalRegisterPath, cluster.ExampleJoinToken, []byte("{}"), &out)

			assertPortalRedirect(t, err, p)
		})
	}
}

func TestClusterRegisterToken_Redirect(t *testing.T) {
	conf := get.Config()

	for _, shape := range portalRedirectShapes {
		t.Run(shape, func(t *testing.T) {
			setNodeCredentials(t, conf, "pp-redirect-node", cluster.ExampleClientID, cluster.ExampleClientSecret)
			p := newRedirectingPortal(t, shape, portalTokenPath)

			// The join token is not used in place of a token request the Portal URL redirects.
			token, err := clusterRegisterToken(conf, p.URL, cluster.ExampleJoinToken, "pp-redirect-node")

			assert.Empty(t, token)
			assertPortalRedirect(t, err, p)
			assert.Equal(t, 1, clusterTokenExitCode(err))
		})
	}
}

func TestClusterRegister_Redirect(t *testing.T) {
	for _, shape := range portalRedirectShapes {
		t.Run(shape, func(t *testing.T) {
			p := newRedirectingPortal(t, shape, portalRegisterPath)

			_, err := RunWithTestContext(ClusterRegisterCommand, []string{
				"register", "--name", "pp-node-redirect", "--role", "instance", "--portal-url", p.URL, "--join-token", cluster.ExampleJoinToken, "--json",
			})

			assertPortalRedirect(t, err, p)
			assertExitCode(t, err, 1)
			assert.ErrorContains(t, err, "portal URL "+p.URL+" redirects to ")
		})
	}
}

func TestRotateNodeViaPortal_Redirect(t *testing.T) {
	conf := get.Config()

	for _, shape := range portalRedirectShapes {
		t.Run(shape, func(t *testing.T) {
			setNodeCredentials(t, conf, "pp-redirect-node", cluster.ExampleClientID, cluster.ExampleClientSecret)
			p := newRedirectingPortal(t, shape, portalRegisterPath)

			_, err := rotateNodeViaPortal(conf, p.URL, "", "pp-redirect-node", false, true)

			assertPortalRedirect(t, err, p)
			assertExitCode(t, err, 1)
		})
	}
}

func TestClusterThemePull_Redirect(t *testing.T) {
	for _, shape := range portalRedirectShapes {
		t.Run(shape+"Theme", func(t *testing.T) {
			p := newRedirectingPortal(t, shape, portalThemePath)

			_, err := RunWithTestContext(ClusterThemePullCommand.Subcommands[0], []string{
				"pull", "--dest", t.TempDir(), "-f", "--portal-url=" + p.URL,
				"--client-id=" + cluster.ExampleClientID, "--client-secret=" + cluster.ExampleClientSecret,
			})

			assertPortalRedirect(t, err, p)
			assertExitCode(t, err, 1)
		})
		t.Run(shape+"Token", func(t *testing.T) {
			p := newRedirectingPortal(t, shape, portalTokenPath)

			_, err := RunWithTestContext(ClusterThemePullCommand.Subcommands[0], []string{
				"pull", "--dest", t.TempDir(), "-f", "--portal-url=" + p.URL,
				"--client-id=" + cluster.ExampleClientID, "--client-secret=" + cluster.ExampleClientSecret,
			})

			assertPortalRedirect(t, err, p)
			assertExitCode(t, err, 1)
		})
		t.Run(shape+"JoinTokenThenToken", func(t *testing.T) {
			p := newRedirectingPortal(t, shape, portalTokenPath)

			_, err := RunWithTestContext(ClusterThemePullCommand.Subcommands[0], []string{
				"pull", "--dest", t.TempDir(), "-f", "--portal-url=" + p.URL,
				"--join-token=" + cluster.ExampleJoinToken,
			})

			assertPortalRedirect(t, err, p)
			assertExitCode(t, err, 1)
		})
		t.Run(shape+"JoinToken", func(t *testing.T) {
			p := newRedirectingPortal(t, shape, portalRegisterPath)

			_, err := RunWithTestContext(ClusterThemePullCommand.Subcommands[0], []string{
				"pull", "--dest", t.TempDir(), "-f", "--portal-url=" + p.URL,
				"--join-token=" + cluster.ExampleJoinToken,
			})

			assertPortalRedirect(t, err, p)
			assertExitCode(t, err, 1)
		})
	}
}

func TestIsPortalRedirect(t *testing.T) {
	t.Run("Redirect", func(t *testing.T) {
		err := &cluster.PortalRedirectError{PortalUrl: "https://portal.example.com", StatusCode: http.StatusFound}
		assert.True(t, isPortalRedirect(err))
		assert.True(t, isPortalRedirect(fmt.Errorf("portal access token request failed: %w", err)))
	})
	t.Run("Other", func(t *testing.T) {
		assert.False(t, isPortalRedirect(nil))
		assert.False(t, isPortalRedirect(ErrMissingPortalToken))
		assert.False(t, isPortalRedirect(&httpError{Status: http.StatusFound}))
	})
}
