package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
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

// TestUpdateUser_EmailDecision checks that a refused email change is logged and never saved, and an allowed one is saved.
func TestUpdateUser_EmailDecision(t *testing.T) {
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	UpdateUser(router)

	// withUserGrant grants the role the permissions on user accounts until the test ends.
	withUserGrant := func(t *testing.T, role acl.Role, grant acl.Grant) {
		prev, had := acl.Rules[acl.ResourceUsers][role]
		acl.Rules[acl.ResourceUsers][role] = grant
		t.Cleanup(func() {
			if had {
				acl.Rules[acl.ResourceUsers][role] = prev
			} else {
				delete(acl.Rules[acl.ResourceUsers], role)
			}
		})
	}

	// update changes the email address of the account with its own login session and reports whether a refusal was
	// logged and the address was saved.
	update := func(t *testing.T, m *entity.User) (refused, saved bool) {
		sess := entity.NewSession(unix.Day, 0).SetUser(m)
		require.NoError(t, sess.Create())
		audit := captureAuditLog(t)

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+m.UserUID, `{"Email":"decision@example.com"}`, sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		for _, entry := range audit.AllEntries() {
			if strings.Contains(entry.Message, "change email") {
				refused = true
			}
		}

		return refused, entity.FindUserByUID(m.UserUID).UserEmail == "decision@example.com"
	}

	t.Run("AdminOwnAccount", func(t *testing.T) {
		refused, saved := update(t, newUpdateTestUser(t, acl.RoleAdmin, false))
		assert.False(t, refused)
		assert.True(t, saved)
	})
	t.Run("ManageOwnWithoutAdmin", func(t *testing.T) {
		// A role that manages its own account, but is not an admin, may not change its address; the refusal is logged.
		withUserGrant(t, acl.RoleGuest, acl.GrantManageOwn)
		refused, saved := update(t, newUpdateTestUser(t, acl.RoleGuest, false))
		assert.True(t, refused)
		assert.False(t, saved)
	})
	t.Run("AdminUpdateWithoutManage", func(t *testing.T) {
		// An admin granted to update, but not to manage, accounts may not change its address; the refusal is logged.
		// This is the grant of the Portal's end-user admin role, which the manage permissions keep from changing it.
		withUserGrant(t, acl.RoleAdmin, acl.Grant{acl.AccessOwn: true, acl.ActionView: true, acl.ActionUpdate: true})
		refused, saved := update(t, newUpdateTestUser(t, acl.RoleAdmin, false))
		assert.True(t, refused)
		assert.False(t, saved)
	})
	t.Run("SuperAdminUpdateWithoutManage", func(t *testing.T) {
		withUserGrant(t, acl.RoleAdmin, acl.Grant{acl.AccessOwn: true, acl.ActionView: true, acl.ActionUpdate: true})
		refused, saved := update(t, newUpdateTestUser(t, acl.RoleAdmin, true))
		assert.False(t, refused)
		assert.True(t, saved)
	})
}

// TestUpdateUser_MixedCaseEmail checks that resubmitting a stored address in mixed case neither logs a refused
// change nor rewrites the address or its verification.
func TestUpdateUser_MixedCaseEmail(t *testing.T) {
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	defer conf.SetAuthMode(config.AuthModePublic)
	UpdateUser(router)

	// resubmit stores a verified mixed-case address for the account, submits it unchanged with the account's own
	// login session, and reports whether a refusal was logged.
	resubmit := func(t *testing.T, m *entity.User) (refused bool, stored *entity.User) {
		email := "Mixed." + m.UserName + "@Example.com"
		verified := entity.Now()
		require.NoError(t, entity.UnscopedDb().Model(m).UpdateColumns(entity.Values{"user_email": email, "verified_at": verified}).Error)
		entity.FlushUserSessionCache(m.UserUID)

		sess := entity.NewSession(unix.Day, 0).SetUser(entity.FindUserByUID(m.UserUID))
		require.NoError(t, sess.Create())
		audit := captureAuditLog(t)

		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/"+m.UserUID, `{"Email":"`+email+`"}`, sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		for _, entry := range audit.AllEntries() {
			if strings.Contains(entry.Message, "change email") {
				refused = true
			}
		}

		stored = entity.FindUserByUID(m.UserUID)
		require.NotNil(t, stored)
		assert.Equal(t, email, stored.UserEmail)
		assert.True(t, stored.EmailVerified())

		return refused, stored
	}

	t.Run("AdminOwnAccount", func(t *testing.T) {
		refused, _ := resubmit(t, newUpdateTestUser(t, acl.RoleAdmin, false))
		assert.False(t, refused)
	})
	t.Run("ManageOwnWithoutAdmin", func(t *testing.T) {
		prev, had := acl.Rules[acl.ResourceUsers][acl.RoleGuest]
		acl.Rules[acl.ResourceUsers][acl.RoleGuest] = acl.GrantManageOwn
		t.Cleanup(func() {
			if had {
				acl.Rules[acl.ResourceUsers][acl.RoleGuest] = prev
			} else {
				delete(acl.Rules[acl.ResourceUsers], acl.RoleGuest)
			}
		})
		refused, _ := resubmit(t, newUpdateTestUser(t, acl.RoleGuest, false))
		assert.False(t, refused)
	})
}
