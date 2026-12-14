package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// Client fixture reserved for tests that mint a token and then use it, so that token creation
// elsewhere in the package cannot consume its token budget.
const isolatedClientID = "cs5cpu17n6gj2rvk"
const isolatedClientSecret = "aQw7tPz2LkNv9XrBeCdH4FsMgJyU1Two" // #nosec G101 test fixture secret

// dropIsolatedClientSessions removes the sessions these tests create, so each subtest starts
// from the same state regardless of how many ran before it.
func dropIsolatedClientSessions(t *testing.T) {
	t.Cleanup(func() {
		if client := entity.FindClientByUID(isolatedClientID); client != nil {
			if _, err := client.DeleteSessions(); err != nil {
				t.Error(err)
			}
		}
	})
}

func TestOAuthRevoke(t *testing.T) {
	const tokenPath = "/api/v1/oauth/token" // #nosec G101 test constant, not a credential
	const revokePath = "/api/v1/oauth/revoke"

	t.Run("ClientSuccessToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)
		dropIsolatedClientSessions(t)
		t.Cleanup(func() { require.NoError(t, entity.UnscopedDb().Save(entity.ClientFixtures.Pointer("isolated")).Error) })

		OAuthToken(router)
		OAuthRevoke(router)

		data := url.Values{
			"grant_type":    {"client_credentials"},
			"client_id":     {isolatedClientID},
			"client_secret": {isolatedClientSecret},
			"scope":         {"metrics"},
		}

		createToken, _ := http.NewRequest("POST", tokenPath, strings.NewReader(data.Encode()))
		createToken.Header.Add(header.ContentType, header.ContentTypeForm)

		createResp := httptest.NewRecorder()
		app.ServeHTTP(createResp, createToken)

		t.Logf("Header: %s", createResp.Header())
		t.Logf("BODY: %s", createResp.Body.String())
		assert.Equal(t, http.StatusOK, createResp.Code)
		authToken := gjson.Get(createResp.Body.String(), "access_token").String()

		revokeToken, _ := http.NewRequest("POST", revokePath, nil)
		revokeToken.Header.Add(header.XAuthToken, authToken)

		revokeResp := httptest.NewRecorder()
		app.ServeHTTP(revokeResp, revokeToken)

		t.Logf("Header: %s", revokeResp.Header())
		t.Logf("BODY: %s", revokeResp.Body.String())
		assert.Equal(t, http.StatusOK, revokeResp.Code)
	})
	t.Run("FormDataAccessToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)
		dropIsolatedClientSessions(t)
		t.Cleanup(func() { require.NoError(t, entity.UnscopedDb().Save(entity.ClientFixtures.Pointer("isolated")).Error) })

		OAuthToken(router)
		OAuthRevoke(router)

		createData := url.Values{
			"grant_type":    {"client_credentials"},
			"client_id":     {isolatedClientID},
			"client_secret": {isolatedClientSecret},
			"scope":         {"metrics"},
		}

		createToken, _ := http.NewRequest("POST", tokenPath, strings.NewReader(createData.Encode()))
		createToken.Header.Add(header.ContentType, header.ContentTypeForm)

		createResp := httptest.NewRecorder()
		app.ServeHTTP(createResp, createToken)

		t.Logf("Header: %s", createResp.Header())
		t.Logf("BODY: %s", createResp.Body.String())
		assert.Equal(t, http.StatusOK, createResp.Code)
		authToken := gjson.Get(createResp.Body.String(), "access_token").String()

		revokeData := url.Values{
			"token":           {authToken},
			"token_type_hint": {form.AccessToken},
		}

		revokeToken, _ := http.NewRequest("POST", revokePath, strings.NewReader(revokeData.Encode()))
		revokeToken.Header.Add(header.ContentType, header.ContentTypeForm)

		revokeResp := httptest.NewRecorder()
		app.ServeHTTP(revokeResp, revokeToken)

		t.Logf("Header: %s", revokeResp.Header())
		t.Logf("BODY: %s", revokeResp.Body.String())
		assert.Equal(t, http.StatusOK, revokeResp.Code)
	})
	t.Run("FormDataSessionId", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)
		dropIsolatedClientSessions(t)
		t.Cleanup(func() { require.NoError(t, entity.UnscopedDb().Save(entity.ClientFixtures.Pointer("isolated")).Error) })

		OAuthToken(router)
		OAuthRevoke(router)

		createData := url.Values{
			"grant_type":    {"client_credentials"},
			"client_id":     {isolatedClientID},
			"client_secret": {isolatedClientSecret},
			"scope":         {"metrics"},
		}

		createToken, _ := http.NewRequest("POST", tokenPath, strings.NewReader(createData.Encode()))
		createToken.Header.Add(header.ContentType, header.ContentTypeForm)

		createResp := httptest.NewRecorder()
		app.ServeHTTP(createResp, createToken)

		t.Logf("Header: %s", createResp.Header())
		t.Logf("BODY: %s", createResp.Body.String())
		assert.Equal(t, http.StatusOK, createResp.Code)
		sessId := gjson.Get(createResp.Body.String(), "session_id").String()

		revokeData := url.Values{
			"token":           {sessId},
			"token_type_hint": {form.SessionID},
		}

		revokeToken, _ := http.NewRequest("POST", revokePath, strings.NewReader(revokeData.Encode()))
		revokeToken.Header.Add(header.ContentType, header.ContentTypeForm)

		revokeResp := httptest.NewRecorder()
		app.ServeHTTP(revokeResp, revokeToken)

		t.Logf("Header: %s", revokeResp.Header())
		t.Logf("BODY: %s", revokeResp.Body.String())
		assert.Equal(t, http.StatusForbidden, revokeResp.Code)
	})
	t.Run("FormDataRefId", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)
		dropIsolatedClientSessions(t)
		t.Cleanup(func() { require.NoError(t, entity.UnscopedDb().Save(entity.ClientFixtures.Pointer("isolated")).Error) })

		OAuthToken(router)
		OAuthRevoke(router)

		createData := url.Values{
			"grant_type":    {"client_credentials"},
			"client_id":     {isolatedClientID},
			"client_secret": {isolatedClientSecret},
			"scope":         {"metrics"},
		}

		createToken, _ := http.NewRequest("POST", tokenPath, strings.NewReader(createData.Encode()))
		createToken.Header.Add(header.ContentType, header.ContentTypeForm)

		createResp := httptest.NewRecorder()
		app.ServeHTTP(createResp, createToken)

		t.Logf("Header: %s", createResp.Header())
		t.Logf("BODY: %s", createResp.Body.String())
		assert.Equal(t, http.StatusOK, createResp.Code)
		sessId := gjson.Get(createResp.Body.String(), "session_id").String()

		revokeData := url.Values{
			"token":           {rnd.RefID(sessId)},
			"token_type_hint": {form.RefID},
		}

		revokeToken, _ := http.NewRequest("POST", revokePath, strings.NewReader(revokeData.Encode()))
		revokeToken.Header.Add(header.ContentType, header.ContentTypeForm)

		revokeResp := httptest.NewRecorder()
		app.ServeHTTP(revokeResp, revokeToken)

		t.Logf("Header: %s", revokeResp.Header())
		t.Logf("BODY: %s", revokeResp.Body.String())
		assert.Equal(t, http.StatusForbidden, revokeResp.Code)
	})
	t.Run("WrongTokenTypeHint", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)
		dropIsolatedClientSessions(t)
		t.Cleanup(func() { require.NoError(t, entity.UnscopedDb().Save(entity.ClientFixtures.Pointer("isolated")).Error) })

		OAuthToken(router)
		OAuthRevoke(router)

		createData := url.Values{
			"grant_type":    {"client_credentials"},
			"client_id":     {isolatedClientID},
			"client_secret": {isolatedClientSecret},
			"scope":         {"metrics"},
		}

		createToken, _ := http.NewRequest("POST", tokenPath, strings.NewReader(createData.Encode()))
		createToken.Header.Add(header.ContentType, header.ContentTypeForm)

		createResp := httptest.NewRecorder()
		app.ServeHTTP(createResp, createToken)

		t.Logf("Header: %s", createResp.Header())
		t.Logf("BODY: %s", createResp.Body.String())
		assert.Equal(t, http.StatusOK, createResp.Code)
		authToken := gjson.Get(createResp.Body.String(), "access_token").String()

		revokeData := url.Values{
			"token":           {authToken},
			"token_type_hint": {form.SessionID},
		}

		revokeToken, _ := http.NewRequest("POST", revokePath, strings.NewReader(revokeData.Encode()))
		revokeToken.Header.Add(header.ContentType, header.ContentTypeForm)

		revokeResp := httptest.NewRecorder()
		app.ServeHTTP(revokeResp, revokeToken)

		// A hint that does not match the token is ignored, so the access token is revoked.
		t.Logf("Header: %s", revokeResp.Header())
		t.Logf("BODY: %s", revokeResp.Body.String())
		assert.Equal(t, http.StatusOK, revokeResp.Code)
		_, err := entity.FindSession(rnd.SessionID(authToken))
		assert.Error(t, err)
	})
	t.Run("PublicMode", func(t *testing.T) {
		app, router, _ := NewApiTest()

		OAuthRevoke(router)
		t.Cleanup(func() { require.NoError(t, entity.UnscopedDb().Save(entity.UserFixtures.Pointer("alice")).Error) })

		sess := entity.SessionFixtures.Get("alice_token")

		revokeToken, _ := http.NewRequest("POST", revokePath, nil)
		revokeToken.Header.Add(header.XAuthToken, sess.AuthToken())

		revokeResp := httptest.NewRecorder()
		app.ServeHTTP(revokeResp, revokeToken)

		t.Logf("Header: %s", revokeResp.Header())
		t.Logf("BODY: %s", revokeResp.Body.String())
		assert.Equal(t, http.StatusForbidden, revokeResp.Code)
	})
	t.Run("UserSuccessToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)

		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Save(entity.ClientFixtures.Pointer("alice")).Error)
			require.NoError(t, entity.UnscopedDb().Save(entity.UserFixtures.Pointer("alice")).Error)
		})

		OAuthToken(router)
		OAuthRevoke(router)

		data := url.Values{
			"grant_type":  {"password"},
			"client_name": {"AppPasswordAlice"},
			"username":    {"alice"},
			"password":    {"Alice123!"},
			"scope":       {"metrics"},
		}

		createToken, _ := http.NewRequest("POST", tokenPath, strings.NewReader(data.Encode()))
		createToken.Header.Add(header.ContentType, header.ContentTypeForm)
		createToken.Header.Add(header.XAuthToken, sessId)

		createResp := httptest.NewRecorder()
		app.ServeHTTP(createResp, createToken)

		t.Logf("Header: %s", createResp.Header())
		t.Logf("BODY: %s", createResp.Body.String())
		assert.Equal(t, http.StatusOK, createResp.Code)
		authToken := gjson.Get(createResp.Body.String(), "access_token").String()

		revokeToken, _ := http.NewRequest("POST", revokePath, nil)
		revokeToken.Header.Add(header.XAuthToken, authToken)
		createToken.Header.Add(header.XAuthToken, sessId)

		revokeResp := httptest.NewRecorder()
		app.ServeHTTP(revokeResp, revokeToken)

		t.Logf("Header: %s", revokeResp.Header())
		t.Logf("BODY: %s", revokeResp.Body.String())
		assert.Equal(t, http.StatusOK, revokeResp.Code)
	})
}

func TestRevokeActor(t *testing.T) {
	t.Run("Client", func(t *testing.T) {
		s := entity.SessionFixtures.Pointer("client_metrics")
		role, actor := revokeActor(s)
		assert.Equal(t, s.GetClientRole(), role)
		assert.Equal(t, "client "+clean.LogQuote(s.GetClientInfo()), actor)
	})
	t.Run("ClientWithAccount", func(t *testing.T) {
		s := entity.SessionFixtures.Pointer("alice_token")
		role, actor := revokeActor(s)
		assert.Equal(t, s.GetClientRole(), role)
		assert.Equal(t, "client "+clean.LogQuote(s.GetClientInfo()), actor)
	})
	t.Run("User", func(t *testing.T) {
		role, actor := revokeActor(entity.SessionFixtures.Pointer("alice"))
		assert.Equal(t, acl.RoleAdmin, role)
		assert.Equal(t, "user 'alice'", actor)
	})
	t.Run("Unknown", func(t *testing.T) {
		role, actor := revokeActor(entity.NewSession(3600, 0))
		assert.Equal(t, acl.RoleNone, role)
		assert.Equal(t, "unknown "+acl.RoleNone.String(), actor)
	})
}
