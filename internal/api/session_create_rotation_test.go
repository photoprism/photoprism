package api

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/time/unix"
)

// TestCreateSession_Rotation checks which session a sign-in with credentials continues, and that a continued
// session gets a new token and ID.
func TestCreateSession_Rotation(t *testing.T) {
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	CreateSession(router)
	GetSession(router)

	const password = "Rotate123!"
	const shareUID = "as6sg6bxpogaaba8"
	shareToken := entity.LinkFixtures["1jxf3jfn2k"].LinkToken
	testentity.CleanupTestSaveLinks(t, "1jxf3jfn2k")

	// newAccount creates an account that signs in with password.
	newAccount := func(t *testing.T) *entity.User {
		m := newUpdateTestUser(t, acl.RoleAdmin, false)
		require.NoError(t, entity.Db().Model(m).UpdateColumn("auth_method", "").Error)
		require.NoError(t, m.SetPassword(password))
		return m
	}

	// signIn posts the login form with the token in the header, if any, and returns the response.
	signIn := func(frm form.Login, token string) (int, string) {
		if token == "" {
			r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", form.AsJson(frm))
			return r.Code, r.Body.String()
		}

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/session", form.AsJson(frm), token)
		return r.Code, r.Body.String()
	}

	// tokenStatus returns the status of a session request with the token.
	tokenStatus := func(token string) int {
		return AuthenticatedRequest(app, http.MethodGet, "/api/v1/session", token).Code
	}

	// newVisitorToken returns the token of a new share link visitor session.
	newVisitorToken := func(t *testing.T) string {
		code, body := signIn(form.Login{Token: shareToken}, "")
		require.Equal(t, http.StatusOK, code, body)
		token := gjson.Get(body, "access_token").String()
		require.NotEmpty(t, token)
		t.Cleanup(func() {
			if s, err := entity.FindSession(rnd.SessionID(token)); err == nil {
				_ = s.Delete()
			}
		})
		return token
	}

	t.Run("VisitorSignsIn", func(t *testing.T) {
		m := newAccount(t)
		visitor := newVisitorToken(t)

		code, body := signIn(form.Login{Username: m.UserName, Password: password}, visitor)
		require.Equal(t, http.StatusOK, code, body)
		token := gjson.Get(body, "access_token").String()
		require.NotEmpty(t, token)

		assert.NotEqual(t, visitor, token)
		assert.Equal(t, rnd.SessionID(token), gjson.Get(body, "session_id").String())
		assert.Equal(t, http.StatusUnauthorized, tokenStatus(visitor))
		assert.Equal(t, http.StatusOK, tokenStatus(token))

		sess, err := entity.FindSession(rnd.SessionID(token))
		require.NoError(t, err)
		assert.Equal(t, m.UserUID, sess.UserUID)
		assert.True(t, sess.GetData().HasShare(shareUID))
	})
	t.Run("VisitorInvalidPassword", func(t *testing.T) {
		m := newAccount(t)
		visitor := newVisitorToken(t)

		code, _ := signIn(form.Login{Username: m.UserName, Password: "wrong-password"}, visitor)
		assert.Equal(t, http.StatusUnauthorized, code)
		assert.Equal(t, http.StatusOK, tokenStatus(visitor))

		sess, err := entity.FindSession(rnd.SessionID(visitor))
		require.NoError(t, err)
		assert.True(t, sess.IsVisitor())
		assert.True(t, sess.HasShare(shareUID))
	})
	t.Run("AccountSignsInAgain", func(t *testing.T) {
		m := newAccount(t)

		code, body := signIn(form.Login{Username: m.UserName, Password: password}, "")
		require.Equal(t, http.StatusOK, code, body)
		first := gjson.Get(body, "access_token").String()

		code, body = signIn(form.Login{Username: m.UserName, Password: password}, first)
		require.Equal(t, http.StatusOK, code, body)
		second := gjson.Get(body, "access_token").String()

		assert.NotEqual(t, first, second)
		assert.Equal(t, http.StatusUnauthorized, tokenStatus(first))
		assert.Equal(t, http.StatusOK, tokenStatus(second))
	})
	t.Run("ClientSession", func(t *testing.T) {
		// A sign-in with a client token starts a new session and leaves the client session as it is.
		m := newAccount(t)
		client := newUpdateTestClientSession(t, acl.RoleClient, nil, "*")
		clientToken := client.AuthToken()

		code, body := signIn(form.Login{Username: m.UserName, Password: password}, clientToken)
		require.Equal(t, http.StatusOK, code, body)
		token := gjson.Get(body, "access_token").String()
		require.NotEqual(t, clientToken, token)
		t.Cleanup(func() {
			if s, err := entity.FindSession(rnd.SessionID(token)); err == nil {
				_ = s.Delete()
			}
		})

		sess, err := entity.FindSession(rnd.SessionID(token))
		require.NoError(t, err)
		assert.Equal(t, m.UserUID, sess.UserUID)
		assert.Empty(t, sess.ClientUID)
		assert.False(t, sess.IsClient())

		stored, err := entity.FindSession(client.ID)
		require.NoError(t, err)
		assert.Equal(t, client.ClientUID, stored.ClientUID)
		assert.True(t, stored.NoUser())
	})
	t.Run("ClientRedeemsShareToken", func(t *testing.T) {
		// A share token without credentials continues the client session and redeems the share for its account.
		owner, client := newOwnedClientSession(t, "*")
		t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.UserShare{}, "user_uid = ?", owner.UserUID) })

		code, body := signIn(form.Login{Token: shareToken}, client.AuthToken())
		require.Equal(t, http.StatusOK, code, body)
		assert.Equal(t, client.ID, gjson.Get(body, "session_id").String())
		assert.Equal(t, http.StatusOK, tokenStatus(client.AuthToken()))

		var shares int64
		require.NoError(t, entity.UnscopedDb().Model(&entity.UserShare{}).Where("user_uid = ? AND share_uid = ?", owner.UserUID, shareUID).Count(&shares).Error)
		assert.Equal(t, int64(1), shares)
	})
	t.Run("VisitorSignsInWithPasscode", func(t *testing.T) {
		testentity.CleanupTestSaveUsers(t, "2fa")
		testentity.CleanupTestSavePasscodes(t, "2fa")
		// The first request asks for the passcode and keeps the session; the second one rotates it.
		visitor := newVisitorToken(t)

		code, body := signIn(form.Login{Username: "2fa", Password: "2fa-123!"}, visitor)
		require.Equal(t, http.StatusUnauthorized, code, body)
		assert.Equal(t, int64(32), gjson.Get(body, "code").Int())
		assert.Equal(t, http.StatusOK, tokenStatus(visitor))

		passcode, err := entity.PasscodeFixture2FA.GenerateCode()
		require.NoError(t, err)

		code, body = signIn(form.Login{Username: "2fa", Password: "2fa-123!", Code: passcode}, visitor)
		require.Equal(t, http.StatusOK, code, body)
		token := gjson.Get(body, "access_token").String()
		t.Cleanup(func() {
			if s, findErr := entity.FindSession(rnd.SessionID(token)); findErr == nil {
				_ = s.Delete()
			}
		})

		assert.NotEqual(t, visitor, token)
		assert.Equal(t, http.StatusUnauthorized, tokenStatus(visitor))
		assert.Equal(t, http.StatusOK, tokenStatus(token))
	})
	t.Run("AppPasswordAsBearerAndPassword", func(t *testing.T) {
		// Signing in with an app password as the password derives a new session and keeps the app password.
		m := newAccount(t)
		appSess, err := entity.AddClientSession("Rotation Test App", unix.Day, "*", authn.GrantPassword, m)
		require.NoError(t, err)
		t.Cleanup(func() { _ = appSess.Delete() })
		appToken := appSess.AuthToken()

		code, body := signIn(form.Login{Username: m.UserName, Password: appToken}, appToken)
		require.Equal(t, http.StatusOK, code, body)
		token := gjson.Get(body, "access_token").String()
		require.NotEqual(t, appToken, token)
		t.Cleanup(func() {
			if s, findErr := entity.FindSession(rnd.SessionID(token)); findErr == nil {
				_ = s.Delete()
			}
		})

		sess, err := entity.FindSession(rnd.SessionID(token))
		require.NoError(t, err)
		assert.Equal(t, appSess.ID, sess.AuthID)
		assert.True(t, sess.IsApplication())
		assert.Equal(t, http.StatusOK, tokenStatus(appToken))
	})
}
