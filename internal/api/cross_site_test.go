package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/log/dummy"
)

// crossSiteRequest sends a request with the specified Sec-Fetch-Site and Origin headers, if not empty.
func crossSiteRequest(app http.Handler, path, contentType, body, site, origin string, prepare ...func(*http.Request)) *httptest.ResponseRecorder {
	req, _ := http.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set(header.ContentType, contentType)

	if site != "" {
		req.Header.Set(header.FetchSite, site)
	}

	if origin != "" {
		req.Header.Set(header.Origin, origin)
	}

	for _, f := range prepare {
		f(req)
	}

	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	return w
}

// setCorsOrigin sets the CORS origin option of conf and restores it when the test ends.
func setCorsOrigin(t *testing.T, conf *config.Config, origin string) {
	t.Helper()
	orig := conf.Options().CORSOrigin
	t.Cleanup(func() { conf.Options().CORSOrigin = orig })
	conf.Options().CORSOrigin = origin
}

// forbiddenBody returns the response body of AbortForbidden.
func forbiddenBody() string {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	AbortForbidden(c)
	return w.Body.String()
}

// captureCrossSiteLog makes the audit logger the dummy logger and returns a hook on the system log at trace level.
func captureCrossSiteLog(t *testing.T) *test.Hook {
	t.Helper()

	origAudit, origSystem := event.AuditLog, event.SystemLog
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	event.AuditLog, event.SystemLog = dummy.NewLogger(), logger
	event.ResetRateLimitWarnings()
	t.Cleanup(func() { event.AuditLog, event.SystemLog = origAudit, origSystem; event.ResetRateLimitWarnings() })

	return hook
}

// noLoginEvent fails the test if a login event is published within a short grace period.
func noLoginEvent(t *testing.T, f func()) {
	t.Helper()

	sub := event.Subscribe("login.*")
	t.Cleanup(func() { event.Unsubscribe(sub) })

	f()

	select {
	case msg := <-sub.Receiver:
		t.Errorf("unexpected login event %s", msg.Name)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestCreateSession_CrossSite(t *testing.T) {
	testentity.CleanupTestUsersClearLoginAt(t, 5)
	const sessionPath = "/api/v1/session"
	const aliceLogin = `{"username": "alice", "password": "Alice123!"}`

	t.Run("AllowedFetchSites", func(t *testing.T) {
		// Requests without the header, as from apps and scripts, and all other values sign in.
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateSession(router)

		for _, site := range []string{"", "same-origin", "same-site", "none"} {
			r := crossSiteRequest(app, sessionPath, header.ContentTypeJson, aliceLogin, site, "https://other.example")
			assert.Equal(t, http.StatusOK, r.Code, site)
		}
	})
	t.Run("PublicMode", func(t *testing.T) {
		// Public mode answers with the public session, which checks no credentials.
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePublic)
		CreateSession(router)

		r := crossSiteRequest(app, sessionPath, header.ContentTypeJson, `{}`, "cross-site", "https://other.example")
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("LoginEventControl", func(t *testing.T) {
		// A failed sign-in that is not cross-site publishes the login event the refusal must not.
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateSession(router)

		sub := event.Subscribe("login.*")
		t.Cleanup(func() { event.Unsubscribe(sub) })

		r := crossSiteRequest(app, sessionPath, header.ContentTypeJson, `{"username": "alice", "password": "wrong"}`, "same-origin", "")
		assert.Equal(t, http.StatusUnauthorized, r.Code)

		select {
		case msg := <-sub.Receiver:
			assert.Equal(t, "login.error", msg.Name)
		case <-time.After(5 * time.Second):
			t.Fatal("no login event")
		}
	})
	t.Run("Refused", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateSession(router)
		hook := captureCrossSiteLog(t)

		oldLogin := limiter.Login
		t.Cleanup(func() { limiter.Login = oldLogin })
		limiter.Login = limiter.NewLimit(rate.Every(24*time.Hour), 3)

		noLoginEvent(t, func() {
			for range 2 {
				r := crossSiteRequest(app, sessionPath, header.ContentTypeJson, `{"username": "alice", "password": "wrong"}`, "cross-site", "https://other.example")
				assert.Equal(t, http.StatusForbidden, r.Code)
				assert.Equal(t, forbiddenBody(), r.Body.String())
			}
		})

		// The refusals write one warning, the second within the interval at debug level, and no session line.
		entries := hook.AllEntries()
		require.Len(t, entries, 2)
		assert.Equal(t, logrus.WarnLevel, entries[0].Level)
		assert.Regexp(t, `^audit: \S+ › session › cross-site request › denied$`, entries[0].Message)
		assert.Equal(t, logrus.DebugLevel, entries[1].Level)

		// The refusals are not charged to the sign-in limit: the full burst of failed sign-ins remains.
		for range 3 {
			r := crossSiteRequest(app, sessionPath, header.ContentTypeJson, `{"username": "alice", "password": "wrong"}`, "same-origin", "")
			assert.Equal(t, http.StatusUnauthorized, r.Code)
		}

		r := crossSiteRequest(app, sessionPath, header.ContentTypeJson, `{"username": "alice", "password": "wrong"}`, "same-origin", "")
		assert.Equal(t, http.StatusTooManyRequests, r.Code)
	})
	t.Run("CorsOrigin", func(t *testing.T) {
		// An origin the CORS setting allows, exactly or with "*", signs in.
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateSession(router)

		setCorsOrigin(t, conf, "https://app.example.com")
		r := crossSiteRequest(app, sessionPath, header.ContentTypeJson, aliceLogin, "cross-site", "https://app.example.com")
		assert.Equal(t, http.StatusOK, r.Code)
		r = crossSiteRequest(app, sessionPath, header.ContentTypeJson, aliceLogin, "cross-site", "https://other.example")
		assert.Equal(t, http.StatusForbidden, r.Code)

		setCorsOrigin(t, conf, "*")
		r = crossSiteRequest(app, sessionPath, header.ContentTypeJson, aliceLogin, "cross-site", "https://other.example")
		assert.Equal(t, http.StatusOK, r.Code)
	})
}

func TestOAuthToken_CrossSite(t *testing.T) {
	testentity.CleanupTestSaveClients(t, "metrics")
	testentity.CleanupTestSaveSessions(t, "client_metrics")
	testentity.CleanupTestUsersClearLoginAt(t, 5)
	cleanupMetrics(t)
	const tokenPath = "/api/v1/oauth/token"

	// clientForm returns a client_credentials request body with the specified secret.
	clientForm := func(secret string) string {
		return url.Values{
			"grant_type":    {authn.GrantClientCredentials.String()},
			"client_id":     {"cs5cpu17n6gj2qo5"},
			"client_secret": {secret},
			"scope":         {"metrics"},
		}.Encode()
	}

	t.Run("ClientCredentials", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		OAuthToken(router)

		r := crossSiteRequest(app, tokenPath, header.ContentTypeForm, clientForm("xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0e"), "", "")
		assert.Equal(t, http.StatusOK, r.Code)
		r = crossSiteRequest(app, tokenPath, header.ContentTypeForm, clientForm("xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0e"), "same-site", "https://other.example")
		assert.Equal(t, http.StatusOK, r.Code)
		r = crossSiteRequest(app, tokenPath, header.ContentTypeForm, clientForm("xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0e"), "cross-site", "https://other.example")
		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.Equal(t, forbiddenBody(), r.Body.String())
	})
	t.Run("BasicAuth", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		OAuthToken(router)

		basic := func(req *http.Request) { req.SetBasicAuth("cs5cpu17n6gj2qo5", "xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0e") }
		r := crossSiteRequest(app, tokenPath, header.ContentTypeForm, "scope=metrics", "cross-site", "https://other.example", basic)
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("Password", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		OAuthToken(router)

		data := url.Values{
			"grant_type":  {authn.GrantPassword.String()},
			"client_name": {"CrossSiteAlice"},
			"username":    {"alice"},
			"password":    {"Alice123!"},
			"scope":       {"*"},
		}.Encode()
		token := func(req *http.Request) { req.Header.Set(header.XAuthToken, sessId) }

		r := crossSiteRequest(app, tokenPath, header.ContentTypeForm, data, "cross-site", "https://other.example", token)
		assert.Equal(t, http.StatusForbidden, r.Code)
		r = crossSiteRequest(app, tokenPath, header.ContentTypeForm, data, "same-origin", "", token)
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("Refused", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		OAuthToken(router)
		hook := captureCrossSiteLog(t)

		oldLogin := limiter.Login
		t.Cleanup(func() { limiter.Login = oldLogin })
		limiter.Login = limiter.NewLimit(rate.Every(24*time.Hour), 3)

		r := crossSiteRequest(app, tokenPath, header.ContentTypeForm, clientForm("INVALID"), "cross-site", "https://other.example")
		assert.Equal(t, http.StatusForbidden, r.Code)

		require.Len(t, hook.AllEntries(), 1)
		assert.Regexp(t, `^audit: \S+ › oauth2 token › cross-site request › denied$`, hook.LastEntry().Message)

		// The refusal is not charged to the sign-in limit: the full burst of failed checks remains.
		for range 3 {
			r = crossSiteRequest(app, tokenPath, header.ContentTypeForm, clientForm("INVALID"), "", "")
			assert.Equal(t, http.StatusUnauthorized, r.Code)
		}

		r = crossSiteRequest(app, tokenPath, header.ContentTypeForm, clientForm("INVALID"), "", "")
		assert.Equal(t, http.StatusTooManyRequests, r.Code)
	})
	t.Run("CorsOrigin", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		OAuthToken(router)

		setCorsOrigin(t, conf, "https://app.example.com")

		r := crossSiteRequest(app, tokenPath, header.ContentTypeForm, clientForm("xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0e"), "cross-site", "https://app.example.com")
		assert.Equal(t, http.StatusOK, r.Code)

		setCorsOrigin(t, conf, "*")
		r = crossSiteRequest(app, tokenPath, header.ContentTypeForm, clientForm("xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0e"), "cross-site", "https://other.example")
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("AppGrantsWithSecret", func(t *testing.T) {
		// A client secret or HTTP Basic credentials make every grant a credential check.
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		calls := 0
		prev := OAuthAuthorizationCodeHandler
		OAuthAuthorizationCodeHandler = func(c *gin.Context) { calls++; c.String(http.StatusOK, "delegated") }
		t.Cleanup(func() { OAuthAuthorizationCodeHandler = prev })
		OAuthToken(router)

		code := url.Values{"grant_type": {authn.GrantAuthorizationCode.String()}, "code": {"raw-code"}, "client_id": {"cs5cpu17n6gj2qo5"}, "client_secret": {"wrong"}}.Encode()
		r := crossSiteRequest(app, tokenPath, header.ContentTypeForm, code, "cross-site", "https://other.example")
		assert.Equal(t, http.StatusForbidden, r.Code)

		basic := func(req *http.Request) { req.SetBasicAuth("cs5cpu17n6gj2qo5", "wrong") }
		code = url.Values{"grant_type": {authn.GrantAuthorizationCode.String()}, "code": {"raw-code"}}.Encode()
		r = crossSiteRequest(app, tokenPath, header.ContentTypeForm, code, "cross-site", "https://other.example", basic)
		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.Equal(t, 0, calls, "the authorization code handler is not reached")

		refresh := url.Values{"grant_type": {authn.GrantRefreshToken.String()}, "refresh_token": {"invalid"}, "client_id": {"cs5cpu17n6gj2qo5"}, "client_secret": {"wrong"}}.Encode()
		r = crossSiteRequest(app, tokenPath, header.ContentTypeForm, refresh, "cross-site", "https://other.example")
		assert.Equal(t, http.StatusForbidden, r.Code)

		// Server-side requests send no Sec-Fetch-Site.
		r = crossSiteRequest(app, tokenPath, header.ContentTypeForm, code, "", "", basic)
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, 1, calls)
	})
	t.Run("AppGrants", func(t *testing.T) {
		// The authorization_code and refresh_token grants answer cross-site requests as before.
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		prev := OAuthAuthorizationCodeHandler
		OAuthAuthorizationCodeHandler = func(c *gin.Context) { c.String(http.StatusOK, "delegated") }
		t.Cleanup(func() { OAuthAuthorizationCodeHandler = prev })
		OAuthToken(router)

		code := url.Values{"grant_type": {authn.GrantAuthorizationCode.String()}, "code": {"raw-code"}, "client_id": {"cs5cpu17n6gj2qo5"}}.Encode()
		r := crossSiteRequest(app, tokenPath, header.ContentTypeForm, code, "cross-site", "https://other.example")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "delegated", r.Body.String())

		refresh := url.Values{"grant_type": {authn.GrantRefreshToken.String()}, "refresh_token": {"invalid"}, "client_id": {"cs5cpu17n6gj2qo5"}}.Encode()
		before := crossSiteRequest(app, tokenPath, header.ContentTypeForm, refresh, "", "")
		after := crossSiteRequest(app, tokenPath, header.ContentTypeForm, refresh, "cross-site", "https://other.example")
		assert.NotEqual(t, http.StatusForbidden, after.Code)
		assert.Equal(t, before.Code, after.Code)
		assert.Equal(t, before.Body.String(), after.Body.String())
	})
	t.Run("NotForm", func(t *testing.T) {
		// A request body that is not a form counts as carrying credentials for every grant.
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		OAuthToken(router)

		refresh := `{"grant_type":"refresh_token","refresh_token":"invalid","client_id":"cs5cpu17n6gj2qo5"}`
		r := crossSiteRequest(app, tokenPath, header.ContentTypeJson, refresh, "cross-site", "https://other.example")
		assert.Equal(t, http.StatusForbidden, r.Code)
		r = crossSiteRequest(app, tokenPath, header.ContentTypeJson, refresh, "", "")
		assert.NotEqual(t, http.StatusForbidden, r.Code)
	})
}

func TestOAuthTokenCredentials(t *testing.T) {
	t.Run("PublicAppGrants", func(t *testing.T) {
		assert.False(t, oauthTokenCredentials(false, true, authn.GrantAuthorizationCode, ""))
		assert.False(t, oauthTokenCredentials(false, true, authn.GrantRefreshToken, ""))
	})
	t.Run("ClientSecret", func(t *testing.T) {
		assert.True(t, oauthTokenCredentials(false, true, authn.GrantAuthorizationCode, "s"))
		assert.True(t, oauthTokenCredentials(false, true, authn.GrantRefreshToken, "s"))
	})
	t.Run("BasicAuth", func(t *testing.T) {
		assert.True(t, oauthTokenCredentials(true, true, authn.GrantAuthorizationCode, ""))
		assert.True(t, oauthTokenCredentials(true, true, authn.GrantRefreshToken, ""))
	})
	t.Run("OtherGrants", func(t *testing.T) {
		assert.True(t, oauthTokenCredentials(false, true, authn.GrantClientCredentials, "s"))
		assert.True(t, oauthTokenCredentials(false, true, authn.GrantPassword, ""))
		assert.True(t, oauthTokenCredentials(false, true, authn.GrantUndefined, ""))
	})
	t.Run("NotForm", func(t *testing.T) {
		assert.True(t, oauthTokenCredentials(false, false, authn.GrantRefreshToken, ""))
		assert.True(t, oauthTokenCredentials(false, false, authn.GrantAuthorizationCode, ""))
	})
}

func TestOIDCRedirect_NotDocumentNavigation(t *testing.T) {
	// A callback that the browser does not load as a top-level document is refused before the sign-in limit.
	conf := useOidcOptions(t, oidcUnreachableUri)
	app := newOidcTestApp(conf)
	hook := captureCrossSiteLog(t)

	origLogin := limiter.Login
	t.Cleanup(func() { limiter.Login = origLogin })
	limiter.Login = limiter.NewLimit(rate.Every(24*time.Hour), 3)

	// callback requests the callback with the specified Sec-Fetch-Mode and Sec-Fetch-Dest headers, if not empty.
	callback := func(mode, dest string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/oidc/redirect?state=s1&code=c1", nil)

		if mode != "" {
			req.Header.Set(header.FetchMode, mode)
		}

		if dest != "" {
			req.Header.Set(header.FetchDest, dest)
		}

		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		return w.Code
	}

	assert.Equal(t, http.StatusForbidden, callback("no-cors", "image"))

	for _, dest := range []string{"iframe", "object", "embed"} {
		assert.Equal(t, http.StatusForbidden, callback("navigate", dest), dest)
	}

	assert.Equal(t, http.StatusForbidden, callback("no-cors", ""))

	entries := hook.AllEntries()
	require.NotEmpty(t, entries)
	assert.Equal(t, logrus.WarnLevel, entries[0].Level)
	assert.Regexp(t, `^audit: \S+ › oidc redirect › cross-site request › denied$`, entries[0].Message)

	for _, e := range entries {
		assert.NotContains(t, e.Message, "› session ses", "no session line")
	}

	// The refusals left the sign-in limit untouched, and provider redirects proceed as before.
	for range 3 {
		code := callback("navigate", "document")
		assert.NotEqual(t, http.StatusForbidden, code)
		assert.NotEqual(t, http.StatusTooManyRequests, code)
	}

	assert.Equal(t, http.StatusTooManyRequests, callback("", ""))
}

func TestOIDCRedirect_NotDocumentNavigationDisabled(t *testing.T) {
	// The callback refuses a request that is not a navigation also while OIDC is disabled, before that refusal.
	conf := useOidcOptions(t, "")
	require.False(t, conf.OIDCEnabled())
	app := newOidcTestApp(conf)

	// callback requests the callback with the specified Sec-Fetch-Mode header.
	callback := func(mode string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/oidc/redirect?error=x&state=s1", nil)
		req.Header.Set(header.FetchMode, mode)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		return w.Code
	}

	assert.Equal(t, http.StatusForbidden, callback("no-cors"))
	assert.Equal(t, http.StatusTemporaryRedirect, callback("navigate"))
}
