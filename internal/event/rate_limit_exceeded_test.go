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
		assert.Equal(t, "limiter: 203.0.113.55 › share › rate limit exceeded", entries[0].Message)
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
}
