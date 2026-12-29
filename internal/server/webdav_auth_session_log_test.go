package server

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/authn"
	"github.com/photoprism/photoprism/pkg/log/dummy"
)

func TestWebDAVAuth_SessionLines(t *testing.T) {
	conf := config.TestConfig()
	webdavHandler := WebDAVAuth(conf)

	origLogin, origAuth := limiter.Login, limiter.Auth
	t.Cleanup(func() { limiter.Login, limiter.Auth = origLogin, origAuth })
	limiter.Login = limiter.NewLimit(rate.Every(time.Millisecond), 100)
	limiter.Auth = limiter.NewLimit(rate.Every(time.Millisecond), 100)

	webdavLogins.Reset()
	t.Cleanup(webdavLogins.Reset)

	signedIn := false

	// login signs in with Basic authentication, as the Community Edition does, and returns the session lines printed.
	login := func(t *testing.T, name, password string) []string {
		t.Helper()

		origAudit, origSystem := event.AuditLog, event.SystemLog
		logger, hook := test.NewNullLogger()
		logger.SetLevel(logrus.InfoLevel)
		event.AuditLog, event.SystemLog = dummy.NewLogger(), logger
		t.Cleanup(func() { event.AuditLog, event.SystemLog = origAudit, origSystem })

		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = &http.Request{Header: make(http.Header), RemoteAddr: "198.51.100.91:1234"}
		c.Request.SetBasicAuth(name, password)

		entity.FlushSessionCache()
		t.Cleanup(entity.FlushSessionCache)
		webdavHandler(c)
		signedIn = c.Writer.Status() == http.StatusOK

		var lines []string

		for _, e := range hook.AllEntries() {
			if strings.HasPrefix(e.Message, event.AuditPrefix) {
				lines = append(lines, e.Level.String()+" "+e.Message)
			}
		}

		return lines
	}

	t.Run("InvalidPassword", func(t *testing.T) {
		assert.Equal(t, []string{"error audit: 198.51.100.91 › webdav › login as 'alice' › invalid credentials"}, login(t, "alice", "wrong-password"))
	})
	t.Run("Succeeded", func(t *testing.T) {
		assert.Equal(t, []string{"info audit: 198.51.100.91 › webdav › login as 'alice' › succeeded"}, login(t, "alice", "Alice123!"))
	})
	t.Run("NameAsLookedUp", func(t *testing.T) {
		// The line names the account as the lookup cleaned it, so a quote typed after the name changes nothing.
		assert.Equal(t, []string{"error audit: 198.51.100.91 › webdav › login as 'alice' › invalid credentials"}, login(t, "alice'", "wrong-password"))
	})
	t.Run("RepeatedOnce", func(t *testing.T) {
		login(t, "alice", "Alice123!")
		assert.Empty(t, login(t, "alice", "Alice123!"))
		assert.True(t, signedIn)
		assert.Len(t, login(t, "alice", "wrong-password"), 1, "every failure is logged")
		assert.Len(t, login(t, "alice", "Alice123!"), 1, "a success after a failure is logged")
		assert.Empty(t, login(t, "alice", "Alice123!"))
	})
	t.Run("AppPassword", func(t *testing.T) {
		sess, err := entity.AddClientSession("Test Phone", 3600, "webdav", authn.GrantPassword, entity.FindUserByName("alice"))
		require.NoError(t, err)
		t.Cleanup(func() { _ = sess.Delete() })

		assert.Equal(t, []string{"info audit: 198.51.100.91 › session " + sess.RefID + " › login as 'alice' › app password › succeeded"}, login(t, "alice", sess.AuthToken()))
		assert.True(t, signedIn)
		assert.Empty(t, login(t, "alice", sess.AuthToken()))
		assert.True(t, signedIn)
	})
}

func TestWebDAVAuth_SessionActivity(t *testing.T) {
	webdavLogins.Reset()
	t.Cleanup(webdavLogins.Reset)

	webdavHandler := WebDAVAuth(config.TestConfig())
	alice := entity.FindUserByName("alice")
	sess, err := entity.AddClientSession("Test Phone", 3600, "webdav", authn.GrantPassword, alice)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sess.Delete() })
	log := activitytest.Start(t)

	login := func(name, password string) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = &http.Request{Method: http.MethodGet, Header: make(http.Header), RemoteAddr: "198.51.100.92:1234"}
		c.Request.SetBasicAuth(name, password)
		entity.FlushSessionCache()
		webdavHandler(c)
	}

	t.Cleanup(entity.FlushSessionCache)

	t.Run("AppPassword", func(t *testing.T) {
		login("alice", sess.AuthToken())
		login("alice", sess.AuthToken())
		e := log.One(activity.ChannelSession, activity.ActionLogin)
		assert.Equal(t, []string{alice.UserUID, "webdav", "Test Phone", sess.RefID, "application", "succeeded"}, []string{e.UserUID, e.Source, e.ClientName, e.SessionRef, e.AuthProvider, e.Outcome})
		assert.NotContains(t, e.JSON(), sess.AuthToken())
	})
	t.Run("AccountPassword", func(t *testing.T) {
		login("alice", "wrong-password")
		e := log.One(activity.ChannelSession, activity.ActionLogin)
		assert.Equal(t, []string{alice.UserUID, "webdav", "failed", "invalid credentials"}, []string{e.UserUID, e.Source, e.Outcome, e.Message})
		login("alice", "Alice123!")
		login("alice", "Alice123!")
		assert.Equal(t, "succeeded", log.One(activity.ChannelSession, activity.ActionLogin).Outcome)
	})
	t.Run("UnknownName", func(t *testing.T) {
		login("nobody-here", "wrong-password")
		assert.Empty(t, log.Events())
	})
}

func TestWebDAVLoginKey(t *testing.T) {
	user := &entity.User{UserUID: "uqxetse3cy5eo9z2"}
	app := (&entity.Session{RefID: "sessxbuq1iks"}).SetProvider(authn.ProviderApplication)

	keys := []string{
		webDAVLoginKey(nil, user, "192.0.2.1"),
		webDAVLoginKey(nil, user, "192.0.2.2"),
		webDAVLoginKey(app, user, "192.0.2.1"),
		webDAVLoginKey(&entity.Session{ClientUID: "cs5cpu17n6gj2qo5"}, user, "192.0.2.1"),
		webDAVLoginKey(&entity.Session{AuthID: "gsxetse3cy5eo9z2", AuthProvider: authn.ProviderOAuthApp.String()}, user, "192.0.2.1"),
	}

	assert.Len(t, slices.Compact(slices.Sorted(slices.Values(keys))), len(keys))

	// A new access token of the same connected app or client is the same app.
	assert.Equal(t, keys[4], webDAVLoginKey(&entity.Session{AuthID: "gsxetse3cy5eo9z2", AuthProvider: authn.ProviderOAuthApp.String(), RefID: "sessxbuq1ikt"}, user, "192.0.2.1"))
	assert.Equal(t, keys[3], webDAVLoginKey(&entity.Session{ClientUID: "cs5cpu17n6gj2qo5", RefID: "sessxbuq1ikt"}, user, "192.0.2.1"))
}
