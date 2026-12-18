package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// badRequestBody returns the response body of AbortBadRequest.
func badRequestBody() string {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	AbortBadRequest(c)
	return w.Body.String()
}

func TestCreateSession_CorsContentType(t *testing.T) {
	testentity.CleanupTestSaveClients(t, "metrics")
	testentity.CleanupTestSaveSessions(t, "client_metrics")
	testentity.CleanupTestUsersClearLoginAt(t, 5)
	const sessionPath = "/api/v1/session"
	const aliceLogin = `{"username": "alice", "password": "Alice123!"}`
	const aliceWrong = `{"username": "alice", "password": "wrong"}`
	const refusedLog = `^audit: \S+ › create session › invalid request › unsupported content type$`

	jsonTypes := []string{header.ContentTypeJson, header.ContentTypeJsonUtf8, "Application/JSON; Charset=UTF-8"}
	otherTypes := []string{"", header.ContentTypeText, "text/plain;charset=UTF-8", "text/plain; a=application/json", "application/json, text/plain", header.ContentTypeForm, header.ContentTypeMultipart, "application/jsonx"}

	t.Run("CorsOriginUnset", func(t *testing.T) {
		// Without a CORS origin, the body is decoded as JSON whatever its content type.
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)
		CreateSession(router)
		setCorsOrigin(t, conf, "")

		for _, contentType := range append(jsonTypes, otherTypes...) {
			r := crossSiteRequest(app, sessionPath, contentType, aliceLogin, "", "")
			assert.Equal(t, http.StatusOK, r.Code, contentType)
			r = crossSiteRequest(app, "/api/v1/sessions", contentType, aliceLogin, "same-origin", "")
			assert.Equal(t, http.StatusOK, r.Code, contentType)
		}
	})
	for _, tc := range []struct{ name, origin string }{{"SpecificOrigin", "https://app.example.com"}, {"AnyOrigin", "*"}} {
		origin := tc.origin
		t.Run(tc.name, func(t *testing.T) {
			app, router, conf := NewApiTest()
			conf.SetAuthMode(config.AuthModePasswd)
			defer conf.SetAuthMode(config.AuthModePublic)
			CreateSession(router)
			setCorsOrigin(t, conf, origin)

			// JSON signs in from apps and scripts, the same origin, and the allowed origin.
			for _, contentType := range jsonTypes {
				r := crossSiteRequest(app, sessionPath, contentType, aliceLogin, "", "")
				assert.Equal(t, http.StatusOK, r.Code, contentType)
				r = crossSiteRequest(app, "/api/v1/sessions", contentType, aliceLogin, "same-origin", "")
				assert.Equal(t, http.StatusOK, r.Code, contentType)
				r = crossSiteRequest(app, sessionPath, contentType, aliceLogin, "cross-site", "https://app.example.com")
				assert.Equal(t, http.StatusOK, r.Code, contentType)
			}

			oldLogin := limiter.Login
			t.Cleanup(func() { limiter.Login = oldLogin })
			limiter.Login = limiter.NewLimit(rate.Every(24*time.Hour), 3)
			hook := captureAuditLog(t)

			// Other content types are refused before the body is read and the credentials are checked.
			noLoginEvent(t, func() {
				for _, contentType := range otherTypes {
					for _, site := range []string{"", "same-origin", "cross-site"} {
						r := crossSiteRequest(app, sessionPath, contentType, aliceLogin, site, "https://app.example.com")
						assert.Equal(t, http.StatusBadRequest, r.Code, contentType)
						assert.Equal(t, badRequestBody(), r.Body.String(), contentType)
					}
				}

				// A body that is not JSON or exceeds the size limit gets the same answer.
				for _, body := range []string{"x", `{"username": "` + strings.Repeat("a", int(MaxSessionRequestBytes)) + `"}`} {
					r := crossSiteRequest(app, sessionPath, header.ContentTypeText, body, "", "")
					assert.Equal(t, http.StatusBadRequest, r.Code)
					assert.Equal(t, badRequestBody(), r.Body.String())
				}

				// The content type is checked before the origin of a cross-site request.
				r := crossSiteRequest(app, sessionPath, header.ContentTypeText, aliceLogin, "cross-site", "https://other.example")
				assert.Equal(t, http.StatusBadRequest, r.Code)
			})

			// Each refusal writes one audit warning.
			entries := hook.AllEntries()
			require.Len(t, entries, len(otherTypes)*3+3)
			for _, entry := range entries {
				assert.Equal(t, logrus.WarnLevel, entry.Level)
				assert.Regexp(t, refusedLog, entry.Message)
			}

			// The refusals are not charged to the sign-in limit: the full burst of failed sign-ins remains.
			for range 3 {
				r := crossSiteRequest(app, sessionPath, header.ContentTypeJson, aliceWrong, "", "")
				assert.Equal(t, http.StatusUnauthorized, r.Code)
			}

			r := crossSiteRequest(app, sessionPath, header.ContentTypeJson, aliceWrong, "", "")
			assert.Equal(t, http.StatusTooManyRequests, r.Code)
		})
	}
	t.Run("PublicMode", func(t *testing.T) {
		// The content type is checked before the public session is returned.
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePublic)
		CreateSession(router)
		setCorsOrigin(t, conf, "*")

		r := crossSiteRequest(app, sessionPath, header.ContentTypeJson, `{}`, "", "")
		assert.Equal(t, http.StatusOK, r.Code)
		r = crossSiteRequest(app, sessionPath, header.ContentTypeText, `{}`, "", "")
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("OAuthTokenForm", func(t *testing.T) {
		// The OAuth token endpoint accepts form-encoded requests with and without a CORS origin.
		app, router, conf := NewApiTest()
		conf.SetAuthMode(config.AuthModePasswd)
		defer conf.SetAuthMode(config.AuthModePublic)
		OAuthToken(router)

		data := url.Values{
			"grant_type":    {authn.GrantClientCredentials.String()},
			"client_id":     {"cs5cpu17n6gj2qo5"},
			"client_secret": {"xcCbOrw6I0vcoXzhnOmXhjpVSyFq0l0e"},
			"scope":         {"metrics"},
		}.Encode()

		for _, origin := range []string{"", "https://app.example.com", "*"} {
			setCorsOrigin(t, conf, origin)
			r := crossSiteRequest(app, "/api/v1/oauth/token", header.ContentTypeForm, data, "", "")
			assert.Equal(t, http.StatusOK, r.Code, origin)
		}
	})
}
