package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// TestSignInFailureResponses pins the status and body clients get when a password check fails.
func TestSignInFailureResponses(t *testing.T) {
	testentity.CleanupTestUsersClearLoginAt(t, 5)
	const sessionBody = `{"code":401,"error":"Invalid credentials","messageId":"Invalid credentials"}`
	const tokenBody = `{"code":44,"error":"invalid credentials","message":"Invalid credentials","messageId":"Invalid credentials"}`

	t.Run("SessionWrongPassword", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateSession(router)

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", `{"username": "alice", "password": "wrong-password-value"}`)

		assert.Equal(t, http.StatusUnauthorized, r.Code)
		assert.Equal(t, sessionBody, r.Body.String())
	})
	t.Run("SessionUnknownUser", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateSession(router)

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", `{"username": "nobody-signs-in", "password": "wrong-password-value"}`)

		assert.Equal(t, http.StatusUnauthorized, r.Code)
		assert.Equal(t, sessionBody, r.Body.String())
	})
	t.Run("TokenConfirmPassword", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		OAuthToken(router)

		data := url.Values{
			"grant_type":  {authn.GrantPassword.String()},
			"client_name": {"AppPasswordAlice"},
			"username":    {"alice"},
			"password":    {"wrong-password-value"},
			"scope":       {"*"},
		}
		req, _ := http.NewRequest(http.MethodPost, "/api/v1/oauth/token", strings.NewReader(data.Encode()))
		req.Header.Add(header.ContentType, header.ContentTypeForm)
		req.Header.Add(header.XAuthToken, sessId)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
		assert.Equal(t, tokenBody, w.Body.String())
	})
}
