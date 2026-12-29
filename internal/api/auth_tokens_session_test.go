package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/auth/tokens"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// previewSessionTestFile is the hash of an indexed video fixture whose thumbnails and video the tests load.
const previewSessionTestFile = "acad9168fa6acc5c5c2965ddf6ec465ca42fd831"

// previewSignIn is a session created by signing in, with its auth token, preview token and cookie value.
type previewSignIn struct {
	Sess      *entity.Session
	AuthToken string
	Preview   string
	Cookie    string
}

// withPreviewSessionRequired enables preview-access session and the session cookie for the test.
func withPreviewSessionRequired(t *testing.T) *config.Config {
	t.Helper()

	conf := withPreviewAuth(t)
	setTestSessionCookie(t, conf, true)

	prev := entity.PreviewSessionRequired
	entity.PreviewSessionRequired = true
	t.Cleanup(func() { entity.PreviewSessionRequired = prev })

	return conf
}

// setPreviewRules replaces the grants on photos and files for the test.
func setPreviewRules(t *testing.T, roles acl.Roles) {
	t.Helper()

	for _, resource := range previewThumbResources {
		prev, ok := acl.Rules[resource]
		require.True(t, ok)
		acl.Rules[resource] = roles
		t.Cleanup(func() { acl.Rules[resource] = prev })
	}
}

// newPreviewSessionApp returns a router with the preview endpoints and the session endpoints.
func newPreviewSessionApp(t *testing.T) *gin.Engine {
	t.Helper()

	app, router, _ := NewApiTest()

	CreateSession(router)
	GetSession(router)
	SearchPhotos(router)
	GetThumb(router)
	GetVideo(router)
	AlbumCover(router)
	LabelCover(router)
	FolderCover(router)

	return app
}

// previewSignInWith signs in with the request body and returns the session it created.
func previewSignInWith(t *testing.T, app *gin.Engine, body string) previewSignIn {
	t.Helper()

	r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", body)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())

	authToken := gjson.Get(r.Body.String(), "access_token").String()
	sess, err := entity.FindSession(rnd.SessionID(authToken))
	require.NoError(t, err)
	t.Cleanup(func() { _ = sess.Delete() })

	cookies := responseSessionCookies(r)
	require.Len(t, cookies, 1)

	preview := gjson.Get(r.Body.String(), "config.previewToken").String()
	require.NotEmpty(t, preview)
	require.Equal(t, sess.PreviewToken, preview)

	return previewSignIn{Sess: sess, AuthToken: authToken, Preview: preview, Cookie: cookies[0].Value}
}

// previewSignInUser signs in with a username and password.
func previewSignInUser(t *testing.T, app *gin.Engine, username, password string) previewSignIn {
	t.Helper()
	return previewSignInWith(t, app, form.AsJson(form.Login{Username: username, Password: password}))
}

// previewRequest performs a GET request with the auth token, if any, and the session cookie values.
func previewRequest(app *gin.Engine, path, authToken string, cookies ...string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	app.ServeHTTP(w, sessionCookieRequest(path, authToken, cookies...))
	return w
}

// previewSessionUrls returns the thumbnail, video and cover URLs of the fixtures with the token.
func previewSessionUrls(token string) map[string]string {
	return map[string]string{
		"Thumb":       "/api/v1/t/" + previewSessionTestFile + "/" + token + "/tile_500",
		"Video":       "/api/v1/videos/" + previewSessionTestFile + "/" + token + "/avc",
		"AlbumCover":  "/api/v1/albums/as6sg6bxpogaaba8/t/" + token + "/tile_500",
		"LabelCover":  "/api/v1/labels/ls6sg6b1wowuy3c2/t/" + token + "/tile_500",
		"FolderCover": "/api/v1/folders/t/dqo63pn35k2d495z/" + token + "/tile_500",
	}
}

// createPreviewSessionOriginals creates the thumbnail and the originals that the preview URLs resolve to,
// so requests for them leave the fixtures as they were.
func createPreviewSessionOriginals(t *testing.T) {
	t.Helper()

	WriteTestThumb(t, previewSessionTestFile, thumb.SizeTile500)
	CreateTestFileOriginal(t, previewSessionTestFile)
	CreateTestAlbumCover(t, "as6sg6bxpogaaba8", "2023/11/IMG_57.jpg")
	CreateTestLabelCover(t, "ls6sg6b1wowuy3c2", "2007/12/PhotoWithEditedAt.jpg")
	CreateTestFolderCover(t, "dqo63pn35k2d495z", "1990/Photo16.jpg")
}

// assertPreviewRefused checks that the response is a refused preview that must not be stored.
func assertPreviewRefused(t *testing.T, w *httptest.ResponseRecorder, msgAndArgs ...any) {
	t.Helper()
	assert.Equal(t, http.StatusForbidden, w.Code, msgAndArgs...)
	assert.Equal(t, header.CacheControlNoStore, w.Header().Get(header.CacheControl), msgAndArgs...)
}

// assertPreviewAdmitted checks that the response passed the preview check.
func assertPreviewAdmitted(t *testing.T, w *httptest.ResponseRecorder, msgAndArgs ...any) {
	t.Helper()
	assert.NotEqual(t, http.StatusForbidden, w.Code, msgAndArgs...)
	assert.NotContains(t, w.Header().Get(header.CacheControl), "public", msgAndArgs...)
	assert.Empty(t, w.Header().Values(header.Vary), msgAndArgs...)
}

func TestInvalidPreviewToken_SessionRequired(t *testing.T) {
	withPreviewSessionRequired(t)
	app := newPreviewSessionApp(t)

	createPreviewSessionOriginals(t)

	alice1 := previewSignInUser(t, app, "alice", "Alice123!")
	alice2 := previewSignInUser(t, app, "alice", "Alice123!")
	bob := previewSignInUser(t, app, "bob", "Bobbob123!")
	require.Equal(t, alice1.Preview, alice2.Preview, "the sessions of an account share its preview token")
	require.NotEqual(t, alice1.Preview, bob.Preview)

	t.Run("CookieOfAnySessionOfTheAccount", func(t *testing.T) {
		for name, path := range previewSessionUrls(alice1.Preview) {
			assertPreviewAdmitted(t, previewRequest(app, path, "", alice1.Cookie), name)
			assertPreviewAdmitted(t, previewRequest(app, path, "", alice2.Cookie), name)
		}
	})
	t.Run("ThumbnailIsPrivate", func(t *testing.T) {
		w := previewRequest(app, previewSessionUrls(alice1.Preview)["Thumb"], "", alice1.Cookie)
		require.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Header().Get(header.CacheControl), "private")
	})
	t.Run("NoCookie", func(t *testing.T) {
		for name, path := range previewSessionUrls(alice1.Preview) {
			assertPreviewRefused(t, previewRequest(app, path, ""), name)
		}
	})
	t.Run("OtherAccountCookie", func(t *testing.T) {
		for name, path := range previewSessionUrls(alice1.Preview) {
			assertPreviewRefused(t, previewRequest(app, path, "", bob.Cookie), name)
		}
	})
	t.Run("ForgedCookie", func(t *testing.T) {
		forged := alice1.Cookie[:len(alice1.Cookie)-1] + "0"

		if forged == alice1.Cookie {
			forged = alice1.Cookie[:len(alice1.Cookie)-1] + "1"
		}

		assertPreviewRefused(t, previewRequest(app, previewSessionUrls(alice1.Preview)["Thumb"], "", forged, alice1.Sess.ID))
	})
	t.Run("ExpiredCookie", func(t *testing.T) {
		expired := tokens.SignSessionCookie(alice1.Sess.ID, time.Now().Add(-time.Minute).Unix())
		assertPreviewRefused(t, previewRequest(app, previewSessionUrls(alice1.Preview)["Thumb"], "", expired))
	})
	t.Run("FirstValidCookieOfSeveral", func(t *testing.T) {
		assertPreviewAdmitted(t, previewRequest(app, previewSessionUrls(alice1.Preview)["Thumb"], "", "forged", alice1.Cookie))
	})
	t.Run("ValidCookieOfOtherAccountFirst", func(t *testing.T) {
		assertPreviewAdmitted(t, previewRequest(app, previewSessionUrls(alice1.Preview)["Thumb"], "", bob.Cookie, alice1.Cookie))
	})
	t.Run("WarnsWithoutCookie", func(t *testing.T) {
		hook := capturePreviewWarnings(t)

		assertPreviewRefused(t, previewRequest(app, previewSessionUrls(alice1.Preview)["Thumb"], ""))
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.WarnLevel, hook.LastEntry().Level)
		assert.Contains(t, hook.LastEntry().Message, "without a session cookie")
	})
	t.Run("HeaderOfTheAccount", func(t *testing.T) {
		assertPreviewAdmitted(t, previewRequest(app, previewSessionUrls(alice1.Preview)["Thumb"], alice2.AuthToken))

		req := sessionCookieRequest(previewSessionUrls(alice1.Preview)["Video"], "")
		req.Header.Set(header.XAuthToken, alice1.AuthToken)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		assertPreviewAdmitted(t, w)
	})
	t.Run("HeaderOfOtherAccount", func(t *testing.T) {
		assertPreviewRefused(t, previewRequest(app, previewSessionUrls(alice1.Preview)["Thumb"], bob.AuthToken, alice1.Cookie))
	})
	t.Run("CdnRequest", func(t *testing.T) {
		req := sessionCookieRequest(previewSessionUrls(alice1.Preview)["Thumb"], "", alice1.Cookie)
		req.Header.Set(header.CdnHost, "cdn.example.com")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		assertPreviewRefused(t, w)
	})
	t.Run("VideoRange", func(t *testing.T) {
		// The fixture's original is too small for its duration, so lift the bitrate limit to stream it.
		conf := get.Config()
		bitrate := conf.Options().FFmpegBitrate
		t.Cleanup(func() { conf.Options().FFmpegBitrate = bitrate })
		conf.Options().FFmpegBitrate = -1

		req := sessionCookieRequest(previewSessionUrls(alice1.Preview)["Video"], "", alice1.Cookie)
		req.Header.Set("Range", "bytes=0-9")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		assert.Equal(t, http.StatusPartialContent, w.Code)
		assert.Contains(t, w.Header().Get(header.CacheControl), "private")
	})
	t.Run("NoOtherEndpointAcceptsTheCookie", func(t *testing.T) {
		assert.Equal(t, http.StatusUnauthorized, previewRequest(app, "/api/v1/session", "", alice1.Cookie).Code)
		assert.Equal(t, http.StatusUnauthorized, previewRequest(app, "/api/v1/photos?count=1", "", alice1.Cookie).Code)
	})
	t.Run("KeepsLastActive", func(t *testing.T) {
		lastActive := time.Now().Unix() - 600
		require.NoError(t, entity.UnscopedDb().Model(&entity.Session{}).Where("id = ?", alice2.Sess.ID).UpdateColumn("last_active", lastActive).Error)
		cached, err := entity.FindSession(alice2.Sess.ID)
		require.NoError(t, err)
		cached.LastActive = lastActive

		assertPreviewAdmitted(t, previewRequest(app, previewSessionUrls(alice1.Preview)["Thumb"], "", alice2.Cookie))
		assertPreviewAdmitted(t, previewRequest(app, previewSessionUrls(alice1.Preview)["Thumb"], alice2.AuthToken))

		assert.Equal(t, lastActive, cached.LastActive)
		stored := &entity.Session{}
		require.NoError(t, entity.UnscopedDb().First(stored, "id = ?", alice2.Sess.ID).Error)
		assert.Equal(t, lastActive, stored.LastActive)
	})
	t.Run("SessionDeleted", func(t *testing.T) {
		gone := previewSignInUser(t, app, "alice", "Alice123!")
		require.NoError(t, gone.Sess.Delete())
		assertPreviewRefused(t, previewRequest(app, previewSessionUrls(alice1.Preview)["Thumb"], "", gone.Cookie))
	})
	t.Run("SessionExpired", func(t *testing.T) {
		expired := previewSignInUser(t, app, "alice", "Alice123!")
		require.NoError(t, entity.UnscopedDb().Model(&entity.Session{}).Where("id = ?", expired.Sess.ID).UpdateColumn("sess_expires", time.Now().Unix()-60).Error)
		entity.FlushUserSessionCache(expired.Sess.UserUID)
		assertPreviewRefused(t, previewRequest(app, previewSessionUrls(alice1.Preview)["Thumb"], "", expired.Cookie))
	})
	t.Run("Visitor", func(t *testing.T) {
		visitor := previewSignInWith(t, app, `{"token": "1jxf3jfn2k"}`)
		require.NotEqual(t, alice1.Preview, visitor.Preview)
		assertPreviewAdmitted(t, previewRequest(app, previewSessionUrls(visitor.Preview)["Thumb"], "", visitor.Cookie))
		assertPreviewRefused(t, previewRequest(app, previewSessionUrls(visitor.Preview)["Thumb"], "", alice1.Cookie))
		assertPreviewRefused(t, previewRequest(app, previewSessionUrls(alice1.Preview)["Thumb"], "", visitor.Cookie))
	})
}

// TestInvalidPreviewToken_SessionRequiredWithCdn checks previews with the configured options rather than
// package variables, with a CDN and public caching enabled and the session cookie option disabled.
func TestInvalidPreviewToken_SessionRequiredWithCdn(t *testing.T) {
	conf := withPreviewAuth(t)
	setTestSessionCookie(t, conf, false)

	prev := *conf.Options()
	t.Cleanup(func() {
		o := conf.Options()
		o.PreviewAccess, o.CdnUrl, o.CdnVideo, o.HttpCachePublic = prev.PreviewAccess, prev.CdnUrl, prev.CdnVideo, prev.HttpCachePublic
		conf.Propagate()
	})

	conf.Options().PreviewAccess = config.PreviewAccessSession
	conf.Options().CdnUrl = "https://cdn.example.com/"
	conf.Options().CdnVideo = true
	conf.Options().HttpCachePublic = true
	conf.Propagate()

	app := newPreviewSessionApp(t)
	createPreviewSessionOriginals(t)

	// The sign-in sets the session cookie, which previewSignInWith requires.
	alice := previewSignInUser(t, app, "alice", "Alice123!")

	assert.Equal(t, conf.ApiUri(), SessionContentUri(alice.Sess))
	assert.Equal(t, conf.ApiUri(), conf.ClientSession(alice.Sess).VideoUri)

	for name, path := range previewSessionUrls(alice.Preview) {
		assertPreviewRefused(t, previewRequest(app, path, ""), name)
		assertPreviewAdmitted(t, previewRequest(app, path, "", alice.Cookie), name)
		assertPreviewAdmitted(t, previewRequest(app, path, alice.AuthToken), name)
	}

	for _, w := range []*httptest.ResponseRecorder{
		previewRequest(app, previewSessionUrls(alice.Preview)["Thumb"], "", alice.Cookie),
		previewRequest(app, previewSessionUrls(alice.Preview)["Thumb"], alice.AuthToken),
	} {
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Header().Get(header.CacheControl), "private")
	}

	// API responses replace a missing cookie, and sign-out clears it.
	refreshed := previewRequest(app, "/api/v1/session", alice.AuthToken)
	require.Equal(t, http.StatusOK, refreshed.Code)
	assert.Len(t, responseSessionCookies(refreshed), 1)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = sessionCookieRequest("/api/v1/session", alice.AuthToken)
	ClearSessionCookie(c, alice.Sess.ID)
	cleared := responseSessionCookies(w)
	require.Len(t, cleared, 1)
	assert.Negative(t, cleared[0].MaxAge)
}

func TestInvalidPreviewToken_SessionRequiredClients(t *testing.T) {
	conf := withPreviewSessionRequired(t)
	app := newPreviewSessionApp(t)

	WriteTestThumb(t, previewSessionTestFile, thumb.SizeTile500)
	alice := previewSignInUser(t, app, "alice", "Alice123!")
	thumbPath := previewSessionUrls(alice.Preview)["Thumb"]

	t.Run("AppPasswordHeader", func(t *testing.T) {
		appSess, err := entity.AddClientSession("preview-session-app", conf.SessionMaxAge(), "*", authn.GrantPassword, entity.FindUserByName("alice"))
		require.NoError(t, err)
		t.Cleanup(func() { _ = appSess.Delete() })
		assertPreviewAdmitted(t, previewRequest(app, thumbPath, appSess.AuthToken()))
	})
	t.Run("ClientTokenOutOfScope", func(t *testing.T) {
		appSess, err := entity.AddClientSession("preview-session-webdav", conf.SessionMaxAge(), "webdav", authn.GrantPassword, entity.FindUserByName("alice"))
		require.NoError(t, err)
		t.Cleanup(func() { _ = appSess.Delete() })
		assertPreviewRefused(t, previewRequest(app, thumbPath, appSess.AuthToken()))
	})
	t.Run("ClientRoleDenied", func(t *testing.T) {
		client, err := entity.AddClient(form.Client{ClientName: "Preview Session Role None", AuthScope: "*", ClientRole: acl.RoleAliasNone, UserUID: entity.FindUserByName("alice").UserUID})
		require.NoError(t, err)
		t.Cleanup(func() { _ = client.Purge() })

		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/oauth/token", nil)
		sess := client.NewSession(c, authn.GrantClientCredentials)
		require.NoError(t, sess.Save())
		t.Cleanup(func() { _ = sess.Delete() })
		require.True(t, sess.IsClient())
		require.Equal(t, acl.RoleNone, sess.GetClientRole())
		require.Equal(t, alice.Preview, SessionPreviewToken(sess))

		assertPreviewRefused(t, previewRequest(app, thumbPath, sess.AuthToken()))
	})
	t.Run("AccountRoleDenied", func(t *testing.T) {
		assertPreviewAdmitted(t, previewRequest(app, thumbPath, "", alice.Cookie))
		setPreviewRules(t, acl.Roles{acl.RoleClient: acl.GrantFullAccess})
		assertPreviewRefused(t, previewRequest(app, thumbPath, "", alice.Cookie))
		assertPreviewRefused(t, previewRequest(app, thumbPath, alice.AuthToken))
	})
	t.Run("AppPasswordsDisabled", func(t *testing.T) {
		appSess, err := entity.AddClientSession("preview-session-disabled", conf.SessionMaxAge(), "*", authn.GrantPassword, entity.FindUserByName("alice"))
		require.NoError(t, err)
		t.Cleanup(func() { _ = appSess.Delete() })

		conf.Settings().Features.AppPasswords = false
		t.Cleanup(func() { conf.Settings().Features.AppPasswords = true })
		assertPreviewRefused(t, previewRequest(app, thumbPath, appSess.AuthToken()))
	})
	t.Run("AudienceToken", func(t *testing.T) {
		appSess, err := entity.AddClientSession("preview-session-audience", conf.SessionMaxAge(), "*", authn.GrantPassword, entity.FindUserByName("alice"))
		require.NoError(t, err)
		t.Cleanup(func() { _ = appSess.Delete() })
		require.NoError(t, entity.UnscopedDb().Model(&entity.Session{}).Where("id = ?", appSess.ID).UpdateColumn("auth_audience", "mcp").Error)
		entity.FlushUserSessionCache(appSess.UserUID)
		assertPreviewRefused(t, previewRequest(app, thumbPath, appSess.AuthToken()))
	})
	t.Run("SignedTokenWithoutCookie", func(t *testing.T) {
		_, _, signed := newPreviewClientSession(t, "*")
		assertPreviewAdmitted(t, previewRequest(app, "/api/v1/t/"+previewSessionTestFile+"/"+signed+"/tile_500", ""))
	})
	t.Run("InstanceTokenWithoutCookie", func(t *testing.T) {
		prev := entity.PreviewToken.Get(entity.TokenConfig)
		entity.PreviewToken.Set(entity.TokenConfig, "instance-preview-test")
		t.Cleanup(func() { entity.PreviewToken.Set(entity.TokenConfig, prev) })
		assertPreviewAdmitted(t, previewRequest(app, "/api/v1/t/"+previewSessionTestFile+"/instance-preview-test/tile_500", ""))
	})
	t.Run("CoarseDownloadTokenWithoutCookie", func(t *testing.T) {
		prev := tokens.CoarseDownload
		tokens.CoarseDownload = "coarse-preview-session-test"
		t.Cleanup(func() { tokens.CoarseDownload = prev })
		assertPreviewAdmitted(t, previewRequest(app, "/api/v1/t/"+previewSessionTestFile+"/coarse-preview-session-test/tile_500", ""))
	})
}

func TestInvalidPreviewToken_SessionRequiredHeaderFallback(t *testing.T) {
	withPreviewSessionRequired(t)
	app := newPreviewSessionApp(t)

	WriteTestThumb(t, previewSessionTestFile, thumb.SizeTile500)
	alice := previewSignInUser(t, app, "alice", "Alice123!")
	thumbPath := previewSessionUrls(alice.Preview)["Thumb"]

	prevAuth := limiter.Auth
	t.Cleanup(func() { limiter.Auth = prevAuth })
	limiter.Auth = limiter.NewLimit(rate.Every(24*time.Hour), 3)

	unknown := rnd.AuthToken()

	t.Run("FailedBearerFallsBackToCookie", func(t *testing.T) {
		assertPreviewAdmitted(t, previewRequest(app, thumbPath, unknown, alice.Cookie))
		assert.Less(t, limiter.Auth.IP("192.0.2.1").Tokens(), 3.0, "the failed header is charged")
	})
	t.Run("OverBudgetRefused", func(t *testing.T) {
		for limiter.Auth.IP("192.0.2.1").Tokens() >= 1 {
			limiter.Auth.Reserve("192.0.2.1")
		}

		assertPreviewRefused(t, previewRequest(app, thumbPath, unknown, alice.Cookie))
		assertPreviewAdmitted(t, previewRequest(app, thumbPath, "", alice.Cookie), "a cookie alone is not charged")
	})
}

func TestInvalidPreviewToken_Defaults(t *testing.T) {
	conf := withPreviewAuth(t)
	require.False(t, entity.PreviewSessionRequired)
	setTestSessionCookie(t, conf, true)

	app := newPreviewSessionApp(t)
	createPreviewSessionOriginals(t)
	alice := previewSignInUser(t, app, "alice", "Alice123!")

	// With preview-access token, previews load without the cookie, and refusals keep their headers.
	for name, path := range previewSessionUrls(alice.Preview) {
		w := previewRequest(app, path, "")
		assert.NotEqual(t, http.StatusForbidden, w.Code, name)
	}

	w := previewRequest(app, previewSessionUrls("unknown1")["Thumb"], "")
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Empty(t, w.Header().Get(header.CacheControl))
}

// previewUnitContext returns a preview request context with the auth token and session cookie values.
func previewUnitContext(authToken string, cookies ...string) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = sessionCookieRequest("/api/v1/t/hash/x/tile_500", authToken, cookies...)
	return c
}

// previewFixtureSession returns the stored fixture session with the preview token it currently holds.
func previewFixtureSession(t *testing.T, name string) *entity.Session {
	t.Helper()

	sess, err := entity.FindSession(entity.SessionFixtures.Pointer(name).ID)
	require.NoError(t, err)
	require.NotEmpty(t, sess.PreviewToken)

	return sess
}

func TestPreviewRequestSession(t *testing.T) {
	withPreviewSessionRequired(t)

	alice := previewFixtureSession(t, "alice")

	t.Run("Cookie", func(t *testing.T) {
		c := previewUnitContext("", sessionCookieValue(alice.ID))
		sess := previewRequestSession(c, alice.PreviewToken, previewThumbResources)
		require.NotNil(t, sess)
		assert.Equal(t, alice.ID, sess.ID)
		assert.Same(t, sess, previewRequestSession(c, alice.PreviewToken, previewThumbResources), "memoized")
		assert.Nil(t, PreviewSession(c), "the signed-token memo is separate")
	})
	t.Run("None", func(t *testing.T) {
		assert.Nil(t, previewRequestSession(previewUnitContext(""), alice.PreviewToken, previewThumbResources))
	})
}

func TestResolvePreviewRequestSession(t *testing.T) {
	withPreviewSessionRequired(t)

	alice := previewFixtureSession(t, "alice")
	bob := previewFixtureSession(t, "bob")
	aliceToken := entity.SessionFixtures.Pointer("alice").AuthToken()
	bobToken := entity.SessionFixtures.Pointer("bob").AuthToken()

	t.Run("Header", func(t *testing.T) {
		sess := resolvePreviewRequestSession(previewUnitContext(aliceToken), alice.PreviewToken, previewThumbResources)
		require.NotNil(t, sess)
		assert.Equal(t, alice.ID, sess.ID)
	})
	t.Run("HeaderOfOtherAccountWins", func(t *testing.T) {
		assert.Nil(t, resolvePreviewRequestSession(previewUnitContext(bobToken, sessionCookieValue(alice.ID)), alice.PreviewToken, previewThumbResources))
	})
	t.Run("CookieFallback", func(t *testing.T) {
		sess := resolvePreviewRequestSession(previewUnitContext(rnd.AuthToken(), sessionCookieValue(alice.ID)), alice.PreviewToken, previewThumbResources)
		require.NotNil(t, sess)
		assert.Equal(t, alice.ID, sess.ID)
	})
	t.Run("CookieOwningTheTokenWins", func(t *testing.T) {
		sess := resolvePreviewRequestSession(previewUnitContext("", sessionCookieValue(bob.ID), sessionCookieValue(alice.ID)), alice.PreviewToken, previewThumbResources)
		require.NotNil(t, sess)
		assert.Equal(t, alice.ID, sess.ID)
	})
	t.Run("UnknownCookieSession", func(t *testing.T) {
		assert.Nil(t, resolvePreviewRequestSession(previewUnitContext("", sessionCookieValue(rnd.SessionID(rnd.AuthToken()))), alice.PreviewToken, previewThumbResources))
	})
	t.Run("Cdn", func(t *testing.T) {
		c := previewUnitContext("", sessionCookieValue(alice.ID))
		c.Request.Header.Set(header.CdnHost, "cdn.example.com")
		assert.Nil(t, resolvePreviewRequestSession(c, alice.PreviewToken, previewThumbResources))
	})
}

func TestPreviewSessionAdmitted(t *testing.T) {
	withPreviewSessionRequired(t)

	alice := previewFixtureSession(t, "alice")
	c := previewUnitContext("")

	assert.True(t, previewSessionAdmitted(c, alice, alice.PreviewToken, previewThumbResources))
	assert.True(t, previewSessionAdmitted(c, alice, strings.ToUpper(alice.PreviewToken), previewThumbResources), "case as in the token registry")
	assert.False(t, previewSessionAdmitted(c, alice, alice.PreviewToken+"x", previewThumbResources))
	assert.False(t, previewSessionAdmitted(c, nil, alice.PreviewToken, previewThumbResources))
	assert.False(t, previewSessionAdmitted(c, &entity.Session{}, "", previewThumbResources))

	t.Run("RoleDenied", func(t *testing.T) {
		require.False(t, alice.IsClient())
		setPreviewRules(t, acl.Roles{acl.RoleClient: acl.GrantFullAccess})
		assert.False(t, previewSessionAdmitted(c, alice, alice.PreviewToken, previewThumbResources))
	})
	t.Run("RoleGranted", func(t *testing.T) {
		setPreviewRules(t, acl.Roles{alice.GetUserRole(): acl.Grant{acl.ActionView: true}})
		assert.True(t, previewSessionAdmitted(c, alice, alice.PreviewToken, previewThumbResources))
	})
}

func TestPreviewDenied(t *testing.T) {
	withPreviewSessionRequired(t)

	c := previewUnitContext("")

	t.Run("Success", func(t *testing.T) {
		assert.False(t, previewDenied(c, previewFixtureSession(t, "alice"), previewThumbResources))
	})
	t.Run("NotAdmitted", func(t *testing.T) {
		client, sess, _ := newPreviewClientSession(t, "*")
		require.False(t, previewDenied(c, sess, previewThumbResources))
		client.AuthEnabled = false
		require.NoError(t, client.SaveChanges("AuthEnabled"))
		require.True(t, sess.ScopePermitsAny(previewThumbResources, acl.ActionView))
		require.True(t, sess.GrantsForAny(previewThumbResources, acl.ActionView))
		assert.True(t, previewDenied(c, sess, previewThumbResources))
	})
	t.Run("OutOfScope", func(t *testing.T) {
		client, sess, _ := newPreviewClientSession(t, "webdav")
		require.False(t, client.Disabled())
		require.True(t, sess.GrantsForAny(previewThumbResources, acl.ActionView))
		assert.True(t, previewDenied(c, sess, previewThumbResources))
	})
	t.Run("RoleDenied", func(t *testing.T) {
		sess := previewFixtureSession(t, "alice")
		setPreviewRules(t, acl.Roles{acl.RoleClient: acl.GrantFullAccess})
		assert.True(t, previewDenied(c, sess, previewThumbResources))
	})
	t.Run("ClientAccountRoleDenied", func(t *testing.T) {
		sess, err := entity.AddClientSession("preview-denied-app", get.Config().SessionMaxAge(), "*", authn.GrantPassword, entity.FindUserByName("alice"))
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Delete() })
		require.True(t, sess.IsClient())
		require.False(t, previewDenied(c, sess, previewThumbResources))
		setPreviewRules(t, acl.Roles{sess.GetClientRole(): acl.GrantFullAccess})
		assert.True(t, previewDenied(c, sess, previewThumbResources))
	})
}

func TestPreviewTokenEqual(t *testing.T) {
	assert.True(t, previewTokenEqual("abc123", "abc123"))
	assert.True(t, previewTokenEqual("ABC123", "abc123"))
	assert.False(t, previewTokenEqual("abc124", "abc123"))
	assert.False(t, previewTokenEqual("", ""))
	assert.False(t, previewTokenEqual("abc123", ""))
}

func TestPreviewOperatorToken(t *testing.T) {
	prevInstance := entity.PreviewToken.Get(entity.TokenConfig)
	prevCoarse := tokens.CoarseDownload
	t.Cleanup(func() {
		entity.PreviewToken.Set(entity.TokenConfig, prevInstance)
		tokens.CoarseDownload = prevCoarse
	})

	entity.PreviewToken.Set(entity.TokenConfig, "instance-operator-test")
	tokens.CoarseDownload = "coarse-operator-test"

	assert.True(t, previewOperatorToken("instance-operator-test"))
	assert.True(t, previewOperatorToken("INSTANCE-operator-test"))
	assert.True(t, previewOperatorToken("coarse-operator-test"))
	assert.False(t, previewOperatorToken("alicepvt1"))
	assert.False(t, previewOperatorToken(""))
}

func TestPreviewSessionDenied(t *testing.T) {
	withPreviewSessionRequired(t)

	alice := previewFixtureSession(t, "alice")

	assert.False(t, previewSessionDenied(previewUnitContext("", sessionCookieValue(alice.ID)), alice.PreviewToken, previewThumbResources))
	assert.True(t, previewSessionDenied(previewUnitContext("", sessionCookieValue(alice.ID)), alice.PreviewToken+"x", previewThumbResources))
	assert.True(t, previewSessionDenied(previewUnitContext(""), alice.PreviewToken, previewThumbResources))
}

func TestInvalidPreviewToken_Internal(t *testing.T) {
	withPreviewSessionRequired(t)

	alice := previewFixtureSession(t, "alice")

	c := previewCtx(alice.PreviewToken, "")
	c.Request.AddCookie(&http.Cookie{Name: SessionCookie, Value: sessionCookieValue(alice.ID)}) //nolint:gosec // request cookie in a test
	assert.False(t, invalidPreviewToken(c, previewThumbResources))
	assert.True(t, invalidPreviewToken(previewCtx(alice.PreviewToken, ""), previewThumbResources))
	assert.True(t, invalidPreviewToken(previewCtx("unknown1", ""), previewThumbResources))
}

// capturePreviewWarnings records the system log and resets the preview warning intervals for the test.
func capturePreviewWarnings(t *testing.T) *logtest.Hook {
	t.Helper()

	logger, hook := logtest.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)

	prevLog, prevWithout, prevInvalid := event.SystemLog, previewWithoutSessionWarning, previewCookieInvalidWarning
	event.SystemLog = logger
	previewWithoutSessionWarning = &rate.Sometimes{Interval: time.Hour}
	previewCookieInvalidWarning = &rate.Sometimes{Interval: time.Hour}

	t.Cleanup(func() {
		event.SystemLog, previewWithoutSessionWarning, previewCookieInvalidWarning = prevLog, prevWithout, prevInvalid
	})

	return hook
}

func TestWarnPreviewWithoutSession(t *testing.T) {
	t.Run("NoCookie", func(t *testing.T) {
		hook := capturePreviewWarnings(t)
		warnPreviewWithoutSession(previewUnitContext(""), "")
		warnPreviewWithoutSession(previewUnitContext(""), "")

		entries := hook.AllEntries()
		require.Len(t, entries, 2)
		assert.Equal(t, logrus.WarnLevel, entries[0].Level)
		assert.Equal(t, logrus.DebugLevel, entries[1].Level, "repeated within the hour")
		assert.Contains(t, entries[0].Message, "check that your proxy forwards the Cookie header")
	})
	t.Run("CookieDoesNotVerify", func(t *testing.T) {
		hook := capturePreviewWarnings(t)
		warnPreviewWithoutSession(previewUnitContext("", "forged"), "")
		warnPreviewWithoutSession(previewUnitContext(""), "")

		entries := hook.AllEntries()
		require.Len(t, entries, 2)
		assert.Equal(t, logrus.WarnLevel, entries[0].Level)
		assert.Contains(t, entries[0].Message, "check that all replicas use the same signing key")
		assert.Equal(t, logrus.WarnLevel, entries[1].Level, "each message has its own interval")
	})
	t.Run("AuthHeader", func(t *testing.T) {
		hook := capturePreviewWarnings(t)
		warnPreviewWithoutSession(previewUnitContext(""), rnd.AuthToken())
		assert.Empty(t, hook.AllEntries())
	})
}

func TestFindSessionByToken(t *testing.T) {
	prevAuth := limiter.Auth
	t.Cleanup(func() { limiter.Auth = prevAuth })
	limiter.Auth = limiter.NewLimit(rate.Every(24*time.Hour), 3)

	alice := entity.SessionFixtures.Pointer("alice")
	const clientIp = "198.51.100.7"

	t.Run("Success", func(t *testing.T) {
		sess, err := findSessionByToken(clientIp, alice.AuthToken(), entity.PeekSession)
		require.NoError(t, err)
		assert.Equal(t, alice.ID, sess.ID)
		assert.Equal(t, 3.0, limiter.Auth.IP(clientIp).Tokens())
	})
	t.Run("TokenRequired", func(t *testing.T) {
		_, err := findSessionByToken(clientIp, "", entity.PeekSession)
		assert.ErrorIs(t, err, authn.ErrTokenRequired)
	})
	t.Run("InvalidFormatNotCharged", func(t *testing.T) {
		_, err := findSessionByToken(clientIp, "not-a-token", entity.PeekSession)
		assert.ErrorIs(t, err, authn.ErrInvalidToken)
		assert.Equal(t, 3.0, limiter.Auth.IP(clientIp).Tokens())
	})
	t.Run("UnknownCharged", func(t *testing.T) {
		_, err := findSessionByToken(clientIp, rnd.AuthToken(), entity.PeekSession)
		assert.ErrorIs(t, err, authn.ErrInvalidToken)
		assert.Less(t, limiter.Auth.IP(clientIp).Tokens(), 3.0)
	})
	t.Run("RateLimited", func(t *testing.T) {
		for limiter.Auth.IP(clientIp).Tokens() >= 1 {
			limiter.Auth.Reserve(clientIp)
		}

		_, err := findSessionByToken(clientIp, alice.AuthToken(), entity.PeekSession)
		assert.ErrorIs(t, err, authn.ErrRateLimitExceeded)
	})
}

func TestPreviewWarningIntervals(t *testing.T) {
	assert.NotSame(t, previewWithoutSessionWarning, previewCookieInvalidWarning, "each message has its own interval")
	assert.Equal(t, time.Hour, previewWithoutSessionWarning.Interval)
	assert.Equal(t, time.Hour, previewCookieInvalidWarning.Interval)
}

func TestAddPreviewRefusalHeader(t *testing.T) {
	newContext := func() (*gin.Context, *httptest.ResponseRecorder) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		return c, w
	}

	t.Run("SessionRequired", func(t *testing.T) {
		withPreviewSessionRequired(t)
		c, w := newContext()
		AddPreviewRefusalHeader(c)
		assert.Equal(t, header.CacheControlNoStore, w.Header().Get(header.CacheControl))
	})
	t.Run("Token", func(t *testing.T) {
		prev := entity.PreviewSessionRequired
		entity.PreviewSessionRequired = false
		t.Cleanup(func() { entity.PreviewSessionRequired = prev })
		c, w := newContext()
		AddPreviewRefusalHeader(c)
		assert.Empty(t, w.Header().Get(header.CacheControl))
	})
}

func TestGetVideo_AttachmentRefused(t *testing.T) {
	t.Run("SessionRequired", func(t *testing.T) {
		withPreviewSessionRequired(t)
		app := newPreviewSessionApp(t)
		createPreviewSessionOriginals(t)
		alice := previewSignInUser(t, app, "alice", "Alice123!")
		videoPath := previewSessionUrls(alice.Preview)["Video"]

		setDownloadSettings(t, false, false, false)
		assertPreviewRefused(t, previewRequest(app, videoPath+"?download=1", "", alice.Cookie))
		assertPreviewAdmitted(t, previewRequest(app, videoPath, "", alice.Cookie), "inline playback")
	})
	t.Run("Token", func(t *testing.T) {
		conf := withPreviewAuth(t)
		require.False(t, entity.PreviewSessionRequired)
		setTestSessionCookie(t, conf, true)
		app := newPreviewSessionApp(t)
		createPreviewSessionOriginals(t)
		alice := previewSignInUser(t, app, "alice", "Alice123!")
		videoPath := previewSessionUrls(alice.Preview)["Video"]

		setDownloadSettings(t, false, false, false)
		w := previewRequest(app, videoPath+"?download=1", "")
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.Empty(t, w.Header().Get(header.CacheControl), "token mode keeps the previous headers")
		assert.NotEqual(t, http.StatusForbidden, previewRequest(app, videoPath, "").Code, "inline playback")
	})
}
