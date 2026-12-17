package event

import (
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"
)

func TestWarnSometimes(t *testing.T) {
	// newLogger returns a logger that records every level.
	newLogger := func() (*logrus.Logger, *test.Hook) {
		logger, hook := test.NewNullLogger()
		logger.SetLevel(logrus.TraceLevel)
		return logger, hook
	}

	t.Run("OncePerInterval", func(t *testing.T) {
		logger, hook := newLogger()
		s := &rate.Sometimes{Interval: time.Hour}

		for range 3 {
			WarnSometimes(logger, s, "%s: refused", "test")
		}

		entries := hook.AllEntries()
		require.Len(t, entries, 3)

		for i, level := range []logrus.Level{logrus.WarnLevel, logrus.DebugLevel, logrus.DebugLevel} {
			assert.Equal(t, level, entries[i].Level)
			assert.Equal(t, "test: refused", entries[i].Message)
		}
	})
	t.Run("SeparateLimiters", func(t *testing.T) {
		logger, hook := newLogger()
		WarnSometimes(logger, &rate.Sometimes{Interval: time.Hour}, "first")
		WarnSometimes(logger, &rate.Sometimes{Interval: time.Hour}, "second")

		entries := hook.AllEntries()
		require.Len(t, entries, 2)
		assert.Equal(t, logrus.WarnLevel, entries[0].Level)
		assert.Equal(t, logrus.WarnLevel, entries[1].Level)
	})
	t.Run("NilLimiter", func(t *testing.T) {
		logger, hook := newLogger()
		WarnSometimes(logger, nil, "debug only")
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.DebugLevel, hook.LastEntry().Level)
	})
	t.Run("NilLogger", func(t *testing.T) {
		// A nil logger leaves the limiter unused, so the next message still warns.
		s := &rate.Sometimes{Interval: time.Hour}
		assert.NotPanics(t, func() { WarnSometimes(nil, s, "dropped") })
		assert.Equal(t, logrus.WarnLevel, SometimesLevel(s, logrus.WarnLevel))
	})
}
