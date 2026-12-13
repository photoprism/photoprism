package event

import (
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// receiveAudit publishes an audit event and returns the fields it was published with.
func receiveAudit(t *testing.T, level logrus.Level, ev []string, args ...any) Data {
	t.Helper()

	s := Subscribe(string(acl.ChannelAudit) + ".log.*")
	defer Unsubscribe(s)

	Audit(level, ev, args...)

	select {
	case msg := <-s.Receiver:
		return msg.Fields
	case <-time.After(time.Second):
		t.Fatal("no audit event was published")
		return nil
	}
}

func TestAudit(t *testing.T) {
	t.Run("ReportsThePeer", func(t *testing.T) {
		fields := receiveAudit(t, logrus.WarnLevel, []string{"203.0.113.55", "session %s", "login", status.Denied}, "sessxx78mbl7")

		assert.Equal(t, "203.0.113.55", fields["ip"])
		assert.Equal(t, "warning", fields["level"])
		assert.Contains(t, fields["message"], "sessxx78mbl7")
	})
	t.Run("ReportsAnIPv6Peer", func(t *testing.T) {
		fields := receiveAudit(t, logrus.WarnLevel, []string{"2001:db8::42", "session %s", "login", status.Denied}, "sessxx78mbl7")

		assert.Equal(t, "2001:db8::42", fields["ip"])
	})
	t.Run("CanonicalizesThePeer", func(t *testing.T) {
		fields := receiveAudit(t, logrus.WarnLevel, []string{"2001:0db8:0000:0000:0000:0000:0000:0042", "session", status.Denied})

		assert.Equal(t, "2001:db8::42", fields["ip"])
	})
	t.Run("WithoutAPeer", func(t *testing.T) {
		fields := receiveAudit(t, logrus.WarnLevel, []string{"cli", "users", "reset", status.Succeeded})

		assert.Equal(t, "", fields["ip"])
		assert.Contains(t, fields["message"], "reset")
	})
	t.Run("OnlyTheFirstSegment", func(t *testing.T) {
		fields := receiveAudit(t, logrus.WarnLevel, []string{"cli", "login as %s", status.Denied}, "backup-198.51.100.66")

		assert.Equal(t, "", fields["ip"])
		assert.Contains(t, fields["message"], "198.51.100.66")
	})
	t.Run("NoEvent", func(t *testing.T) {
		s := Subscribe(string(acl.ChannelAudit) + ".log.*")
		defer Unsubscribe(s)

		Audit(logrus.WarnLevel, nil)

		select {
		case <-s.Receiver:
			t.Fatal("an empty event must not be published")
		case <-time.After(100 * time.Millisecond):
		}
	})
}

func TestAuditIP(t *testing.T) {
	t.Run("IPv4", func(t *testing.T) {
		assert.Equal(t, "203.0.113.55", AuditIP([]string{"203.0.113.55", "session"}))
	})
	t.Run("IPv6", func(t *testing.T) {
		assert.Equal(t, "2001:db8::42", AuditIP([]string{"2001:0db8::0042", "session"}))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", AuditIP(nil))
		assert.Equal(t, "", AuditIP([]string{}))
		assert.Equal(t, "", AuditIP([]string{""}))
	})
	t.Run("NotAnAddress", func(t *testing.T) {
		assert.Equal(t, "", AuditIP([]string{"cli", "203.0.113.55"}))
		assert.Equal(t, "", AuditIP([]string{"backup-198.51.100.66"}))
		assert.Equal(t, "", AuditIP([]string{"198.51.100.66:1234"}))
		assert.Equal(t, "", AuditIP([]string{"user@example.com"}))
	})
}

func TestAuditLevels(t *testing.T) {
	t.Run("TraceIsNotPublished", func(t *testing.T) {
		s := Subscribe(string(acl.ChannelAudit) + ".log.*")
		defer Unsubscribe(s)

		AuditTrace([]string{"203.0.113.55", "session", status.Denied})
		AuditDebug([]string{"203.0.113.55", "session", status.Denied})

		select {
		case msg := <-s.Receiver:
			t.Fatalf("an event below info was published: %v", msg.Fields)
		case <-time.After(100 * time.Millisecond):
		}
	})
	t.Run("InfoAndAboveArePublished", func(t *testing.T) {
		for _, record := range []func(ev []string, args ...any){AuditInfo, AuditWarn, AuditErr} {
			s := Subscribe(string(acl.ChannelAudit) + ".log.*")

			record([]string{"203.0.113.55", "session", status.Denied})

			select {
			case msg := <-s.Receiver:
				require.Equal(t, "203.0.113.55", msg.Fields["ip"])
			case <-time.After(time.Second):
				t.Fatal("no audit event was published")
			}

			Unsubscribe(s)
		}
	})
}

func TestSetAuditRecorder(t *testing.T) {
	orig := auditRecorder.Load()
	t.Cleanup(func() { auditRecorder.Store(orig) })

	t.Run("RecordsAndPublishes", func(t *testing.T) {
		var recorded []Data
		SetAuditRecorder(func(data Data) { recorded = append(recorded, data) })
		assert.True(t, AuditRecordedSync())

		fields := receiveAudit(t, logrus.WarnLevel, []string{"203.0.113.55", "session", status.Denied})

		require.Len(t, recorded, 1)
		assert.Equal(t, fields, recorded[0])
		assert.Equal(t, "warning", recorded[0]["level"])
		assert.Equal(t, "203.0.113.55", recorded[0]["ip"])
	})
	t.Run("BelowInfo", func(t *testing.T) {
		var recorded []Data
		SetAuditRecorder(func(data Data) { recorded = append(recorded, data) })

		AuditDebug([]string{"203.0.113.55", "session", status.Denied})
		Audit(logrus.WarnLevel, nil)

		assert.Empty(t, recorded)
	})
	t.Run("ReturnsPrevious", func(t *testing.T) {
		var recorded []Data
		SetAuditRecorder(nil)
		assert.Nil(t, SetAuditRecorder(func(data Data) { recorded = append(recorded, data) }))
		prev := SetAuditRecorder(nil)
		require.NotNil(t, prev)
		prev(Data{"message": "previous"})
		assert.Equal(t, []Data{{"message": "previous"}}, recorded)
	})
	t.Run("Cleared", func(t *testing.T) {
		var recorded []Data
		SetAuditRecorder(func(data Data) { recorded = append(recorded, data) })
		SetAuditRecorder(nil)
		assert.False(t, AuditRecordedSync())

		receiveAudit(t, logrus.WarnLevel, []string{"203.0.113.55", "session", status.Denied})
		assert.Empty(t, recorded)
	})
}

func TestAuditWarnSometimes(t *testing.T) {
	// capture replaces AuditLog with a logger that records its entries.
	capture := func(t *testing.T) *test.Hook {
		t.Helper()

		orig := AuditLog
		logger, hook := test.NewNullLogger()
		logger.SetLevel(logrus.TraceLevel)
		AuditLog = logger
		t.Cleanup(func() { AuditLog = orig })

		return hook
	}

	ev := []string{"203.0.113.55", "share", status.RateLimited}

	t.Run("WarnsOncePerInterval", func(t *testing.T) {
		hook := capture(t)
		s := &rate.Sometimes{Interval: time.Hour}

		AuditWarnSometimes(s, ev)
		AuditWarnSometimes(s, ev)
		AuditWarnSometimes(s, ev)

		entries := hook.AllEntries()
		require.Len(t, entries, 3)
		assert.Equal(t, logrus.WarnLevel, entries[0].Level)
		assert.Equal(t, logrus.DebugLevel, entries[1].Level)
		assert.Equal(t, logrus.DebugLevel, entries[2].Level)
		assert.Equal(t, entries[0].Message, entries[1].Message)
	})
	t.Run("WarnsAgainAfterInterval", func(t *testing.T) {
		hook := capture(t)
		s := &rate.Sometimes{Interval: time.Millisecond}

		AuditWarnSometimes(s, ev)
		time.Sleep(5 * time.Millisecond)
		AuditWarnSometimes(s, ev)

		entries := hook.AllEntries()
		require.Len(t, entries, 2)
		assert.Equal(t, logrus.WarnLevel, entries[0].Level)
		assert.Equal(t, logrus.WarnLevel, entries[1].Level)
	})
	t.Run("NilLogsAtDebugLevel", func(t *testing.T) {
		hook := capture(t)

		AuditWarnSometimes(nil, ev)

		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.DebugLevel, hook.LastEntry().Level)
	})
}
