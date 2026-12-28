package api

import (
	"net/http"
	"testing"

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

// TestUpdateUser_ClusterJWTRevokeAndGrant checks that the access revoke the Portal sends refuses every credential
// of the account, and that the following grant restores the kept app passwords and clients.
func TestUpdateUser_ClusterJWTRevokeAndGrant(t *testing.T) {
	fx := newPortalJWTFixture(t, "users-update-revoke")
	fx.nodeConf.Options().JWTScope = "cluster users"
	fx.nodeConf.SetAuthMode(config.AuthModePasswd)
	get.SetConfig(fx.nodeConf)

	app, router, _ := NewApiTest()
	UpdateUser(router)

	spec := fx.defaultClaimsSpec()
	spec.Scope = []string{"cluster", "users"}
	token := fx.issue(t, spec)

	target := newUpdateTestUser(t, acl.RoleAdmin, false)
	target.WebDAV = true
	require.NoError(t, target.Save())
	require.True(t, target.CanLogIn())

	login := entity.NewSession(unix.Day, 0).SetUser(target)
	require.NoError(t, login.Create())
	appPassword, err := entity.AddClientSession("Revoke Test App", unix.Day, "*", authn.GrantPassword, target)
	require.NoError(t, err)
	t.Cleanup(func() { _ = appPassword.Delete() })
	webdavPassword, err := entity.AddClientSession("Revoke Test WebDAV", unix.Day, "webdav", authn.GrantPassword, target)
	require.NoError(t, err)
	t.Cleanup(func() { _ = webdavPassword.Delete() })
	client := newUpdateTestClientSession(t, acl.RoleClient, target, "*")

	// admitted reports whether the stored session is authorized to view photos.
	admitted := func(t *testing.T, s *entity.Session) bool {
		entity.FlushSessionCache()
		found, err := entity.FindSession(s.ID)
		require.NoError(t, err)
		return authorizeSession("10.7.7.7", found, acl.ResourcePhotos, acl.Permissions{acl.ActionView}).Valid()
	}

	require.True(t, admitted(t, appPassword))
	require.True(t, admitted(t, client))

	t.Run("Revoke", func(t *testing.T) {
		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+target.UserUID, `{"CanLogin":false,"Role":"none"}`, token)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		updated := entity.FindUserByUID(target.UserUID)
		require.NotNil(t, updated)
		assert.Equal(t, acl.RoleNone, updated.AclRole())
		assert.False(t, updated.CanLogin)
		assert.False(t, updated.CanUseWebDAV())
		assert.False(t, updated.CanUseMCP())

		_, err := entity.FindSession(login.ID)
		assert.Error(t, err, "login session")
		assert.False(t, admitted(t, appPassword), "app password")
		assert.False(t, admitted(t, webdavPassword), "WebDAV app password")
		assert.False(t, admitted(t, client), "client of the account")
	})
	t.Run("Grant", func(t *testing.T) {
		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+target.UserUID, `{"CanLogin":true,"Role":"admin"}`, token)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		updated := entity.FindUserByUID(target.UserUID)
		require.NotNil(t, updated)
		assert.Equal(t, acl.RoleAdmin, updated.AclRole())
		assert.True(t, updated.CanLogIn())
		assert.True(t, updated.CanUseWebDAV())
		assert.True(t, admitted(t, appPassword), "app password")
		assert.True(t, admitted(t, client), "client of the account")
	})
	t.Run("SuperAdmin", func(t *testing.T) {
		// A super admin keeps an admin role, so the revoke is refused and changes nothing.
		admin := newUpdateTestUser(t, acl.RoleAdmin, true)
		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+admin.UserUID, `{"CanLogin":false,"Role":"none"}`, token)
		assert.NotEqual(t, http.StatusOK, r.Code, r.Body.String())

		unchanged := entity.FindUserByUID(admin.UserUID)
		require.NotNil(t, unchanged)
		assert.Equal(t, acl.RoleAdmin, unchanged.AclRole())
		assert.True(t, unchanged.CanLogin)
	})
	t.Run("SuperAdminGrant", func(t *testing.T) {
		// A grant for a linked super admin updates its profile, and keeps its username, rights, link and sessions.
		admin := newUpdateTestUser(t, acl.RoleAdmin, true)
		admin.SetProvider(authn.ProviderOIDC)
		admin.SetAuthID(rnd.GenerateUID(entity.UserUID), "")
		admin.WebDAV = true
		require.NoError(t, admin.Save())
		session := entity.NewSession(unix.Day, 0).SetUser(admin)
		require.NoError(t, session.Create())
		before := *entity.FindUserByUID(admin.UserUID)

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+admin.UserUID, `{"CanLogin":true,"Role":"admin","Name":"portal-name","DisplayName":"Portal Name","Email":"portal-name@example.com"}`, token)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		after := entity.FindUserByUID(admin.UserUID)
		require.NotNil(t, after)
		assert.Equal(t, "Portal Name", after.DisplayName)
		assert.Equal(t, "portal-name@example.com", after.UserEmail)
		assert.Equal(t, before.UserName, after.UserName)
		assert.Equal(t, before.UserRole, after.UserRole)
		assert.True(t, after.SuperAdmin)
		assert.True(t, after.CanLogin)
		assert.True(t, after.WebDAV)
		assert.Equal(t, before.AuthProvider, after.AuthProvider)
		assert.Equal(t, before.AuthID, after.AuthID)
		entity.FlushSessionCache()
		_, err := entity.FindSession(session.ID)
		assert.NoError(t, err, "login session")

		// Another role is refused and changes nothing.
		r = AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+admin.UserUID, `{"CanLogin":true,"Role":"user"}`, token)
		assert.NotEqual(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, before.UserRole, entity.FindUserByUID(admin.UserUID).UserRole)
	})
	t.Run("UnknownAccount", func(t *testing.T) {
		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+rnd.GenerateUID(entity.UserUID), `{"CanLogin":false,"Role":"none"}`, token)
		assert.Equal(t, http.StatusNotFound, r.Code, r.Body.String())
	})
}
