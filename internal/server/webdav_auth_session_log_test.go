package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/log/dummy"
)

func TestWebDAVAuth_SessionLines(t *testing.T) {
	conf := config.TestConfig()
	webdavHandler := WebDAVAuth(conf)

	origLogin, origAuth := limiter.Login, limiter.Auth
	t.Cleanup(func() { limiter.Login, limiter.Auth = origLogin, origAuth })
	limiter.Login = limiter.NewLimit(rate.Every(time.Millisecond), 100)
	limiter.Auth = limiter.NewLimit(rate.Every(time.Millisecond), 100)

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
}
