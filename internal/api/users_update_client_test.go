package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

// newUpdateTestUser creates an account with the specified role for the test and deletes it afterwards.
func newUpdateTestUser(t *testing.T, role acl.Role, superAdmin bool) *entity.User {
	t.Helper()

	m := entity.NewUser()
	m.UserName = "update-" + rnd.Base36(8)
	m.DisplayName = "Update Test"
	m.UserEmail = m.UserName + "@example.com"
	m.UserRole = role.String()
	m.SuperAdmin = superAdmin
	m.CanLogin = true
	m.AuthMethod = authn.Method2FA.String()
	require.NoError(t, m.Create())

	t.Cleanup(func() {
		entity.UnscopedDb().Unscoped().Delete(&entity.Session{}, "user_uid = ?", m.UserUID)
		entity.UnscopedDb().Unscoped().Delete(&entity.UserDetails{}, "user_uid = ?", m.UserUID)
		entity.UnscopedDb().Unscoped().Delete(&entity.UserSettings{}, "user_uid = ?", m.UserUID)
		entity.UnscopedDb().Unscoped().Delete(&entity.Password{}, "uid = ?", m.UserUID)
		entity.UnscopedDb().Unscoped().Delete(m)
		entity.FlushUserSessionCache(m.UserUID)
		_ = os.RemoveAll(filepath.Join(get.Config().UsersStoragePath(), m.UserUID))
	})

	return m
}

// newUpdateTestClientSession creates a session of a client with the specified role and scope, bound to the
// owner if it is not nil, and deletes both afterwards.
func newUpdateTestClientSession(t *testing.T, role acl.Role, owner *entity.User, scope string) *entity.Session {
	t.Helper()

	client := entity.NewClient().SetName("Update Test Client").SetRole(role.String())

	if owner != nil {
		client.SetUser(owner)
	}

	client.AuthScope = scope
	require.NoError(t, client.Create())

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request, _ = http.NewRequest(http.MethodPost, "/api/v1/oauth/token", nil)
	c.Request.RemoteAddr = "10.4.4.4:1234"

	sess := client.NewSession(c, authn.GrantClientCredentials)
	require.NoError(t, sess.Save())

	t.Cleanup(func() {
		_ = sess.Delete()
		entity.UnscopedDb().Unscoped().Delete(client)
		entity.FlushClientCache()
	})

	return sess
}

// newUpdateTestAppPassword creates an app password session of the owner with the specified scope.
func newUpdateTestAppPassword(t *testing.T, owner *entity.User, scope string) *entity.Session {
	t.Helper()

	sess, err := entity.AddClientSession("Update Test App", unix.Day, scope, authn.GrantPassword, owner)
	require.NoError(t, err)
	require.True(t, sess.IsApplication())

	t.Cleanup(func() { _ = sess.Delete() })

	return sess
}

// TestUpdateUser_Credentials checks which client sessions may change accounts through the update endpoint.
func TestUpdateUser_Credentials(t *testing.T) {
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	defer conf.SetAuthMode(config.AuthModePublic)
	UpdateUser(router)

	// The request changes the display name, email, upload path, WebDAV and the sign-in method.
	body := `{"DisplayName":"Changed","Email":"changed@example.com","UploadPath":"changed","WebDAV":true,"AuthMethod":"default"}`

	// assertUnchanged checks that the account still has the values newUpdateTestUser assigned.
	assertUnchanged := func(t *testing.T, m *entity.User) {
		t.Helper()
		stored := entity.FindUserByUID(m.UserUID)
		require.NotNil(t, stored)
		assert.Equal(t, "Update Test", stored.DisplayName)
		assert.Equal(t, m.UserEmail, stored.UserEmail)
		assert.Equal(t, "", stored.UploadPath)
		assert.False(t, stored.WebDAV)
		assert.Equal(t, authn.Method2FA.String(), stored.AuthMethod)
	}

	t.Run("AppPasswordOwnAccount", func(t *testing.T) {
		owner := newUpdateTestUser(t, acl.RoleAdmin, true)

		for _, scope := range []string{"*", "users"} {
			sess := newUpdateTestAppPassword(t, owner, scope)
			r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+owner.UserUID, body, sess.AuthToken())
			assert.Equal(t, http.StatusForbidden, r.Code, "scope %s", scope)
			assertUnchanged(t, owner)
		}
	})
	t.Run("AppPasswordOtherAccount", func(t *testing.T) {
		owner := newUpdateTestUser(t, acl.RoleAdmin, true)
		other := newUpdateTestUser(t, acl.RoleAdmin, false)
		sess := newUpdateTestAppPassword(t, owner, "*")

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+other.UserUID, body, sess.AuthToken())
		assert.Equal(t, http.StatusForbidden, r.Code)
		assertUnchanged(t, other)
	})
	t.Run("ClientRoleOwnAccount", func(t *testing.T) {
		owner := newUpdateTestUser(t, acl.RoleAdmin, true)
		sess := newUpdateTestClientSession(t, acl.RoleClient, owner, "*")

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+owner.UserUID, body, sess.AuthToken())
		assert.Equal(t, http.StatusForbidden, r.Code)
		assertUnchanged(t, owner)
	})
	t.Run("ServiceRoleOwnAccount", func(t *testing.T) {
		owner := newUpdateTestUser(t, acl.RoleAdmin, true)

		for _, role := range []acl.Role{acl.RoleService, acl.RoleInstance} {
			sess := newUpdateTestClientSession(t, role, owner, "*")
			r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+owner.UserUID, body, sess.AuthToken())
			assert.Equal(t, http.StatusForbidden, r.Code, "role %s", role)
			assertUnchanged(t, owner)
		}
	})
	t.Run("AdminRoleClientOwnAccount", func(t *testing.T) {
		// A client with the admin role acts with the authority of the account it belongs to.
		owner := newUpdateTestUser(t, acl.RoleAdmin, true)
		sess := newUpdateTestClientSession(t, acl.RoleAdmin, owner, "*")

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+owner.UserUID, body, sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		stored := entity.FindUserByUID(owner.UserUID)
		require.NotNil(t, stored)
		assert.Equal(t, "Changed", stored.DisplayName)
		assert.Equal(t, "changed@example.com", stored.UserEmail)
		assert.Equal(t, "changed", stored.UploadPath)
		assert.True(t, stored.WebDAV)
		assert.Equal(t, authn.MethodDefault.String(), stored.AuthMethod)
	})
	t.Run("AdminRoleClientOfGuest", func(t *testing.T) {
		// The session is limited by the owner's role, which may not manage accounts.
		owner := newUpdateTestUser(t, acl.RoleGuest, false)
		sess := newUpdateTestClientSession(t, acl.RoleAdmin, owner, "*")

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+owner.UserUID, body, sess.AuthToken())
		assert.Equal(t, http.StatusForbidden, r.Code)
		assertUnchanged(t, owner)
	})
	t.Run("ClientWithoutAccount", func(t *testing.T) {
		// An admin role without access to all accounts may not update another account.
		other := newUpdateTestUser(t, acl.RoleAdmin, false)
		sess := newUpdateTestClientSession(t, acl.RoleAdmin, nil, "*")
		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+other.UserUID, body, sess.AuthToken())
		assert.Equal(t, http.StatusForbidden, r.Code)
		assertUnchanged(t, other)

		// The portal role manages all accounts, except for the fields that require a super admin.
		sess = newUpdateTestClientSession(t, acl.RolePortal, nil, "*")
		r = AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+other.UserUID, body, sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		stored := entity.FindUserByUID(other.UserUID)
		require.NotNil(t, stored)
		assert.Equal(t, "Changed", stored.DisplayName)
		assert.Equal(t, "changed@example.com", stored.UserEmail)
		assert.Equal(t, "changed", stored.UploadPath)
		assert.True(t, stored.WebDAV)
		assert.Equal(t, authn.Method2FA.String(), stored.AuthMethod)
	})
	t.Run("SuperAdminBrowserSession", func(t *testing.T) {
		owner := newUpdateTestUser(t, acl.RoleAdmin, true)
		require.NoError(t, owner.SetPassword("Update123!"))

		// Sign in without a passcode, then restore the sign-in method the request changes.
		require.NoError(t, entity.Db().Model(owner).UpdateColumn("auth_method", authn.MethodDefault.String()).Error)
		sessId := AuthenticateUser(t, app, router, owner.UserName, "Update123!")
		require.NotEmpty(t, sessId)
		require.NoError(t, entity.Db().Model(owner).UpdateColumn("auth_method", authn.Method2FA.String()).Error)

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+owner.UserUID, body, sessId)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		stored := entity.FindUserByUID(owner.UserUID)
		require.NotNil(t, stored)
		assert.Equal(t, "Changed", stored.DisplayName)
		assert.Equal(t, "changed@example.com", stored.UserEmail)
		assert.Equal(t, "changed", stored.UploadPath)
		assert.True(t, stored.WebDAV)
		assert.Equal(t, authn.MethodDefault.String(), stored.AuthMethod)
	})
}
