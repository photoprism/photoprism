package oidc

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/service/cluster"
	"github.com/photoprism/photoprism/pkg/authn"
)

// newRedirectTarget starts a server that counts the requests reaching it.
func newRedirectTarget(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()

	var reached atomic.Int32

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)

	return target, &reached
}

// redirectNames are subtest names for the redirect status codes.
var redirectNames = map[int]string{
	http.StatusFound:             "Found",
	http.StatusSeeOther:          "SeeOther",
	http.StatusTemporaryRedirect: "TemporaryRedirect",
	http.StatusPermanentRedirect: "PermanentRedirect",
}

func TestPortalHttpClient(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		target, reached := newRedirectTarget(t)

		portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+r.URL.Path, status) //nolint:gosec // test server
		}))
		t.Cleanup(portal.Close)

		t.Run(redirectNames[status]+"/TokenRequest", func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, portal.URL+"/token", strings.NewReader("grant_type=authorization_code"))
			require.NoError(t, err)
			req.SetBasicAuth("cs5gfen1bgxz7s9i", "secret")

			resp, err := PortalHttpClient(false).Do(req)

			if resp != nil {
				_ = resp.Body.Close()
			}

			var redirectErr *cluster.PortalRedirectError
			require.True(t, errors.As(err, &redirectErr), "expected a portal redirect error, got %v", err)
			assert.Equal(t, portal.URL+"/token", redirectErr.PortalUrl)
			assert.Equal(t, target.URL+"/token", redirectErr.Location)
			assert.Equal(t, int32(0), reached.Load(), "no request may reach the redirect target")
		})
		t.Run(redirectNames[status]+"/BearerRequest", func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, portal.URL+"/userinfo", nil)
			require.NoError(t, err)
			req.Header.Set("Authorization", "Bearer token")

			resp, err := PortalHttpClient(false).Do(req)

			if resp != nil {
				_ = resp.Body.Close()
			}

			var redirectErr *cluster.PortalRedirectError
			require.True(t, errors.As(err, &redirectErr), "expected a portal redirect error, got %v", err)
			assert.Equal(t, int32(0), reached.Load(), "no request may reach the redirect target")
		})
		t.Run(redirectNames[status]+"/Discovery", func(t *testing.T) {
			resp, err := PortalHttpClient(false).Get(portal.URL + "/.well-known/openid-configuration")

			if resp != nil {
				_ = resp.Body.Close()
			}

			var redirectErr *cluster.PortalRedirectError
			require.True(t, errors.As(err, &redirectErr), "expected a portal redirect error, got %v", err)
			assert.Equal(t, int32(0), reached.Load(), "no request may reach the redirect target")
		})
	}
}

func TestPortalHttpClient_MethodChange(t *testing.T) {
	// A 302 or 303 turns the token POST into a GET without a body, here to another host name.
	for _, status := range []int{http.StatusFound, http.StatusSeeOther} {
		t.Run(redirectNames[status], func(t *testing.T) {
			target, reached := newRedirectTarget(t)
			targetUrl, err := url.Parse(target.URL)
			require.NoError(t, err)
			targetUrl.Host = "localhost:" + targetUrl.Port()

			portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, targetUrl.String()+r.URL.Path, status) //nolint:gosec // test server
			}))
			t.Cleanup(portal.Close)

			resp, err := PortalHttpClient(false).Post(portal.URL+"/token", "application/x-www-form-urlencoded", strings.NewReader("grant_type=authorization_code"))

			if resp != nil {
				_ = resp.Body.Close()
			}

			var redirectErr *cluster.PortalRedirectError
			require.True(t, errors.As(err, &redirectErr), "expected a portal redirect error, got %v", err)
			assert.Equal(t, int32(0), reached.Load(), "no request may reach the redirect target")
		})
	}
}

func TestPortalTransport(t *testing.T) {
	t.Run("NoLocation", func(t *testing.T) {
		portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusFound)
		}))
		t.Cleanup(portal.Close)

		resp, err := PortalHttpClient(false).Get(portal.URL + "/keys")

		if resp != nil {
			_ = resp.Body.Close()
		}

		var redirectErr *cluster.PortalRedirectError
		require.True(t, errors.As(err, &redirectErr), "expected a portal redirect error, got %v", err)
		assert.Empty(t, redirectErr.Location)
	})
	t.Run("Fragment", func(t *testing.T) {
		portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "https://other.example.com/t?code=abc123#access_token=def456")
			w.WriteHeader(http.StatusTemporaryRedirect)
		}))
		t.Cleanup(portal.Close)

		resp, err := PortalHttpClient(false).Post(portal.URL+"/token", "application/x-www-form-urlencoded", strings.NewReader("grant_type=authorization_code"))

		if resp != nil {
			_ = resp.Body.Close()
		}

		require.Error(t, err)
		assert.NotContains(t, err.Error(), "abc123")
		assert.NotContains(t, err.Error(), "def456")
		assert.Contains(t, err.Error(), "redirects to https://other.example.com/t?***")
	})
	t.Run("Success", func(t *testing.T) {
		portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("ok"))
		}))
		t.Cleanup(portal.Close)

		resp, err := PortalHttpClient(false).Get(portal.URL + "/keys")
		require.NoError(t, err)
		_ = resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})
	t.Run("Debug", func(t *testing.T) {
		transport, ok := PortalHttpClient(true).Transport.(portalTransport)
		require.True(t, ok)
		assert.IsType(t, LoggingRoundTripper{}, transport.base)
	})
	t.Run("TransportError", func(t *testing.T) {
		portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		portal.Close()

		resp, err := PortalHttpClient(false).Get(portal.URL + "/keys")

		if resp != nil {
			_ = resp.Body.Close()
		}

		var redirectErr *cluster.PortalRedirectError
		require.Error(t, err)
		assert.False(t, errors.As(err, &redirectErr))
	})
}

func TestNewClient_PortalDiscoveryRedirect(t *testing.T) {
	for _, portal := range []bool{true, false} {
		name := "Portal"

		if !portal {
			name = "ThirdParty"
		}

		t.Run(name, func(t *testing.T) {
			target, reached := newRedirectTarget(t)

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, target.URL+r.URL.Path, http.StatusFound) //nolint:gosec // test server
			}))
			t.Cleanup(srv.Close)

			uri, err := url.Parse(srv.URL)
			require.NoError(t, err)

			client, err := NewClient(uri, "cs5gfen1bgxz7s9i", "nd09wkee0ElsMvzLGkgWS9wJAttHwF2h", authn.OidcDefaultScopes, "", "https://app.localssl.dev/", true, portal)

			require.Error(t, err)
			assert.Nil(t, client)

			if portal {
				var redirectErr *cluster.PortalRedirectError
				assert.True(t, errors.As(err, &redirectErr), "expected a portal redirect error, got %v", err)
				assert.Equal(t, int32(0), reached.Load(), "no request may reach the redirect target")
			} else {
				assert.NotZero(t, reached.Load(), "a third-party provider keeps the default client")
			}
		})
	}
}

func TestClient_CodeExchangeUserInfo_PortalRedirect(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		for _, portal := range []bool{true, false} {
			name := redirectNames[status] + "/Portal"

			if !portal {
				name = redirectNames[status] + "/ThirdParty"
			}

			t.Run(name, func(t *testing.T) {
				target, reached := newRedirectTarget(t)

				var srv *httptest.Server
				srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/.well-known/openid-configuration":
						w.Header().Set("Content-Type", "application/json")
						_, _ = w.Write([]byte(`{"issuer":"` + srv.URL + `","authorization_endpoint":"` + srv.URL + `/authorize","token_endpoint":"` + srv.URL + `/token","userinfo_endpoint":"` + srv.URL + `/userinfo","jwks_uri":"` + srv.URL + `/keys","code_challenge_methods_supported":["S256"]}`))
					case "/token":
						http.Redirect(w, r, target.URL+"/token?code=c0de", status) //nolint:gosec // test server
					default:
						http.NotFound(w, r)
					}
				}))
				t.Cleanup(srv.Close)

				var buf bytes.Buffer
				orig := event.SystemLog
				testLog := logrus.New()
				testLog.SetOutput(&buf)
				event.SystemLog = testLog
				t.Cleanup(func() { event.SystemLog = orig })

				uri, err := url.Parse(srv.URL)
				require.NoError(t, err)
				client, err := NewClient(uri, "cs5gfen1bgxz7s9i", "nd09wkee0ElsMvzLGkgWS9wJAttHwF2h", authn.OidcDefaultScopes, "", "https://app.localssl.dev/", true, portal)
				require.NoError(t, err)

				gin.SetMode(gin.TestMode)
				login := httptest.NewRecorder()
				lc, _ := gin.CreateTestContext(login)
				lc.Request, _ = http.NewRequest(http.MethodGet, "/api/v1/oidc/login", nil)
				client.AuthURLHandler(lc)
				authUrl, err := url.Parse(login.Header().Get("Location"))
				require.NoError(t, err)

				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request, _ = http.NewRequest(http.MethodGet, "/api/v1/oidc/redirect?code=c0de&state="+url.QueryEscape(authUrl.Query().Get("state")), nil)

				for _, ck := range login.Result().Cookies() {
					c.Request.AddCookie(ck)
				}

				_, _, exErr := client.CodeExchangeUserInfo(c)
				require.Error(t, exErr)

				if portal {
					assert.Equal(t, int32(0), reached.Load(), "no request may reach the redirect target")
					assert.Contains(t, buf.String(), "portal URL "+srv.URL+"/token redirects to "+target.URL+"/token?***")
					assert.Contains(t, buf.String(), "configure the URL the portal serves")
					assert.NotContains(t, buf.String(), "nd09wkee0ElsMvzLGkgWS9wJAttHwF2h")
					assert.NotContains(t, buf.String(), "c0de")
				} else {
					assert.NotZero(t, reached.Load(), "a third-party provider keeps the default client")
				}
			})
		}
	}
}
