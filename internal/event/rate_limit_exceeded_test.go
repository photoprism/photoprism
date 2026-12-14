package event

import (
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/log/dummy"
)

func TestRateLimitExceeded(t *testing.T) {
	// capture replaces AuditLog with a logger that records its entries, and resets the throttles.
	capture := func(t *testing.T) *test.Hook {
		t.Helper()

		orig := AuditLog
		logger, hook := test.NewNullLogger()
		logger.SetLevel(logrus.TraceLevel)
		AuditLog = logger
		ResetRateLimitWarnings()
		t.Cleanup(func() { AuditLog = orig; ResetRateLimitWarnings() })

		return hook
	}

	t.Run("WarnsOncePerEndpoint", func(t *testing.T) {
		hook := capture(t)
		require.Equal(t, time.Minute, RateLimitWarnInterval)

		RateLimitExceeded("203.0.113.55", "share")
		RateLimitExceeded("198.51.100.7", "share")
		RateLimitExceeded("203.0.113.55", "oauth2 token")

		entries := hook.AllEntries()
		require.Len(t, entries, 3)
		assert.Equal(t, logrus.WarnLevel, entries[0].Level)
		assert.Equal(t, "audit: 203.0.113.55 › share › rate limit exceeded", entries[0].Message)
		assert.Equal(t, logrus.DebugLevel, entries[1].Level, "the second refusal of the endpoint in the interval")
		assert.Equal(t, logrus.WarnLevel, entries[2].Level, "another endpoint has its own interval")
	})
	t.Run("Details", func(t *testing.T) {
		hook := capture(t)

		RateLimitExceeded("203.0.113.55", "oauth2", "revoke", "%x")

		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, "audit: 203.0.113.55 › oauth2 › revoke › %x › rate limit exceeded", hook.LastEntry().Message, "values are printed as they are")
	})
	t.Run("Reset", func(t *testing.T) {
		hook := capture(t)

		RateLimitExceeded("203.0.113.55", "share")
		ResetRateLimitWarnings()
		RateLimitExceeded("203.0.113.55", "share")

		for _, entry := range hook.AllEntries() {
			assert.Equal(t, logrus.WarnLevel, entry.Level)
		}
	})
	t.Run("SystemWithoutAuditLog", func(t *testing.T) {
		capture(t)
		AuditLog = dummy.NewLogger()

		origSystem := SystemLog
		logger, hook := test.NewNullLogger()
		logger.SetLevel(logrus.TraceLevel)
		SystemLog = logger
		t.Cleanup(func() { SystemLog = origSystem })

		RateLimitExceeded("203.0.113.55", "share")
		RateLimitExceeded("203.0.113.55", "share")

		entries := hook.AllEntries()
		require.Len(t, entries, 2)
		assert.Equal(t, logrus.WarnLevel, entries[0].Level)
		assert.Equal(t, "audit: 203.0.113.55 › share › rate limit exceeded", entries[0].Message, "the same line as in the audit log")
		assert.Equal(t, logrus.DebugLevel, entries[1].Level, "the same throttle applies")
	})
	t.Run("AuditEnabled", func(t *testing.T) {
		orig := AuditLog
		t.Cleanup(func() { AuditLog = orig })

		AuditLog = nil
		assert.False(t, auditEnabled())
		AuditLog = dummy.NewLogger()
		assert.False(t, auditEnabled())
		AuditLog = logrus.New()
		assert.True(t, auditEnabled())
	})
	t.Run("AuditOrSystemWithoutSystemLog", func(t *testing.T) {
		capture(t)
		AuditLog = dummy.NewLogger()

		origSystem := SystemLog
		SystemLog = nil
		t.Cleanup(func() { SystemLog = origSystem })

		assert.NotPanics(t, func() { auditOrSystem(logrus.WarnLevel, []string{"203.0.113.55", "share", "x"}) })
	})
}

func TestHostNotAllowed(t *testing.T) {
	orig := AuditLog
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	AuditLog = logger
	ResetRateLimitWarnings()
	t.Cleanup(func() { AuditLog = orig; ResetRateLimitWarnings() })

	HostNotAllowed("203.0.113.55", "evil.example.com")
	HostNotAllowed("198.51.100.7", "other.example.com")
	RateLimitExceeded("203.0.113.55", "share")

	entries := hook.AllEntries()
	require.Len(t, entries, 3)
	assert.Equal(t, logrus.WarnLevel, entries[0].Level)
	assert.Equal(t, "audit: 203.0.113.55 › host evil.example.com › denied", entries[0].Message)
	assert.Equal(t, logrus.DebugLevel, entries[1].Level, "one warning per interval for all hosts")
	assert.Equal(t, logrus.WarnLevel, entries[2].Level, "the rate limit endpoints keep their own interval")
}

func TestCrossSiteRefused(t *testing.T) {
	orig := AuditLog
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	AuditLog = logger
	ResetRateLimitWarnings()
	t.Cleanup(func() { AuditLog = orig; ResetRateLimitWarnings() })

	CrossSiteRefused("203.0.113.55", "session")
	CrossSiteRefused("198.51.100.7", "session")
	CrossSiteRefused("203.0.113.55", "oauth2 token")
	RateLimitExceeded("203.0.113.55", "session")

	entries := hook.AllEntries()
	require.Len(t, entries, 4)
	assert.Equal(t, logrus.WarnLevel, entries[0].Level)
	assert.Equal(t, "audit: 203.0.113.55 › session › cross-site request › denied", entries[0].Message)
	assert.Equal(t, logrus.DebugLevel, entries[1].Level, "one warning per interval for each endpoint")
	assert.Equal(t, logrus.WarnLevel, entries[2].Level, "each endpoint keeps its own interval")
	assert.Equal(t, logrus.WarnLevel, entries[3].Level, "the rate limit endpoints keep their own interval")
}

func TestThrottledLevel(t *testing.T) {
	ResetRateLimitWarnings()
	t.Cleanup(ResetRateLimitWarnings)

	assert.Equal(t, logrus.WarnLevel, throttledLevel("zz-name"))
	assert.Equal(t, logrus.DebugLevel, throttledLevel("zz-name"))
	assert.Equal(t, logrus.WarnLevel, throttledLevel("zz-other"))
}

func TestAuditOrSystem(t *testing.T) {
	ev := []string{"203.0.113.55", "host %s", "denied"}

	t.Run("Audit", func(t *testing.T) {
		l := useSessionLoggers(t, false, logrus.TraceLevel, logrus.TraceLevel)

		auditOrSystem(logrus.WarnLevel, ev, "a.example")

		require.Len(t, l.audit.AllEntries(), 1)
		assert.Equal(t, "audit: 203.0.113.55 › host a.example › denied", l.audit.LastEntry().Message)
		assert.Empty(t, l.system.AllEntries(), "printed once")
	})
	t.Run("System", func(t *testing.T) {
		origAudit, origSystem := AuditLog, SystemLog
		logger, hook := test.NewNullLogger()
		logger.SetLevel(logrus.TraceLevel)
		AuditLog, SystemLog = dummy.NewLogger(), logger
		t.Cleanup(func() { AuditLog, SystemLog = origAudit, origSystem })

		auditOrSystem(logrus.WarnLevel, ev, "a.example")

		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.WarnLevel, hook.LastEntry().Level)
		assert.Equal(t, "audit: 203.0.113.55 › host a.example › denied", hook.LastEntry().Message, "the same line")
	})
	t.Run("NoAuditEventWithoutAuditLog", func(t *testing.T) {
		// Where audit logs are not enabled, the line goes to the system log and no audit event is published.
		l := useSessionLoggers(t, true, logrus.InfoLevel, logrus.InfoLevel)

		assert.Zero(t, published(t, func() { auditOrSystem(logrus.WarnLevel, ev, "a.example") }))
		assert.Len(t, l.system.AllEntries(), 1)
		assert.Zero(t, l.recorded)
	})
	t.Run("SystemWhenAuditLevelExcludes", func(t *testing.T) {
		// An audit logger at warning level records and publishes a debug entry it does not print, so the system
		// log prints it if its level admits it.
		l := useSessionLoggers(t, false, logrus.WarnLevel, logrus.DebugLevel)

		auditOrSystem(logrus.DebugLevel, ev, "a.example")
		auditOrSystem(logrus.WarnLevel, ev, "b.example")

		require.Len(t, l.audit.AllEntries(), 1)
		assert.Equal(t, "audit: 203.0.113.55 › host b.example › denied", l.audit.LastEntry().Message)
		require.Len(t, l.system.AllEntries(), 1)
		assert.Equal(t, logrus.DebugLevel, l.system.LastEntry().Level)
		assert.Equal(t, "audit: 203.0.113.55 › host a.example › denied", l.system.LastEntry().Message)
	})
}

func TestAuditThrottled(t *testing.T) {
	orig := AuditLog
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	AuditLog = logger
	ResetRateLimitWarnings()
	t.Cleanup(func() { AuditLog = orig; ResetRateLimitWarnings() })

	AuditThrottled("public mode oauth token", []string{"203.0.113.55", "oauth2", "disabled in public mode"})
	AuditThrottled("public mode oauth token", []string{"198.51.100.7", "oauth2", "disabled in public mode"})
	AuditThrottled("public mode oauth revoke", []string{"203.0.113.55", "oauth2", "disabled in public mode"})
	RateLimitExceeded("203.0.113.55", "public mode oauth token")

	entries := hook.AllEntries()
	require.Len(t, entries, 4)
	assert.Equal(t, logrus.WarnLevel, entries[0].Level)
	assert.Equal(t, "audit: 203.0.113.55 › oauth2 › disabled in public mode", entries[0].Message)
	assert.Equal(t, logrus.DebugLevel, entries[1].Level, "one warning per interval for each name")
	assert.Equal(t, logrus.WarnLevel, entries[2].Level, "each name keeps its own interval")
	assert.Equal(t, logrus.WarnLevel, entries[3].Level, "the rate limit endpoints keep their own interval")
}
