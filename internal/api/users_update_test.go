package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
)

func TestUpdateUser(t *testing.T) {
	t.Run("InvalidRequestBody", func(t *testing.T) {
		// Body validation runs after the ownership check, so target the
		// session user's own UID to exercise the BindJSON failure path.
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		testentity.CleanupTestSaveUsers(t, "alice")
		aliceUid := "uqxetse3cy5eo9z2"
		reqUrl := fmt.Sprintf("/api/v1/users/%s", aliceUid)
		r := AuthenticatedRequestWithBody(app, "PUT", reqUrl, "{Email:\"admin@example.com\",Details:{Location:\"WebStorm\"}}", sessId)
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("PublicMode", func(t *testing.T) {
		app, router, _ := NewApiTest()
		adminUid := entity.Admin.UserUID
		reqUrl := fmt.Sprintf("/api/v1/users/%s", adminUid)
		UpdateUser(router)
		r := PerformRequestWithBody(app, "PUT", reqUrl, "{foo:123}")
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("Unauthorized", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)
		sessId := AuthenticateUser(t, app, router, "jens.mander", "Alice123!")

		f := form.User{
			DisplayName: "New Name",
		}

		if userForm, err := json.Marshal(f); err != nil { //nolint:gosec // test marshals a form with a password field to build the request body
			log.Fatal(err)
		} else {
			r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/uqxetse3cy5eo9z2",
				string(userForm), sessId)
			assert.Equal(t, http.StatusUnauthorized, r.Code)
		}
	})
	t.Run("AliceChangeOwn", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)

		// The display name and upload path are restored, so later tests see the fixture.
		stored := entity.FindUserByUID("uqxetse3cy5eo9z2")
		require.NotNil(t, stored)
		t.Cleanup(func() {
			assert.NoError(t, entity.Db().Model(&entity.User{}).Where("user_uid = ?", stored.UserUID).
				UpdateColumns(entity.Values{"display_name": stored.DisplayName, "upload_path": stored.UploadPath}).Error)
			entity.FlushUserSessionCache(stored.UserUID)
		})

		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		testentity.CleanupTestSaveUsers(t, "alice")

		f := form.User{
			DisplayName: "Alicia",
			UploadPath:  "uploads-alice",
		}

		if userForm, err := json.Marshal(f); err != nil { //nolint:gosec // test marshals a form with a password field to build the request body
			log.Fatal(err)
		} else {
			r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/uqxetse3cy5eo9z2",
				string(userForm), sessId)
			assert.Equal(t, http.StatusOK, r.Code)
			assert.Contains(t, r.Body.String(), "\"DisplayName\":\"Alicia\"")
			assert.Contains(t, r.Body.String(), "\"UploadPath\":\"uploads-alice\"")
		}
	})
	t.Run("AliceChangeBob", func(t *testing.T) {
		// Community Edition grants admins own-account user management only;
		// full-access editions permit cross-account admin profile updates.
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		testentity.CleanupTestSaveUsers(t, "alice")

		f := form.User{
			DisplayName: "Bobby",
			WebDAV:      false,
			UploadPath:  "uploads-bob",
		}

		if userForm, err := json.Marshal(f); err != nil { //nolint:gosec // test marshals a form with a password field to build the request body
			log.Fatal(err)
		} else {
			r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/uqxc08w3d0ej2283",
				string(userForm), sessId)
			assert.Equal(t, http.StatusForbidden, r.Code)
		}
	})
	t.Run("GuestCannotEditOtherUser", func(t *testing.T) {
		// Guest sessions may update their own profile, but not another account.
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)

		guestUsername := "guest_update_idor_test"
		if err := entity.AddUser(form.User{
			UserName: guestUsername,
			UserRole: acl.RoleGuest.String(),
			Password: "GuestPass123!",
			CanLogin: true,
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if u := entity.FindUserByName(guestUsername); u != nil {
				require.NoError(t, entity.UnscopedDb().Delete(&entity.Password{UID: u.UserUID}).Error)
				require.NoError(t, entity.UnscopedDb().Delete(u).Error)
			}
		})

		sessId := AuthenticateUser(t, app, router, guestUsername, "GuestPass123!")
		if sessId == "" {
			t.Fatal("guest authentication failed")
		}

		adminUid := entity.Admin.UserUID
		body, err := json.Marshal(form.User{ //nolint:gosec // test marshals a form with a password field to build the request body
			UserEmail:   "attacker@example.test",
			DisplayName: "PWNED",
		})
		if err != nil {
			t.Fatal(err)
		}

		r := AuthenticatedRequestWithBody(app, "PUT", fmt.Sprintf("/api/v1/users/%s", adminUid), string(body), sessId)
		assert.Equal(t, http.StatusForbidden, r.Code)

		// Confirm the admin record was not mutated.
		fresh := entity.FindUserByUID(adminUid)
		if fresh == nil {
			t.Fatal("admin user not found after guest request")
		}
		assert.NotEqual(t, "attacker@example.test", fresh.UserEmail)
		assert.NotEqual(t, "PWNED", fresh.DisplayName)
	})
	t.Run("BobChangeOwn", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)
		sessId := AuthenticateUser(t, app, router, "bob", "Bobbob123!")
		testentity.CleanupTestSaveUsers(t, "bob")

		f := form.User{
			DisplayName: "Bobo",
		}

		if userForm, err := json.Marshal(f); err != nil { //nolint:gosec // test marshals a form with a password field to build the request body
			log.Fatal(err)
		} else {
			r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/uqxc08w3d0ej2283",
				string(userForm), sessId)
			assert.Equal(t, http.StatusOK, r.Code)
			assert.Contains(t, r.Body.String(), "\"DisplayName\":\"Bobo\"")
		}
	})
	t.Run("UserNotFound", func(t *testing.T) {
		// Ownership is checked before lookup, so non-admin requests for
		// unknown foreign UIDs return 403 without leaking account existence.
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		testentity.CleanupTestSaveUsers(t, "alice")

		f := form.User{
			DisplayName: "Bobby",
		}

		if userForm, err := json.Marshal(f); err != nil { //nolint:gosec // test marshals a form with a password field to build the request body
			log.Fatal(err)
		} else {
			r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/uqxc08w3d0ej2555",
				string(userForm), sessId)
			assert.Equal(t, http.StatusForbidden, r.Code)
		}
	})
	t.Run("RequestTooLarge", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)

		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		testentity.CleanupTestSaveUsers(t, "alice")
		body := `{"DisplayName":"` + strings.Repeat("a", int(MaxMutationRequestBytes)) + `"}`
		r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/uqxetse3cy5eo9z2", body, sessId)

		assert.Equal(t, http.StatusRequestEntityTooLarge, r.Code)
	})
}

func TestUpdateUser_Guards(t *testing.T) {
	testentity.CleanupTestUsersClearLoginAt(t, 1)
	testentity.CleanupTestSaveUsers(t, "alice")
	t.Run("SelfRoleChangeForbidden", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		body, _ := json.Marshal(form.User{UserName: "alice", UserRole: "user"}) //nolint:gosec // test marshals a form with a password field to build the request body
		r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/uqxetse3cy5eo9z2", string(body), sessId)
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("SelfSuperAdminDisableForbidden", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)
		sessId := AuthenticateAdmin(t, app, router)
		// Raw JSON so the explicit false survives marshaling (the form tags
		// use omitempty, mirroring what the web UI sends).
		body := `{"UserName":"admin","SuperAdmin":false}`
		r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/"+entity.Admin.UserUID, body, sessId)
		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.True(t, entity.FindUserByUID(entity.Admin.UserUID).SuperAdmin, "own super admin status must remain enabled")
	})
	t.Run("SelfWebLoginDisableForbidden", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)
		sessId := AuthenticateAdmin(t, app, router)
		body := `{"UserName":"admin","CanLogin":false}`
		r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/"+entity.Admin.UserUID, body, sessId)
		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.True(t, entity.FindUserByUID(entity.Admin.UserUID).CanLogin, "own web login must remain enabled")
	})
	t.Run("SelfProfileEditStillAllowed", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)
		sessId := AuthenticateAdmin(t, app, router)
		admin := entity.FindUserByUID(entity.Admin.UserUID)
		body := `{"UserName":"admin","SuperAdmin":true,"CanLogin":true,"DisplayName":"` + admin.DisplayName + `"}`
		r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/"+entity.Admin.UserUID, body, sessId)
		assert.Equal(t, http.StatusOK, r.Code, "unchanged privilege flags must not block own-profile edits; body=%s", r.Body.String())
	})
	t.Run("MCPSetting", func(t *testing.T) {
		// Revoking sessions and grants on a change is covered by the edition suites, where admins manage all accounts.
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)
		sessId := AuthenticateAdmin(t, app, router)
		t.Cleanup(func() {
			if m := entity.FindUserByUID(entity.Admin.UserUID); m != nil && m.MCP != 0 {
				m.MCP = 0
				_ = m.Save()
			}
		})

		r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/"+entity.Admin.UserUID, `{"MCP":-1}`, sessId)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, int64(-1), gjson.Get(r.Body.String(), "MCP").Int())
		assert.Equal(t, -1, entity.FindUserByUID(entity.Admin.UserUID).MCP)

		r = AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/"+entity.Admin.UserUID, `{"MCP":0}`, sessId)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, 0, entity.FindUserByUID(entity.Admin.UserUID).MCP)
	})
	t.Run("SystemAccountForbidden", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUser(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		body, _ := json.Marshal(form.User{DisplayName: "Hacked"}) //nolint:gosec // test marshals a form with a password field to build the request body
		r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/"+entity.UnknownUser.UserUID, string(body), sessId)
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	// The super-admin-protection guard only takes effect in full-access editions where
	// admins manage all accounts; CE grants own-account management only, so it is
	// unreachable here and covered by the edition suites with cross-account management.
}

func TestUpdateUser_ClusterJWT(t *testing.T) {
	// A Portal cluster JWT (GrantJwtBearer + users-manage scope) is a user-less
	// service principal that UpdateUser authorizes like an admin so the Portal can
	// sync instance user state: it bypasses the per-user owner check and applies
	// the privilege-level fields (login, WebDAV, role) the form carries.
	t.Run("ManagesAnotherUser", func(t *testing.T) {
		fx := newPortalJWTFixture(t, "users-update-manage")
		fx.nodeConf.Options().JWTScope = "cluster users"
		get.SetConfig(fx.nodeConf)

		username := "cluster-sync-target"
		require.NoError(t, entity.AddUser(form.User{
			UserName: username,
			UserRole: acl.RoleGuest.String(),
			Password: "ClusterSync123!",
			CanLogin: false,
			WebDAV:   false,
		}))
		target := entity.FindUserByName(username)
		require.NotNil(t, target)
		require.False(t, target.CanLogin, "precondition: target login is disabled")
		require.False(t, target.WebDAV, "precondition: target WebDAV is disabled")
		t.Cleanup(func() {
			if u := entity.FindUserByName(username); u != nil {
				_ = u.Delete()
			}
		})

		app, router, _ := NewApiTest()
		UpdateUser(router)

		spec := fx.defaultClaimsSpec()
		spec.Scope = []string{"cluster", "users"}
		token := fx.issue(t, spec)

		body, err := json.Marshal(form.User{ //nolint:gosec // test marshals a form with a password field to build the request body
			UserName:    username,
			DisplayName: "Synced By Portal",
			UserEmail:   "synced@example.com",
			CanLogin:    true,
			WebDAV:      true,
		})
		require.NoError(t, err)

		r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/"+target.UserUID, string(body), token)
		assert.Equal(t, http.StatusOK, r.Code)

		updated := entity.FindUserByUID(target.UserUID)
		require.NotNil(t, updated)
		assert.True(t, updated.CanLogin, "cluster JWT must apply the privilege-level CanLogin change")
		assert.True(t, updated.WebDAV, "cluster JWT must apply the privilege-level WebDAV change")
		assert.Equal(t, "Synced By Portal", updated.DisplayName)
		assert.Equal(t, "synced@example.com", updated.UserEmail)
		assert.Equal(t, acl.RoleGuest.String(), updated.UserRole, "role stays unchanged when the form omits it")
	})
	t.Run("SiteUrlIssuer", func(t *testing.T) {
		// The client role of a token issued under another accepted name than portal:<uuid> is client.
		fx := newPortalJWTFixture(t, "users-update-issuer")
		fx.nodeConf.Options().JWTScope = "cluster users"
		get.SetConfig(fx.nodeConf)

		target := newUpdateTestUser(t, acl.RoleGuest, false)

		app, router, _ := NewApiTest()
		UpdateUser(router)

		spec := fx.defaultClaimsSpec()
		spec.Scope = []string{"cluster", "users"}
		spec.Issuer = strings.TrimRight(fx.nodeConf.SiteUrl(), "/")
		token := fx.issue(t, spec)

		r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/"+target.UserUID, `{"DisplayName":"Synced By Portal","WebDAV":true}`, token)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		updated := entity.FindUserByUID(target.UserUID)
		require.NotNil(t, updated)
		assert.Equal(t, "Synced By Portal", updated.DisplayName)
		assert.True(t, updated.WebDAV)
	})
	t.Run("WithoutUsersScopeDenied", func(t *testing.T) {
		fx := newPortalJWTFixture(t, "users-update-deny")
		fx.nodeConf.Options().JWTScope = "cluster users"
		get.SetConfig(fx.nodeConf)

		username := "cluster-sync-denied"
		require.NoError(t, entity.AddUser(form.User{
			UserName: username,
			UserRole: acl.RoleGuest.String(),
			Password: "ClusterSync123!",
			CanLogin: false,
		}))
		target := entity.FindUserByName(username)
		require.NotNil(t, target)
		t.Cleanup(func() {
			if u := entity.FindUserByName(username); u != nil {
				_ = entity.UnscopedDb().Delete(&entity.Password{}, "uid = ?", u.UserUID).Error
				_ = entity.UnscopedDb().Delete(u).Error
			}
		})

		app, router, _ := NewApiTest()
		UpdateUser(router)

		spec := fx.defaultClaimsSpec()
		spec.Scope = []string{"cluster"} // no users scope → not authorized to manage users
		token := fx.issue(t, spec)

		body, _ := json.Marshal(form.User{UserName: username, CanLogin: true}) //nolint:gosec // test marshals a form with a password field to build the request body
		r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/"+target.UserUID, string(body), token)
		assert.NotEqual(t, http.StatusOK, r.Code, "a JWT without the users scope must not manage users")

		unchanged := entity.FindUserByUID(target.UserUID)
		require.NotNil(t, unchanged)
		assert.False(t, unchanged.CanLogin, "a denied request must not enable login")
	})
}

func TestUpdateUser_RoleChangeAllowed(t *testing.T) {
	fx := newPortalJWTFixture(t, "users-update-role-gate")
	fx.nodeConf.Options().JWTScope = "cluster users"
	get.SetConfig(fx.nodeConf)

	username := "role-gate-target"
	require.NoError(t, entity.AddUser(form.User{UserName: username, UserRole: acl.RoleGuest.String(), Password: "RoleGate123!"}))
	target := entity.FindUserByName(username)
	require.NotNil(t, target)
	t.Cleanup(func() {
		if u := entity.FindUserByName(username); u != nil {
			_ = u.Delete()
		}
	})

	app, router, _ := NewApiTest()
	UpdateUser(router)

	spec := fx.defaultClaimsSpec()
	spec.Scope = []string{"cluster", "users"}
	token := fx.issue(t, spec)

	// gate installs a UserRoleChangeAllowed hook that allows only the role and records the roles it was asked about.
	gate := func(t *testing.T, allow acl.Role) *[]acl.Role {
		asked := []acl.Role{}
		prev := UserRoleChangeAllowed
		UserRoleChangeAllowed = func(role acl.Role) bool {
			asked = append(asked, role)
			return role == allow
		}
		t.Cleanup(func() { UserRoleChangeAllowed = prev })

		return &asked
	}

	// send sends the form with the role and returns the response.
	send := func(t *testing.T, role string) *httptest.ResponseRecorder {
		body, err := json.Marshal(form.User{UserName: username, UserRole: role}) //nolint:gosec // test marshals a form with a password field to build the request body
		require.NoError(t, err)

		return AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/"+target.UserUID, string(body), token)
	}

	// update sends the form with the role and returns the status code.
	update := func(t *testing.T, role acl.Role) int {
		return send(t, role.String()).Code
	}

	t.Run("Refused", func(t *testing.T) {
		asked := gate(t, acl.RoleGuest)

		r := send(t, acl.RoleAdmin.String())
		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrFeatureDisabled), gjson.Get(r.Body.String(), "error").String())
		assert.Equal(t, []acl.Role{acl.RoleAdmin}, *asked)
		assert.Equal(t, acl.RoleGuest.String(), entity.FindUserByUID(target.UserUID).UserRole)
	})
	t.Run("UnknownRoleCheckedAsNone", func(t *testing.T) {
		asked := gate(t, acl.RoleGuest)

		assert.Equal(t, http.StatusForbidden, send(t, "bogus").Code)
		assert.Equal(t, []acl.Role{acl.RoleNone}, *asked)
	})
	t.Run("UnchangedRoleNotChecked", func(t *testing.T) {
		asked := gate(t, acl.RoleNone)

		assert.Equal(t, http.StatusOK, update(t, acl.RoleGuest))
		assert.Equal(t, http.StatusOK, send(t, "GUEST").Code)
		assert.Empty(t, *asked)
	})
	t.Run("Allowed", func(t *testing.T) {
		asked := gate(t, acl.RoleAdmin)

		assert.Equal(t, http.StatusOK, update(t, acl.RoleAdmin))
		assert.Equal(t, []acl.Role{acl.RoleAdmin}, *asked)
		assert.Equal(t, acl.RoleAdmin.String(), entity.FindUserByUID(target.UserUID).UserRole)
	})
}

func TestUpdateUserAuditFields(t *testing.T) {
	// The segment list carries no value, so nothing but the argument order decides which field a
	// value lands in, and a transposition compiles and renders a plausible line.
	orig := event.AuditLog
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	event.AuditLog = logger

	t.Cleanup(func() { event.AuditLog = orig })

	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	UpdateUser(router)
	sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
	testentity.CleanupTestSaveUsers(t, "alice")
	body, _ := json.Marshal(form.User{UserName: "alice", UserRole: "user"}) //nolint:gosec // test marshals a form with a password field to build the request body

	hook.Reset()

	r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/uqxetse3cy5eo9z2", string(body), sessId)
	require.Equal(t, http.StatusForbidden, r.Code)

	var fields []string

	for _, entry := range hook.AllEntries() {
		if strings.Contains(entry.Message, "update own role") {
			fields = strings.Split(entry.Message, event.MessageSep)
		}
	}

	require.Len(t, fields, 6)
	assert.True(t, strings.HasPrefix(fields[1], "session sess"), fields[1])
	assert.Equal(t, "'alice'", fields[3])
	assert.Equal(t, status.Denied, fields[5])
}

func TestUpdateUserSharedEmail(t *testing.T) {
	audit := captureAuditLog(t)
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	UpdateUser(router)

	alice := entity.FindUserByName("alice")
	require.NotNil(t, alice)
	other := newSharedEmailUser(t, "update-shared-email", "update-shared-email@example.com", false)
	t.Cleanup(func() {
		assert.NoError(t, entity.UnscopedDb().Model(&entity.User{}).Where("user_uid = ?", alice.UserUID).Updates(entity.Values{
			"user_email":   alice.UserEmail,
			"verified_at":  alice.VerifiedAt,
			"verify_token": alice.VerifyToken,
		}).Error)
	})

	sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
	testentity.CleanupTestSaveUsers(t, "alice")

	// reported returns whether the audit log reports the email address of alice as shared.
	reported := func() (found bool) {
		for _, entry := range audit.AllEntries() {
			if strings.Contains(entry.Message, "'alice' › email is also assigned to 1 other account") {
				found = entry.Level == logrus.InfoLevel
			}
		}

		return found
	}

	body, _ := json.Marshal(form.User{UserName: "alice", UserEmail: other.UserEmail, UserRole: alice.UserRole}) //nolint:gosec // test marshals a form with a password field to build the request body
	audit.Reset()

	r := AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/"+alice.UserUID, string(body), sessId)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	assert.Equal(t, other.UserEmail, entity.FindUserByUID(alice.UserUID).UserEmail)
	assert.True(t, reported(), "an email address another account holds is reported")

	// Saving the account again without changing the address is not reported.
	audit.Reset()

	r = AuthenticatedRequestWithBody(app, "PUT", "/api/v1/users/"+alice.UserUID, string(body), sessId)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	assert.False(t, reported(), "an unchanged address is not reported again")
}

// TestUpdateUser_DetailsSaveFailed checks that a details change that was not stored is reported as a failure.
func TestUpdateUser_DetailsSaveFailed(t *testing.T) {
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	UpdateUser(router)
	sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
	testentity.CleanupTestSaveUsers(t, "alice")

	const aliceUid = "uqxetse3cy5eo9z2"
	reqUrl := "/api/v1/users/" + aliceUid
	location := entity.FindUserByUID(aliceUid).Details().UserLocation
	displayName := entity.FindUserByUID(aliceUid).DisplayName

	t.Cleanup(func() {
		assert.NoError(t, entity.UnscopedDb().Model(&entity.UserDetails{}).Where("user_uid = ?", aliceUid).
			UpdateColumn("user_location", location).Error)
		assert.NoError(t, entity.UnscopedDb().Model(&entity.User{}).Where("user_uid = ?", aliceUid).
			UpdateColumn("display_name", displayName).Error)
		entity.FlushUserSessionCache(aliceUid)
	})

	t.Run("Success", func(t *testing.T) {
		r := AuthenticatedRequestWithBody(app, "PUT", reqUrl, `{"Details":{"Location":"Berlin\u0000"}}`, sessId)
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "Berlin", entity.FindUserByUID(aliceUid).Details().UserLocation)
	})
	t.Run("Failed", func(t *testing.T) {
		name := "test:fail_update_user_details"
		fail := func(db *gorm.DB) {
			if db.Statement.Table == (entity.UserDetails{}).TableName() {
				_ = db.AddError(errors.New("details write failed"))
			}
		}

		require.NoError(t, entity.Db().Callback().Create().Before("gorm:create").Register(name, fail))
		require.NoError(t, entity.Db().Callback().Update().Before("gorm:update").Register(name, fail))
		t.Cleanup(func() {
			_ = entity.Db().Callback().Create().Remove(name)
			_ = entity.Db().Callback().Update().Remove(name)
		})

		before := entity.FindUserByUID(aliceUid)
		r := AuthenticatedRequestWithBody(app, "PUT", reqUrl, `{"DisplayName":"Not Stored","Details":{"Location":"Hamburg"}}`, sessId)
		assert.Equal(t, http.StatusInternalServerError, r.Code)
		after := entity.FindUserByUID(aliceUid)
		assert.Equal(t, before.Details().UserLocation, after.Details().UserLocation)
		assert.Equal(t, before.DisplayName, after.DisplayName)
	})
}

func TestUserUpdateByAdmin(t *testing.T) {
	// sessionFor returns a session of the specified user.
	sessionFor := func(m *entity.User) *entity.Session {
		s := &entity.Session{}
		s.SetUser(m)
		return s
	}
	t.Run("Admin", func(t *testing.T) {
		admin := &entity.User{ID: 1000, UserUID: "uqxetse3cy5eo9z2", UserName: "admin-test", UserRole: acl.RoleAdmin.String()}
		assert.True(t, userUpdateByAdmin(sessionFor(admin), false, false))
	})
	t.Run("Guest", func(t *testing.T) {
		guest := &entity.User{UserUID: "uqxc08w3d0ej2283", UserName: "guest-test", UserRole: acl.RoleGuest.String()}
		assert.False(t, userUpdateByAdmin(sessionFor(guest), false, false))
	})
	t.Run("ClusterJWT", func(t *testing.T) {
		assert.True(t, userUpdateByAdmin(&entity.Session{}, true, false))
	})
	t.Run("ManagesAllWithoutAccount", func(t *testing.T) {
		s := &entity.Session{AuthProvider: authn.ProviderAccessToken.String(), AuthMethod: authn.MethodJWT.String(), AuthIssuer: "portal:test"}
		require.True(t, s.NoUser())
		assert.True(t, userUpdateByAdmin(s, false, true))
		assert.False(t, userUpdateByAdmin(s, false, false))
	})
	t.Run("ManagesAllWithAccount", func(t *testing.T) {
		// Managing all accounts permits admin-level fields only without an account of its own, or for an admin.
		guest := &entity.User{ID: 1001, UserUID: "uqxc08w3d0ej2283", UserName: "guest-test", UserRole: acl.RoleGuest.String()}
		assert.False(t, userUpdateByAdmin(sessionFor(guest), false, true))
	})
	t.Run("NoSession", func(t *testing.T) {
		assert.False(t, userUpdateByAdmin(nil, true, true))
	})
}
