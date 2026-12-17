package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/auth/acl"
	clusterjwt "github.com/photoprism/photoprism/internal/auth/jwt"
	"github.com/photoprism/photoprism/internal/auth/session"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/service/cluster"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestAuth(t *testing.T) {
	t.Run("Public", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = &http.Request{
			Header: make(http.Header),
		}

		// Add authorization header.
		header.SetAuthorization(c.Request, session.PublicAuthToken)

		// Check auth token.
		authToken := AuthToken(c)
		assert.Equal(t, session.PublicAuthToken, authToken)

		// Check successful authorization in public mode.
		s := Auth(c, acl.ResourceFiles, acl.ActionUpdate)
		assert.NotNil(t, s)
		assert.Equal(t, "admin", s.GetUserName())
		assert.Equal(t, session.PublicID, s.ID)
		assert.Equal(t, http.StatusOK, s.HttpStatus())
		assert.False(t, s.Abort(c))

		// Check failed authorization in public mode.
		s = Auth(c, acl.ResourceUsers, acl.ActionUpload)
		assert.NotNil(t, s)
		assert.Equal(t, "", s.GetUserName())
		assert.Equal(t, "", s.ID)
		assert.Equal(t, http.StatusForbidden, s.HttpStatus())
		assert.True(t, s.Abort(c))
	})
}

func TestAuthAny(t *testing.T) {
	t.Run("Public", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = &http.Request{
			Header: make(http.Header),
		}

		// Add authorization header.
		header.SetAuthorization(c.Request, session.PublicAuthToken)

		// Check auth token.
		authToken := AuthToken(c)
		assert.Equal(t, session.PublicAuthToken, authToken)

		// Check successful authorization in public mode.
		s := AuthAny(c, acl.ResourceFiles, acl.Permissions{acl.ActionUpdate})
		assert.NotNil(t, s)
		assert.Equal(t, "admin", s.GetUserName())
		assert.Equal(t, session.PublicID, s.ID)
		assert.Equal(t, http.StatusOK, s.HttpStatus())
		assert.False(t, s.Abort(c))

		// Check failed authorization in public mode.
		s = AuthAny(c, acl.ResourceUsers, acl.Permissions{acl.ActionUpload})
		assert.NotNil(t, s)
		assert.Equal(t, "", s.GetUserName())
		assert.Equal(t, "", s.ID)
		assert.Equal(t, http.StatusForbidden, s.HttpStatus())
		assert.True(t, s.Abort(c))

		// Check successful authorization with multiple actions in public mode.
		s = AuthAny(c, acl.ResourceUsers, acl.Permissions{acl.ActionUpload, acl.ActionView})
		assert.NotNil(t, s)
		assert.Equal(t, "admin", s.GetUserName())
		assert.Equal(t, session.PublicID, s.ID)
		assert.Equal(t, http.StatusOK, s.HttpStatus())
		assert.False(t, s.Abort(c))
	})
}

func TestAuthAny_AppPasswordsDisabled(t *testing.T) {
	conf := config.TestConfig()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() {
		conf.Settings().Features.AppPasswords = true
	})

	user := entity.FindUserByName("alice")
	require.NotNil(t, user)

	// App passwords are minted with different grant types (password for local users,
	// session for OIDC-only users, cli for "auth add"); the gate must reject all of them.
	for _, grant := range []authn.GrantType{authn.GrantPassword, authn.GrantSession, authn.GrantCLI} {
		t.Run(grant.String(), func(t *testing.T) {
			sess, err := entity.AddClientSession("alice-app-"+grant.String(), conf.SessionMaxAge(), "*", grant, user)
			require.NoError(t, err)
			t.Cleanup(func() {
				require.NoError(t, entity.UnscopedDb().Delete(sess).Error)
				entity.FlushSessionCache()
			})
			require.True(t, sess.IsApplication())
			token := sess.AuthToken()

			authPhotos := func() *entity.Session {
				gin.SetMode(gin.TestMode)
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				req, _ := http.NewRequest(http.MethodGet, "/api/v1/photos", nil)
				header.SetAuthorization(req, token)
				req.RemoteAddr = "10.9.8.7:4321"
				c.Request = req
				return AuthAny(c, acl.ResourcePhotos, acl.Permissions{acl.ActionView})
			}

			// Enabled: the app password authorizes within its scope.
			conf.Settings().Features.AppPasswords = true
			s := authPhotos()
			require.NotNil(t, s)
			assert.Equal(t, http.StatusOK, s.HttpStatus())

			// Disabled: the same app password is rejected before any ACL check.
			conf.Settings().Features.AppPasswords = false
			s2 := authPhotos()
			require.NotNil(t, s2)
			assert.Equal(t, http.StatusForbidden, s2.HttpStatus())
		})
	}

	// Negative control: the gate keys on IsApplication(), so a non-application
	// session (here a client-credentials grant) must keep authorizing whether or
	// not app passwords are disabled, proving the flag does not over-reject.
	t.Run("NonApplicationSessionUnaffected", func(t *testing.T) {
		sess, err := entity.AddClientSession("alice-client-cred", conf.SessionMaxAge(), "*", authn.GrantClientCredentials, nil)
		require.NoError(t, err)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(sess).Error)
			entity.FlushSessionCache()
		})
		require.False(t, sess.IsApplication())
		token := sess.AuthToken()

		authPhotos := func() *entity.Session {
			gin.SetMode(gin.TestMode)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			req, _ := http.NewRequest(http.MethodGet, "/api/v1/photos", nil)
			header.SetAuthorization(req, token)
			req.RemoteAddr = "10.9.8.7:4321"
			c.Request = req
			return AuthAny(c, acl.ResourcePhotos, acl.Permissions{acl.ActionView})
		}

		conf.Settings().Features.AppPasswords = true
		s := authPhotos()
		require.NotNil(t, s)
		assert.Equal(t, http.StatusOK, s.HttpStatus())

		conf.Settings().Features.AppPasswords = false
		s2 := authPhotos()
		require.NotNil(t, s2)
		assert.Equal(t, http.StatusOK, s2.HttpStatus(), "disabling app passwords must not reject non-application sessions")
	})
}

func TestAuthAny_AppPasswordWebLoginDisabled(t *testing.T) {
	conf := config.TestConfig()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)

	// Use a non-super-admin account; super admins keep web login regardless of CanLogin.
	user := entity.FindUserByName("bob")
	require.NotNil(t, user)
	require.False(t, user.SuperAdmin)

	sess, err := entity.AddClientSession("bob-app-pw", conf.SessionMaxAge(), "*", authn.GrantPassword, user)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(sess).Error)
		entity.FlushSessionCache()
	})
	require.True(t, sess.IsApplication())
	token := sess.AuthToken()

	authPhotos := func() *entity.Session {
		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req, _ := http.NewRequest(http.MethodGet, "/api/v1/photos", nil)
		header.SetAuthorization(req, token)
		req.RemoteAddr = "10.9.8.7:4321"
		c.Request = req
		return AuthAny(c, acl.ResourcePhotos, acl.Permissions{acl.ActionView})
	}

	// Restore the fixture's web login state after the test.
	t.Cleanup(func() {
		if m := entity.FindLocalUser("bob"); m != nil {
			m.CanLogin = true
			_ = m.Save()
		}
		entity.FlushSessionCache()
	})

	// Web login enabled: the app password authorizes within its scope.
	s := authPhotos()
	require.NotNil(t, s)
	assert.Equal(t, http.StatusOK, s.HttpStatus())

	// Web login disabled: the same app password is rejected on the REST API. WebDAV
	// access stays governed by CanUseWebDAV (verified in the entity tests).
	m := entity.FindLocalUser("bob")
	require.NotNil(t, m)
	m.CanLogin = false
	require.NoError(t, m.Save())
	entity.FlushSessionCache()

	s2 := authPhotos()
	require.NotNil(t, s2)
	assert.Equal(t, http.StatusForbidden, s2.HttpStatus())
}

func TestAuthAny_AppPasswordDeactivated(t *testing.T) {
	conf := config.TestConfig()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)

	user := entity.FindUserByName("bob")
	require.NotNil(t, user)

	sess, err := entity.AddClientSession("bob-app-deact", conf.SessionMaxAge(), "*", authn.GrantPassword, user)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(sess).Error)
		entity.FlushSessionCache()
	})
	require.True(t, sess.IsApplication())
	token := sess.AuthToken()

	authPhotos := func() *entity.Session {
		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req, _ := http.NewRequest(http.MethodGet, "/api/v1/photos", nil)
		header.SetAuthorization(req, token)
		req.RemoteAddr = "10.9.8.7:4321"
		c.Request = req
		return AuthAny(c, acl.ResourcePhotos, acl.Permissions{acl.ActionView})
	}

	// Restore the fixture's auth provider after the test. FindUserByName is used instead
	// of FindLocalUser because a disabled account (provider none) is excluded from the
	// local-provider lookup, which would otherwise skip the restore and leak the disabled
	// state into later tests that sign in as bob.
	t.Cleanup(func() {
		if m := entity.FindUserByName("bob"); m != nil {
			m.SetProvider(authn.ProviderLocal)
			m.CanLogin = true
			_ = m.Save()
		}
		entity.FlushSessionCache()
	})

	// Active account: the app password authorizes within its scope.
	s := authPhotos()
	require.NotNil(t, s)
	assert.Equal(t, http.StatusOK, s.HttpStatus())

	// Deactivated (auth provider set to none): the app password is rejected on the REST
	// API by the per-request DenyLogIn gate, even though the record is not revoked.
	m := entity.FindLocalUser("bob")
	require.NotNil(t, m)
	m.SetProvider(authn.ProviderNone)
	require.NoError(t, m.Save())
	entity.FlushSessionCache()

	s2 := authPhotos()
	require.NotNil(t, s2)
	assert.Equal(t, http.StatusForbidden, s2.HttpStatus())

	// The app password record itself is preserved, so reactivating the account restores
	// access without reconfiguring devices.
	rec, err := entity.FindSession(sess.ID)
	require.NoError(t, err)
	assert.NotNil(t, rec)
}

func TestAuthAny_AppPasswordOidcUserDisabled(t *testing.T) {
	conf := config.TestConfig()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)

	user := entity.FindUserByName("bob")
	require.NotNil(t, user)
	require.False(t, user.SuperAdmin)

	// GrantSession is the grant type app passwords are minted with for OIDC-only users,
	// who have no local password. This mirrors the #5647 user story: such an app password
	// must be rejected once an admin disables the account, even though no real IdP is
	// involved. The DenyLogIn gate keys on the account's login state, not the grant type.
	sess, err := entity.AddClientSession("bob-app-oidc-disabled", conf.SessionMaxAge(), "*", authn.GrantSession, user)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, entity.UnscopedDb().Delete(sess).Error) })
	require.True(t, sess.IsApplication())
	token := sess.AuthToken()

	authPhotos := func() *entity.Session {
		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req, _ := http.NewRequest(http.MethodGet, "/api/v1/photos", nil)
		header.SetAuthorization(req, token)
		req.RemoteAddr = "10.9.8.7:4321"
		c.Request = req
		return AuthAny(c, acl.ResourcePhotos, acl.Permissions{acl.ActionView})
	}

	// Restore the fixture's auth provider after the test. FindUserByName is used instead
	// of FindLocalUser because a disabled account (provider none) is excluded from the
	// local-provider lookup, which would otherwise skip the restore and leak the disabled
	// state into later tests that sign in as bob.
	t.Cleanup(func() {
		if m := entity.FindUserByName("bob"); m != nil {
			m.SetProvider(authn.ProviderLocal)
			m.CanLogin = true
			_ = m.Save()
		}
		entity.FlushSessionCache()
	})

	// Active account: the OIDC-minted app password authorizes within its scope.
	s := authPhotos()
	require.NotNil(t, s)
	assert.Equal(t, http.StatusOK, s.HttpStatus())

	// Admin disables the account (auth provider set to none): the per-request DenyLogIn
	// gate rejects the app password on the REST API regardless of its grant type.
	m := entity.FindLocalUser("bob")
	require.NotNil(t, m)
	m.SetProvider(authn.ProviderNone)
	require.NoError(t, m.Save())
	entity.FlushSessionCache()

	s2 := authPhotos()
	require.NotNil(t, s2)
	assert.Equal(t, http.StatusForbidden, s2.HttpStatus())
}

func TestAuthToken(t *testing.T) {
	t.Run("None", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = &http.Request{
			Header: make(http.Header),
		}

		// No headers have been set, so no token should be returned.
		token := AuthToken(c)
		assert.Equal(t, "", token)
	})
	t.Run("BearerToken", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = &http.Request{
			Header: make(http.Header),
		}

		// Add authorization header.
		header.SetAuthorization(c.Request, "69be27ac5ca305b394046a83f6fda18167ca3d3f2dbe7ac0")

		// Check result.
		authToken := AuthToken(c)
		assert.Equal(t, "69be27ac5ca305b394046a83f6fda18167ca3d3f2dbe7ac0", authToken)
		bearerToken := header.BearerToken(c)
		assert.Equal(t, authToken, bearerToken)
	})
	t.Run("Header", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = &http.Request{
			Header: make(http.Header),
		}

		// Add authorization header.
		c.Request.Header.Add(header.XAuthToken, "69be27ac5ca305b394046a83f6fda18167ca3d3f2dbe7ac0")

		// Check result.
		authToken := AuthToken(c)
		assert.Equal(t, "69be27ac5ca305b394046a83f6fda18167ca3d3f2dbe7ac0", authToken)
		bearerToken := header.BearerToken(c)
		assert.Equal(t, "", bearerToken)
	})
}

func TestSessionRefID(t *testing.T) {
	origConf := get.Config()
	t.Cleanup(func() { get.SetConfig(origConf) })

	t.Run("Nil", func(t *testing.T) {
		assert.Equal(t, "unknown", SessionRefID(nil))
	})
	t.Run("UnknownWithoutSession", func(t *testing.T) {
		conf := config.NewMinimalTestConfig(t.TempDir())
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)
		get.SetConfig(conf)

		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/session", nil)
		req.RemoteAddr = "198.51.100.25:1234"
		c.Request = req

		assert.Equal(t, "unknown", SessionRefID(c))
	})
	t.Run("PublicSession", func(t *testing.T) {
		conf := config.NewMinimalTestConfig(t.TempDir())
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePublic)
		get.SetConfig(conf)

		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/session", nil)
		req.RemoteAddr = "198.51.100.26:1234"
		header.SetAuthorization(req, session.PublicAuthToken)
		c.Request = req

		expected := get.Session().Public().RefID
		actual := SessionRefID(c)

		assert.Equal(t, expected, actual)
		assert.True(t, rnd.IsRefID(actual))
	})
}

func TestAuthAnyVisionServiceKey(t *testing.T) {
	origAPI := vision.ServiceApi
	origKey := vision.ServiceKey
	t.Cleanup(func() {
		vision.ServiceApi = origAPI
		vision.ServiceKey = origKey
	})

	vision.ServiceApi = true
	vision.ServiceKey = "vision-service-key-abc123"

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/vision/labels", nil)
	header.SetAuthorization(req, vision.ServiceKey)
	req.RemoteAddr = "198.51.100.24:1234"
	req.Header.Set(header.UserAgent, "VisionClient/1.0")
	c.Request = req

	s := AuthAny(c, acl.ResourceVision, acl.Permissions{acl.ActionUse})
	require.NotNil(t, s)
	assert.False(t, s.Abort(c))
	assert.Equal(t, http.StatusOK, s.HttpStatus())
	assert.Equal(t, vision.ServiceKey, s.AuthToken())
	assert.Equal(t, rnd.SessionID(vision.ServiceKey), s.ID)
	assert.Equal(t, acl.ResourceVision.String(), s.Scope())
	assert.Equal(t, authn.GrantToken, s.GetGrantType())
	assert.Equal(t, authn.ProviderAccessToken, s.GetProvider())
	assert.Equal(t, authn.MethodDefault, s.GetMethod())
	assert.Equal(t, header.ClientIP(c), s.ClientIP)
	assert.Equal(t, req.UserAgent(), s.UserAgent)
	assert.True(t, s.IsClient())
	assert.Equal(t, acl.RoleClient, s.GetClientRole())
	assert.EqualValues(t, 60, s.SessTimeout)
	assert.True(t, rnd.IsRefID(s.RefID))
}

// TestAuthAnyVisionServiceKeyScope checks that the vision service key is accepted only for using the Vision API.
func TestAuthAnyVisionServiceKeyScope(t *testing.T) {
	origAPI, origKey := vision.ServiceApi, vision.ServiceKey
	t.Cleanup(func() { vision.ServiceApi, vision.ServiceKey = origAPI, origKey })
	vision.ServiceApi = true
	vision.ServiceKey = "vision-service-key-abc123"

	for _, tc := range []struct {
		name     string
		resource acl.Resource
		perms    acl.Permissions
	}{
		{"OtherResource", acl.ResourcePhotos, acl.Permissions{acl.ActionUse}},
		{"OtherPermission", acl.ResourceVision, acl.Permissions{acl.ActionView}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			req := httptest.NewRequest(http.MethodPost, "/api/v1/vision/labels", nil)
			header.SetAuthorization(req, vision.ServiceKey)
			c.Request = req

			s := AuthAny(c, tc.resource, tc.perms)
			require.NotNil(t, s)
			assert.NotEqual(t, rnd.SessionID(vision.ServiceKey), s.ID)
			assert.NotEqual(t, acl.ResourceVision.String(), s.Scope())
		})
	}
}

func TestAuthAnyPortalJWT(t *testing.T) {
	fx := newPortalJWTFixture(t, "ok")

	spec := fx.defaultClaimsSpec()
	token := fx.issue(t, spec)

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req, _ := http.NewRequest(http.MethodGet, "/api/v1/cluster/theme", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.RemoteAddr = "10.0.0.5:1234"
	c.Request = req

	s := AuthAny(c, acl.ResourceCluster, acl.Permissions{acl.ActionView})
	require.NotNil(t, s)
	assert.True(t, s.IsClient())
	assert.Equal(t, http.StatusOK, s.HttpStatus())
	assert.Contains(t, s.AuthScope, "cluster")
	assert.Equal(t, fmt.Sprintf("portal:%s", fx.clusterUUID), s.AuthIssuer)
	assert.Empty(t, s.ClientUID)
	assert.Equal(t, "portal:client-test", s.GetClientName())
	assert.False(t, s.Abort(c))

	// Audience mismatch should reject the token once the node UUID changes.
	req2, _ := http.NewRequest(http.MethodGet, "/api/v1/cluster/theme", nil)
	req2.Header.Set("Authorization", "Bearer "+token)
	req2.RemoteAddr = "10.0.0.5:1234"
	c.Request = req2
	fx.nodeConf.Options().NodeUUID = rnd.UUID()
	get.SetConfig(fx.nodeConf)
	s = AuthAny(c, acl.ResourceCluster, acl.Permissions{acl.ActionView})
	require.NotNil(t, s)
	assert.Equal(t, http.StatusUnauthorized, s.HttpStatus())
	assert.True(t, s.Abort(c))
}

func TestAuthAnyPortalJWT_MissingScope(t *testing.T) {
	fx := newPortalJWTFixture(t, "missing-scope")
	spec := fx.defaultClaimsSpec()
	spec.Scope = []string{"vision"}
	token := fx.issue(t, spec)

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req, _ := http.NewRequest(http.MethodGet, "/api/v1/cluster/theme", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.RemoteAddr = "10.0.0.5:1234"
	c.Request = req

	s := AuthAny(c, acl.ResourceCluster, acl.Permissions{acl.ActionView})
	require.NotNil(t, s)
	assert.Equal(t, http.StatusUnauthorized, s.HttpStatus())
	assert.True(t, s.Abort(c))
}

func TestAuthAnyPortalJWT_ClientsScope(t *testing.T) {
	fx := newPortalJWTFixture(t, "clients-scope")
	spec := fx.defaultClaimsSpec()
	spec.Scope = []string{"cluster", "clients"}
	token := fx.issue(t, spec)

	gin.SetMode(gin.TestMode)

	for _, perm := range []acl.Permission{acl.ActionSearch, acl.ActionView, acl.ActionManage} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		req, _ := http.NewRequest(http.MethodGet, "/api/v1/clients", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.RemoteAddr = "10.0.0.5:1234"
		c.Request = req

		// The default JWT scope allowlist does not include clients.
		s := AuthAny(c, acl.ResourceClients, acl.Permissions{perm})
		require.NotNil(t, s)
		assert.True(t, s.Abort(c), perm)
	}
}

func TestAuthAnyPortalJWT_InvalidIssuer(t *testing.T) {
	fx := newPortalJWTFixture(t, "invalid-issuer")
	spec := fx.defaultClaimsSpec()
	spec.Issuer = "https://portal.invalid.test"
	token := fx.issue(t, spec)

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req, _ := http.NewRequest(http.MethodGet, "/api/v1/cluster/theme", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.RemoteAddr = "10.0.0.5:1234"
	c.Request = req

	s := AuthAny(c, acl.ResourceCluster, acl.Permissions{acl.ActionView})
	require.NotNil(t, s)
	assert.Equal(t, http.StatusUnauthorized, s.HttpStatus())
	assert.True(t, s.Abort(c))
}

func TestAuthAnyPortalJWT_NoJWKSConfigured(t *testing.T) {
	fx := newPortalJWTFixture(t, "no-jwks")
	fx.nodeConf.SetJWKSUrl("")
	get.SetConfig(fx.nodeConf)

	spec := fx.defaultClaimsSpec()
	token := fx.issue(t, spec)

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req, _ := http.NewRequest(http.MethodGet, "/api/v1/cluster/theme", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.RemoteAddr = "10.0.0.5:1234"
	c.Request = req

	s := AuthAny(c, acl.ResourceCluster, acl.Permissions{acl.ActionView})
	require.NotNil(t, s)
	assert.Equal(t, http.StatusUnauthorized, s.HttpStatus())
	assert.True(t, s.Abort(c))
}

type portalJWTFixture struct {
	nodeConf    *config.Config
	issuer      *clusterjwt.Issuer
	clusterUUID string
	nodeUUID    string
}

// newPortalJWTFixture builds portal credentials with isolated test databases.
func newPortalJWTFixture(t *testing.T, suffix string) portalJWTFixture {
	t.Helper()

	origConf := get.Config()
	t.Cleanup(func() {
		get.SetConfig(origConf)
		entity.SetDbProvider(origConf)
	})

	nodeConf := config.NewMinimalTestConfigWithDb("auth-any-portal-jwt-"+suffix, t.TempDir())
	nodeConf.SetAuthMode(config.AuthModePasswd)
	closeConfigDb(t, nodeConf)

	nodeConf.Options().NodeRole = cluster.RoleInstance
	nodeConf.Options().Public = false
	clusterUUID := rnd.UUID()
	nodeConf.Options().ClusterUUID = clusterUUID
	nodeUUID := nodeConf.NodeUUID()
	nodeConf.Options().PortalUrl = "https://portal.example.test"

	portalConf := config.NewMinimalTestConfigWithDb("auth-any-portal-jwt-issuer-"+suffix, t.TempDir())
	closeConfigDb(t, portalConf)

	enablePortalAPIs(t, portalConf)
	portalConf.Options().ClusterUUID = clusterUUID

	mgr, err := clusterjwt.NewManager(portalConf)
	require.NoError(t, err)
	_, err = mgr.EnsureActiveKey()
	require.NoError(t, err)

	jwksBytes, err := json.Marshal(mgr.JWKS())
	require.NoError(t, err)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(jwksBytes)
	}))
	t.Cleanup(srv.Close)

	nodeConf.SetJWKSUrl(srv.URL + "/.well-known/jwks.json")
	get.SetConfig(nodeConf)

	return portalJWTFixture{
		nodeConf:    nodeConf,
		issuer:      clusterjwt.NewIssuer(mgr),
		clusterUUID: clusterUUID,
		nodeUUID:    nodeUUID,
	}
}

// TestPortalJWTFixtureRestoresProvider checks that the shared database resumes and the fixture database is closed.
func TestPortalJWTFixtureRestoresProvider(t *testing.T) {
	original := get.Config()
	var fixture *config.Config

	t.Run("Fixture", func(t *testing.T) {
		fixture = newPortalJWTFixture(t, "provider-restore").nodeConf
		require.True(t, fixture.IsDbOpen())
	})

	require.Same(t, original, get.Config())
	require.Same(t, original.Db(), entity.Db())
	assert.False(t, fixture.IsDbOpen())
}

func (fx portalJWTFixture) defaultClaimsSpec() clusterjwt.ClaimsSpec {
	return clusterjwt.ClaimsSpec{
		Issuer:   fmt.Sprintf("portal:%s", fx.clusterUUID),
		Subject:  "portal:client-test",
		Audience: fmt.Sprintf("node:%s", fx.nodeUUID),
		Scope:    []string{"cluster", "vision"},
	}
}

func (fx portalJWTFixture) issue(t *testing.T, spec clusterjwt.ClaimsSpec) string {
	t.Helper()
	token, err := fx.issuer.Issue(spec)
	require.NoError(t, err)
	return token
}

func TestAuthorizeSuperAdmin(t *testing.T) {
	t.Run("SuperAdminSession", func(t *testing.T) {
		s := entity.SessionFixtures.Pointer("alice")
		require.True(t, s.GetUser().IsSuperAdmin(), "alice fixture must be a super admin")
		assert.True(t, AuthorizeSuperAdmin(s))
	})
	t.Run("NonSuperAdminSession", func(t *testing.T) {
		s := entity.SessionFixtures.Pointer("bob")
		require.False(t, s.GetUser().IsSuperAdmin(), "bob fixture must not be a super admin")
		assert.False(t, AuthorizeSuperAdmin(s))
	})
	t.Run("NilSession", func(t *testing.T) {
		assert.False(t, AuthorizeSuperAdmin(nil))
	})
	t.Run("ClusterJWTUsersScope", func(t *testing.T) {
		s := &entity.Session{GrantType: authn.GrantJwtBearer.String(), AuthScope: "cluster users"}
		assert.True(t, AuthorizeSuperAdmin(s))
	})
	t.Run("ClusterJWTOtherScope", func(t *testing.T) {
		s := &entity.Session{GrantType: authn.GrantJwtBearer.String(), AuthScope: "cluster vision"}
		assert.False(t, AuthorizeSuperAdmin(s))
	})
	t.Run("ClusterJWTUsersReadScope", func(t *testing.T) {
		s := &entity.Session{GrantType: authn.GrantJwtBearer.String(), AuthScope: "cluster users:read"}
		assert.False(t, AuthorizeSuperAdmin(s))
	})
	t.Run("ClientUsersScope", func(t *testing.T) {
		// Only the cluster service principal is exempt; another grant with the same scope is not.
		s := &entity.Session{GrantType: authn.GrantClientCredentials.String(), AuthScope: "cluster users"}
		assert.False(t, AuthorizeSuperAdmin(s))
	})
}

// TestAuthAnyVisionServiceKeyLimit checks that the authentication rate limit applies to service keys in the formats Session() counts.
func TestAuthAnyVisionServiceKeyLimit(t *testing.T) {
	conf := get.Config()
	origAPI, origKey, origLimit, origNodeUUID := vision.ServiceApi, vision.ServiceKey, limiter.Auth, conf.Options().NodeUUID
	t.Cleanup(func() {
		vision.ServiceApi, vision.ServiceKey, limiter.Auth = origAPI, origKey, origLimit
		conf.Options().NodeUUID = origNodeUUID
	})
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	vision.ServiceApi = true
	vision.ServiceKey = "vision-service-key-abc123"

	// Returns the HTTP status of a Vision API authorization with the specified token and client address.
	authVision := func(token, remoteAddr string) int {
		gin.SetMode(gin.TestMode)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		req := httptest.NewRequest(http.MethodPost, "/api/v1/vision/labels", nil)
		if token != "" {
			header.SetAuthorization(req, token)
		}
		req.RemoteAddr = remoteAddr
		c.Request = req
		return AuthAny(c, acl.ResourceVision, acl.Permissions{acl.ActionUse}).HttpStatus()
	}

	// Replaces the authentication rate limit with one that allows three failures.
	resetLimit := func() { limiter.Auth = limiter.NewLimit(rate.Every(24*time.Hour), 3) }

	// Checks that failed attempts with a key in a format Session() counts are counted, and that a client over the limit is refused.
	limited := func(t *testing.T, newKey func() string, addr string) {
		t.Helper()

		resetLimit()
		prev := vision.ServiceKey
		vision.ServiceKey = newKey()
		t.Cleanup(func() { vision.ServiceKey = prev })
		for range 3 {
			assert.False(t, limiter.Auth.Reject(addr))
			assert.Equal(t, http.StatusUnauthorized, authVision(newKey(), addr+":1234"))
		}
		assert.True(t, limiter.Auth.Reject(addr))
		assert.Equal(t, http.StatusTooManyRequests, authVision(vision.ServiceKey, addr+":1234"), "refused over the limit")
		assert.Equal(t, http.StatusTooManyRequests, authVision(newKey(), addr+":1234"))
		assert.Greater(t, limiter.Auth.IP(addr).Tokens(), -0.5, "not counted over the limit")
		assert.False(t, limiter.Auth.Reject("198.51.100.32"), "other address")
		assert.Equal(t, http.StatusOK, authVision(vision.ServiceKey, "198.51.100.32:1234"))
	}

	t.Run("TokenKey", func(t *testing.T) {
		limited(t, rnd.AuthToken, "198.51.100.31")
	})
	t.Run("AppPasswordKey", func(t *testing.T) {
		limited(t, rnd.AppPassword, "198.51.100.30")
	})
	t.Run("RightKey", func(t *testing.T) {
		resetLimit()
		prev := vision.ServiceKey
		vision.ServiceKey = rnd.AuthToken()
		t.Cleanup(func() { vision.ServiceKey = prev })
		for range 5 {
			assert.Equal(t, http.StatusOK, authVision(vision.ServiceKey, "198.51.100.33:1234"))
		}
		assert.False(t, limiter.Auth.Reject("198.51.100.33"))
	})
	t.Run("AppPasswordFormat", func(t *testing.T) {
		// A wrong key that has the format of an app password is counted once.
		resetLimit()
		for range 2 {
			assert.Equal(t, http.StatusUnauthorized, authVision(rnd.AppPassword(), "198.51.100.38:1234"))
		}
		assert.False(t, limiter.Auth.Reject("198.51.100.38"))
		assert.Equal(t, http.StatusUnauthorized, authVision(rnd.AppPassword(), "198.51.100.38:1234"))
		assert.True(t, limiter.Auth.Reject("198.51.100.38"))
	})
	t.Run("OtherFormat", func(t *testing.T) {
		// Failed attempts with a key in another format are not counted, but a client over the limit is refused.
		resetLimit()
		for range 5 {
			assert.Equal(t, http.StatusUnauthorized, authVision("vision-service-key-abc124", "198.51.100.34:1234"))
		}
		assert.False(t, limiter.Auth.Reject("198.51.100.34"))
		for range 3 {
			assert.Equal(t, http.StatusUnauthorized, authVision(rnd.AuthToken(), "198.51.100.34:1234"))
		}
		assert.True(t, limiter.Auth.Reject("198.51.100.34"))
		assert.Equal(t, http.StatusTooManyRequests, authVision(vision.ServiceKey, "198.51.100.34:1234"), "refused over the limit")
	})
	t.Run("JwtFormat", func(t *testing.T) {
		// Without a JWKS URL, no JWT is checked, so a key in JWT format is not counted.
		resetLimit()
		origJwks := conf.JWKSUrl()
		conf.SetJWKSUrl("")
		t.Cleanup(func() { conf.SetJWKSUrl(origJwks) })
		for range 5 {
			assert.Equal(t, http.StatusUnauthorized, authVision("eyJhbGciOiJFZERTQSJ9.eyJzdWIiOiJ0ZXN0In0.c2ln", "198.51.100.39:1234"))
		}
		assert.False(t, limiter.Auth.Reject("198.51.100.39"))
	})
	t.Run("JwtFormatWithJwks", func(t *testing.T) {
		// With a JWKS URL, a token in JWT format without a key id is counted by authAnyJWT.
		resetLimit()
		origJwks := conf.JWKSUrl()
		conf.SetJWKSUrl("https://portal.example.test/.well-known/jwks.json")
		t.Cleanup(func() { conf.SetJWKSUrl(origJwks) })
		for range 3 {
			assert.Equal(t, http.StatusUnauthorized, authVision("eyJhbGciOiJFZERTQSJ9.eyJzdWIiOiJ0ZXN0In0.c2ln", "198.51.100.40:1234"))
		}
		assert.True(t, limiter.Auth.Reject("198.51.100.40"))
	})
	t.Run("SessionRefused", func(t *testing.T) {
		// A valid session without permission to use the Vision API is refused, but not counted.
		resetLimit()
		sess, err := entity.AddClientSession("vision-limit-metrics", conf.SessionMaxAge(), "metrics", authn.GrantClientCredentials, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Delete() })
		for range 5 {
			assert.Equal(t, http.StatusForbidden, authVision(sess.AuthToken(), "198.51.100.41:1234"))
		}
		assert.False(t, limiter.Auth.Reject("198.51.100.41"))
	})
	t.Run("OtherResource", func(t *testing.T) {
		resetLimit()
		for range 5 {
			gin.SetMode(gin.TestMode)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			req := httptest.NewRequest(http.MethodGet, "/api/v1/photos", nil)
			header.SetAuthorization(req, "vision-service-key-abc124")
			req.RemoteAddr = "198.51.100.42:1234"
			c.Request = req
			assert.Equal(t, http.StatusUnauthorized, AuthAny(c, acl.ResourcePhotos, acl.Permissions{acl.ActionView}).HttpStatus())
		}
		assert.False(t, limiter.Auth.Reject("198.51.100.42"))
	})
	t.Run("Session", func(t *testing.T) {
		resetLimit()
		sess, err := entity.AddClientSession("vision-limit-client", conf.SessionMaxAge(), "vision", authn.GrantClientCredentials, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Delete() })
		for range 5 {
			assert.NotEqual(t, http.StatusUnauthorized, authVision(sess.AuthToken(), "198.51.100.35:1234"))
		}
		assert.False(t, limiter.Auth.Reject("198.51.100.35"))
	})
	t.Run("SessionOverLimit", func(t *testing.T) {
		// A client over the limit is refused with any credential and resource.
		resetLimit()
		sess, err := entity.AddClientSession("vision-limit-over", conf.SessionMaxAge(), "*", authn.GrantClientCredentials, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Delete() })
		for range 3 {
			authVision(rnd.AuthToken(), "198.51.100.43:1234")
		}
		require.True(t, limiter.Auth.Reject("198.51.100.43"))

		gin.SetMode(gin.TestMode)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		req := httptest.NewRequest(http.MethodGet, "/api/v1/photos", nil)
		header.SetAuthorization(req, sess.AuthToken())
		req.RemoteAddr = "198.51.100.43:1234"
		c.Request = req

		logHook, systemHook := captureLog(t), captureSystemLog(t)
		origAudit := event.AuditLog
		auditLogger, auditHook := test.NewNullLogger()
		auditLogger.SetLevel(logrus.TraceLevel)
		event.AuditLog = auditLogger
		t.Cleanup(func() { event.AuditLog = origAudit })

		event.ResetRateLimitWarnings()
		t.Cleanup(event.ResetRateLimitWarnings)

		// The first refusal is audited as a warning, and the next one within the interval at debug level.
		assert.Equal(t, http.StatusTooManyRequests, AuthAny(c, acl.ResourcePhotos, acl.Permissions{acl.ActionView}).HttpStatus())
		assert.Equal(t, http.StatusTooManyRequests, AuthAny(c, acl.ResourcePhotos, acl.Permissions{acl.ActionView}).HttpStatus())
		assert.Empty(t, logHook.AllEntries())
		assert.Empty(t, systemHook.AllEntries())

		entries := auditHook.AllEntries()
		require.Len(t, entries, 2)
		assert.Equal(t, logrus.WarnLevel, entries[0].Level)
		assert.Equal(t, "audit: 198.51.100.43 › auth › rate limit exceeded", entries[0].Message)
		assert.Equal(t, logrus.DebugLevel, entries[1].Level)
	})
	t.Run("NoToken", func(t *testing.T) {
		resetLimit()
		for range 5 {
			assert.Equal(t, http.StatusUnauthorized, authVision("", "198.51.100.36:1234"))
		}
		assert.False(t, limiter.Auth.Reject("198.51.100.36"))
	})
	t.Run("ServiceApiOff", func(t *testing.T) {
		// An instance that does not serve the Vision API does not compare the key.
		resetLimit()
		vision.ServiceApi = false
		t.Cleanup(func() { vision.ServiceApi = true })
		for range 5 {
			assert.Equal(t, http.StatusUnauthorized, authVision(vision.ServiceKey, "198.51.100.37:1234"))
		}
		assert.False(t, limiter.Auth.Reject("198.51.100.37"))
	})
}

// scopedSessionToken creates a session with the specified scope for the user, or for a user-less
// client if user is nil, and returns its auth token.
func scopedSessionToken(t *testing.T, conf *config.Config, scope string, user *entity.User) string {
	t.Helper()

	grant := authn.GrantPassword

	if user == nil {
		grant = authn.GrantClientCredentials
	}

	s, err := entity.AddClientSession("scoped-session-test", conf.SessionMaxAge(), scope, grant, user)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Delete() })

	return s.AuthToken()
}

// scopedUserSessionToken creates a user session (not a client session) with the specified scope and
// returns its auth token.
func scopedUserSessionToken(t *testing.T, conf *config.Config, scope string, user *entity.User) string {
	t.Helper()

	s := entity.NewSession(conf.SessionMaxAge(), conf.SessionTimeout()).SetUser(user).SetScope(scope)
	require.NoError(t, s.Create())
	t.Cleanup(func() { _ = s.Delete() })

	return s.AuthToken()
}

func TestAuthAccess(t *testing.T) {
	_, _, conf := NewApiTest()

	// authAccess runs AuthAccess for the calendar with the specified auth token.
	authAccess := func(authToken string) *entity.Session {
		gin.SetMode(gin.TestMode)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = &http.Request{Header: make(http.Header)}

		if authToken != "" {
			header.SetAuthorization(c.Request, authToken)
		}

		return AuthAccess(c, acl.ResourceCalendar, acl.ActionSearch, acl.Permissions{acl.AccessAll, acl.AccessLibrary})
	}

	t.Run("Public", func(t *testing.T) {
		s := authAccess(session.PublicAuthToken)
		assert.Equal(t, http.StatusOK, s.HttpStatus())
		assert.Equal(t, session.PublicID, s.ID)
	})

	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)

	t.Run("Success", func(t *testing.T) {
		s := authAccess(scopedSessionToken(t, conf, "*", entity.UserFixtures.Pointer("alice")))
		assert.Equal(t, http.StatusOK, s.HttpStatus())
		assert.Equal(t, "alice", s.GetUserName())
	})
	t.Run("Unauthorized", func(t *testing.T) {
		assert.Equal(t, http.StatusUnauthorized, authAccess("").HttpStatus())
	})
	t.Run("AccessDenied", func(t *testing.T) {
		token := scopedSessionToken(t, conf, "*", entity.UserFixtures.Pointer("guest"))

		origAudit := event.AuditLog
		auditLogger, auditHook := test.NewNullLogger()
		auditLogger.SetLevel(logrus.TraceLevel)
		event.AuditLog = auditLogger
		t.Cleanup(func() { event.AuditLog = origAudit })

		// Guests may search the calendar, but only for shared content.
		s := authAccess(token)
		assert.Equal(t, http.StatusForbidden, s.HttpStatus())
		assert.Empty(t, s.ID)

		// The refusal is the only event at warning level or above, which Pro stores by default.
		var denied []string

		for _, entry := range auditHook.AllEntries() {
			if entry.Level <= logrus.WarnLevel {
				assert.Equal(t, logrus.ErrorLevel, entry.Level)
				denied = append(denied, entry.Message)
			}
		}

		require.Len(t, denied, 1)
		assert.Contains(t, denied[0], " › client scoped-session-test › ")
		assert.Contains(t, denied[0], " › access all, access library calendar as 'guest' › denied")
	})
	t.Run("ActionOutOfScope", func(t *testing.T) {
		s := authAccess(scopedSessionToken(t, conf, "calendar write", entity.UserFixtures.Pointer("alice")))
		assert.Equal(t, http.StatusForbidden, s.HttpStatus())
	})
}

// TestAuthAccess_ScopeModifiers checks that the handlers using AuthAccess accept a scope limited to
// read or write operations only if it matches what the handler does.
func TestAuthAccess_ScopeModifiers(t *testing.T) {
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)

	GetConfigOptions(router)
	GetPhotoYaml(router)
	GetSettings(router)
	GetMetrics(router)
	SearchFoldersOriginals(router)
	GetMomentsTime(router)
	BatchPhotosEdit(router)
	BatchPhotosPrivate(router)
	GetAlbumLinks(router)
	FindUserSessions(router)

	alice := entity.UserFixtures.Pointer("alice")
	photoUid := entity.PhotoFixtures.Get("19800101_000002_D640C559").PhotoUID
	albumUid := entity.AlbumFixtures.Get("christmas2030").AlbumUID

	// The write requests send an empty selection, so a request that passes authorization ends with 400.
	cases := []struct {
		name, method, path, body, resource string
		allowed                            string
		status                             int
	}{
		{"ConfigOptions", http.MethodGet, "/api/v1/config/options", "", "config", "read", http.StatusOK},
		{"PhotoYaml", http.MethodGet, "/api/v1/photos/" + photoUid + "/yaml", "", "photos", "read", http.StatusOK},
		{"Settings", http.MethodGet, "/api/v1/settings", "", "settings", "read", http.StatusOK},
		{"Metrics", http.MethodGet, "/api/v1/metrics", "", "metrics", "read", http.StatusOK},
		{"Folders", http.MethodGet, "/api/v1/folders/originals", "", "files", "read", http.StatusOK},
		{"MomentsTime", http.MethodGet, "/api/v1/moments/time", "", "calendar", "read", http.StatusOK},
		{"AlbumLinks", http.MethodGet, "/api/v1/albums/" + albumUid + "/links", "", "albums", "read", http.StatusOK},
		{"UserSessions", http.MethodGet, "/api/v1/users/" + alice.UserUID + "/sessions?count=10", "", "sessions", "read", http.StatusOK},
		{"BatchPhotosEdit", http.MethodPost, "/api/v1/batch/photos/edit", `{"photos":[]}`, "photos", "write", http.StatusBadRequest},
		{"BatchPhotosPrivate", http.MethodPost, "/api/v1/batch/photos/private", `{"photos":[]}`, "photos", "write", http.StatusBadRequest},
	}

	t.Run("SettingsOwn", func(t *testing.T) {
		// Guests may read their own settings with a scope limited to read operations.
		token := scopedUserSessionToken(t, conf, "settings read", entity.UserFixtures.Pointer("guest"))
		assert.Equal(t, http.StatusOK, AuthenticatedRequest(app, http.MethodGet, "/api/v1/settings", token).Code)
	})
	t.Run("GuestAlbumLinks", func(t *testing.T) {
		// Guests may view shared albums, but not their share links.
		token := scopedUserSessionToken(t, conf, "", entity.UserFixtures.Pointer("guest"))
		assert.Equal(t, http.StatusForbidden, AuthenticatedRequest(app, http.MethodGet, "/api/v1/albums/"+albumUid+"/links", token).Code)
	})
	t.Run("GuestUserSessions", func(t *testing.T) {
		guest := entity.UserFixtures.Pointer("guest")
		token := scopedUserSessionToken(t, conf, "", guest)
		assert.Equal(t, http.StatusForbidden, AuthenticatedRequest(app, http.MethodGet, "/api/v1/users/"+guest.UserUID+"/sessions?count=10", token).Code)
	})
	t.Run("BatchPhotosEditClient", func(t *testing.T) {
		// A client without an owner is authorized by its client role.
		token := scopedSessionToken(t, conf, "photos", nil)
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/batch/photos/edit", `{"photos":[]}`, token)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})

	for _, tc := range cases {
		denied := "write"

		if tc.allowed == "write" {
			denied = "read"
		}

		// request uses a recorder that supports streamed responses, as the metrics endpoint requires.
		request := func(scope string) int {
			var body io.Reader

			if tc.body != "" {
				body = strings.NewReader(tc.body)
			}

			req, _ := http.NewRequest(tc.method, tc.path, body)
			header.SetAuthorization(req, scopedUserSessionToken(t, conf, scope, alice))
			w := &CloseableResponseRecorder{httptest.NewRecorder(), make(chan bool, 1)}
			app.ServeHTTP(w, req)

			return w.Code
		}

		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.status, request(tc.resource+" "+tc.allowed), "%s %s", tc.resource, tc.allowed)
			assert.Equal(t, tc.status, request(tc.resource), tc.resource)
			assert.Equal(t, http.StatusForbidden, request(tc.resource+" "+denied), "%s %s", tc.resource, denied)
		})
	}
}

func TestAuditAccessDenied(t *testing.T) {
	access := acl.Permissions{acl.AccessAll, acl.AccessLibrary}
	guest := entity.UserFixtures.Pointer("guest")
	alice := entity.UserFixtures.Pointer("alice")

	// audit returns the messages auditAccessDenied logs for the session.
	audit := func(t *testing.T, s *entity.Session) []string {
		t.Helper()

		origAudit := event.AuditLog
		auditLogger, auditHook := test.NewNullLogger()
		auditLogger.SetLevel(logrus.TraceLevel)
		event.AuditLog = auditLogger
		t.Cleanup(func() { event.AuditLog = origAudit })

		auditAccessDenied("198.51.100.80", s, acl.ResourceCalendar, access)

		var messages []string

		for _, entry := range auditHook.AllEntries() {
			assert.Equal(t, logrus.ErrorLevel, entry.Level)
			messages = append(messages, entry.Message)
		}

		return messages
	}

	t.Run("User", func(t *testing.T) {
		s := entity.NewSession(3600, 0).SetUser(guest)
		messages := audit(t, s)
		require.Len(t, messages, 1)
		assert.Equal(t, "audit: 198.51.100.80 › session "+s.RefID+" › access all, access library calendar as guest › denied", messages[0])
	})
	t.Run("Client", func(t *testing.T) {
		s := entity.NewClientSession("audit-client", 3600, "*", authn.GrantClientCredentials, nil)
		messages := audit(t, s)
		require.Len(t, messages, 1)
		assert.Equal(t, "audit: 198.51.100.80 › client audit-client › session "+s.RefID+" › access all, access library calendar › denied", messages[0])
	})
	t.Run("ClientOwner", func(t *testing.T) {
		// The client role allows access, but its owner's role does not.
		s := entity.NewClientSession("audit-app", 3600, "*", authn.GrantPassword, guest)
		messages := audit(t, s)
		require.Len(t, messages, 1)
		assert.Equal(t, "audit: 198.51.100.80 › client audit-app › session "+s.RefID+" › access all, access library calendar as 'guest' › denied", messages[0])
	})
	t.Run("ClientRole", func(t *testing.T) {
		// The owner's role allows access, but the client role does not.
		client := entity.NewClient()
		client.ClientName = "Audit Portal"
		client.ClientRole = acl.RolePortal.String()
		client.UserUID = alice.UserUID
		client.UserName = alice.UserName
		require.NoError(t, entity.Save(client))
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(client) })

		s := entity.NewClientSession(client.ClientName, 3600, "*", authn.GrantClientCredentials, alice)
		s.ClientUID = client.ClientUID
		require.Equal(t, acl.RolePortal, s.GetClientRole())
		require.Equal(t, "alice", s.GetUserName())
		require.False(t, acl.Rules.DenyAll(acl.ResourceCalendar, s.GetUserRole(), access))

		messages := audit(t, s)
		require.Len(t, messages, 1)
		assert.Equal(t, "audit: 198.51.100.80 › client "+clean.Log(s.GetClientInfo())+" › session "+s.RefID+" › access all, access library calendar › denied", messages[0])
	})
}

func TestAuthAny_InvalidTokenAuditLevel(t *testing.T) {
	_, _, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)

	require.NotNil(t, malformedTokenWarning)
	assert.Equal(t, event.RateLimitWarnInterval, malformedTokenWarning.Interval)
	assert.Zero(t, malformedTokenWarning.First)
	assert.Zero(t, malformedTokenWarning.Every)

	origWarning, origAuth := malformedTokenWarning, limiter.Auth
	limiter.Auth = limiter.NewLimit(rate.Every(time.Second), 100)
	t.Cleanup(func() { malformedTokenWarning, limiter.Auth = origWarning, origAuth })

	auditHook := captureAuditLog(t)

	// levels sends each token to AuthAny and returns the level of the "invalid authentication" entry it writes.
	levels := func(t *testing.T, tokens ...string) (result []logrus.Level) {
		t.Helper()
		malformedTokenWarning = &rate.Sometimes{Interval: time.Hour}

		for _, token := range tokens {
			auditHook.Reset()
			gin.SetMode(gin.TestMode)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			req := httptest.NewRequest(http.MethodGet, "/api/v1/cluster/theme", nil)

			if token != "" {
				header.SetAuthorization(req, token)
			}

			req.RemoteAddr = "198.51.100.61:1234"
			c.Request = req

			assert.Equal(t, http.StatusUnauthorized, AuthAny(c, acl.ResourceCluster, acl.Permissions{acl.ActionView}).HttpStatus())

			for _, e := range auditHook.AllEntries() {
				if strings.Contains(e.Message, "with invalid authentication") {
					result = append(result, e.Level)
				}
			}
		}

		return result
	}

	t.Run("Malformed", func(t *testing.T) {
		assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.DebugLevel, logrus.DebugLevel}, levels(t, "x", "not-a-token", "x"))
	})
	t.Run("JWTShapedWithoutVerification", func(t *testing.T) {
		assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.DebugLevel}, levels(t, "a.b.c", "a.b.c"))
	})
	t.Run("WellFormedUnknown", func(t *testing.T) {
		assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.WarnLevel}, levels(t, rnd.AuthToken(), rnd.AuthToken()))
	})
	t.Run("ChargedAfterMalformed", func(t *testing.T) {
		assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.WarnLevel, logrus.DebugLevel}, levels(t, "x", rnd.AuthToken(), "x"))
	})
	t.Run("Missing", func(t *testing.T) {
		assert.Empty(t, levels(t, ""))

		var anonymous []logrus.Level

		for _, e := range auditHook.AllEntries() {
			if strings.Contains(e.Message, "without authentication") {
				anonymous = append(anonymous, e.Level)
			}
		}

		assert.Equal(t, []logrus.Level{logrus.DebugLevel}, anonymous)
	})
	t.Run("JWTWithInvalidSignature", func(t *testing.T) {
		fx := newPortalJWTFixture(t, "invalid-signature")
		token := fx.issue(t, fx.defaultClaimsSpec())
		parts := strings.Split(token, ".")
		require.Len(t, parts, 3)
		forged := parts[0] + "." + parts[1] + "." + strings.Repeat("A", len(parts[2]))
		assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.WarnLevel}, levels(t, forged, forged))
	})
	t.Run("JWTVerifiedButRefused", func(t *testing.T) {
		fx := newPortalJWTFixture(t, "verified-refused")
		spec := fx.defaultClaimsSpec()
		spec.Scope = []string{"vision"}
		wrongScope := fx.issue(t, spec)
		spec = fx.defaultClaimsSpec()
		spec.Issuer = "https://portal.invalid.test"
		wrongIssuer := fx.issue(t, spec)
		assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.WarnLevel, logrus.WarnLevel, logrus.WarnLevel}, levels(t, wrongScope, wrongScope, wrongIssuer, wrongIssuer))
	})
}

func TestAuthAnyJWT_Checked(t *testing.T) {
	fx := newPortalJWTFixture(t, "checked")

	// check returns whether authAnyJWT found a session for the token and whether it checked its signature.
	check := func(token string, resource acl.Resource) (bool, bool) {
		gin.SetMode(gin.TestMode)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/cluster/theme", nil)
		sess, checked := authAnyJWT(c, "192.0.2.71", token, resource, nil)
		return sess != nil, checked
	}

	token := fx.issue(t, fx.defaultClaimsSpec())
	parts := strings.Split(token, ".")
	require.Len(t, parts, 3)

	t.Run("Valid", func(t *testing.T) {
		found, checked := check(token, acl.ResourceCluster)
		assert.True(t, found)
		assert.False(t, checked)
	})
	t.Run("ForgedSignature", func(t *testing.T) {
		found, checked := check(parts[0]+"."+parts[1]+"."+strings.Repeat("A", len(parts[2])), acl.ResourceCluster)
		assert.False(t, found)
		assert.True(t, checked)
	})
	t.Run("ScopeRefused", func(t *testing.T) {
		found, checked := check(token, acl.ResourcePhotos)
		assert.False(t, found)
		assert.True(t, checked)
	})
	t.Run("AllowListRefused", func(t *testing.T) {
		orig := fx.nodeConf.Options().JWTScope
		fx.nodeConf.Options().JWTScope = "cluster"
		t.Cleanup(func() { fx.nodeConf.Options().JWTScope = orig })
		found, checked := check(token, acl.ResourceVision)
		assert.False(t, found)
		assert.True(t, checked)
	})
	t.Run("NotAToken", func(t *testing.T) {
		found, checked := check("a.b", acl.ResourceCluster)
		assert.False(t, found)
		assert.False(t, checked)
	})
	t.Run("NoKeySet", func(t *testing.T) {
		fx.nodeConf.SetJWKSUrl("")
		get.SetConfig(fx.nodeConf)
		found, checked := check("a.b.c", acl.ResourceCluster)
		assert.False(t, found)
		assert.False(t, checked)
	})
}
