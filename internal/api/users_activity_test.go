package api

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestUserActivity checks which account changes the API records.
func TestUserActivity(t *testing.T) {
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
	installGrant(t, acl.ResourceUsers, acl.RoleAdmin, acl.GrantFullAccess)
	UpdateUser(router)
	UpdateUserPassword(router)
	CreateUserPasscode(router)
	ConfirmUserPasscode(router)
	ActivateUserPasscode(router)
	DeactivateUserPasscode(router)
	token := AuthenticateAdmin(app, router)

	user, err := entity.AddNewUser(form.User{UserName: "activity-" + rnd.Base36(8), Password: "Activity123!", UserRole: "guest", CanLogin: true})
	require.NoError(t, err)
	t.Cleanup(func() { _ = user.Delete() })
	log := activitytest.Start(t)
	path := "/api/v1/users/" + user.UserUID

	t.Run("Role", func(t *testing.T) {
		r := AuthenticatedRequestWithBody(app, http.MethodPut, path, `{"Role": "admin", "DisplayName": "Jane Doe"}`, token)
		require.Equal(t, http.StatusOK, r.Code)
		e := log.One(activity.ChannelAccount, activity.ActionRole)
		assert.Equal(t, []string{"admin", "web", "PUT /api/v1/users/:uid", user.UserUID}, []string{e.UserName, e.Source, e.Endpoint, e.OwnerUID})
		assert.Equal(t, http.StatusOK, e.Status)
		assert.Equal(t, map[string]any{"old": "guest", "new": "admin"}, e.Targets[user.UserUID]["Role"])
		assert.Contains(t, e.Targets[user.UserUID], "DisplayName")
		assert.Equal(t, user.UserName, e.Values["name"])
	})
	t.Run("Unchanged", func(t *testing.T) {
		require.Equal(t, http.StatusOK, AuthenticatedRequestWithBody(app, http.MethodPut, path, `{"Role": "admin"}`, token).Code)
		assert.Empty(t, log.Events())
	})
	t.Run("Refused", func(t *testing.T) {
		require.Equal(t, http.StatusBadRequest, AuthenticatedRequestWithBody(app, http.MethodPut, path, `{"Role": 1}`, token).Code)
		assert.Empty(t, log.Events())
	})
	t.Run("Password", func(t *testing.T) {
		r := AuthenticatedRequestWithBody(app, http.MethodPut, path+"/password", form.AsJson(form.ChangePassword{NewPassword: "Changed1234!"}), token)
		require.Equal(t, http.StatusOK, r.Code)
		e := log.One(activity.ChannelAccount, activity.ActionPassword)
		assert.Equal(t, map[string]any{"Password": map[string]any{"changed": true}}, e.Targets[user.UserUID])
		assert.NotContains(t, e.JSON(), "Changed1234!")
	})
	t.Run("Passcode", func(t *testing.T) {
		userToken := signIn(app, user.UserName, "Changed1234!")
		log.Events()
		r := AuthenticatedRequestWithBody(app, http.MethodPost, path+"/passcode", form.AsJson(form.Passcode{Type: "totp", Password: "Changed1234!"}), userToken)
		require.Equal(t, http.StatusCreated, r.Code)
		e := log.One(activity.ChannelAccount, activity.ActionPasscode)
		assert.Equal(t, http.StatusCreated, e.Status)
		assert.Equal(t, map[string]any{"Passcode": map[string]any{"changed": true}}, e.Targets[user.UserUID])

		// setUp verifies the current passcode key and activates it.
		setUp := func() {
			key := entity.FindUserByUID(user.UserUID).Passcode(authn.KeyTOTP)
			require.NotNil(t, key)
			code, codeErr := key.GenerateCode()
			require.NoError(t, codeErr)
			r = AuthenticatedRequestWithBody(app, http.MethodPost, path+"/passcode/confirm", form.AsJson(form.Passcode{Type: "totp", Code: code}), userToken)
			require.Equal(t, http.StatusOK, r.Code)
			assert.Empty(t, log.Events(), "a verified code changes nothing")
			r = AuthenticatedRequestWithBody(app, http.MethodPost, path+"/passcode/activate", form.AsJson(form.Passcode{Type: "totp"}), userToken)
			require.Equal(t, http.StatusOK, r.Code)
			e = log.One(activity.ChannelAccount, activity.ActionPasscode)
			assert.Equal(t, map[string]any{"old": "", "new": "2fa"}, e.Targets[user.UserUID]["AuthMethod"])
		}

		setUp()

		// Signing in with the recovery code disables two-factor authentication.
		recovery := entity.FindUserByUID(user.UserUID).Passcode(authn.KeyTOTP).RecoveryCode
		w := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", form.AsJson(form.Login{Username: user.UserName, Password: "Changed1234!", Code: recovery}))
		require.Equal(t, http.StatusOK, w.Code)
		events := log.Events()
		require.Equal(t, []string{"account/passcode", "session/login"}, activitytest.Names(events))
		assert.Equal(t, []string{user.UserUID, user.UserUID, "recovery code used"}, []string{events[0].UserUID, events[0].OwnerUID, events[0].Values["reason"].(string)})
		assert.NotContains(t, events[0].JSON(), recovery)

		r = AuthenticatedRequestWithBody(app, http.MethodPost, path+"/passcode", form.AsJson(form.Passcode{Type: "totp", Password: "Changed1234!"}), userToken)
		require.Equal(t, http.StatusCreated, r.Code)
		log.Events()
		// So does confirming the key with it.
		recovery = entity.FindUserByUID(user.UserUID).Passcode(authn.KeyTOTP).RecoveryCode
		r = AuthenticatedRequestWithBody(app, http.MethodPost, path+"/passcode/confirm", form.AsJson(form.Passcode{Type: "totp", Code: recovery}), userToken)
		require.Equal(t, http.StatusOK, r.Code)
		log.One(activity.ChannelAccount, activity.ActionPasscode)

		r = AuthenticatedRequestWithBody(app, http.MethodPost, path+"/passcode", form.AsJson(form.Passcode{Type: "totp", Password: "Changed1234!"}), userToken)
		require.Equal(t, http.StatusCreated, r.Code)
		log.Events()
		r = AuthenticatedRequestWithBody(app, http.MethodPost, path+"/passcode/deactivate", form.AsJson(form.Passcode{Type: "totp", Password: "Changed1234!"}), userToken)
		require.Equal(t, http.StatusOK, r.Code)
		log.One(activity.ChannelAccount, activity.ActionPasscode)
	})
	t.Run("Deleted", func(t *testing.T) {
		require.NoError(t, entity.FindUserByUID(user.UserUID).Delete())
		deleted := entity.FindUserByUID(user.UserUID)
		frm, formErr := deleted.Form()
		require.NoError(t, formErr)
		frm.UserRole = "guest"
		require.Equal(t, http.StatusOK, AuthenticatedRequestWithBody(app, http.MethodPut, path, form.AsJson(frm), token).Code)
		log.One(activity.ChannelAccount, activity.ActionRole)
	})
}
