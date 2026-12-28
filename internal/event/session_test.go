package event

import (
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/pkg/log/dummy"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// sessionLoggers holds the hooks of the loggers useSessionLoggers installs and counts the recorded events.
type sessionLoggers struct {
	audit, system *test.Hook
	recorded      int
}

// useSessionLoggers installs an audit logger at the level, or the dummy logger if dummyAudit is true, a system
// logger at systemLevel and a recorder, as the editions configure them.
func useSessionLoggers(t *testing.T, dummyAudit bool, auditLevel, systemLevel logrus.Level) *sessionLoggers {
	t.Helper()

	origAudit, origSystem := AuditLog, SystemLog
	l := &sessionLoggers{}

	if dummyAudit {
		AuditLog = dummy.NewLogger()
		l.audit = &test.Hook{}
	} else {
		logger, hook := test.NewNullLogger()
		logger.SetLevel(auditLevel)
		AuditLog, l.audit = logger, hook
	}

	systemLogger, systemHook := test.NewNullLogger()
	systemLogger.SetLevel(systemLevel)
	SystemLog, l.system = systemLogger, systemHook

	prevRecorder := SetAuditRecorder(func(Data) { l.recorded++ })

	t.Cleanup(func() {
		AuditLog, SystemLog = origAudit, origSystem
		SetAuditRecorder(prevRecorder)
	})

	return l
}

// published returns the number of audit hub events that fn publishes.
func published(t *testing.T, fn func()) int {
	t.Helper()

	s := Subscribe(string(acl.ChannelAudit) + ".log.*")
	defer Unsubscribe(s)

	fn()

	count := 0

	for {
		select {
		case <-s.Receiver:
			count++
		case <-time.After(50 * time.Millisecond):
			return count
		}
	}
}

// failedLogin is a failed password sign-in in the format of the issue.
var failedLogin = SessionEvent{ClientIP: "172.16.100.1", RefID: "sessxbuq1iks", UserName: "alice", Action: SessionLogin, Outcome: "invalid password"}

// failedLoginLine is the line of failedLogin.
const failedLoginLine = "audit: 172.16.100.1 › session sessxbuq1iks › login as 'alice' › invalid password"

func TestSessionEvent_Routing(t *testing.T) {
	succeeded := SessionEvent{ClientIP: "172.16.100.1", RefID: "sessxbuq1iks", UserName: "alice", Action: SessionLogin, Outcome: status.Succeeded}

	t.Run("CommunityEdition", func(t *testing.T) {
		// The dummy audit logger prints nothing, so both lines go to the system log, and Audit still publishes them.
		l := useSessionLoggers(t, true, logrus.InfoLevel, logrus.InfoLevel)

		assert.Equal(t, 1, published(t, func() { SessionWarn(failedLogin) }))
		assert.Equal(t, 1, published(t, func() { SessionInfo(succeeded) }))

		require.Len(t, l.system.AllEntries(), 2)
		assert.Equal(t, logrus.WarnLevel, l.system.AllEntries()[0].Level)
		assert.Equal(t, failedLoginLine, l.system.AllEntries()[0].Message)
		assert.Equal(t, logrus.InfoLevel, l.system.AllEntries()[1].Level)
		assert.Equal(t, "audit: 172.16.100.1 › session sessxbuq1iks › login as 'alice' › succeeded", l.system.AllEntries()[1].Message)
	})
	t.Run("AuditAtWarning", func(t *testing.T) {
		// As in Plus: failures print through the audit logger, successes through the system log, each once.
		l := useSessionLoggers(t, false, logrus.WarnLevel, logrus.InfoLevel)

		assert.Equal(t, 1, published(t, func() { SessionWarn(failedLogin) }))
		assert.Equal(t, 1, published(t, func() { SessionInfo(succeeded) }))

		require.Len(t, l.audit.AllEntries(), 1)
		assert.Equal(t, failedLoginLine, l.audit.LastEntry().Message)
		require.Len(t, l.system.AllEntries(), 1)
		assert.Equal(t, logrus.InfoLevel, l.system.LastEntry().Level)
		assert.Equal(t, "audit: 172.16.100.1 › session sessxbuq1iks › login as 'alice' › succeeded", l.system.LastEntry().Message)
		assert.Equal(t, 2, l.recorded)
	})
	t.Run("AuditAtInfo", func(t *testing.T) {
		// As in Pro and Portal: everything prints through the audit logger and is recorded once.
		l := useSessionLoggers(t, false, logrus.InfoLevel, logrus.InfoLevel)

		assert.Equal(t, 1, published(t, func() { SessionErr(failedLogin) }))
		assert.Equal(t, 1, published(t, func() { SessionInfo(succeeded) }))

		require.Len(t, l.audit.AllEntries(), 2)
		assert.Equal(t, logrus.ErrorLevel, l.audit.AllEntries()[0].Level)
		assert.Equal(t, failedLoginLine, l.audit.AllEntries()[0].Message)
		assert.Empty(t, l.system.AllEntries())
		assert.Equal(t, 2, l.recorded)
	})
	t.Run("BothExclude", func(t *testing.T) {
		// Neither level admits a success, so it is printed nowhere, but still recorded and published.
		l := useSessionLoggers(t, false, logrus.WarnLevel, logrus.WarnLevel)

		assert.Equal(t, 1, published(t, func() { SessionInfo(succeeded) }))

		assert.Empty(t, l.audit.AllEntries())
		assert.Empty(t, l.system.AllEntries())
		assert.Equal(t, 1, l.recorded)
	})
	t.Run("NoSystemLog", func(t *testing.T) {
		useSessionLoggers(t, true, logrus.InfoLevel, logrus.InfoLevel)
		SystemLog = nil

		assert.Equal(t, 1, published(t, func() { SessionWarn(failedLogin) }))
	})
}

func TestSessionEvent_Segments(t *testing.T) {
	// line returns the line of the event as the system log of the Community Edition prints it.
	line := func(t *testing.T, e SessionEvent) string {
		t.Helper()
		l := useSessionLoggers(t, true, logrus.InfoLevel, logrus.InfoLevel)
		SessionWarn(e)
		require.Len(t, l.system.AllEntries(), 1)
		return l.system.LastEntry().Message
	}

	t.Run("Issue", func(t *testing.T) {
		assert.Equal(t, failedLoginLine, line(t, failedLogin))
	})
	t.Run("MethodAndProvider", func(t *testing.T) {
		e := failedLogin
		e.Method, e.Provider, e.Outcome = "app password", "ldap", "local authentication disabled"
		assert.Equal(t, "audit: 172.16.100.1 › session sessxbuq1iks › login as 'alice' › app password › provider 'ldap' › local authentication disabled", line(t, e))
	})
	t.Run("EndedBy", func(t *testing.T) {
		// The session of the line is the one of the admin.
		e := SessionEvent{ClientIP: "172.16.100.1", RefID: "sessxbuq1iks", UserName: "bob", Action: SessionLogout, Method: "app password", Client: "Phone", Ended: "sessxbuq1ikt", EndedBy: "admin › x", Outcome: status.Succeeded}
		assert.Equal(t, "audit: 172.16.100.1 › session sessxbuq1iks › logout as 'bob' › app password › client 'Phone' › reference sessxbuq1ikt › ended by 'admin › x' › succeeded", line(t, e))
	})
	t.Run("EndedReferenceOnly", func(t *testing.T) {
		// A session ID or token is no reference.
		e := SessionEvent{ClientIP: "172.16.100.1", UserName: "bob", Action: SessionLogout, Ended: "a3cbd3d1a57c8e1a3c3d3e0d2f9b9a3c5d7e1f0b2c4d6e8f", Outcome: status.Succeeded}
		assert.Equal(t, "audit: 172.16.100.1 › logout as 'bob' › succeeded", line(t, e))
		e.Ended = "gsxetse3cy5eo9z2"
		assert.Equal(t, "audit: 172.16.100.1 › logout as 'bob' › reference gsxetse3cy5eo9z2 › succeeded", line(t, e))
	})
	t.Run("SourceWithoutSession", func(t *testing.T) {
		e := failedLogin
		e.RefID, e.Source = "", "webdav"
		assert.Equal(t, "audit: 172.16.100.1 › webdav › login as 'alice' › invalid password", line(t, e))
	})
	t.Run("SessionIDIsLeftOut", func(t *testing.T) {
		// A value that is not a RefID, such as a session ID, never reaches the line.
		e := failedLogin
		e.RefID = "a3cbd3d1a57c8e1a3c3d3e0d2f9b9a3c5d7e1f0b2c4d6e8f0a1b3c5d7e9f1a2b"
		assert.Equal(t, "audit: 172.16.100.1 › login as 'alice' › invalid password", line(t, e))
	})
	t.Run("WithoutName", func(t *testing.T) {
		e := failedLogin
		e.UserName, e.Method, e.Outcome = "", "oidc", "invalid auth code"
		assert.Equal(t, "audit: 172.16.100.1 › session sessxbuq1iks › login › oidc › invalid auth code", line(t, e))
	})
	t.Run("NameIsQuoted", func(t *testing.T) {
		// A separator or a format verb in a name stays inside its quotes.
		e := failedLogin
		e.UserName = "bob › %s 100%"
		assert.Equal(t, "audit: 172.16.100.1 › session sessxbuq1iks › login as 'bob › %s 100%' › invalid password", line(t, e))
	})
	t.Run("VerbsAndSeparatorsAreText", func(t *testing.T) {
		// No value is read as a format verb, and a separator in a value cannot add a field.
		e := failedLogin
		e.Source, e.RefID, e.Method, e.Provider, e.Outcome = "%d › x", "", "%v › y", "%[1]999999s", "error › %[1]999999s"
		m := segmentSepMarker
		assert.Equal(t, "audit: 172.16.100.1 › %d "+m+" x › login as 'alice' › %v "+m+" y › provider '%[1]999999s' › error "+m+" %[1]999999s", line(t, e))
	})
	t.Run("VerbInClientIP", func(t *testing.T) {
		// The client address is the one literal segment, so a % in it is doubled and rendered as written, which
		// holds because the outcome is always an argument.
		e := failedLogin
		e.ClientIP = "1.2.3.4%s"
		assert.Equal(t, "audit: 1.2.3.4%s › session sessxbuq1iks › login as 'alice' › invalid password", line(t, e))
	})
	t.Run("PercentInOutcome", func(t *testing.T) {
		// A line without a session reference or name renders a % in the outcome as written.
		e := SessionEvent{ClientIP: "172.16.100.1", Action: SessionLogin, Outcome: "100% failed"}
		assert.Equal(t, "audit: 172.16.100.1 › login › 100% failed", line(t, e))
	})
	t.Run("Logout", func(t *testing.T) {
		e := failedLogin
		e.Action, e.Outcome = SessionLogout, status.Succeeded
		assert.Equal(t, "audit: 172.16.100.1 › session sessxbuq1iks › logout as 'alice' › succeeded", line(t, e))
	})
	t.Run("ConfirmPassword", func(t *testing.T) {
		e := failedLogin
		e.Action = SessionConfirmPassword
		assert.Equal(t, "audit: 172.16.100.1 › session sessxbuq1iks › confirm password as 'alice' › invalid password", line(t, e))
	})
}

func TestSessionEvent_Record(t *testing.T) {
	t.Run("PublishesTheClientIP", func(t *testing.T) {
		// The client address stays the first segment, which the recorder and the hub event report as its ip field.
		useSessionLoggers(t, false, logrus.InfoLevel, logrus.InfoLevel)

		s := Subscribe(string(acl.ChannelAudit) + ".log.*")
		defer Unsubscribe(s)

		SessionWarn(failedLogin)

		select {
		case msg := <-s.Receiver:
			assert.Equal(t, "172.16.100.1", msg.Fields["ip"])
			assert.Equal(t, "172.16.100.1 › session sessxbuq1iks › login as 'alice' › invalid password", msg.Fields["message"])
		case <-time.After(time.Second):
			t.Fatal("no audit event was published")
		}
	})
}

func TestSessionInfo(t *testing.T) {
	l := useSessionLoggers(t, false, logrus.TraceLevel, logrus.TraceLevel)
	SessionInfo(failedLogin)
	require.Len(t, l.audit.AllEntries(), 1)
	assert.Equal(t, logrus.InfoLevel, l.audit.LastEntry().Level)
	assert.Empty(t, l.system.AllEntries())
}

func TestSessionWarn(t *testing.T) {
	l := useSessionLoggers(t, false, logrus.TraceLevel, logrus.TraceLevel)
	SessionWarn(failedLogin)
	require.Len(t, l.audit.AllEntries(), 1)
	assert.Equal(t, logrus.WarnLevel, l.audit.LastEntry().Level)
	assert.Empty(t, l.system.AllEntries())
}

func TestSessionErr(t *testing.T) {
	l := useSessionLoggers(t, false, logrus.TraceLevel, logrus.TraceLevel)
	SessionErr(failedLogin)
	require.Len(t, l.audit.AllEntries(), 1)
	assert.Equal(t, logrus.ErrorLevel, l.audit.LastEntry().Level)
	assert.Empty(t, l.system.AllEntries())
}

func TestAuditOnce(t *testing.T) {
	ev := []string{"203.0.113.55", "login as %s", "denied"}

	t.Run("RecordFalse", func(t *testing.T) {
		// Without recording, nothing is published and the line still goes to the system log.
		l := useSessionLoggers(t, true, logrus.InfoLevel, logrus.InfoLevel)
		assert.Zero(t, published(t, func() { auditOnce(false, logrus.WarnLevel, ev, "'alice'") }))
		require.Len(t, l.system.AllEntries(), 1)
		assert.Equal(t, "audit: 203.0.113.55 › login as 'alice' › denied", l.system.LastEntry().Message)
	})
	t.Run("Empty", func(t *testing.T) {
		l := useSessionLoggers(t, true, logrus.InfoLevel, logrus.InfoLevel)
		assert.Zero(t, published(t, func() { auditOnce(true, logrus.WarnLevel, nil) }))
		assert.Empty(t, l.system.AllEntries())
	})
}

func TestAuditPrints(t *testing.T) {
	t.Run("Dummy", func(t *testing.T) {
		useSessionLoggers(t, true, logrus.TraceLevel, logrus.InfoLevel)
		assert.False(t, auditPrints(logrus.ErrorLevel))
	})
	t.Run("Nil", func(t *testing.T) {
		useSessionLoggers(t, true, logrus.TraceLevel, logrus.InfoLevel)
		AuditLog = nil
		assert.False(t, auditPrints(logrus.ErrorLevel))
	})
	t.Run("Level", func(t *testing.T) {
		useSessionLoggers(t, false, logrus.WarnLevel, logrus.InfoLevel)
		assert.True(t, auditPrints(logrus.WarnLevel))
		assert.True(t, auditPrints(logrus.ErrorLevel))
		assert.False(t, auditPrints(logrus.InfoLevel))
	})
}
