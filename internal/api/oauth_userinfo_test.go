package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/http/header"
)

func TestOAuthUserinfo(t *testing.T) {
	t.Run("PublicMode", func(t *testing.T) {
		app, router, _ := NewApiTest()

		OAuthUserinfo(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/oauth/userinfo")
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("UnauthenticatedGet", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

		OAuthUserinfo(router)

		r := PerformRequest(app, http.MethodGet, "/api/v1/oauth/userinfo")
		assert.Equal(t, http.StatusUnauthorized, r.Code)
		assert.Equal(t, header.AuthBearer, r.Header().Get(header.WWWAuthenticate))
	})
	t.Run("UnauthenticatedPost", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

		OAuthUserinfo(router)

		// POST must route to the same handler per OIDC Core §5.3.1.
		r := PerformRequest(app, http.MethodPost, "/api/v1/oauth/userinfo")
		assert.Equal(t, http.StatusUnauthorized, r.Code)
		assert.Equal(t, header.AuthBearer, r.Header().Get(header.WWWAuthenticate))
	})
	t.Run("InvalidToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

		OAuthUserinfo(router)

		r := AuthenticatedRequest(app, http.MethodGet, "/api/v1/oauth/userinfo", "invalid-token")
		assert.Equal(t, http.StatusUnauthorized, r.Code)
		assert.Equal(t, header.AuthBearer+` error="invalid_token"`, r.Header().Get(header.WWWAuthenticate))
	})
	t.Run("AuthenticatedGet", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

		OAuthUserinfo(router)

		token := scopedUserSessionToken(t, conf, "*", entity.UserFixtures.Pointer("bob"))

		r := AuthenticatedRequest(app, http.MethodGet, "/api/v1/oauth/userinfo", token)
		require.Equal(t, http.StatusOK, r.Code)
		assert.Contains(t, r.Header().Get("Content-Type"), "application/json")
		assert.Equal(t, header.CacheControlNoStore, r.Header().Get(header.CacheControl))

		var info oidc.UserInfo

		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &info))
		assert.Equal(t, "uqxc08w3d0ej2283", info.Subject)
		assert.Equal(t, "bob", info.PreferredUsername)
		assert.Equal(t, "Robert Rich", info.Name)
		assert.Equal(t, "Bob", info.Nickname)
		assert.Equal(t, oidc.Gender("male"), info.Gender)
		assert.Equal(t, "1981-01-22", info.Birthdate)
		assert.Equal(t, "bob@example.com", info.Email)
		assert.Equal(t, oidc.Bool(false), info.EmailVerified)
		assert.False(t, gjson.Get(r.Body.String(), "email_verified").Exists())
	})
	t.Run("AuthenticatedPost", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

		OAuthUserinfo(router)

		token := scopedUserSessionToken(t, conf, "*", entity.UserFixtures.Pointer("alice"))

		r := AuthenticatedRequest(app, http.MethodPost, "/api/v1/oauth/userinfo", token)
		require.Equal(t, http.StatusOK, r.Code)

		var info oidc.UserInfo

		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &info))
		assert.Equal(t, "uqxetse3cy5eo9z2", info.Subject)
		assert.Equal(t, "alice", info.PreferredUsername)
		assert.Equal(t, "Alice", info.Name)
		assert.Equal(t, "Lys", info.Nickname)
		assert.Equal(t, oidc.Gender("female"), info.Gender)
		assert.Equal(t, "alice@example.com", info.Email)
	})
	t.Run("ClientSession", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

		OAuthUserinfo(router)

		token := scopedSessionToken(t, conf, "*", entity.UserFixtures.Pointer("bob"))

		r := AuthenticatedRequest(app, http.MethodGet, "/api/v1/oauth/userinfo", token)
		require.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "bob", gjson.Get(r.Body.String(), "preferred_username").String())
	})
	t.Run("UserRequired", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

		OAuthUserinfo(router)

		token := scopedSessionToken(t, conf, "*", nil)

		r := AuthenticatedRequest(app, http.MethodGet, "/api/v1/oauth/userinfo", token)
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("InsufficientScope", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })

		OAuthUserinfo(router)

		token := scopedUserSessionToken(t, conf, "photos", entity.UserFixtures.Pointer("bob"))

		r := AuthenticatedRequest(app, http.MethodGet, "/api/v1/oauth/userinfo", token)
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("OverrideHookDelegates", func(t *testing.T) {
		app, router, _ := NewApiTest()

		OAuthUserinfo(router)

		prev := OAuthUserinfoHandler
		OAuthUserinfoHandler = func(c *gin.Context) { c.String(http.StatusOK, "delegated:"+c.Request.Method) }
		defer func() { OAuthUserinfoHandler = prev }()

		get := PerformRequest(app, http.MethodGet, "/api/v1/oauth/userinfo")
		assert.Equal(t, http.StatusOK, get.Code)
		assert.Equal(t, "delegated:GET", get.Body.String())

		post := PerformRequest(app, http.MethodPost, "/api/v1/oauth/userinfo")
		assert.Equal(t, http.StatusOK, post.Code)
		assert.Equal(t, "delegated:POST", post.Body.String())
	})
}
