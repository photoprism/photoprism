package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/api/download"
	"github.com/photoprism/photoprism/internal/auth/tokens"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/fs"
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

// TestDownload_RateLimit checks that the download endpoints take a token from limiter.Download.
func TestDownload_RateLimit(t *testing.T) {
	testentity.CleanupTestSaveFiles(t, "exampleDNGFile.dng")
	app, router, conf := NewApiTest()
	GetDownload(router)
	DownloadAlbum(router)
	GetPhotoDownload(router)
	ZipCreate(router)
	ZipDownload(router)

	origLimit := limiter.Download
	t.Cleanup(func() { limiter.Download = origLimit })

	// A temporary download is charged only once it is found.
	tempFile := filepath.Join(t.TempDir(), "limit.jpg")
	require.NoError(t, os.WriteFile(tempFile, []byte("jpeg"), fs.ModeFile))
	origPaths := download.AllowedPaths
	t.Cleanup(func() { download.AllowedPaths = origPaths })
	download.AllowedPaths = append(slices.Clone(origPaths), filepath.Dir(tempFile))
	tempUuid := rnd.UUID()
	require.NoError(t, download.Register(tempUuid, tempFile))
	t.Cleanup(func() { download.Unregister(tempUuid) })

	// Selection archives contain a picture whose original exists, so the fixture is not marked as missing.
	const zipPhotoUid = "ps6sg6be2lvl0yh7"
	zipFile, err := query.FileByPhotoUID(zipPhotoUid)
	require.NoError(t, err)
	CreateTestOriginal(t, zipFile)

	// request performs a download request from the client address.
	request := func(clientIp, method, path, body string) *httptest.ResponseRecorder {
		req, _ := http.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = clientIp + ":1234"
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		return w
	}

	// fresh replaces limiter.Download with one that allows three downloads per client network.
	fresh := func() { limiter.Download = limiter.NewLimit(rate.Every(24*time.Hour), 3) }

	token := "?t=" + conf.DownloadToken()
	routes := []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/dl/3cad9168fa6acc5c5c2965ddf6ec465ca42fd818" + token, ""},
		{http.MethodGet, "/api/v1/dl/" + tempUuid, ""},
		{http.MethodGet, "/api/v1/albums/" + entity.AlbumFixtures.Get("christmas2030").AlbumUID + "/dl" + token, ""},
		{http.MethodGet, "/api/v1/photos/" + entity.PhotoFixtures.Get("Photo01").PhotoUID + "/dl" + token, ""},
		{http.MethodPost, "/api/v1/zip", `{"photos": ["` + zipPhotoUid + `"]}`},
		{http.MethodGet, "/api/v1/zip/zzLimitTest.zip" + token, ""},
	}

	t.Run("OverLimit", func(t *testing.T) {
		fresh()
		for i := 0; i < 3; i++ {
			require.True(t, limiter.Download.Allow("198.51.100.92"))
		}
		hook := captureAuditLog(t)
		event.ResetRateLimitWarnings()
		t.Cleanup(event.ResetRateLimitWarnings)
		for _, r := range routes {
			w := request("198.51.100.92", r.method, r.path, r.body)
			assert.Equal(t, http.StatusTooManyRequests, w.Code, r.path)
			assert.NotEmpty(t, w.Header().Get(header.RetryAfter), r.path)
		}
		var audited bool
		for _, entry := range hook.AllEntries() {
			audited = audited || strings.Contains(entry.Message, "download limit")
		}
		assert.True(t, audited)
	})
	t.Run("OneTokenPerRequest", func(t *testing.T) {
		fresh()
		for i, r := range routes {
			clientIp := fmt.Sprintf("198.51.100.%d", 111+i)
			for n := 0; n < 3; n++ {
				w := request(clientIp, r.method, r.path, r.body)
				assert.NotEqual(t, http.StatusTooManyRequests, w.Code, r.path)

				// Remove a selection archive the request created.
				if name := gjson.Get(w.Body.String(), "filename").String(); name != "" {
					_ = os.Remove(filepath.Join(conf.TempPath(), fs.ZipDir, filepath.Base(name)))
				}
			}
			assert.Equal(t, http.StatusTooManyRequests, request(clientIp, r.method, r.path, r.body).Code, r.path)
		}
	})
	t.Run("UnknownTemporaryDownload", func(t *testing.T) {
		fresh()
		assert.Equal(t, http.StatusForbidden, request("198.51.100.121", http.MethodGet, "/api/v1/dl/"+rnd.UUID(), "").Code)
		assert.InDelta(t, 3, limiter.Download.IP("198.51.100.121").Tokens(), 0.01)
	})
	t.Run("Unauthorized", func(t *testing.T) {
		// A request the download token does not authorize takes no download token.
		fresh()
		conf.SetAuthMode(config.AuthModePasswd)
		t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
		for i, r := range routes {
			if r.method != http.MethodGet || strings.Contains(r.path, tempUuid) {
				continue
			}
			clientIp := fmt.Sprintf("198.51.100.%d", 131+i)
			path := strings.Replace(r.path, token, "?t=zzInvalidDownloadToken", 1)
			assert.Equal(t, http.StatusForbidden, request(clientIp, r.method, path, "").Code, path)
			assert.InDelta(t, 3, limiter.Download.IP(clientIp).Tokens(), 0.01, path)
		}
	})
	t.Run("ArchiveFetch", func(t *testing.T) {
		// Fetching a finished archive takes no token, as creating it was charged; a name that is not found takes one.
		fresh()
		create := request("198.51.100.142", routes[4].method, routes[4].path, routes[4].body)
		require.Equal(t, http.StatusOK, create.Code)
		name := gjson.Get(create.Body.String(), "filename").String()
		require.NotEmpty(t, name)
		assert.InDelta(t, 2, limiter.Download.IP("198.51.100.142").Tokens(), 0.01)
		// The archive counts as in use while it is fetched, until it has been removed.
		var inUse atomic.Bool
		stop := make(chan struct{})
		go func() {
			for {
				select {
				case <-stop:
					return
				default:
					if mutex.ArchivesInUse.Active(name) {
						inUse.Store(true)
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
		}()
		assert.Equal(t, http.StatusOK, request("198.51.100.142", http.MethodGet, "/api/v1/zip/"+name+token, "").Code)
		close(stop)
		assert.True(t, inUse.Load())
		assert.False(t, mutex.ArchivesInUse.Active(name), "the fetch ends with the request")
		assert.InDelta(t, 2, limiter.Download.IP("198.51.100.142").Tokens(), 0.01)
		assert.Equal(t, http.StatusNotFound, request("198.51.100.142", http.MethodGet, "/api/v1/zip/zzLimitTest.zip"+token, "").Code)
		assert.InDelta(t, 1, limiter.Download.IP("198.51.100.142").Tokens(), 0.01)
	})
	t.Run("DownloadsDisabled", func(t *testing.T) {
		// A download the settings refuse takes no download token.
		fresh()
		settings := *conf.Settings()
		t.Cleanup(func() { *conf.Settings() = settings })
		conf.Settings().Download.Disabled = true
		assert.Equal(t, http.StatusForbidden, request("198.51.100.141", routes[4].method, routes[4].path, routes[4].body).Code)
		assert.InDelta(t, 3, limiter.Download.IP("198.51.100.141").Tokens(), 0.01)
	})
}

// TestDownloadLimitExceeded checks that the helper takes one token per call and answers 429 once none is left.
func TestDownloadLimitExceeded(t *testing.T) {
	origLimit := limiter.Download
	t.Cleanup(func() { limiter.Download = origLimit })
	limiter.Download = limiter.NewLimit(rate.Every(24*time.Hour), 3)

	// check calls DownloadLimitExceeded for a request from the client address.
	check := func(clientIp string) (bool, int, string) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/api/v1/dl/x", nil)
		c.Request.RemoteAddr = clientIp + ":1234"
		exceeded := DownloadLimitExceeded(c)
		return exceeded, w.Code, w.Header().Get(header.RetryAfter)
	}

	t.Run("Success", func(t *testing.T) {
		for i := 0; i < 3; i++ {
			exceeded, _, _ := check("198.51.100.151")
			assert.False(t, exceeded)
		}
	})
	t.Run("Exceeded", func(t *testing.T) {
		exceeded, code, retryAfter := check("198.51.100.151")
		assert.True(t, exceeded)
		assert.Equal(t, http.StatusTooManyRequests, code)
		assert.Equal(t, "86400", retryAfter)
	})
	t.Run("FetchSite", func(t *testing.T) {
		// The refusal names where the browser says the request comes from, if it is a defined value.
		for i, tc := range []struct{ site, want string }{
			{"cross-site", "download limit › cross-site › rate limit exceeded"},
			{"Evil", "download limit › rate limit exceeded"},
			{"", "download limit › rate limit exceeded"},
		} {
			clientIp := fmt.Sprintf("198.51.100.%d", 152+i)
			for limiter.Download.Allow(clientIp) {
			}
			hook := captureAuditLog(t)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request, _ = http.NewRequest(http.MethodGet, "/api/v1/dl/x", nil)
			c.Request.RemoteAddr = clientIp + ":1234"
			if tc.site != "" {
				c.Request.Header.Set(header.FetchSite, tc.site)
			}
			require.True(t, DownloadLimitExceeded(c))
			var found bool
			for _, entry := range hook.AllEntries() {
				found = found || strings.HasSuffix(entry.Message, tc.want) && strings.Contains(entry.Message, clientIp)
			}
			assert.True(t, found, tc.site)
		}
	})
}

// TestDownload_ArchiveWeight checks that creating an archive takes limiter.DownloadArchiveTokens tokens.
func TestDownload_ArchiveWeight(t *testing.T) {
	testentity.CleanupTestSaveFiles(t, "exampleDNGFile.dng")
	app, router, conf := NewApiTest()
	GetDownload(router)
	DownloadAlbum(router)
	ZipCreate(router)

	origLimit := limiter.Download
	t.Cleanup(func() { limiter.Download = origLimit })

	// removeArchive removes a selection archive the test created.
	removeArchive := func(w *httptest.ResponseRecorder) {
		if name := gjson.Get(w.Body.String(), "filename").String(); name != "" {
			_ = os.Remove(filepath.Join(conf.TempPath(), fs.ZipDir, filepath.Base(name)))
		}
	}

	// A burst of 100 allows 20 archives of 5 tokens each.
	limiter.Download = limiter.NewLimit(rate.Every(24*time.Hour), 100)
	require.Equal(t, 5, limiter.DownloadArchiveTokens())

	// request performs a GET request from the client address.
	request := func(clientIp, path string) *httptest.ResponseRecorder {
		req, _ := http.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = clientIp + ":1234"
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		return w
	}

	token := "?t=" + conf.DownloadToken()
	album := "/api/v1/albums/" + entity.AlbumFixtures.Get("christmas2030").AlbumUID + "/dl" + token
	single := "/api/v1/dl/3cad9168fa6acc5c5c2965ddf6ec465ca42fd818" + token

	t.Run("UnderLimit", func(t *testing.T) {
		for i := 0; i < limiter.DownloadArchives; i++ {
			assert.NotEqual(t, http.StatusTooManyRequests, request("198.51.100.161", album).Code, i)
		}
	})
	t.Run("OverLimit", func(t *testing.T) {
		w := request("198.51.100.161", album)
		assert.Equal(t, http.StatusTooManyRequests, w.Code)
		assert.Equal(t, "432000", w.Header().Get(header.RetryAfter))
	})
	t.Run("SelectionArchives", func(t *testing.T) {
		const photoUid = "ps6sg6be2lvl0yh7"
		f, err := query.FileByPhotoUID(photoUid)
		require.NoError(t, err)
		CreateTestOriginal(t, f)
		body := `{"photos": ["` + photoUid + `"]}`
		create := func() *httptest.ResponseRecorder {
			req, _ := http.NewRequest(http.MethodPost, "/api/v1/zip", strings.NewReader(body))
			req.RemoteAddr = "198.51.100.163:1234"
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
			return w
		}
		for i := 0; i < limiter.DownloadArchives; i++ {
			w := create()
			assert.Equal(t, http.StatusOK, w.Code, i)
			removeArchive(w)
		}
		w := create()
		assert.Equal(t, http.StatusTooManyRequests, w.Code)
		assert.Equal(t, "432000", w.Header().Get(header.RetryAfter))
	})
	t.Run("SingleDownloads", func(t *testing.T) {
		// Single downloads take one token each, so another network gets the whole burst.
		for i := 0; i < 100; i++ {
			assert.NotEqual(t, http.StatusTooManyRequests, request("198.51.100.162", single).Code, i)
		}
		assert.Equal(t, http.StatusTooManyRequests, request("198.51.100.162", single).Code)
	})
}

// TestArchiveLimitExceeded checks that the helper takes limiter.DownloadArchiveTokens tokens per call.
func TestArchiveLimitExceeded(t *testing.T) {
	origLimit := limiter.Download
	t.Cleanup(func() { limiter.Download = origLimit })
	limiter.Download = limiter.NewLimit(rate.Every(24*time.Hour), 40)

	// check calls ArchiveLimitExceeded for a request from the client address.
	check := func(clientIp string) bool {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodPost, "/api/v1/zip", nil)
		c.Request.RemoteAddr = clientIp + ":1234"
		return ArchiveLimitExceeded(c)
	}

	t.Run("Success", func(t *testing.T) {
		for i := 0; i < limiter.DownloadArchives; i++ {
			assert.False(t, check("198.51.100.171"), i)
		}
		assert.InDelta(t, 0, limiter.Download.IP("198.51.100.171").Tokens(), 0.01)
	})
	t.Run("Exceeded", func(t *testing.T) {
		assert.True(t, check("198.51.100.171"))
	})
}

// Test_downloadLimitExceeded checks that the helper takes n tokens and sends the time to refill them.
func Test_downloadLimitExceeded(t *testing.T) {
	l := limiter.NewLimit(rate.Every(time.Hour), 10)

	// check calls downloadLimitExceeded with n tokens for a request from the client address.
	check := func(clientIp string, n int) (bool, int, string) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/api/v1/dl/x", nil)
		c.Request.RemoteAddr = clientIp + ":1234"
		exceeded := downloadLimitExceeded(c, l, n)
		return exceeded, w.Code, w.Header().Get(header.RetryAfter)
	}

	t.Run("Success", func(t *testing.T) {
		exceeded, _, _ := check("198.51.100.181", 4)
		assert.False(t, exceeded)
		assert.InDelta(t, 6, l.IP("198.51.100.181").Tokens(), 0.01)
	})
	t.Run("Exceeded", func(t *testing.T) {
		exceeded, code, retryAfter := check("198.51.100.181", 7)
		assert.True(t, exceeded)
		assert.Equal(t, http.StatusTooManyRequests, code)
		assert.Equal(t, "25200", retryAfter)
		assert.InDelta(t, 6, l.IP("198.51.100.181").Tokens(), 0.01)
	})
}

// TestDownloadAlbum_FetchMetadata checks that album archives refuse subresource loads before they are charged,
// and are charged only once the album has been found.
func TestDownloadAlbum_FetchMetadata(t *testing.T) {
	app, router, conf := NewApiTest()
	testconfig.CleanupTestResetNamedOptions(t, conf, "PreviewToken")
	testentity.CleanupTestSaveSessions(t, "visitor")
	DownloadAlbum(router)

	origLimit := limiter.Download
	t.Cleanup(func() { limiter.Download = origLimit })
	limiter.Download = limiter.NewLimit(rate.Every(24*time.Hour), 100)

	album := "/api/v1/albums/" + entity.AlbumFixtures.Get("christmas2030").AlbumUID + "/dl?t=" + conf.DownloadToken()

	// request sends the album download with the given Sec-Fetch-Dest header, if any.
	request := func(clientIp, path, dest string) *httptest.ResponseRecorder {
		req, _ := http.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = clientIp + ":1234"
		if dest != "" {
			req.Header.Set(header.FetchDest, dest)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		return w
	}

	t.Run("Subresource", func(t *testing.T) {
		for i, dest := range []string{"image", "script", "style", "iframe"} {
			clientIp := fmt.Sprintf("198.51.100.%d", 191+i)
			assert.Equal(t, http.StatusForbidden, request(clientIp, album, dest).Code, dest)
			assert.InDelta(t, 100, limiter.Download.IP(clientIp).Tokens(), 0.01, dest)
		}
	})
	t.Run("Navigation", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, request("198.51.100.196", album, "document").Code)
		assert.InDelta(t, 95, limiter.Download.IP("198.51.100.196").Tokens(), 0.01)
	})
	t.Run("Fetch", func(t *testing.T) {
		assert.Equal(t, http.StatusOK, request("198.51.100.197", album, "empty").Code)
	})
	t.Run("NoHeaders", func(t *testing.T) {
		// Apps send no Sec-Fetch headers and are unaffected.
		assert.Equal(t, http.StatusOK, request("198.51.100.198", album, "").Code)
		assert.InDelta(t, 95, limiter.Download.IP("198.51.100.198").Tokens(), 0.01)
	})
	t.Run("InvisibleAlbum", func(t *testing.T) {
		// An album the session may not view is refused without a charge.
		mode := conf.AuthMode()
		conf.SetAuthMode(config.AuthModePasswd)
		conf.Propagate()
		t.Cleanup(func() { conf.SetAuthMode(mode); conf.Propagate() })
		hidden := entity.NewAlbum("Fetch Metadata "+rnd.Base36(6), entity.AlbumManual)
		require.NoError(t, hidden.Create())
		t.Cleanup(func() { assert.NoError(t, entity.UnscopedDb().Delete(hidden).Error) })
		visitorToken := tokens.DownloadToken(entity.SessionFixtures.Get("visitor").ID)
		path := "/api/v1/albums/" + hidden.AlbumUID + "/dl?t=" + visitorToken
		assert.Equal(t, http.StatusNotFound, request("198.51.100.200", path, "").Code)
		assert.InDelta(t, 100, limiter.Download.IP("198.51.100.200").Tokens(), 0.01)
	})
	t.Run("UnknownAlbum", func(t *testing.T) {
		unknown := "/api/v1/albums/as6sg6bxpogzzzz9/dl?t=" + conf.DownloadToken()
		assert.Equal(t, http.StatusNotFound, request("198.51.100.199", unknown, "").Code)
		assert.InDelta(t, 100, limiter.Download.IP("198.51.100.199").Tokens(), 0.01)
	})
}
