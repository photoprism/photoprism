package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/time/unix"
)

// TestWebDAVAuthSession_WebLoginDisabled checks that a login session is refused once its account may not sign in,
// while an app password of the account keeps its WebDAV access.
func TestWebDAVAuthSession_WebLoginDisabled(t *testing.T) {
	conf := get.Config()
	prevAuthMode := conf.AuthMode()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(prevAuthMode) })

	m := entity.NewUser()
	m.UserName = "webdav-login-" + rnd.Base36(6)
	m.UserRole = acl.RoleAdmin.String()
	m.CanLogin = true
	m.WebDAV = true
	require.NoError(t, m.Create())

	login := entity.NewSession(unix.Day, 0).SetUser(m)
	require.NoError(t, login.Create())
	app, err := entity.AddClientSession("WebDAV Login Test", unix.Day, "webdav", authn.GrantPassword, m)
	require.NoError(t, err)

	t.Cleanup(func() {
		_ = login.Delete()
		_ = app.Delete()
		entity.UnscopedDb().Unscoped().Delete(&entity.UserDetails{}, "user_uid = ?", m.UserUID)
		entity.UnscopedDb().Unscoped().Delete(&entity.UserSettings{}, "user_uid = ?", m.UserUID)
		entity.UnscopedDb().Unscoped().Delete(m)
	})

	// authenticates reports whether the token authenticates a WebDAV request.
	authenticates := func(token string) bool {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request, _ = http.NewRequest(http.MethodGet, "/originals/", nil)
		c.Request.RemoteAddr = "10.6.6.6:1234"
		sess, user, _, _ := WebDAVAuthSession(c, token)
		return sess != nil && user != nil
	}

	require.True(t, authenticates(login.AuthToken()))
	require.True(t, authenticates(app.AuthToken()))
	before := *m

	m.CanLogin = false
	require.NoError(t, m.Save())

	assert.False(t, authenticates(login.AuthToken()))
	assert.True(t, authenticates(app.AuthToken()))

	// A cached WebDAV account, as it was before the change, does not let the login session through.
	loginSid := rnd.SessionID(login.AuthToken())
	entity.CacheWebDAVUser(loginSid, &before, entity.CurrentAuthCacheGeneration())
	t.Cleanup(func() { entity.FlushUserSessionCache(m.UserUID) })
	require.NotNil(t, entity.CachedWebDAVUser(loginSid))
	assert.False(t, authenticates(login.AuthToken()))
}
