package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/authn"
)

// TestPublicModeRefusals checks that each endpoint refusing requests in public mode audits the first refusal as a
// warning and the next one within the interval at debug level, with a throttle of its own.
func TestPublicModeRefusals(t *testing.T) {
	app, router, conf := NewApiTest()
	require.True(t, conf.Public())

	OAuthAuthorize(router)
	OAuthToken(router)
	OAuthRevoke(router)
	OAuthUserinfo(router)
	OAuthLogout(router)
	OAuthConsentApprove(router)
	OIDCLogin(router)
	OIDCRedirect(router)

	audit := captureAuditLog(t)
	event.ResetRateLimitWarnings()
	t.Cleanup(event.ResetRateLimitWarnings)

	for _, r := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/oauth/authorize"},
		{http.MethodPost, "/api/v1/oauth/token"},
		{http.MethodPost, "/api/v1/oauth/revoke"},
		{http.MethodGet, "/api/v1/oauth/userinfo"},
		{http.MethodGet, "/api/v1/oauth/logout"},
		{http.MethodPost, "/api/v1/oauth/consent/approve"},
		{http.MethodGet, "/api/v1/oidc/login"},
		{http.MethodGet, "/api/v1/oidc/redirect"},
	} {
		audit.Reset()

		for i := 0; i < 2; i++ {
			PerformRequest(app, r.method, r.path)
		}

		var levels []logrus.Level

		for _, e := range audit.AllEntries() {
			if strings.Contains(e.Message, authn.ErrDisabledInPublicMode.Error()) {
				levels = append(levels, e.Level)
			}
		}

		assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.DebugLevel}, levels, "%s %s", r.method, r.path)
	}
}
