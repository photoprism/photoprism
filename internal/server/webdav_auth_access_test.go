package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/time/unix"
)

// TestWebDAVAuth_AccountAccessStates records which WebDAV credentials of a local account work with login disabled
// and with provider none, and that each works again once the account is local.
func TestWebDAVAuth_AccountAccessStates(t *testing.T) {
	const password = "Access-Test-123"

	conf := get.Config()
	prevAuthMode := conf.AuthMode()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(prevAuthMode) })

	origLogin, origAuth := limiter.Login, limiter.Auth
	limiter.Login = limiter.NewLimit(rate.Every(time.Millisecond), 100)
	limiter.Auth = limiter.NewLimit(rate.Every(time.Millisecond), 100)
	t.Cleanup(func() { limiter.Login, limiter.Auth = origLogin, origAuth })

	webdavHandler := WebDAVAuth(conf)

	u := newWebDAVMethodsUser(t, acl.RoleAdmin, password)
	t.Cleanup(func() {
		entity.UnscopedDb().Unscoped().Delete(&entity.Session{}, "user_uid = ?", u.UserUID)
		entity.UnscopedDb().Unscoped().Delete(&entity.Client{}, "user_uid = ?", u.UserUID)
		entity.FlushUserSessionCache(u.UserUID)
	})

	require.True(t, u.CanLogIn())
	require.True(t, u.CanUseWebDAV())

	login := entity.NewSession(unix.Day, 0).SetUser(u)
	require.NoError(t, login.Create())
	appPassword, err := entity.AddClientSession("Sync", unix.Day, "webdav", authn.GrantPassword, u)
	require.NoError(t, err)
	client := entity.NewClient().SetName("WebDAV Access").SetRole(acl.RoleClient.String()).SetUser(u)
	client.AuthScope = "webdav"
	require.NoError(t, client.Create())
	clientToken := entity.NewSession(unix.Day, 0).SetClient(client).SetGrantType(authn.GrantClientCredentials)
	require.NoError(t, clientToken.Create())

	// request runs the WebDAV authentication with the credentials and returns the response status, or the UID of
	// the authenticated account if the request was admitted.
	request := func(setAuth func(r *http.Request)) any {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request, _ = http.NewRequest(http.MethodGet, "/originals/", nil)
		c.Request.RemoteAddr = "10.7.7.7:1234"
		setAuth(c.Request)
		webdavHandler(c)

		if c.IsAborted() {
			return c.Writer.Status()
		} else if user, ok := c.Get(gin.AuthUserKey); ok {
			if m, isUser := user.(*entity.User); isUser {
				return m.UserUID
			}
		}

		return c.Writer.Status()
	}

	bearer := func(token string) func(r *http.Request) {
		return func(r *http.Request) { header.SetAuthorization(r, token) }
	}

	basic := func(secret string) func(r *http.Request) {
		return func(r *http.Request) { r.SetBasicAuth(u.UserName, secret) }
	}

	admitted := u.UserUID

	cases := []struct {
		name    string
		setAuth func(r *http.Request)
		want    [4]any
	}{
		{"AccountPassword", basic(password), [4]any{admitted, 401, 401, admitted}},
		{"LoginSession", bearer(login.AuthToken()), [4]any{admitted, 401, 401, admitted}},
		{"AppPasswordBasic", basic(appPassword.AuthToken()), [4]any{admitted, admitted, 401, admitted}},
		{"AppPasswordBearer", bearer(appPassword.AuthToken()), [4]any{admitted, admitted, 401, admitted}},
		{"ClientToken", bearer(clientToken.AuthToken()), [4]any{admitted, admitted, 401, admitted}},
	}

	states := []struct {
		name     string
		canLogin bool
		provider authn.ProviderType
	}{
		{"Local", true, authn.ProviderLocal},
		{"LoginDisabled", false, authn.ProviderLocal},
		{"ProviderNone", true, authn.ProviderNone},
		{"LocalAgain", true, authn.ProviderLocal},
	}

	for i, state := range states {
		// The state is saved to a freshly loaded copy, so cached sessions keep the account they were loaded with.
		m := entity.FindUserByUID(u.UserUID)
		require.NotNil(t, m)
		m.CanLogin = state.canLogin
		m.SetProvider(state.provider)
		require.NoError(t, m.Save())

		// Each credential is checked twice, so that an admitted credential is also checked from the cache.
		for _, tc := range cases {
			assert.Equal(t, tc.want[i], request(tc.setAuth), "%s: %s", state.name, tc.name)
			assert.Equal(t, tc.want[i], request(tc.setAuth), "%s: %s (cached)", state.name, tc.name)
		}
	}
}
