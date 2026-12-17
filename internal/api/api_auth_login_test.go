package api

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
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// TestLoginSession_DenyLogIn checks that sessions of accounts that may not sign in are refused, while visitors,
// super admins, and clients bound to such an account keep their access.
func TestLoginSession_DenyLogIn(t *testing.T) {
	conf := get.Config()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)

	active := entity.UserFixtures.Get("bob")
	require.False(t, active.SuperAdmin)
	noLogin := active
	noLogin.CanLogin = false
	providerNone := active
	providerNone.AuthProvider = authn.ProviderNone.String()
	superNoLogin := entity.UserFixtures.Get("alice")
	require.True(t, superNoLogin.SuperAdmin)
	superNoLogin.CanLogin = false

	cases := []struct {
		name    string
		user    *entity.User
		refused bool
	}{
		{"Active", &active, false},
		{"WebLoginDisabled", &noLogin, true},
		{"ProviderNone", &providerNone, true},
		{"SuperAdminWebLoginDisabled", &superNoLogin, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess := entity.NewSession(3600, 0).SetUser(tc.user)
			assert.Equal(t, tc.refused, !authorizeSession("10.4.4.4", sess, acl.ResourceAlbums, acl.Permissions{acl.ActionView, acl.AccessShared}).Valid(), "authorizeSession")
			assert.Equal(t, tc.refused, downloadNotAdmitted(downloadCtx(""), sess), "downloadNotAdmitted")
			assert.Equal(t, tc.refused, wsSessionUser(sess).UserUID != tc.user.UserUID, "wsSessionUser")
		})
	}
	t.Run("Visitor", func(t *testing.T) {
		sess := entity.SessionFixtures.Get("visitor")
		require.True(t, sess.GetUser().IsVisitor())
		assert.True(t, authorizeSession("10.4.4.4", &sess, acl.ResourceAlbums, acl.Permissions{acl.ActionView, acl.AccessShared}).Valid(), "authorizeSession")
		assert.False(t, downloadNotAdmitted(downloadCtx(""), &sess), "downloadNotAdmitted")
		assert.Equal(t, sess.GetUser().UserUID, wsSessionUser(&sess).UserUID, "wsSessionUser")
	})
	t.Run("PublicMode", func(t *testing.T) {
		// Every request acts as the built-in admin in public mode, whose sign-in options do not apply.
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePublic)
		admin := entity.Admin
		admin.AuthProvider = authn.ProviderNone.String()
		require.True(t, admin.IsRegistered())
		require.True(t, admin.DenyLogIn())
		sess := entity.NewSession(3600, 0).SetUser(&admin)
		assert.True(t, authorizeSession("10.4.4.4", sess, acl.ResourceAlbums, acl.Permissions{acl.ActionView, acl.AccessShared}).Valid(), "authorizeSession")
		assert.False(t, downloadNotAdmitted(downloadCtx(""), sess), "downloadNotAdmitted")
		assert.Equal(t, admin.UserUID, wsSessionUser(sess).UserUID, "wsSessionUser")
	})
	t.Run("ClientOfAccountWithoutWebLogin", func(t *testing.T) {
		sess := entity.Session{AuthProvider: authn.ProviderClient.String()}
		assert.False(t, downloadNotAdmitted(downloadCtx(""), sess.SetUser(&noLogin)))
	})
}

// TestAuthAny_LoginSessionWebLoginDisabled checks that a stored login session is refused once its account
// may no longer sign in, and admitted again when it may.
func TestAuthAny_LoginSessionWebLoginDisabled(t *testing.T) {
	conf := get.Config()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)

	m := newUpdateTestUser(t, acl.RoleAdmin, false)
	sess := entity.NewSession(conf.SessionMaxAge(), conf.SessionTimeout()).SetUser(m)
	require.NoError(t, sess.Create())
	t.Cleanup(func() { _ = sess.Delete() })
	token := sess.AuthToken()

	// authPhotos returns the HTTP status of the session check for viewing photos.
	authPhotos := func() int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req, _ := http.NewRequest(http.MethodGet, "/api/v1/photos", nil)
		header.SetAuthorization(req, token)
		req.RemoteAddr = "10.9.8.6:4321"
		c.Request = req
		return AuthAny(c, acl.ResourcePhotos, acl.Permissions{acl.ActionView}).HttpStatus()
	}

	require.Equal(t, http.StatusOK, authPhotos())
	require.NoError(t, entity.Db().Model(m).UpdateColumn("can_login", false).Error)
	m.CanLogin = false
	require.NoError(t, m.Save())
	assert.Equal(t, http.StatusUnauthorized, authPhotos())
	m.CanLogin = true
	require.NoError(t, m.Save())
	assert.Equal(t, http.StatusOK, authPhotos())
}

func TestSessionUserDenied(t *testing.T) {
	conf := get.Config()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)

	active := entity.UserFixtures.Get("bob")
	noLogin := active
	noLogin.CanLogin = false
	login := entity.NewSession(3600, 0)
	app := &entity.Session{AuthProvider: authn.ProviderOAuthApp.String()}

	t.Run("Active", func(t *testing.T) {
		assert.False(t, sessionUserDenied(login, &active))
		assert.False(t, sessionUserDenied(app, &active))
	})
	t.Run("WebLoginDisabled", func(t *testing.T) {
		assert.True(t, sessionUserDenied(login, &noLogin))
		assert.True(t, sessionUserDenied(app, &noLogin))
	})
	t.Run("Unknown", func(t *testing.T) {
		assert.True(t, sessionUserDenied(login, &entity.UnknownUser))
		assert.True(t, sessionUserDenied(login, nil))
	})
	t.Run("Visitor", func(t *testing.T) {
		assert.False(t, sessionUserDenied(login, &entity.Visitor))
		assert.True(t, sessionUserDenied(app, &entity.Visitor))
	})
	t.Run("PublicMode", func(t *testing.T) {
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePublic)
		assert.False(t, sessionUserDenied(login, &noLogin))
		assert.True(t, sessionUserDenied(app, &noLogin))
	})
}
