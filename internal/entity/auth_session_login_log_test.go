package entity

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/log/dummy"
	"github.com/photoprism/photoprism/pkg/time/unix"
)

// captureSessionLines makes the audit logger the dummy logger, as in the Community Edition, and returns a function
// that lists the audit lines the system log printed, each prefixed with its level.
func captureSessionLines(t *testing.T) func() []string {
	t.Helper()

	origAudit, origSystem := event.AuditLog, event.SystemLog
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.InfoLevel)
	event.AuditLog, event.SystemLog = dummy.NewLogger(), logger
	t.Cleanup(func() { event.AuditLog, event.SystemLog = origAudit, origSystem })

	return func() (lines []string) {
		for _, e := range hook.AllEntries() {
			if strings.HasPrefix(e.Message, event.AuditPrefix) {
				lines = append(lines, e.Level.String()+" "+e.Message)
			}
		}

		return lines
	}
}

// loginContext returns a request context for a sign-in from 1.2.3.4.
func loginContext(frm form.Login) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/session", form.AsReader(frm))
	c.Request.RemoteAddr = "1.2.3.4:5678"
	return c
}

func TestAuthLocal_SessionLines(t *testing.T) {
	cleanupTestSaveSessions(t, "alice_token_personal")
	// login signs in with the form and returns the session lines it printed.
	login := func(t *testing.T, frm form.Login) (*Session, []string) {
		t.Helper()
		lines := captureSessionLines(t)
		m := NewSession(unix.Day, 0)
		_, _, _ = AuthLocal(FindUserByName(frm.Username), frm, m, loginContext(frm))
		return m, lines()
	}

	t.Run("Succeeded", func(t *testing.T) {
		m, lines := login(t, form.Login{Username: "alice", Password: "Alice123!"})
		assert.Equal(t, []string{"info audit: 1.2.3.4 › session " + m.RefID + " › login as 'alice' › succeeded"}, lines)
	})
	t.Run("InvalidPassword", func(t *testing.T) {
		m, lines := login(t, form.Login{Username: "alice", Password: "photoprism"})
		assert.Equal(t, []string{"error audit: 1.2.3.4 › session " + m.RefID + " › login as 'alice' › invalid password"}, lines)
	})
	t.Run("AccountNotFound", func(t *testing.T) {
		m, lines := login(t, form.Login{Username: "nobody-session-lines", Password: "photoprism"})
		assert.Equal(t, []string{"warning audit: 1.2.3.4 › session " + m.RefID + " › login as 'nobody-session-lines' › account not found"}, lines)
	})
	t.Run("PasscodeRequired", func(t *testing.T) {
		m, lines := login(t, form.Login{Username: "jane", Password: "Jane123!"})
		assert.Equal(t, []string{"info audit: 1.2.3.4 › session " + m.RefID + " › login as 'jane' › passcode required"}, lines)
	})
	t.Run("InvalidPasscode", func(t *testing.T) {
		m, lines := login(t, form.Login{Username: "jane", Password: "Jane123!", Code: "xxxxxx"})
		assert.Equal(t, []string{"error audit: 1.2.3.4 › session " + m.RefID + " › login as 'jane' › invalid passcode"}, lines)
	})
	t.Run("AccountDisabled", func(t *testing.T) {
		m, lines := login(t, form.Login{Username: "deleted", Password: "photoprism"})
		require.Len(t, lines, 1)
		assert.True(t, strings.HasPrefix(lines[0], "warning audit: 1.2.3.4 › session "+m.RefID+" › login as 'deleted' › "), lines[0])
	})
	t.Run("AppPasswordOtherUser", func(t *testing.T) {
		//nolint:gosec // G101: Static password fixture is intentional for login tests.
		m, lines := login(t, form.Login{Username: "bob", Password: "DIbS8T-uyGMe1-R3fmTv-vVaR35"})
		require.Len(t, lines, 1)
		assert.True(t, strings.HasPrefix(lines[0], "error audit: 1.2.3.4 › session "+m.RefID+" › login as 'bob' › app password › "), lines[0])
		assert.NotContains(t, lines[0], "DIbS8T")
	})
	t.Run("AppPassword", func(t *testing.T) {
		//nolint:gosec // G101: Static password fixture is intentional for login tests.
		m, lines := login(t, form.Login{Username: "alice", Password: "DIbS8T-uyGMe1-R3fmTv-vVaR35"})
		assert.Equal(t, []string{"info audit: 1.2.3.4 › session " + m.RefID + " › login as 'alice' › app password › succeeded"}, lines)
		assert.NotContains(t, lines[0], "DIbS8T")
	})
	t.Run("NoSession", func(t *testing.T) {
		// Callers without a session, such as WebDAV, write the line themselves.
		lines := captureSessionLines(t)
		frm := form.Login{Username: "alice", Password: "photoprism"}
		_, _, _ = AuthLocal(FindUserByName("alice"), frm, nil, loginContext(frm))
		assert.Empty(t, lines())
	})
}

func TestAuthLocal_ProviderLine(t *testing.T) {
	// provider stores an account with the provider and returns it, removing it after the test.
	provider := func(t *testing.T, name, value string) *User {
		t.Helper()
		m := NewUser()
		m.UserName, m.UserRole, m.AuthProvider, m.CanLogin = name, "admin", value, true
		require.NoError(t, Db().Create(m).Error)
		t.Cleanup(func() { assert.NoError(t, UnscopedDb().Delete(&User{}, "user_uid = ?", m.UserUID).Error) })
		return m
	}

	// login signs in as the account and returns the session lines and the stored provider afterwards.
	login := func(t *testing.T, m *User) (*Session, []string, string) {
		t.Helper()
		lines := captureSessionLines(t)
		s := NewSession(unix.Day, 0)
		frm := form.Login{Username: m.UserName, Password: "provider-line-password"}
		_, _, err := AuthLocal(FindUserByName(m.UserName), frm, s, loginContext(frm))
		require.Error(t, err)
		return s, lines(), FindUserByUID(m.UserUID).AuthProvider
	}

	t.Run("Unsupported", func(t *testing.T) {
		// An LDAP account in an edition that signs it in only locally, e.g. the Community Edition.
		s, lines, stored := login(t, provider(t, "provider-line-ldap", "ldap"))
		assert.Equal(t, []string{"warning audit: 1.2.3.4 › session " + s.RefID + " › login as 'provider-line-ldap' › provider 'ldap' › local authentication disabled"}, lines)
		assert.Equal(t, "ldap", stored)
	})
	t.Run("Unknown", func(t *testing.T) {
		s, lines, stored := login(t, provider(t, "provider-line-typo", "ldpa"))
		assert.Equal(t, []string{"warning audit: 1.2.3.4 › session " + s.RefID + " › login as 'provider-line-typo' › provider 'ldpa' › unknown provider"}, lines)
		assert.Equal(t, "ldpa", stored)
	})
	t.Run("LegacyValue", func(t *testing.T) {
		// A value written without SetProvider is printed as stored, not as ProviderType.String normalizes it.
		s, lines, _ := login(t, provider(t, "provider-line-legacy", "password"))
		assert.Equal(t, []string{"warning audit: 1.2.3.4 › session " + s.RefID + " › login as 'provider-line-legacy' › provider 'password' › unknown provider"}, lines)
	})
}
