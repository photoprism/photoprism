package api

import (
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestRespondSearchUsers(t *testing.T) {
	app, router, conf := NewApiTest()
	router.GET("/test/users", func(c *gin.Context) { RespondSearchUsers(c, entity.SessionFixtures.Pointer("alice")) })

	t.Run("Success", func(t *testing.T) {
		r := PerformRequest(app, http.MethodGet, "/api/v1/test/users?count=10&offset=0&q=alice")
		require.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "10", r.Header().Get("X-Limit"))
		assert.Equal(t, "0", r.Header().Get("X-Offset"))
		assert.Equal(t, entity.UserFixtures.Get("alice").UserUID, gjson.Get(r.Body.String(), "0.UID").String())
	})
	t.Run("AuthID", func(t *testing.T) {
		const issuer = "https://portal.example.com/"
		prevIssuer := conf.Options().OIDCUri
		conf.SetOIDCUri(issuer)
		t.Cleanup(func() { conf.SetOIDCUri(prevIssuer) })

		// newAccount creates an OIDC account linked to the subject under the issuer.
		newAccount := func(authIssuer, subject string) string {
			m := entity.NewUser()
			m.UserName = "search-authid-" + rnd.Base36(8)
			m.UserRole = acl.RoleAdmin.String()
			m.AuthProvider = authn.ProviderOIDC.String()
			m.AuthIssuer = authIssuer
			m.AuthID = subject
			require.NoError(t, m.Create())
			t.Cleanup(func() {
				entity.UnscopedDb().Unscoped().Delete(&entity.UserDetails{}, "user_uid = ?", m.UserUID)
				entity.UnscopedDb().Unscoped().Delete(&entity.UserSettings{}, "user_uid = ?", m.UserUID)
				entity.UnscopedDb().Unscoped().Delete(m)
			})
			return m.UserUID
		}

		subject, foreign := rnd.GenerateUID(entity.UserUID), rnd.GenerateUID(entity.UserUID)
		holder := newAccount(issuer, subject)
		newAccount("https://other.example.com/", foreign)

		// found returns the UIDs of the accounts the search finds for the query.
		found := func(query string) (uids []string) {
			r := PerformRequest(app, http.MethodGet, "/api/v1/test/users?count=100&"+query)
			require.Equal(t, http.StatusOK, r.Code)
			for _, uid := range gjson.Get(r.Body.String(), "#.UID").Array() {
				uids = append(uids, uid.String())
			}
			return uids
		}

		assert.Equal(t, []string{holder}, found("auth_id="+subject))
		assert.Empty(t, found("auth_id="+foreign))
		assert.Empty(t, found("auth_id="+foreign+"&auth_issuer=https://other.example.com/"))
	})
	t.Run("IssuerInQuery", func(t *testing.T) {
		r := PerformRequest(app, http.MethodGet, "/api/v1/test/users?count=10&q=auth_issuer:https://other.example.com/")
		assert.Equal(t, http.StatusBadRequest, r.Code)
		r = PerformRequest(app, http.MethodGet, "/api/v1/test/users?count=10&q=-:https://other.example.com/")
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("NoSession", func(t *testing.T) {
		router.GET("/test/users-no-session", func(c *gin.Context) { RespondSearchUsers(c, nil) })
		r := PerformRequest(app, http.MethodGet, "/api/v1/test/users-no-session?count=10")
		assert.Equal(t, http.StatusUnauthorized, r.Code)
		assert.False(t, gjson.Parse(r.Body.String()).IsArray(), r.Body.String())
	})
	t.Run("RefusedSession", func(t *testing.T) {
		router.GET("/test/users-refused", func(c *gin.Context) { RespondSearchUsers(c, entity.SessionStatusForbidden()) })
		r := PerformRequest(app, http.MethodGet, "/api/v1/test/users-refused?count=10")
		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.False(t, gjson.Parse(r.Body.String()).IsArray(), r.Body.String())
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		r := PerformRequest(app, http.MethodGet, "/api/v1/test/users?count=invalid")
		assert.Equal(t, http.StatusBadRequest, r.Code)
		assert.True(t, gjson.Get(r.Body.String(), "error").Exists(), r.Body.String())
		assert.False(t, gjson.Parse(r.Body.String()).IsArray(), r.Body.String())
	})
}
