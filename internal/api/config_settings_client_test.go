package api

import (
	"net/http"
	"os"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/time/unix"
)

// TestSaveSettings_Credentials checks which sessions may change the global defaults and the preferences of their account.
func TestSaveSettings_Credentials(t *testing.T) {
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	SaveSettings(router)

	// Restore the global defaults after each change a subtest makes.
	stored, err := os.ReadFile(conf.SettingsYaml())
	require.NoError(t, err)

	restore := func() {
		require.NoError(t, os.WriteFile(conf.SettingsYaml(), stored, fs.ModeFile)) //nolint:gosec // G703: restores the test config file
		require.NoError(t, conf.Settings().Load(conf.SettingsYaml()))
	}

	t.Cleanup(restore)

	download := conf.Settings().Features.Download
	body := `{"features":{"download":` + strconv.FormatBool(!download) + `},"ui":{"theme":"lavender"}}`

	// globalChanged reports whether the request changed the global defaults, in memory or on disk.
	globalChanged := func(t *testing.T) bool {
		t.Helper()
		saved := customize.NewDefaultSettings()
		require.NoError(t, saved.Load(conf.SettingsYaml()))
		return conf.Settings().Features.Download != download || saved.Features.Download != download
	}

	// themeSaved reports whether the request saved the theme preference of the account.
	themeSaved := func(t *testing.T, m *entity.User) bool {
		t.Helper()
		var prefs entity.UserSettings
		if err := entity.UnscopedDb().Where("user_uid = ?", m.UserUID).First(&prefs).Error; err != nil {
			return false
		}
		return prefs.UITheme == "lavender"
	}

	t.Run("AppPassword", func(t *testing.T) {
		t.Cleanup(restore)
		owner := newUpdateTestUser(t, acl.RoleAdmin, true)

		for _, scope := range []string{"*", "settings"} {
			sess := newUpdateTestAppPassword(t, owner, scope)
			r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/settings", body, sess.AuthToken())
			assert.Equal(t, http.StatusOK, r.Code, "scope %s", scope)
			assert.False(t, globalChanged(t), "scope %s", scope)
			assert.False(t, themeSaved(t, owner), "scope %s", scope)
		}
	})
	t.Run("AppPasswordOwnerSession", func(t *testing.T) {
		// The settings applied for the credential do not change the preferences the owner's own sessions see.
		t.Cleanup(restore)
		ownerApp, ownerRouter, _ := NewApiTest()
		SaveSettings(ownerRouter)
		GetSettings(ownerRouter)

		owner := newUpdateTestUser(t, acl.RoleAdmin, true)
		require.NoError(t, owner.SetPassword("Update123!"))
		require.NoError(t, entity.Db().Model(owner).UpdateColumn("auth_method", "").Error)
		token := AuthenticateUser(t, ownerApp, ownerRouter, owner.UserName, "Update123!")
		require.NotEmpty(t, token)

		r := AuthenticatedRequest(ownerApp, http.MethodGet, "/api/v1/settings", token)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		theme := gjson.Get(r.Body.String(), "ui.theme").String()
		require.NotEqual(t, "lavender", theme)

		// As the token endpoint does, the app password is created with the account of the cached browser session.
		browser, findErr := entity.FindSession(rnd.SessionID(token))
		require.NoError(t, findErr)
		sess, addErr := entity.AddClientSession("Settings Test App", unix.Day, "*", authn.GrantSession, browser.GetUser())
		require.NoError(t, addErr)
		t.Cleanup(func() { _ = sess.Delete() })

		r = AuthenticatedRequestWithBody(ownerApp, http.MethodPost, "/api/v1/settings", body, sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, "lavender", gjson.Get(r.Body.String(), "ui.theme").String())

		r = AuthenticatedRequest(ownerApp, http.MethodGet, "/api/v1/settings", token)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, theme, gjson.Get(r.Body.String(), "ui.theme").String())
		assert.False(t, themeSaved(t, owner))
	})
	t.Run("ClientRole", func(t *testing.T) {
		t.Cleanup(restore)
		owner := newUpdateTestUser(t, acl.RoleAdmin, true)
		sess := newUpdateTestClientSession(t, acl.RoleClient, owner, "*")

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/settings", body, sess.AuthToken())
		assert.Equal(t, http.StatusOK, r.Code)
		assert.False(t, globalChanged(t))
		assert.False(t, themeSaved(t, owner))
	})
	t.Run("PortalClientWithoutAccount", func(t *testing.T) {
		t.Cleanup(restore)
		sess := newUpdateTestClientSession(t, acl.RolePortal, nil, "*")

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/settings", body, sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.False(t, globalChanged(t))
	})
	t.Run("Visitor", func(t *testing.T) {
		t.Cleanup(restore)
		sess := entity.NewSession(unix.Day, unix.Hour)
		require.NoError(t, sess.LogIn(form.Login{Token: entity.LinkFixtures["1jxf3jfn2k"].LinkToken}, nil))
		require.True(t, sess.IsVisitor())
		require.NoError(t, sess.Save())
		t.Cleanup(func() { _ = sess.Delete() })
		testentity.CleanupTestSaveLinks(t, "1jxf3jfn2k")

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/settings", body, sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, "lavender", gjson.Get(r.Body.String(), "ui.theme").String())
		assert.False(t, globalChanged(t))
		assert.NotEqual(t, "lavender", entity.Visitor.Settings().UITheme)
	})
	t.Run("AdminRoleClient", func(t *testing.T) {
		// A client with the admin role acts with the authority of the super admin it belongs to.
		t.Cleanup(restore)
		owner := newUpdateTestUser(t, acl.RoleAdmin, true)
		sess := newUpdateTestClientSession(t, acl.RoleAdmin, owner, "*")

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/settings", body, sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.True(t, globalChanged(t))
		assert.True(t, themeSaved(t, owner))
	})
	t.Run("ScopedAdminRoleClient", func(t *testing.T) {
		// A client restricted to the settings scope saves the preferences of its account, but not the global defaults.
		t.Cleanup(restore)
		owner := newUpdateTestUser(t, acl.RoleAdmin, true)
		sess := newUpdateTestClientSession(t, acl.RoleAdmin, owner, "settings")

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/settings", body, sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.False(t, globalChanged(t))
		assert.True(t, themeSaved(t, owner))
	})
	t.Run("PortalRoleClient", func(t *testing.T) {
		t.Cleanup(restore)
		owner := newUpdateTestUser(t, acl.RoleAdmin, true)
		sess := newUpdateTestClientSession(t, acl.RolePortal, owner, "*")

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/settings", body, sess.AuthToken())
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.True(t, globalChanged(t))
		assert.True(t, themeSaved(t, owner))
	})
	t.Run("SuperAdminBrowserSession", func(t *testing.T) {
		t.Cleanup(restore)
		owner := newUpdateTestUser(t, acl.RoleAdmin, true)
		require.NoError(t, owner.SetPassword("Update123!"))
		require.NoError(t, entity.Db().Model(owner).UpdateColumn("auth_method", "").Error)
		token := AuthenticateUser(t, app, router, owner.UserName, "Update123!")
		require.NotEmpty(t, token)

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/settings", body, token)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.True(t, globalChanged(t))
		assert.True(t, themeSaved(t, owner))
	})
}
