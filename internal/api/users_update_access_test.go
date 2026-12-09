package api

import (
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestUpdateUser_AccessEndedHandler(t *testing.T) {
	// setup creates an account that can sign in and records the accounts passed to the handler.
	setup := func(t *testing.T, name string, canLogin bool) (app *gin.Engine, sessId string, user *entity.User, notified *[]string) {
		var router *gin.RouterGroup
		t.Helper()

		// A cluster JWT may update other accounts, as the Portal does when it syncs them.
		fx := newPortalJWTFixture(t, name)
		fx.nodeConf.Options().JWTScope = "cluster users"
		get.SetConfig(fx.nodeConf)

		app, router, _ = NewApiTest()
		UpdateUser(router)

		spec := fx.defaultClaimsSpec()
		spec.Scope = []string{"cluster", "users"}
		sessId = fx.issue(t, spec)

		name += "-" + rnd.Base36(6)
		require.NoError(t, entity.AddUser(form.User{UserName: name, UserRole: acl.RoleGuest.String(), Password: "AccessEnded123!", CanLogin: canLogin}))
		user = entity.FindUserByName(name)
		require.NotNil(t, user)
		require.Equal(t, canLogin, user.CanLogIn())
		t.Cleanup(func() {
			if u := entity.FindUserByName(name); u != nil {
				_ = u.Delete()
			}
		})

		notified = &[]string{}
		prev := UserAccessEndedHandler
		UserAccessEndedHandler = func(c *gin.Context, m *entity.User) { *notified = append(*notified, m.UserUID) }
		t.Cleanup(func() { UserAccessEndedHandler = prev })

		return app, sessId, user, notified
	}

	t.Run("LoginDisabled", func(t *testing.T) {
		app, sessId, user, notified := setup(t, "access-ended-login", true)

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+user.UserUID, `{"CanLogin": false}`, sessId)

		require.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, []string{user.UserUID}, *notified)
	})
	t.Run("RoleNone", func(t *testing.T) {
		app, sessId, user, notified := setup(t, "access-ended-role", true)

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+user.UserUID, `{"Role": "none"}`, sessId)

		require.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, []string{user.UserUID}, *notified)
	})
	t.Run("StillCanLogIn", func(t *testing.T) {
		app, sessId, user, notified := setup(t, "access-ended-keep", true)

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+user.UserUID, `{"DisplayName": "Still Here"}`, sessId)

		require.Equal(t, http.StatusOK, r.Code)
		assert.Empty(t, *notified)
	})
	t.Run("CouldNotLogIn", func(t *testing.T) {
		app, sessId, user, notified := setup(t, "access-ended-before", false)

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+user.UserUID, `{"DisplayName": "Still Disabled"}`, sessId)

		require.Equal(t, http.StatusOK, r.Code)
		assert.Empty(t, *notified, "an account that could not sign in before is not reported again")
	})
	t.Run("SaveFailed", func(t *testing.T) {
		app, sessId, user, notified := setup(t, "access-ended-fail", true)

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+user.UserUID, `{"CanLogin": false, "SuperAdmin": true, "Role": "guest"}`, sessId)

		assert.NotEqual(t, http.StatusOK, r.Code)
		assert.Empty(t, *notified, "nothing is reported for an update that was not saved")
		assert.True(t, entity.FindUserByUID(user.UserUID).CanLogIn(), "the refused update changed nothing")
	})
	t.Run("NoHandler", func(t *testing.T) {
		app, sessId, user, _ := setup(t, "access-ended-none", true)
		UserAccessEndedHandler = nil

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+user.UserUID, `{"CanLogin": false}`, sessId)

		assert.Equal(t, http.StatusOK, r.Code)
		assert.False(t, entity.FindUserByUID(user.UserUID).CanLogin, "the update is saved without a handler")
	})
}
