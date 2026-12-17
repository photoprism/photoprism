package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestOAuthConsentRequest_HeaderToken(t *testing.T) {
	testentity.CleanupTestUsersClearLoginAt(t, 1)
	app, router, _, _ := prepareAppFlowTest(t, "mcp")
	hook := captureAuditLog(t)
	body := `{"request":"0123456789abcdef0123456789abcdef0123456789abcdef"}`

	// refusals returns the levels of the audit entries for a header token without a session.
	refusals := func() (result []logrus.Level) {
		for _, e := range hook.AllEntries() {
			if strings.Contains(e.Message, "no active session for header token") {
				result = append(result, e.Level)
			}
		}

		return result
	}

	t.Run("WithoutSession", func(t *testing.T) {
		hook.Reset()
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/oauth/consent", body, rnd.AuthToken())
		assert.Equal(t, http.StatusUnauthorized, r.Code)
		assert.Equal(t, []logrus.Level{logrus.WarnLevel}, refusals())
		assert.Contains(t, hook.LastEntry().Message, "oauth2 › view consent › no active session for header token › denied")
	})
	t.Run("Malformed", func(t *testing.T) {
		hook.Reset()
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/oauth/consent/approve", body, "not-a-token")
		assert.Equal(t, http.StatusUnauthorized, r.Code)
		assert.Empty(t, refusals())
	})
	t.Run("Missing", func(t *testing.T) {
		hook.Reset()
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/oauth/consent/deny", body)
		assert.Equal(t, http.StatusUnauthorized, r.Code)
		assert.Empty(t, refusals())
	})
	t.Run("BoundedByLimit", func(t *testing.T) {
		origAuth := limiter.Auth
		limiter.Auth = limiter.NewLimit(rate.Every(24*time.Hour), 3)
		t.Cleanup(func() { limiter.Auth = origAuth })

		hook.Reset()

		for range 5 {
			AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/oauth/consent", body, rnd.AuthToken())
		}

		assert.Len(t, refusals(), 3)
	})
	t.Run("ValidSession", func(t *testing.T) {
		authToken := AuthenticateAdmin(t, app, router)
		hook.Reset()
		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/oauth/consent", body, authToken)
		assert.Equal(t, http.StatusNotFound, r.Code)
		assert.Empty(t, refusals())
	})
}
