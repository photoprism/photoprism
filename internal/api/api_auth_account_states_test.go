package api

import (
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/rnd"
)

const (
	accessTestPassword = "Access-Test-123"
	accessTestMcpInit  = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test-client","version":"1.0"}}}`
)

// accessStates lists the account states in the order the access tests apply them.
var accessStates = []struct {
	name     string
	canLogin bool
	provider authn.ProviderType
}{
	{"Local", true, authn.ProviderLocal},
	{"LoginDisabled", false, authn.ProviderLocal},
	{"ProviderNone", true, authn.ProviderNone},
	{"LocalAgain", true, authn.ProviderLocal},
}

// newAccessTestUser creates a local account with a password, and deletes it with its sessions and clients after
// the test.
func newAccessTestUser(t *testing.T, role string) *entity.User {
	t.Helper()

	u := entity.NewUser()
	u.UserName = "access-" + rnd.Base36(8)
	u.UserRole = role
	u.AuthProvider = authn.ProviderLocal.String()
	u.CanLogin = true
	require.NoError(t, u.Create())
	require.NoError(t, u.SetPassword(accessTestPassword))

	t.Cleanup(func() {
		entity.UnscopedDb().Unscoped().Delete(&entity.Session{}, "user_uid = ?", u.UserUID)
		entity.UnscopedDb().Unscoped().Delete(&entity.Password{}, "uid = ?", u.UserUID)
		entity.UnscopedDb().Unscoped().Delete(&entity.UserDetails{}, "user_uid = ?", u.UserUID)
		entity.UnscopedDb().Unscoped().Delete(&entity.UserSettings{}, "user_uid = ?", u.UserUID)
		entity.UnscopedDb().Unscoped().Delete(u)
		entity.FlushUserSessionCache(u.UserUID)
	})

	require.True(t, u.CanLogIn())

	return u
}

// setAccessState saves the login flag and provider of the state to a freshly loaded copy of the account, without
// the session revocation that the user form and the CLI add.
func setAccessState(t *testing.T, uid string, canLogin bool, provider authn.ProviderType) {
	t.Helper()

	m := entity.FindUserByUID(uid)
	require.NotNil(t, m)
	m.CanLogin = canLogin
	m.SetProvider(provider)
	require.NoError(t, m.Save())
}

// newAccessTestClient registers a client bound to the account and returns it with its secret.
func newAccessTestClient(t *testing.T, u *entity.User, scope string) (*entity.Client, string) {
	t.Helper()

	client, secret := newTokenTestClient(t, scope)
	require.NoError(t, client.SetUser(u).Save())

	return client, secret
}

// accessTestLogin signs in with the password of the account and returns the status and access token.
func accessTestLogin(app *gin.Engine, u *entity.User) (int, string) {
	r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", form.AsJson(form.Login{
		Username: u.UserName,
		Password: accessTestPassword,
	}))

	return r.Code, gjson.Get(r.Body.String(), "access_token").String()
}

// accessTestAppToken connects an app to the account of the session and returns its access token.
func accessTestAppToken(t *testing.T, app *gin.Engine, conf *config.Config, client *entity.Client, authToken string) string {
	t.Helper()

	id := authorizeRequestID(t, app, testAuthorizeQuery(conf, client.ClientUID))
	code := approveRequest(t, app, id, authToken)

	r := postTokenForm(app, "/api/v1/oauth/token", codeTokenForm(client.ClientUID, code), "", "")
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())

	return gjson.Get(r.Body.String(), "access_token").String()
}

// TestAuthAny_AccountAccessStates records which credentials of a local account work with login disabled and
// with provider none, and that each works again once the account is local.
func TestAuthAny_AccountAccessStates(t *testing.T) {
	app, router, conf, appClient := prepareAppTokenTest(t)
	CreateSession(router)

	u := newAccessTestUser(t, acl.RoleAdmin.String())

	loginStatus, loginToken := accessTestLogin(app, u)
	require.Equal(t, http.StatusOK, loginStatus)
	require.NotEmpty(t, loginToken)

	appPassword, err := entity.AddClientSession("REST App", 3600, "photos", authn.GrantPassword, u)
	require.NoError(t, err)
	require.True(t, appPassword.IsApplication())

	cliToken, err := entity.AddClientSession("CLI Token", 3600, "*", authn.GrantCLI, u)
	require.NoError(t, err)
	require.True(t, cliToken.IsApplication())

	client, secret := newAccessTestClient(t, u, "photos")
	r := clientTokenRequest(app, client.ClientUID, secret)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	clientToken := gjson.Get(r.Body.String(), "access_token").String()

	appToken := accessTestAppToken(t, app, conf, appClient, loginToken)

	photos := func(token string) int {
		return AuthenticatedRequest(app, http.MethodGet, "/api/v1/photos?count=1", token).Code
	}

	cases := []struct {
		name    string
		request func() int
		want    [4]int
	}{
		{"LoginSession", func() int { return photos(loginToken) }, [4]int{200, 401, 401, 200}},
		{"PasswordLogin", func() int { code, _ := accessTestLogin(app, u); return code }, [4]int{200, 401, 401, 200}},
		{"AppPassword", func() int { return photos(appPassword.AuthToken()) }, [4]int{200, 403, 403, 200}},
		{"CliToken", func() int { return photos(cliToken.AuthToken()) }, [4]int{200, 403, 403, 200}},
		{"ClientToken", func() int { return photos(clientToken) }, [4]int{200, 200, 403, 200}},
		{"ClientTokenRequest", func() int { return clientTokenRequest(app, client.ClientUID, secret).Code }, [4]int{200, 200, 401, 200}},
		{"AppToken", func() int { return mcpPost(app, accessTestMcpInit, appToken, "").Code }, [4]int{200, 401, 401, 200}},
	}

	for i, state := range accessStates {
		setAccessState(t, u.UserUID, state.canLogin, state.provider)

		for _, tc := range cases {
			assert.Equal(t, tc.want[i], tc.request(), "%s: %s", state.name, tc.name)
		}
	}
}

// TestAuthAny_ProviderKeptAsStored records that an account with a provider the edition does not support or
// know keeps it as stored, cannot sign in with its password, and keeps its sessions, app passwords and clients.
func TestAuthAny_ProviderKeptAsStored(t *testing.T) {
	app, router, _, _ := prepareAppTokenTest(t)
	CreateSession(router)

	for _, tc := range []struct{ name, provider string }{{"Ldap", authn.ProviderLDAP.String()}, {"Unknown", "off"}} {
		t.Run(tc.name, func(t *testing.T) {
			provider := tc.provider
			u := newAccessTestUser(t, acl.RoleAdmin.String())
			appPassword, err := entity.AddClientSession("REST App", 3600, "photos", authn.GrantPassword, u)
			require.NoError(t, err)
			client, secret := newAccessTestClient(t, u, "photos")

			code, loginToken := accessTestLogin(app, u)
			require.Equal(t, http.StatusOK, code)

			setAccessState(t, u.UserUID, true, authn.ProviderType(provider))

			assert.Equal(t, http.StatusOK, AuthenticatedRequest(app, http.MethodGet, "/api/v1/photos?count=1", loginToken).Code)

			code, _ = accessTestLogin(app, u)
			assert.Equal(t, http.StatusUnauthorized, code)
			assert.Equal(t, http.StatusOK, AuthenticatedRequest(app, http.MethodGet, "/api/v1/photos?count=1", appPassword.AuthToken()).Code)

			r := clientTokenRequest(app, client.ClientUID, secret)
			require.Equal(t, http.StatusOK, r.Code, r.Body.String())
			assert.Equal(t, http.StatusOK, AuthenticatedRequest(app, http.MethodGet, "/api/v1/photos?count=1", gjson.Get(r.Body.String(), "access_token").String()).Code)

			assert.Equal(t, provider, entity.FindUserByUID(u.UserUID).AuthProvider)
		})
	}
}

// TestCreateSession_TwoFactorAfterReactivation records that an account with an activated passcode needs it again to
// sign in once its provider returns to one with passcodes.
func TestCreateSession_TwoFactorAfterReactivation(t *testing.T) {
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	CreateSession(router)

	login := func(u *entity.User, code string) (int, string) {
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", form.AsJson(form.Login{Username: u.UserName, Password: accessTestPassword, Code: code}))
		return r.Code, gjson.Get(r.Body.String(), "message").String()
	}

	for _, tc := range []struct {
		name string
		via  authn.ProviderType
	}{{"None", authn.ProviderNone}, {"Unknown", "off"}, {"Oidc", authn.ProviderOIDC}} {
		t.Run(tc.name, func(t *testing.T) {
			u := newAccessTestUser(t, acl.RoleAdmin.String())
			t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(&entity.Passcode{}, "uid = ?", u.UserUID) })

			passcode, err := entity.NewPasscode(u.UserUID, "otpauth://totp/PhotoPrism:"+u.UserName+"?secret=JBSWY3DPEHPK3PXP&issuer=PhotoPrism", rnd.RecoveryCode())
			require.NoError(t, err)
			passcode.VerifiedAt = entity.TimeStamp()
			require.NoError(t, passcode.Create())
			_, err = entity.FindUserByUID(u.UserUID).ActivatePasscode()
			require.NoError(t, err)

			code, message := login(u, "")
			require.Equal(t, http.StatusUnauthorized, code)
			require.Equal(t, i18n.Msg(i18n.ErrPasscodeRequired), message)

			setAccessState(t, u.UserUID, true, tc.via)
			setAccessState(t, u.UserUID, true, authn.ProviderLocal)
			require.Equal(t, authn.Method2FA, entity.FindUserByUID(u.UserUID).Method())

			code, message = login(u, "")
			assert.Equal(t, http.StatusUnauthorized, code)
			assert.Equal(t, i18n.Msg(i18n.ErrPasscodeRequired), message)

			valid, err := passcode.GenerateCode()
			require.NoError(t, err)
			code, _ = login(u, valid)
			assert.Equal(t, http.StatusOK, code)
		})
	}
}

// TestCreateSession_RefusedAccountBody checks that signing in to an account that may not sign in, or to an unknown
// account, gets the same status and body as a wrong password.
func TestCreateSession_RefusedAccountBody(t *testing.T) {
	app, router, conf := NewApiTest()
	mode := conf.AuthMode()
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(mode) })
	CreateSession(router)

	login := func(name, password string) (int, string) {
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", form.AsJson(form.Login{Username: name, Password: password}))
		return r.Code, r.Body.String()
	}

	wrong := newAccessTestUser(t, acl.RoleAdmin.String())
	wrongCode, wrongBody := login(wrong.UserName, accessTestPassword+"x")
	require.Equal(t, http.StatusUnauthorized, wrongCode)
	require.Equal(t, i18n.Msg(i18n.ErrInvalidCredentials), gjson.Get(wrongBody, "error").String(), wrongBody)

	t.Run("UnknownAccount", func(t *testing.T) {
		code, body := login("unknown-"+rnd.Base36(8), accessTestPassword)
		assert.Equal(t, wrongCode, code)
		assert.JSONEq(t, wrongBody, body)
	})
	t.Run("TwoFactorLoginDisabled", func(t *testing.T) {
		u := newAccessTestUser(t, acl.RoleAdmin.String())
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(&entity.Passcode{}, "uid = ?", u.UserUID) })

		passcode, err := entity.NewPasscode(u.UserUID, "otpauth://totp/PhotoPrism:"+u.UserName+"?secret=JBSWY3DPEHPK3PXP&issuer=PhotoPrism", rnd.RecoveryCode())
		require.NoError(t, err)
		passcode.VerifiedAt = entity.TimeStamp()
		require.NoError(t, passcode.Create())
		_, err = entity.FindUserByUID(u.UserUID).ActivatePasscode()
		require.NoError(t, err)
		setAccessState(t, u.UserUID, false, authn.ProviderLocal)

		code, body := login(u.UserName, accessTestPassword)
		assert.Equal(t, wrongCode, code)
		assert.JSONEq(t, wrongBody, body)
	})

	for _, state := range accessStates[1:3] {
		t.Run(state.name, func(t *testing.T) {
			u := newAccessTestUser(t, acl.RoleAdmin.String())
			setAccessState(t, u.UserUID, state.canLogin, state.provider)

			code, body := login(u.UserName, accessTestPassword)
			assert.Equal(t, wrongCode, code)
			assert.JSONEq(t, wrongBody, body)
		})
	}
}
