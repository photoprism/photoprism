package api

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/auth/tokens"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// setTestSessionCookie enables or disables the session cookie and restores the option afterward.
func setTestSessionCookie(t *testing.T, conf *config.Config, enabled bool) {
	t.Helper()

	prev := conf.Options().SessionCookie
	conf.Options().SessionCookie = enabled
	t.Cleanup(func() { conf.Options().SessionCookie = prev })
}

// responseSessionCookies returns the session cookies the response sets.
func responseSessionCookies(r *httptest.ResponseRecorder) (result []*http.Cookie) {
	for _, cookie := range r.Result().Cookies() {
		if cookie.Name == SessionCookie {
			result = append(result, cookie)
		}
	}

	return result
}

// requireSessionCookie returns the only session cookie the response sets and the session ID it names.
func requireSessionCookie(t *testing.T, r *httptest.ResponseRecorder) (*http.Cookie, string) {
	t.Helper()

	cookies := responseSessionCookies(r)
	require.Len(t, cookies, 1)

	id, ok := tokens.VerifySessionCookie(cookies[0].Value)
	require.True(t, ok)

	return cookies[0], id
}

// sessionCookieRequest returns a GET request with the auth token and cookie values.
func sessionCookieRequest(path, authToken string, values ...string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, path, nil)

	if authToken != "" {
		header.SetAuthorization(req, authToken)
	}

	for _, v := range values {
		req.AddCookie(&http.Cookie{Name: SessionCookie, Value: v}) //nolint:gosec // request cookie in a test
	}

	return req
}

// sessionCookieValue returns a valid cookie value for the session ID.
func sessionCookieValue(id string) string {
	return tokens.SignSessionCookie(id, time.Now().Add(time.Hour).Unix())
}

func TestSessionCookiePath(t *testing.T) {
	conf := config.TestConfig()
	assert.Equal(t, conf.BaseUri(config.ApiUri), SessionCookiePath(conf))
}

func TestCreateSession_SessionCookie(t *testing.T) {
	testentity.CleanupTestUsersClearLoginAt(t, 5)
	testentity.CleanupTestSaveLinks(t, "1jxf3jfn2k")
	t.Run("Disabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		setTestSessionCookie(t, conf, false)

		CreateSession(router)

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", form.AsJson(form.Login{Username: "alice", Password: "Alice123!"}))
		require.Equal(t, http.StatusOK, r.Code)
		assert.Empty(t, responseSessionCookies(r))
	})
	t.Run("Password", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		setTestSessionCookie(t, conf, true)

		CreateSession(router)

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", form.AsJson(form.Login{Username: "alice", Password: "Alice123!"}))
		require.Equal(t, http.StatusOK, r.Code)

		cookie, id := requireSessionCookie(t, r)
		authToken := gjson.Get(r.Body.String(), "access_token").String()
		assert.Equal(t, rnd.SessionID(authToken), id)
		assert.Equal(t, SessionCookiePath(conf), cookie.Path)
		assert.True(t, cookie.HttpOnly)
		assert.False(t, cookie.Secure)
		assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
		assert.Empty(t, cookie.Domain)
		assert.Greater(t, cookie.MaxAge, 0)
		assert.LessOrEqual(t, cookie.MaxAge, int(conf.SessionMaxAge()))
		assert.Len(t, cookie.Value, 108)
	})
	t.Run("AppPassword", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		setTestSessionCookie(t, conf, true)

		CreateSession(router)

		appSess, err := entity.AddClientSession("session-cookie-app-password", conf.SessionMaxAge(), "*", authn.GrantPassword, entity.UserFixtures.Pointer("alice"))
		require.NoError(t, err)
		t.Cleanup(func() { _ = appSess.Delete() })

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", form.AsJson(form.Login{Username: "alice", Password: appSess.AuthToken()}))
		require.Equal(t, http.StatusOK, r.Code)

		_, id := requireSessionCookie(t, r)
		assert.Equal(t, rnd.SessionID(gjson.Get(r.Body.String(), "access_token").String()), id)
	})
	t.Run("Visitor", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		setTestSessionCookie(t, conf, true)

		CreateSession(router)

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", `{"token": "1jxf3jfn2k"}`)
		require.Equal(t, http.StatusOK, r.Code)

		_, id := requireSessionCookie(t, r)
		authToken := gjson.Get(r.Body.String(), "access_token").String()
		assert.Equal(t, rnd.SessionID(authToken), id)

		sess, err := entity.FindSession(id)
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Delete() })
		assert.True(t, sess.IsVisitor())
	})
}

func TestSetSessionCookie(t *testing.T) {
	conf := config.TestConfig()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	setTestSessionCookie(t, conf, true)

	alice := entity.SessionFixtures.Pointer("alice")

	newContext := func(req *http.Request) (*gin.Context, *httptest.ResponseRecorder) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = req
		return c, w
	}

	t.Run("Http", func(t *testing.T) {
		c, w := newContext(httptest.NewRequest(http.MethodGet, "/api/v1/session", nil))
		SetSessionCookie(c, alice)
		cookie, id := requireSessionCookie(t, w)
		assert.Equal(t, alice.ID, id)
		assert.False(t, cookie.Secure)
	})
	t.Run("Tls", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/session", nil)
		req.TLS = &tls.ConnectionState{}
		c, w := newContext(req)
		SetSessionCookie(c, alice)
		cookie, _ := requireSessionCookie(t, w)
		assert.True(t, cookie.Secure)
	})
	t.Run("TrustedProxy", func(t *testing.T) {
		prev := conf.Options().TrustedProxies
		conf.Options().TrustedProxies = []string{"10.0.0.0/8"}
		t.Cleanup(func() { conf.Options().TrustedProxies = prev })

		req := httptest.NewRequest(http.MethodGet, "/api/v1/session", nil)
		req.RemoteAddr = "10.1.2.3:4567"
		req.Header.Set(header.XForwardedProto, "https")
		c, w := newContext(req)
		SetSessionCookie(c, alice)
		cookie, _ := requireSessionCookie(t, w)
		assert.True(t, cookie.Secure)

		req = httptest.NewRequest(http.MethodGet, "/api/v1/session", nil)
		req.RemoteAddr = "192.0.2.1:4567"
		req.Header.Set(header.XForwardedProto, "https")
		c, w = newContext(req)
		SetSessionCookie(c, alice)
		cookie, _ = requireSessionCookie(t, w)
		assert.False(t, cookie.Secure, "untrusted peer")
	})
	t.Run("NoExpiry", func(t *testing.T) {
		sess := *alice
		sess.SessExpires = 0
		c, w := newContext(httptest.NewRequest(http.MethodGet, "/api/v1/session", nil))
		SetSessionCookie(c, &sess)
		cookie, _ := requireSessionCookie(t, w)
		assert.Greater(t, cookie.MaxAge, int(tokens.PreviewDay))
		assert.LessOrEqual(t, cookie.MaxAge, int(2*tokens.PreviewDay))
	})
	t.Run("NoPreviewToken", func(t *testing.T) {
		c, w := newContext(httptest.NewRequest(http.MethodGet, "/api/v1/session", nil))
		SetSessionCookie(c, entity.SessionFixtures.Pointer("client_metrics"))
		SetSessionCookie(c, &entity.Session{})
		SetSessionCookie(c, nil)
		assert.Empty(t, responseSessionCookies(w))
	})
	t.Run("ReplacesEarlierValue", func(t *testing.T) {
		c, w := newContext(httptest.NewRequest(http.MethodGet, "/api/v1/session", nil))
		SetSessionCookie(c, entity.SessionFixtures.Pointer("bob"))
		SetSessionCookie(c, alice)
		_, id := requireSessionCookie(t, w)
		assert.Equal(t, alice.ID, id)
	})
}

func TestSessionCookieIDs(t *testing.T) {
	alice := entity.SessionFixtures.Pointer("alice")
	bob := entity.SessionFixtures.Pointer("bob")

	newContext := func(req *http.Request) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = req
		return c
	}

	t.Run("None", func(t *testing.T) {
		assert.Empty(t, SessionCookieIDs(newContext(sessionCookieRequest("/api/v1/config", ""))))
		assert.Empty(t, SessionCookieIDs(nil))
	})
	t.Run("ValidValuesInOrder", func(t *testing.T) {
		c := newContext(sessionCookieRequest("/api/v1/config", "", "forged", sessionCookieValue(bob.ID), alice.ID, sessionCookieValue(alice.ID)))
		assert.Equal(t, []string{bob.ID, alice.ID}, SessionCookieIDs(c))
	})
	t.Run("Expired", func(t *testing.T) {
		c := newContext(sessionCookieRequest("/api/v1/config", "", tokens.SignSessionCookie(alice.ID, time.Now().Add(-time.Minute).Unix())))
		assert.Empty(t, SessionCookieIDs(c))
	})
	t.Run("Bounded", func(t *testing.T) {
		values := make([]string, 0, sessionCookieMaxValues+1)

		for i := 0; i < sessionCookieMaxValues; i++ {
			values = append(values, "forged")
		}

		c := newContext(sessionCookieRequest("/api/v1/config", "", append(values, sessionCookieValue(alice.ID))...))
		assert.Empty(t, SessionCookieIDs(c))
	})
}

func TestRefreshSessionCookie(t *testing.T) {
	testentity.CleanupTestSaveSessions(t, "alice")
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)

	GetClientConfig(router)

	alice := entity.SessionFixtures.Get("alice")
	bob := entity.SessionFixtures.Pointer("bob")

	t.Run("Disabled", func(t *testing.T) {
		setTestSessionCookie(t, conf, false)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, sessionCookieRequest("/api/v1/config", alice.AuthToken()))
		require.Equal(t, http.StatusOK, w.Code)
		assert.Empty(t, responseSessionCookies(w))
	})
	t.Run("MissingCookie", func(t *testing.T) {
		setTestSessionCookie(t, conf, true)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, sessionCookieRequest("/api/v1/config", alice.AuthToken()))
		require.Equal(t, http.StatusOK, w.Code)
		_, id := requireSessionCookie(t, w)
		assert.Equal(t, alice.ID, id)
	})
	t.Run("CurrentCookie", func(t *testing.T) {
		setTestSessionCookie(t, conf, true)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, sessionCookieRequest("/api/v1/config", alice.AuthToken(), sessionCookieValue(alice.ID)))
		require.Equal(t, http.StatusOK, w.Code)
		assert.Empty(t, responseSessionCookies(w))
	})
	t.Run("OtherSessionCookie", func(t *testing.T) {
		setTestSessionCookie(t, conf, true)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, sessionCookieRequest("/api/v1/config", alice.AuthToken(), sessionCookieValue(bob.ID)))
		require.Equal(t, http.StatusOK, w.Code)
		_, id := requireSessionCookie(t, w)
		assert.Equal(t, alice.ID, id)
	})
	t.Run("ExpiredCookie", func(t *testing.T) {
		setTestSessionCookie(t, conf, true)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, sessionCookieRequest("/api/v1/config", alice.AuthToken(), tokens.SignSessionCookie(alice.ID, time.Now().Add(-time.Minute).Unix())))
		require.Equal(t, http.StatusOK, w.Code)
		_, id := requireSessionCookie(t, w)
		assert.Equal(t, alice.ID, id)
	})
	t.Run("Unauthenticated", func(t *testing.T) {
		setTestSessionCookie(t, conf, true)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, sessionCookieRequest("/api/v1/config", ""))
		assert.Empty(t, responseSessionCookies(w))
	})
}

func TestDeleteSession_SessionCookie(t *testing.T) {
	testentity.CleanupTestUsersClearLoginAt(t, 1, 5)
	t.Run("OwnSession", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		setTestSessionCookie(t, conf, true)

		DeleteSession(router)
		authToken := AuthenticateUser(t, app, router, "alice", "Alice123!")

		req := sessionCookieRequest("/api/v1/session", authToken)
		req.Method = http.MethodDelete
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)

		cookies := responseSessionCookies(w)
		require.Len(t, cookies, 1)
		assert.Empty(t, cookies[0].Value)
		assert.Less(t, cookies[0].MaxAge, 0)
		assert.Equal(t, SessionCookiePath(conf), cookies[0].Path)
	})
	t.Run("OtherSessionByRefID", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		setTestSessionCookie(t, conf, true)

		DeleteSession(router)
		allowSessionManagement(t)
		adminToken := AuthenticateAdmin(t, app, router)
		userToken := gjson.Get(PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", form.AsJson(form.Login{Username: "alice", Password: "Alice123!"})).Body.String(), "access_token").String()

		userSess, err := entity.FindSession(rnd.SessionID(userToken))
		require.NoError(t, err)

		adminSess, err := entity.FindSession(rnd.SessionID(adminToken))
		require.NoError(t, err)

		req := sessionCookieRequest("/api/v1/session/"+userSess.RefID, adminToken, sessionCookieValue(adminSess.ID))
		req.Method = http.MethodDelete
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Empty(t, responseSessionCookies(w))
	})
	t.Run("CookieOfOtherTabStays", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		setTestSessionCookie(t, conf, true)

		DeleteSession(router)
		authToken := AuthenticateUser(t, app, router, "alice", "Alice123!")
		otherToken := gjson.Get(PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", form.AsJson(form.Login{Username: "alice", Password: "Alice123!"})).Body.String(), "access_token").String()
		t.Cleanup(func() {
			if other, err := entity.FindSession(rnd.SessionID(otherToken)); err == nil {
				_ = other.Delete()
			}
		})

		req := sessionCookieRequest("/api/v1/session", authToken, sessionCookieValue(rnd.SessionID(otherToken)))
		req.Method = http.MethodDelete
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Empty(t, responseSessionCookies(w))
	})
	t.Run("Disabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		setTestSessionCookie(t, conf, false)

		DeleteSession(router)
		authToken := AuthenticateUser(t, app, router, "alice", "Alice123!")

		r := AuthenticatedRequest(app, http.MethodDelete, "/api/v1/session", authToken)
		require.Equal(t, http.StatusOK, r.Code)
		assert.Empty(t, responseSessionCookies(r))
	})
}

func TestClearSessionCookie(t *testing.T) {
	conf := config.TestConfig()

	newContext := func(req *http.Request) (*gin.Context, *httptest.ResponseRecorder) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = req
		return c, w
	}

	alice := entity.SessionFixtures.Pointer("alice")
	bob := entity.SessionFixtures.Pointer("bob")

	t.Run("Enabled", func(t *testing.T) {
		setTestSessionCookie(t, conf, true)
		c, w := newContext(httptest.NewRequest(http.MethodDelete, "/api/v1/session", nil))
		ClearSessionCookie(c, alice.ID)
		cookies := responseSessionCookies(w)
		require.Len(t, cookies, 1)
		assert.Less(t, cookies[0].MaxAge, 0)
	})
	t.Run("DisabledWithCookie", func(t *testing.T) {
		setTestSessionCookie(t, conf, false)
		c, w := newContext(sessionCookieRequest("/api/v1/session", "", "stale"))
		ClearSessionCookie(c, alice.ID)
		require.Len(t, responseSessionCookies(w), 1)
	})
	t.Run("DisabledWithoutCookie", func(t *testing.T) {
		setTestSessionCookie(t, conf, false)
		c, w := newContext(httptest.NewRequest(http.MethodDelete, "/api/v1/session", nil))
		ClearSessionCookie(c, alice.ID)
		assert.Empty(t, responseSessionCookies(w))
	})
	t.Run("OwnCookie", func(t *testing.T) {
		setTestSessionCookie(t, conf, true)
		c, w := newContext(sessionCookieRequest("/api/v1/session", "", sessionCookieValue(alice.ID)))
		ClearSessionCookie(c, alice.ID)
		require.Len(t, responseSessionCookies(w), 1)
	})
	t.Run("CookieOfOtherSessionStays", func(t *testing.T) {
		setTestSessionCookie(t, conf, true)
		c, w := newContext(sessionCookieRequest("/api/v1/session", "", sessionCookieValue(bob.ID)))
		SetSessionCookie(c, alice)
		ClearSessionCookie(c, alice.ID)
		assert.Empty(t, responseSessionCookies(w))
	})
	t.Run("ReplacesRefresh", func(t *testing.T) {
		setTestSessionCookie(t, conf, true)
		c, w := newContext(httptest.NewRequest(http.MethodDelete, "/api/v1/session", nil))
		SetSessionCookie(c, alice)
		ClearSessionCookie(c, alice.ID)
		cookies := responseSessionCookies(w)
		require.Len(t, cookies, 1)
		assert.Empty(t, cookies[0].Value)
	})
}

func TestSessionCookieEligible(t *testing.T) {
	assert.True(t, sessionCookieEligible(entity.SessionFixtures.Pointer("alice")))
	assert.False(t, sessionCookieEligible(entity.SessionFixtures.Pointer("client_metrics")))
	assert.False(t, sessionCookieEligible(&entity.Session{}))

	audience := *entity.SessionFixtures.Pointer("alice")
	audience.AuthAudience = "mcp"
	assert.False(t, sessionCookieEligible(&audience))
	assert.False(t, sessionCookieEligible(nil))
}

func TestSessionCookieTrustedProxies(t *testing.T) {
	nets := sessionCookieTrustedProxies([]string{"10.0.0.0/8"})
	require.Len(t, nets, 1)
	assert.Same(t, nets[0], sessionCookieTrustedProxies([]string{"10.0.0.0/8"})[0], "parsed once")
	assert.Len(t, sessionCookieTrustedProxies([]string{"10.0.0.0/8", "192.168.0.0/16"}), 2)
	assert.Empty(t, sessionCookieTrustedProxies(nil))
}

func TestRemoveSetCookie(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Writer.Header().Add(header.SetCookie, SessionCookie+"=a; Path=/api/v1")
	c.Writer.Header().Add(header.SetCookie, "other=b; Path=/")
	c.Writer.Header().Add(header.SetCookie, SessionCookie+"x=c; Path=/")
	removeSetCookie(c, SessionCookie)
	assert.Equal(t, []string{"other=b; Path=/", SessionCookie + "x=c; Path=/"}, c.Writer.Header().Values(header.SetCookie))
}

func TestSessionCookieSecure(t *testing.T) {
	conf := config.TestConfig()

	prev := conf.Options().TrustedProxies
	conf.Options().TrustedProxies = []string{"10.0.0.0/8"}
	t.Cleanup(func() { conf.Options().TrustedProxies = prev })

	newContext := func(remoteAddr, proto string, tlsState *tls.ConnectionState) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/session", nil)
		c.Request.RemoteAddr = remoteAddr
		c.Request.TLS = tlsState

		if proto != "" {
			c.Request.Header.Set(header.XForwardedProto, proto)
		}

		return c
	}

	assert.False(t, sessionCookieSecure(newContext("192.0.2.1:1234", "", nil), conf))
	assert.True(t, sessionCookieSecure(newContext("192.0.2.1:1234", "", &tls.ConnectionState{}), conf))
	assert.True(t, sessionCookieSecure(newContext("10.1.2.3:1234", "https", nil), conf))
	assert.False(t, sessionCookieSecure(newContext("10.1.2.3:1234", "http", nil), conf))
	assert.False(t, sessionCookieSecure(newContext("192.0.2.1:1234", "https", nil), conf))
}
