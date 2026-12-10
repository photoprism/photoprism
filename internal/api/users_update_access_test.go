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

func TestUpdateUser_AccessRestoredHandler(t *testing.T) {
	// setup creates an account and records the accounts passed to each handler.
	setup := func(t *testing.T, name string, canLogin bool, role acl.Role) (app *gin.Engine, sessId string, user *entity.User, restored, ended *[]string) {
		var router *gin.RouterGroup
		t.Helper()

		fx := newPortalJWTFixture(t, name)
		fx.nodeConf.Options().JWTScope = "cluster users"
		get.SetConfig(fx.nodeConf)

		app, router, _ = NewApiTest()
		UpdateUser(router)

		spec := fx.defaultClaimsSpec()
		spec.Scope = []string{"cluster", "users"}
		sessId = fx.issue(t, spec)

		name += "-" + rnd.Base36(6)
		require.NoError(t, entity.AddUser(form.User{UserName: name, UserRole: acl.RoleGuest.String(), Password: "AccessRestored123!", CanLogin: canLogin}))
		user = entity.FindUserByName(name)
		require.NotNil(t, user)

		if role != acl.RoleGuest {
			require.NoError(t, user.SetRole(role.String()).Save())
		}

		t.Cleanup(func() {
			if u := entity.FindUserByName(name); u != nil {
				_ = u.Delete()
			}
		})

		restored, ended = &[]string{}, &[]string{}
		prevRestored, prevEnded := UserAccessRestoredHandler, UserAccessEndedHandler
		UserAccessRestoredHandler = func(c *gin.Context, m *entity.User) { *restored = append(*restored, m.UserUID) }
		UserAccessEndedHandler = func(c *gin.Context, m *entity.User) { *ended = append(*ended, m.UserUID) }
		t.Cleanup(func() { UserAccessRestoredHandler, UserAccessEndedHandler = prevRestored, prevEnded })

		return app, sessId, user, restored, ended
	}

	t.Run("LoginEnabled", func(t *testing.T) {
		app, sessId, user, restored, ended := setup(t, "access-restored-login", false, acl.RoleGuest)

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+user.UserUID, `{"CanLogin": true}`, sessId)

		require.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, []string{user.UserUID}, *restored)
		assert.Empty(t, *ended)
	})
	t.Run("RoleRestored", func(t *testing.T) {
		app, sessId, user, restored, _ := setup(t, "access-restored-role", true, acl.RoleNone)
		require.False(t, user.CanLogIn())

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+user.UserUID, `{"Role": "guest"}`, sessId)

		require.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, []string{user.UserUID}, *restored)
	})
	t.Run("StillCannotLogIn", func(t *testing.T) {
		app, sessId, user, restored, ended := setup(t, "access-restored-keep", false, acl.RoleGuest)

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+user.UserUID, `{"DisplayName": "Still Disabled"}`, sessId)

		require.Equal(t, http.StatusOK, r.Code)
		assert.Empty(t, *restored)
		assert.Empty(t, *ended)
	})
	t.Run("CouldLogIn", func(t *testing.T) {
		app, sessId, user, restored, _ := setup(t, "access-restored-before", true, acl.RoleGuest)

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+user.UserUID, `{"DisplayName": "Still Here"}`, sessId)

		require.Equal(t, http.StatusOK, r.Code)
		assert.Empty(t, *restored, "an account that could sign in before is not reported")
	})
	t.Run("AccountRestored", func(t *testing.T) {
		app, sessId, user, restored, _ := setup(t, "access-restored-deleted", true, acl.RoleGuest)
		require.NoError(t, user.Delete())

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+user.UserUID, `{"DeletedAt": null}`, sessId)

		require.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, []string{user.UserUID}, *restored)
	})
	t.Run("SaveFailed", func(t *testing.T) {
		app, sessId, user, restored, _ := setup(t, "access-restored-fail", false, acl.RoleGuest)

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+user.UserUID, `{"CanLogin": true, "SuperAdmin": true, "Role": "guest"}`, sessId)

		assert.NotEqual(t, http.StatusOK, r.Code)
		assert.Empty(t, *restored, "nothing is reported for an update that was not saved")
	})
	t.Run("NoHandler", func(t *testing.T) {
		app, sessId, user, _, _ := setup(t, "access-restored-none", false, acl.RoleGuest)
		UserAccessRestoredHandler = nil

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+user.UserUID, `{"CanLogin": true}`, sessId)

		assert.Equal(t, http.StatusOK, r.Code)
		assert.True(t, entity.FindUserByUID(user.UserUID).CanLogIn(), "the update is saved without a handler")
	})
}
