package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/auth/tokens"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestDownload_AuthLimit checks the answer to download requests with a header token.
func TestDownload_AuthLimit(t *testing.T) {
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetOptionAuthMode(t, conf)
	conf.SetAuthMode(config.AuthModePasswd)
	GetDownload(router)
	DownloadAlbum(router)
	GetPhotoDownload(router)
	ZipDownload(router)

	origLimit := limiter.Auth
	t.Cleanup(func() { limiter.Auth = origLimit })
	limiter.Auth = limiter.NewLimit(rate.Every(24*time.Hour), 1)

	exhaust := func(clientIp string) {
		for !limiter.Auth.Reject(clientIp) {
			limiter.Auth.Reserve(clientIp)
		}
	}

	request := func(clientIp, path string) *httptest.ResponseRecorder {
		req, _ := http.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = clientIp + ":1234"
		header.SetAuthorization(req, rnd.AuthToken())
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		return w
	}

	routes := []string{
		"/api/v1/dl/3cad9168fa6acc5c5c2965ddf6ec465ca42fd818",
		"/api/v1/albums/" + entity.AlbumFixtures.Get("christmas2030").AlbumUID + "/dl",
		"/api/v1/photos/" + entity.PhotoFixtures.Get("Photo01").PhotoUID + "/dl",
		"/api/v1/zip/zzLimitTest.zip",
	}

	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("photo_id = ?", entity.PhotoFixtures.Get("Photo01").ID).UpdateColumn("file_missing", false).Error)
	})

	t.Run("OverLimit", func(t *testing.T) {
		exhaust("198.51.100.81")
		for _, path := range routes {
			assert.Equal(t, http.StatusTooManyRequests, request("198.51.100.81", path).Code, path)
		}
	})
	t.Run("UnderLimit", func(t *testing.T) {
		for _, path := range routes {
			assert.Equal(t, http.StatusForbidden, request("198.51.100.83", path).Code, path)
		}
	})
	t.Run("OverLimitWithCoarseToken", func(t *testing.T) {
		// A download token still authorizes the request, as it is not checked against the limit.
		exhaust("198.51.100.82")
		prev := tokens.CoarseDownload
		tokens.CoarseDownload = "zzCoarseDownloadTestToken"
		t.Cleanup(func() { tokens.CoarseDownload = prev })
		r := request("198.51.100.82", routes[0]+"?t="+tokens.CoarseDownload)
		assert.NotEqual(t, http.StatusTooManyRequests, r.Code)
		assert.NotEqual(t, http.StatusForbidden, r.Code)
	})
	t.Run("OverLimitWithSignedToken", func(t *testing.T) {
		exhaust("198.51.100.84")
		signed := tokens.SignDownload(entity.SessionFixtures.Pointer("alice").ID)
		require.NotEmpty(t, signed)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Model(&entity.Session{}).Where("id = ?", entity.SessionFixtures.Get("alice").ID).UpdateColumn("last_active", 0).Error)
		})
		hook := captureAuditLog(t)
		event.ResetRateLimitWarnings()
		t.Cleanup(event.ResetRateLimitWarnings)
		r := request("198.51.100.84", routes[0]+"?t="+signed)
		assert.NotEqual(t, http.StatusTooManyRequests, r.Code)
		assert.NotEqual(t, http.StatusForbidden, r.Code)

		for _, entry := range hook.AllEntries() {
			assert.NotContains(t, entry.Message, "rate limit exceeded", "an authorized download is not reported as refused")
		}
	})
	t.Run("DeniedAtDebugLevel", func(t *testing.T) {
		// A request without a credential charges no limit, so its refusal is audited at debug level.
		hook := captureAuditLog(t)

		for _, path := range routes {
			req, _ := http.NewRequest(http.MethodGet, path, nil)
			req.RemoteAddr = "198.51.100.86:1234"
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
			assert.Equal(t, http.StatusForbidden, w.Code, path)
		}

		require.NotEmpty(t, hook.AllEntries())

		for _, entry := range hook.AllEntries() {
			assert.Equal(t, logrus.DebugLevel, entry.Level, entry.Message)
		}
	})
	t.Run("AuditLevels", func(t *testing.T) {
		// Refusals over the limit are audited as a warning once per interval, and at debug level otherwise.
		exhaust("198.51.100.85")
		hook := captureAuditLog(t)
		event.ResetRateLimitWarnings()
		t.Cleanup(event.ResetRateLimitWarnings)

		for _, path := range routes {
			assert.Equal(t, http.StatusTooManyRequests, request("198.51.100.85", path).Code, path)
		}

		var levels []logrus.Level

		for _, entry := range hook.AllEntries() {
			if entry.Level <= logrus.WarnLevel {
				assert.True(t, strings.HasSuffix(entry.Message, "198.51.100.85 › download › rate limit exceeded"), entry.Message)
			}

			if strings.HasSuffix(entry.Message, "download › rate limit exceeded") {
				levels = append(levels, entry.Level)
			}
		}

		assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.DebugLevel, logrus.DebugLevel, logrus.DebugLevel}, levels)
	})
}
