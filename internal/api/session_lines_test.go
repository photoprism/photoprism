package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/log/dummy"
)

// captureSessionLines makes the audit logger the dummy logger, as in the Community Edition, and returns a function
// that lists the audit lines the system log printed since, each prefixed with its level.
func captureSessionLines(t *testing.T) func() []string {
	t.Helper()

	origAudit, origSystem := event.AuditLog, event.SystemLog
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.InfoLevel)
	event.AuditLog, event.SystemLog = dummy.NewLogger(), logger
	t.Cleanup(func() { event.AuditLog, event.SystemLog = origAudit, origSystem })

	return func() (lines []string) {
		for _, e := range hook.AllEntries() {
			if strings.HasPrefix(e.Message, event.AuditPrefix) {
				lines = append(lines, e.Level.String()+" "+e.Message)
			}
		}

		return lines
	}
}

// hasLine checks that exactly one line was printed, at the level, and that it ends with suffix.
func hasLine(t *testing.T, lines []string, level, suffix string) {
	t.Helper()

	if assert.Len(t, lines, 1, "lines: %v", lines) {
		assert.True(t, strings.HasPrefix(lines[0], level+" audit: "), lines[0])
		assert.True(t, strings.HasSuffix(lines[0], suffix), lines[0])
	}
}

func TestSessionLines(t *testing.T) {
	testentity.CleanupTestUsersClearLoginAt(t, 5)
	testentity.CleanupTestSaveClients(t, "metrics")
	testentity.CleanupTestSaveSessions(t, "client_metrics")
	t.Run("Logout", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		DeleteSession(router)

		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		lines := captureSessionLines(t)

		r := AuthenticatedRequest(app, http.MethodDelete, "/api/v1/session", sessId)
		assert.Equal(t, http.StatusOK, r.Code)
		hasLine(t, lines(), "info", " › logout as 'alice' › succeeded")
		assert.NotContains(t, lines()[0], sessId)
	})
	t.Run("ClientCredentials", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)
		cleanupMetrics(t)

		OAuthToken(router)

		// token requests a client credentials token with the secret and returns the status and the lines.
		token := func(secret string) (int, []string) {
			lines := captureSessionLines(t)
			data := url.Values{
				"grant_type":    {authn.GrantClientCredentials.String()},
				"client_id":     {"cs5cpu17n6gj2qo5"},
				"client_secret": {secret},
				"scope":         {"metrics"},
			}
			req, _ := http.NewRequest(http.MethodPost, "/api/v1/oauth/token", strings.NewReader(data.Encode()))
			req.Header.Add(header.ContentType, header.ContentTypeForm)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
			return w.Code, lines()
		}

		code, lines := token("xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0X")
		assert.Equal(t, http.StatusUnauthorized, code)
		hasLine(t, lines, "warning", " › oauth2 › login as 'cs5cpu17n6gj2qo5' › client credentials › invalid client secret")
		assert.NotContains(t, strings.Join(lines, " "), "xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0X")

		code, lines = token("xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0e")
		assert.Equal(t, http.StatusOK, code)
		hasLine(t, lines, "info", " › oauth2 › login as 'cs5cpu17n6gj2qo5' › client credentials › created")
	})
	t.Run("ClientCredentialsInvalidID", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		OAuthToken(router)
		lines := captureSessionLines(t)

		data := url.Values{
			"grant_type":    {authn.GrantClientCredentials.String()},
			"client_id":     {"cs5cpu17n6gj2qzz"},
			"client_secret": {"xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0e"},
		}
		req, _ := http.NewRequest(http.MethodPost, "/api/v1/oauth/token", strings.NewReader(data.Encode()))
		req.Header.Add(header.ContentType, header.ContentTypeForm)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		assert.Equal(t, http.StatusUnauthorized, w.Code)
		hasLine(t, lines(), "warning", " › oauth2 › login as 'cs5cpu17n6gj2qzz' › client credentials › invalid client id")
	})
	t.Run("PasswordGrantNoClientLine", func(t *testing.T) {
		// An app password created with the password grant writes no client credentials line.
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		OAuthToken(router)
		lines := captureSessionLines(t)

		data := url.Values{
			"grant_type":  {authn.GrantPassword.String()},
			"client_name": {"AppPasswordAlice"},
			"username":    {"alice"},
			"password":    {"Alice123!"},
			"scope":       {"*"},
		}
		req, _ := http.NewRequest(http.MethodPost, "/api/v1/oauth/token", strings.NewReader(data.Encode()))
		req.Header.Add(header.ContentType, header.ContentTypeForm)
		req.Header.Add(header.XAuthToken, sessId)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Empty(t, lines())
	})
	t.Run("ConfirmPasswordAppToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		OAuthToken(router)
		lines := captureSessionLines(t)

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
		hasLine(t, lines(), "warning", " › confirm password as 'alice' › invalid credentials")
		assert.NotContains(t, lines()[0], "wrong-password-value")
	})
	t.Run("ConfirmPasswordChange", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		UpdateUserPassword(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		lines := captureSessionLines(t)

		body, err := json.Marshal(form.ChangePassword{OldPassword: "wrong-password-value", NewPassword: "aliceinwonderland"})
		require.NoError(t, err)
		r := AuthenticatedRequestWithBody(app, http.MethodPut, "/api/v1/users/uqxetse3cy5eo9z2/password", string(body), sessId)

		assert.Equal(t, http.StatusBadRequest, r.Code)
		hasLine(t, lines(), "warning", " › confirm password as 'alice' › invalid password")
	})
	t.Run("ConfirmPasswordPasscode", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		CreateUserPasscode(router)
		sessId := AuthenticateUser(t, app, router, "alice", "Alice123!")
		lines := captureSessionLines(t)

		body, err := json.Marshal(form.Passcode{Type: "totp", Password: "wrong-password-value"}) //nolint:gosec // test form
		require.NoError(t, err)
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/users/uqxetse3cy5eo9z2/passcode", string(body), sessId)

		assert.Equal(t, http.StatusForbidden, r.Code)
		hasLine(t, lines(), "warning", " › confirm password as 'alice' › invalid password")
	})
}
