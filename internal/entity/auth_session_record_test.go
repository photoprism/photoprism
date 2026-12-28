package entity

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/authn"
)

func TestNewSessionRecord(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/session?t=secret", nil)
	c.Request.Header.Set("User-Agent", "Test")
	alice := FindUserByName("alice")

	t.Run("NotRecorded", func(t *testing.T) {
		assert.Equal(t, event.SessionRecord{}, NewSessionRecord(c, alice, ""))
	})

	prev := event.SetSessionRecorder(func(event.SessionEvent, logrus.Level) {})
	t.Cleanup(func() { event.SetSessionRecorder(prev) })

	t.Run("Account", func(t *testing.T) {
		assert.Equal(t, event.SessionRecord{UserUID: alice.UserUID, UserName: "alice", UserRole: "admin", AuthProvider: alice.AuthProvider,
			Endpoint: "POST", RemoteAddr: "192.0.2.1", UserAgent: "Test", Status: http.StatusUnauthorized}, NewSessionRecord(c, alice, ""))
	})
	t.Run("Provider", func(t *testing.T) {
		assert.Equal(t, "oidc", NewSessionRecord(c, alice, authn.ProviderOIDC).AuthProvider)
	})
	t.Run("NoAccount", func(t *testing.T) {
		for _, user := range []*User{nil, {}, &Visitor, &UnknownUser} {
			assert.True(t, NewSessionRecord(c, user, "").Empty())
		}
	})
	t.Run("NoRequest", func(t *testing.T) {
		assert.Equal(t, alice.UserUID, NewSessionRecord(nil, alice, "").UserUID)
	})
}
