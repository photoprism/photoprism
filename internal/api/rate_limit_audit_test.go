package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// TestRateLimitExceeded_Endpoints checks that the first refusal of an endpoint over a limit is audited as a
// warning, and the next one within the interval at debug level.
func TestRateLimitExceeded_Endpoints(t *testing.T) {
	cases := []struct {
		name     string
		register func(router *gin.RouterGroup)
		method   string
		path     string
		body     string
		endpoint string
		setup    func(conf *config.Config)
	}{
		{"OAuthToken", OAuthToken, http.MethodPost, "/api/v1/oauth/token", "grant_type=client_credentials", "oauth2 token", nil},
		{"OAuthRevoke", OAuthRevoke, http.MethodPost, "/api/v1/oauth/revoke", "token=x", "oauth2 revoke", nil},
		{"OAuthAuthorize", OAuthAuthorize, http.MethodGet, "/api/v1/oauth/authorize?client_id=x", "", "oauth2 authorize", nil},
		{"CreateSession", CreateSession, http.MethodPost, "/api/v1/session", `{"username":"admin","password":"wrong"}`, "session", nil},
		{"OAuthConsent", OAuthConsent, http.MethodPost, "/api/v1/oauth/consent", `{}`, "oauth2 consent", func(conf *config.Config) {
			prev := conf.Options().OAuthApps
			conf.Options().OAuthApps = config.OAuthAppsAny
			t.Cleanup(func() { conf.Options().OAuthApps = prev })
		}},
		{"CreateUserPasscode", CreateUserPasscode, http.MethodPost, "/api/v1/users/uqxetse3cy5eo9z2/passcode", `{}`, "passcode", nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, router, conf := NewApiTest()
			testconfig.CleanupTestResetOptionAuthMode(t, conf)
			conf.SetAuthMode(config.AuthModePasswd)

			if tc.setup != nil {
				tc.setup(conf)
			}

			tc.register(router)

			// Every limit the endpoints check is used up for the address of the test requests.
			prevAuth, prevAuthorize, prevLogin := limiter.Auth, limiter.Authorize, limiter.Login
			t.Cleanup(func() { limiter.Auth, limiter.Authorize, limiter.Login = prevAuth, prevAuthorize, prevLogin })

			for _, l := range []**limiter.Limit{&limiter.Auth, &limiter.Authorize, &limiter.Login} {
				*l = limiter.NewLimit(rate.Every(24*time.Hour), 3)
				(*l).ReserveN(header.UnknownIP, 3)
				require.True(t, (*l).Reject(header.UnknownIP))
			}

			hook := captureAuditLog(t)
			event.ResetRateLimitWarnings()
			t.Cleanup(event.ResetRateLimitWarnings)

			for range 2 {
				w := PerformRequestWithBody(app, tc.method, tc.path, tc.body)
				assert.Equal(t, http.StatusTooManyRequests, w.Code)
			}

			var levels []logrus.Level

			for _, entry := range hook.AllEntries() {
				if strings.HasSuffix(entry.Message, tc.endpoint+" › rate limit exceeded") {
					levels = append(levels, entry.Level)
				}
			}

			assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.DebugLevel}, levels)
		})
	}
}
