package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// installShareBudget gives limiter.Authorize, limiter.Auth and limiter.Login the same burst of n that does not refill
// during the test, so taking a token from any limiter other than Authorize shows up in its Reject result.
func installShareBudget(t *testing.T, n int) {
	t.Helper()

	prevAuth, prevAuthorize, prevLogin := limiter.Auth, limiter.Authorize, limiter.Login
	t.Cleanup(func() { limiter.Auth, limiter.Authorize, limiter.Login = prevAuth, prevAuthorize, prevLogin })

	limiter.Authorize = limiter.NewLimit(rate.Every(24*time.Hour), n)
	limiter.Auth = limiter.NewLimit(rate.Every(24*time.Hour), n)
	limiter.Login = limiter.NewLimit(rate.Every(24*time.Hour), n)
}

// installShareRateLimitWarn replaces the share rate limit warning with one that has not run yet.
func installShareRateLimitWarn(t *testing.T) {
	t.Helper()

	prev := shareRateLimitWarn
	t.Cleanup(func() { shareRateLimitWarn = prev })

	require.Equal(t, time.Minute, prev.Interval)
	shareRateLimitWarn = &rate.Sometimes{Interval: prev.Interval}
}

// newShareTestLink creates a share link for an album UID that is deleted when the test ends.
func newShareTestLink(t *testing.T) entity.Link {
	t.Helper()

	link := entity.NewLink(rnd.GenerateUID(entity.AlbumUID), false, false)
	require.NoError(t, link.Save())
	t.Cleanup(func() { assert.NoError(t, link.Delete()) })

	return link
}

// assertOtherBudgetsUntouched checks that neither the budget of authenticated requests nor the login budget was used.
func assertOtherBudgetsUntouched(t *testing.T) {
	t.Helper()
	assert.False(t, limiter.Auth.Reject(header.UnknownIP), "the budget of authenticated requests is not used")
	assert.False(t, limiter.Login.Reject(header.UnknownIP), "the login budget is not used")
}

func TestShareRequest(t *testing.T) {
	// requests calls the route path n times and returns the status codes.
	requests := func(app *gin.Engine, path string, n int) []int {
		codes := make([]int, 0, n)

		for i := 0; i < n; i++ {
			codes = append(codes, PerformRequest(app, http.MethodGet, path).Code)
		}

		return codes
	}

	redirects := func(n int) []int {
		codes := make([]int, n)

		for i := range codes {
			codes[i] = http.StatusTemporaryRedirect
		}

		return codes
	}

	t.Run("ShareToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		app.LoadHTMLFiles(conf.TemplateFiles()...)
		ShareToken(router)
		setSharing(t, true)
		installShareBudget(t, 3)
		link := newShareTestLink(t)
		valid := "/api/v1/" + link.LinkToken

		// A valid link returns its token.
		assert.Equal(t, []int{http.StatusOK, http.StatusOK, http.StatusOK, http.StatusOK}, requests(app, valid, 4))

		// Unknown tokens use up the budget, and then a valid link is redirected like an unknown one, without a lookup.
		unknown := PerformRequest(app, http.MethodGet, "/api/v1/"+rnd.Base36(10))
		assert.Equal(t, redirects(2), requests(app, "/api/v1/"+rnd.Base36(10), 2))
		r := PerformRequest(app, http.MethodGet, valid)
		assert.Equal(t, http.StatusTemporaryRedirect, r.Code)
		assert.Equal(t, unknown.Header().Get("Location"), r.Header().Get("Location"))
		assert.True(t, limiter.Authorize.Reject(header.UnknownIP))
		assertOtherBudgetsUntouched(t)
	})
	t.Run("ShareTokenShared", func(t *testing.T) {
		app, router, conf := NewApiTest()
		app.LoadHTMLFiles(conf.TemplateFiles()...)
		ShareTokenShared(router)
		setSharing(t, true)
		installShareBudget(t, 3)

		valid := "/api/v1/" + shareFixture.LinkToken + "/" + shareFixture.ShareUID
		assert.Equal(t, []int{http.StatusOK, http.StatusOK, http.StatusOK, http.StatusOK}, requests(app, valid, 4))

		unknown := "/api/v1/" + shareFixture.LinkToken + "/" + rnd.GenerateUID(entity.AlbumUID)
		miss := PerformRequest(app, http.MethodGet, unknown)
		assert.Equal(t, redirects(2), requests(app, unknown, 2))
		r := PerformRequest(app, http.MethodGet, valid)
		assert.Equal(t, http.StatusTemporaryRedirect, r.Code)
		assert.Equal(t, miss.Header().Get("Location"), r.Header().Get("Location"))
		assertOtherBudgetsUntouched(t)
	})
	t.Run("SharePreview", func(t *testing.T) {
		app, router, conf := NewApiTest()
		SharePreview(router)
		setSharing(t, true)
		installShareBudget(t, 3)

		previewFile := filepath.Join(conf.ThumbCachePath(), "share", shareFixture.ShareUID+fs.ExtJpeg)
		prior, readErr := os.ReadFile(previewFile)
		require.NoError(t, os.MkdirAll(filepath.Dir(previewFile), fs.ModeDir))
		require.NoError(t, os.WriteFile(previewFile, []byte("cached preview"), fs.ModeFile))
		t.Cleanup(func() {
			if readErr == nil {
				assert.NoError(t, os.WriteFile(previewFile, prior, fs.ModeFile))
			} else {
				assert.NoError(t, os.Remove(previewFile))
			}
		})

		valid := "/api/v1/" + shareFixture.LinkToken + "/" + shareFixture.ShareUID + "/preview"
		assert.Equal(t, []int{http.StatusOK, http.StatusOK, http.StatusOK, http.StatusOK}, requests(app, valid, 4))

		unknown := "/api/v1/" + rnd.Base36(10) + "/" + shareFixture.ShareUID + "/preview"
		assert.Equal(t, redirects(3), requests(app, unknown, 3))

		// The preview redirects to the default preview image instead.
		r := PerformRequest(app, http.MethodGet, valid)
		assert.Equal(t, http.StatusTemporaryRedirect, r.Code)
		assert.Equal(t, conf.SitePreview(), r.Header().Get("Location"))
		assertOtherBudgetsUntouched(t)
	})
	t.Run("ExpiredLink", func(t *testing.T) {
		app, router, conf := NewApiTest()
		app.LoadHTMLFiles(conf.TemplateFiles()...)
		ShareToken(router)
		setSharing(t, true)
		installShareBudget(t, 3)
		valid := newShareTestLink(t)

		expired := entity.NewLink(rnd.GenerateUID(entity.AlbumUID), false, false)
		expired.LinkExpires = 1
		require.NoError(t, expired.Save())
		t.Cleanup(func() { assert.NoError(t, expired.Delete()) })
		require.NoError(t, entity.UnscopedDb().Model(&entity.Link{}).Where("link_uid = ?", expired.LinkUID).UpdateColumn("modified_at", entity.Now().Add(-time.Hour)).Error)

		// An expired link uses the budget like an unknown one.
		assert.Equal(t, redirects(3), requests(app, "/api/v1/"+expired.LinkToken, 3))
		assert.Equal(t, http.StatusTemporaryRedirect, PerformRequest(app, http.MethodGet, "/api/v1/"+valid.LinkToken).Code)
	})
	t.Run("AuthSpentElsewhere", func(t *testing.T) {
		app, router, conf := NewApiTest()
		app.LoadHTMLFiles(conf.TemplateFiles()...)
		ShareToken(router)
		setSharing(t, true)
		installShareBudget(t, 3)
		link := newShareTestLink(t)

		for i := 0; i < 4; i++ {
			limiter.Auth.Reserve(header.UnknownIP)
			limiter.Login.Reserve(header.UnknownIP)
		}

		require.True(t, limiter.Auth.Reject(header.UnknownIP))
		require.True(t, limiter.Login.Reject(header.UnknownIP))

		// The share pages do not check the budgets of authenticated requests and logins.
		assert.Equal(t, http.StatusOK, PerformRequest(app, http.MethodGet, "/api/v1/"+link.LinkToken).Code)
	})
	t.Run("ClientAddress", func(t *testing.T) {
		app, router, conf := NewApiTest()
		app.LoadHTMLFiles(conf.TemplateFiles()...)
		ShareToken(router)
		setSharing(t, true)
		installShareBudget(t, 3)
		link := newShareTestLink(t)

		// requestFrom calls the route path from the client address.
		requestFrom := func(path, remoteAddr string) int {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.RemoteAddr = remoteAddr
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
			return w.Code
		}

		for i := 0; i < 3; i++ {
			require.Equal(t, http.StatusTemporaryRedirect, requestFrom("/api/v1/"+rnd.Base36(10), "198.51.100.7:4321"))
		}

		assert.Equal(t, http.StatusTemporaryRedirect, requestFrom("/api/v1/"+link.LinkToken, "198.51.100.7:4321"))
		assert.Equal(t, http.StatusOK, requestFrom("/api/v1/"+link.LinkToken, "203.0.113.9:4321"), "another address has its own budget")
	})
	t.Run("ParallelRequests", func(t *testing.T) {
		app, router, conf := NewApiTest()
		app.LoadHTMLFiles(conf.TemplateFiles()...)
		ShareToken(router)
		setSharing(t, true)
		installShareBudget(t, 3)
		link := newShareTestLink(t)

		// Concurrent unknown tokens can take no more tokens than the budget holds, and only those are looked up.
		// The check is reliable only while the goroutines overlap, which they do once start is closed.
		hook := captureAuditLog(t)
		start := make(chan struct{})

		var wg sync.WaitGroup

		for i := 0; i < 12; i++ {
			wg.Add(1)

			go func() {
				defer wg.Done()
				<-start
				PerformRequest(app, http.MethodGet, "/api/v1/"+rnd.Base36(10))
			}()
		}

		close(start)
		wg.Wait()

		lookups, refused := 0, 0

		for _, entry := range hook.AllEntries() {
			switch {
			case strings.HasSuffix(entry.Message, "share › invalid token › denied"):
				lookups++
			case strings.HasSuffix(entry.Message, "share › rate limit exceeded"):
				refused++
			}
		}

		assert.Equal(t, 3, lookups, "no more lookups than the budget allows")
		assert.Equal(t, 9, refused)
		assert.GreaterOrEqual(t, limiter.Authorize.IP(header.UnknownIP).Tokens(), -0.01)
		assert.Equal(t, http.StatusTemporaryRedirect, PerformRequest(app, http.MethodGet, "/api/v1/"+link.LinkToken).Code)
	})
	t.Run("AuditLevels", func(t *testing.T) {
		app, router, conf := NewApiTest()
		app.LoadHTMLFiles(conf.TemplateFiles()...)
		ShareToken(router)
		ShareTokenShared(router)
		SharePreview(router)
		setSharing(t, true)
		installShareBudget(t, 3)
		installShareRateLimitWarn(t)

		// requestFrom sends a request for path from the client address.
		requestFrom := func(path, addr string) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.RemoteAddr = addr
			app.ServeHTTP(httptest.NewRecorder(), req)
		}

		logHook, auditHook := captureLog(t), captureAuditLog(t)

		// Three unknown links use up the budget of an address, and the requests that follow are refused.
		requestFrom("/api/v1/"+rnd.Base36(10), "198.51.100.7:4321")
		requestFrom("/api/v1/"+rnd.Base36(10)+"/"+rnd.GenerateUID(entity.AlbumUID), "198.51.100.7:4321")
		requestFrom("/api/v1/"+rnd.Base36(10)+"/"+shareFixture.ShareUID+"/preview", "198.51.100.7:4321")
		requestFrom("/api/v1/"+rnd.Base36(10), "198.51.100.7:4321")
		requestFrom("/api/v1/"+rnd.Base36(10), "198.51.100.7:4321")

		// Another address within the interval is not warned about either.
		for i := 0; i < 4; i++ {
			requestFrom("/api/v1/"+rnd.Base36(10), "203.0.113.9:4321")
		}

		entries := auditHook.AllEntries()
		require.Len(t, entries, 9)

		expected := []struct {
			level  logrus.Level
			suffix string
		}{
			{logrus.DebugLevel, "198.51.100.7 › share › invalid token › denied"},
			{logrus.DebugLevel, "198.51.100.7 › share › invalid token or slug › denied"},
			{logrus.DebugLevel, "198.51.100.7 › share preview › invalid token › denied"},
			{logrus.WarnLevel, "198.51.100.7 › share › rate limit exceeded"},
			{logrus.DebugLevel, "198.51.100.7 › share › rate limit exceeded"},
			{logrus.DebugLevel, "203.0.113.9 › share › invalid token › denied"},
			{logrus.DebugLevel, "203.0.113.9 › share › invalid token › denied"},
			{logrus.DebugLevel, "203.0.113.9 › share › invalid token › denied"},
			{logrus.DebugLevel, "203.0.113.9 › share › rate limit exceeded"},
		}

		for i, e := range expected {
			assert.Equal(t, e.level, entries[i].Level, entries[i].Message)
			assert.True(t, strings.HasSuffix(entries[i].Message, e.suffix), entries[i].Message)
		}

		for _, entry := range logHook.AllEntries() {
			assert.LessOrEqual(t, logrus.DebugLevel, entry.Level, entry.Message)
		}
	})
	t.Run("PreviewWithoutUID", func(t *testing.T) {
		app, router, conf := NewApiTest()
		SharePreview(router)
		setSharing(t, true)
		installShareBudget(t, 3)

		logHook, auditHook := captureLog(t), captureAuditLog(t)

		// A value that is not an album UID is an unknown link, even with a valid token and its slug.
		for _, shared := range []string{"x", shareFixture.ShareSlug + "...."} {
			r := PerformRequest(app, http.MethodGet, "/api/v1/"+shareFixture.LinkToken+"/"+shared+"/preview")

			assert.Equal(t, http.StatusTemporaryRedirect, r.Code)
			assert.Equal(t, conf.SitePreview(), r.Header().Get("Location"))
		}

		require.Len(t, auditHook.AllEntries(), 2)

		for _, entry := range auditHook.AllEntries() {
			assert.True(t, strings.HasSuffix(entry.Message, "share preview › invalid token › denied"), entry.Message)
		}

		for _, entry := range logHook.AllEntries() {
			assert.LessOrEqual(t, logrus.DebugLevel, entry.Level, entry.Message)
		}

		assert.Less(t, limiter.Authorize.IP(header.UnknownIP).Tokens(), 1.5, "the tokens are kept")
	})
	t.Run("DisabledSharingTakesNoToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		app.LoadHTMLFiles(conf.TemplateFiles()...)
		ShareToken(router)
		ShareTokenShared(router)
		SharePreview(router)
		setSharing(t, false)
		installShareBudget(t, 3)

		for _, path := range []string{"/api/v1/" + rnd.Base36(10), "/api/v1/" + shareFixture.LinkToken + "/" + rnd.GenerateUID(entity.AlbumUID), "/api/v1/" + rnd.Base36(10) + "/" + shareFixture.ShareUID + "/preview"} {
			assert.Equal(t, http.StatusTemporaryRedirect, PerformRequest(app, http.MethodGet, path).Code, path)
		}

		assert.InDelta(t, 3, limiter.Authorize.IP(header.UnknownIP).Tokens(), 0.01, "no token is taken while sharing is off")
	})
	t.Run("EmptyPreviewReturnsToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		SharePreview(router)
		setSharing(t, true)
		installShareBudget(t, 3)

		// An empty cached preview marks an album without an image, which is still a valid link.
		previewFile := filepath.Join(conf.ThumbCachePath(), "share", shareFixture.ShareUID+fs.ExtJpeg)
		prior, readErr := os.ReadFile(previewFile)
		require.NoError(t, os.MkdirAll(filepath.Dir(previewFile), fs.ModeDir))
		require.NoError(t, os.WriteFile(previewFile, nil, fs.ModeFile))
		t.Cleanup(func() {
			if readErr == nil {
				assert.NoError(t, os.WriteFile(previewFile, prior, fs.ModeFile))
			} else {
				assert.NoError(t, os.Remove(previewFile))
			}
		})

		assert.Equal(t, redirects(4), requests(app, "/api/v1/"+shareFixture.LinkToken+"/"+shareFixture.ShareUID+"/preview", 4))
		assert.InDelta(t, 3, limiter.Authorize.IP(header.UnknownIP).Tokens(), 0.01, "a valid link returns its token")
	})
	t.Run("DisabledLimit", func(t *testing.T) {
		app, router, conf := NewApiTest()
		app.LoadHTMLFiles(conf.TemplateFiles()...)
		ShareToken(router)
		setSharing(t, true)
		installShareBudget(t, 3)
		limiter.Authorize = limiter.NewLimit(rate.Every(24*time.Hour), -1)
		link := newShareTestLink(t)

		// A disabled limit never runs out.
		assert.Equal(t, redirects(10), requests(app, "/api/v1/"+rnd.Base36(10), 10))
		assert.Equal(t, http.StatusOK, PerformRequest(app, http.MethodGet, "/api/v1/"+link.LinkToken).Code)
	})
	t.Run("DisabledSharingIsNotCharged", func(t *testing.T) {
		app, router, conf := NewApiTest()
		app.LoadHTMLFiles(conf.TemplateFiles()...)
		ShareToken(router)
		setSharing(t, false)
		installShareBudget(t, 3)

		// With sharing off, no lookup runs and no token is taken.
		assert.Equal(t, redirects(4), requests(app, "/api/v1/"+rnd.Base36(10), 4))

		setSharing(t, true)
		link := newShareTestLink(t)

		assert.Equal(t, http.StatusOK, PerformRequest(app, http.MethodGet, "/api/v1/"+link.LinkToken).Code, "the budget is still full")
	})
}
