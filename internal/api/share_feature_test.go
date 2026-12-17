package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// shareFixture is the share link fixture the tests open and redeem.
var shareFixture = entity.LinkFixtures["1jxf3jfn2k"]

// setSharing turns sharing on or off in the global settings until the test ends.
func setSharing(t *testing.T, enabled bool) {
	t.Helper()
	setFeatures(t, func(f *customize.FeatureSettings) { f.Share = enabled })
}

// keepLinkViews restores the view count of the share link fixture when the test ends.
func keepLinkViews(t *testing.T) {
	t.Helper()

	var link entity.Link
	require.NoError(t, entity.Db().Where("link_uid = ?", shareFixture.LinkUID).First(&link).Error)

	t.Cleanup(func() {
		assert.NoError(t, entity.UnscopedDb().Model(&entity.Link{}).Where("link_uid = ?", link.LinkUID).UpdateColumn("link_views", link.LinkViews).Error)
	})
}

// linkViews returns the stored view count of the share link fixture.
func linkViews(t *testing.T) uint {
	t.Helper()

	var link entity.Link
	require.NoError(t, entity.Db().Where("link_uid = ?", shareFixture.LinkUID).First(&link).Error)

	return link.LinkViews
}

// withoutUserShare removes the user's share of the album for the test, and restores it and the
// view count of the share link fixture when the test ends.
func withoutUserShare(t *testing.T, user *entity.User, shareUID string) {
	t.Helper()

	prior := entity.FindUserShare(entity.UserShare{UserUID: user.UserUID, ShareUID: shareUID})
	keepLinkViews(t)

	t.Cleanup(func() {
		if prior == nil {
			assert.NoError(t, entity.UnscopedDb().Delete(&entity.UserShare{}, "user_uid = ? AND share_uid = ?", user.UserUID, shareUID).Error)
		} else {
			assert.NoError(t, entity.UnscopedDb().Save(prior).Error)
		}

		user.RefreshShares()
	})

	if prior != nil {
		require.NoError(t, entity.UnscopedDb().Delete(prior).Error)
		user.RefreshShares()
	}
}

// deleteSessionOnCleanup deletes the session of the auth token when the test ends.
func deleteSessionOnCleanup(t *testing.T, authToken string) {
	t.Helper()

	t.Cleanup(func() {
		if sess, err := entity.FindSession(rnd.SessionID(authToken)); err == nil {
			_ = sess.Delete()
		}
	})
}

func TestShareDisabled(t *testing.T) {
	t.Run("Enabled", func(t *testing.T) {
		setSharing(t, true)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)

		assert.False(t, shareDisabled(c, "/library/"))
		assert.False(t, c.Writer.Written())
	})
	t.Run("Disabled", func(t *testing.T) {
		setSharing(t, false)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/s/abc", nil)

		assert.True(t, shareDisabled(c, "/library/"))
		assert.Equal(t, http.StatusTemporaryRedirect, w.Code)
		assert.Equal(t, "/library/", w.Header().Get("Location"))
	})
}

func TestShareFeatureSwitch_Routes(t *testing.T) {
	newLink := func(t *testing.T) entity.Link {
		t.Helper()

		link := entity.NewLink(rnd.GenerateUID(entity.AlbumUID), false, false)
		require.NoError(t, link.Save())
		t.Cleanup(func() { assert.NoError(t, link.Delete()) })

		return link
	}

	t.Run("ShareToken", func(t *testing.T) {
		app, router, conf := NewApiTest()
		app.LoadHTMLFiles(conf.TemplateFiles()...)
		ShareToken(router)
		link := newLink(t)
		path := "/api/v1/" + link.LinkToken

		setSharing(t, true)
		r := PerformRequest(app, http.MethodGet, path)
		assert.Equal(t, http.StatusOK, r.Code)
		invalid := PerformRequest(app, http.MethodGet, "/api/v1/"+rnd.Base36(10))

		setSharing(t, false)
		r = PerformRequest(app, http.MethodGet, path)

		// The response is the same as for a token that does not exist while sharing is on.
		assert.Equal(t, http.StatusTemporaryRedirect, r.Code)
		assert.Equal(t, invalid.Code, r.Code)
		assert.Equal(t, invalid.Header().Get("Location"), r.Header().Get("Location"))
	})
	t.Run("ShareTokenShared", func(t *testing.T) {
		app, router, conf := NewApiTest()
		app.LoadHTMLFiles(conf.TemplateFiles()...)
		ShareTokenShared(router)
		path := "/api/v1/" + shareFixture.LinkToken + "/" + shareFixture.ShareUID

		setSharing(t, true)
		r := PerformRequest(app, http.MethodGet, path)
		require.Equal(t, http.StatusOK, r.Code)
		invalid := PerformRequest(app, http.MethodGet, "/api/v1/"+shareFixture.LinkToken+"/"+rnd.GenerateUID(entity.AlbumUID))

		setSharing(t, false)
		r = PerformRequest(app, http.MethodGet, path)

		// The response is the same as for a link that does not exist while sharing is on.
		assert.Equal(t, http.StatusTemporaryRedirect, r.Code)
		assert.Equal(t, invalid.Code, r.Code)
		assert.Equal(t, invalid.Header().Get("Location"), r.Header().Get("Location"))
	})
	t.Run("SharePreview", func(t *testing.T) {
		app, router, conf := NewApiTest()
		SharePreview(router)

		// A cached preview is served without composing one, so the switch is the only difference.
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

		path := "/api/v1/" + shareFixture.LinkToken + "/" + shareFixture.ShareUID + "/preview"

		setSharing(t, true)
		r := PerformRequest(app, http.MethodGet, path)
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, "cached preview", r.Body.String())

		setSharing(t, false)
		r = PerformRequest(app, http.MethodGet, path)
		assert.Equal(t, http.StatusTemporaryRedirect, r.Code)
		assert.Equal(t, conf.SitePreview(), r.Header().Get("Location"))
	})
}

func TestShareFeatureSwitch_CreateSession(t *testing.T) {
	testentity.CleanupTestUsersClearLoginAt(t, 5)
	tokenBody := `{"token": "` + shareFixture.LinkToken + `"}`

	t.Run("VisitorEnabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		installAuthBudget(t, 10)
		keepLinkViews(t)
		setSharing(t, true)
		CreateSession(router)

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", tokenBody)

		require.Equal(t, http.StatusOK, r.Code)
		deleteSessionOnCleanup(t, gjson.Get(r.Body.String(), "access_token").String())
		assert.Contains(t, gjson.Get(r.Body.String(), "data.shares").String(), shareFixture.ShareUID)
	})
	t.Run("VisitorDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		installAuthBudget(t, 10)
		keepLinkViews(t)
		CreateSession(router)
		setSharing(t, false)

		orig := event.AuditLog
		logger, hook := logtest.NewNullLogger()
		logger.SetLevel(logrus.TraceLevel)
		event.AuditLog = logger
		t.Cleanup(func() { event.AuditLog = orig })

		views := linkViews(t)
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", tokenBody)

		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrFeatureDisabled), gjson.Get(r.Body.String(), "error").String())
		assert.Empty(t, gjson.Get(r.Body.String(), "access_token").String())
		assert.Equal(t, views, linkViews(t), "nothing is redeemed")

		var audited bool

		for _, entry := range hook.AllEntries() {
			if entry.Level == logrus.WarnLevel && strings.Contains(entry.Message, "share › feature disabled") {
				audited = true
			}
		}

		assert.True(t, audited, "the refusal is audited")
	})
	t.Run("SignedInDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		installAuthBudget(t, 10)
		alice := entity.UserFixtures.Pointer("alice")
		withoutUserShare(t, alice, shareFixture.ShareUID)
		authToken := AuthenticateUser(t, app, router, "alice", "Alice123!")
		deleteSessionOnCleanup(t, authToken)
		GetSession(router)
		setSharing(t, false)

		r := AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/session", tokenBody, authToken)

		assert.Equal(t, http.StatusForbidden, r.Code)
		assert.Equal(t, i18n.Msg(i18n.ErrFeatureDisabled), gjson.Get(r.Body.String(), "error").String())
		assert.Nil(t, entity.FindUserShare(entity.UserShare{UserUID: alice.UserUID, ShareUID: shareFixture.ShareUID}))

		// The session stays signed in.
		r = AuthenticatedRequest(app, http.MethodGet, "/api/v1/session", authToken)
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("CredentialsDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		installAuthBudget(t, 10)
		alice := entity.UserFixtures.Pointer("alice")
		withoutUserShare(t, alice, shareFixture.ShareUID)
		CreateSession(router)
		setSharing(t, false)

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", `{"username": "alice", "password": "Alice123!", "token": "`+shareFixture.LinkToken+`"}`)

		require.Equal(t, http.StatusOK, r.Code)
		deleteSessionOnCleanup(t, gjson.Get(r.Body.String(), "access_token").String())
		assert.Equal(t, "alice", gjson.Get(r.Body.String(), "user.Name").String())
		assert.Nil(t, entity.FindUserShare(entity.UserShare{UserUID: alice.UserUID, ShareUID: shareFixture.ShareUID}))
	})
	t.Run("RedeemedBeforeDisabled", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		installAuthBudget(t, 10)
		keepLinkViews(t)
		setSharing(t, true)
		CreateSession(router)
		GetAlbum(router)

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/session", tokenBody)
		require.Equal(t, http.StatusOK, r.Code)
		authToken := gjson.Get(r.Body.String(), "access_token").String()
		deleteSessionOnCleanup(t, authToken)

		setSharing(t, false)

		// Access redeemed before sharing was turned off is kept until the session ends.
		r = AuthenticatedRequest(app, http.MethodGet, "/api/v1/albums/"+shareFixture.ShareUID, authToken)
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, shareFixture.ShareUID, gjson.Get(r.Body.String(), "UID").String())
	})
}
