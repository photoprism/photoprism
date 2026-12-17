package photoprism

import (
	"context"
	"os/exec"
	"runtime"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/pkg/proc"
)

// captureConvertLog replaces the package logger with a test logger and resets the warning interval; the tests that use
// it start no background work that logs.
func captureConvertLog(t *testing.T) *test.Hook {
	t.Helper()

	origLog, origWarning := log, convertKilledWarning
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	log = logger
	convertKilledWarning = &rate.Sometimes{Interval: time.Hour}
	t.Cleanup(func() { log, convertKilledWarning = origLog, origWarning })

	return hook
}

func TestLogConverterKilled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("exit signals are not reported on Windows")
	}

	require.NotNil(t, proc.Killed, "the hook is registered")

	t.Run("Killed", func(t *testing.T) {
		hook := captureConvertLog(t)

		// A converter ended by a SIGKILL that PhotoPrism did not send is reported once per interval as a warning.
		for range 2 {
			err := proc.Run(exec.Command("sh", "-c", "kill -KILL $$"), time.Minute)
			require.Error(t, err)
		}

		entries := hook.AllEntries()
		require.Len(t, entries, 2)
		assert.Equal(t, logrus.WarnLevel, entries[0].Level)
		assert.Equal(t, "convert: sh was stopped by the system and may have run out of memory", entries[0].Message)
		assert.Equal(t, logrus.DebugLevel, entries[1].Level)
	})
	t.Run("WithoutDeadline", func(t *testing.T) {
		hook := captureConvertLog(t)
		require.Error(t, proc.Run(exec.Command("sh", "-c", "kill -KILL $$"), 0))
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.WarnLevel, hook.LastEntry().Level)
	})
	t.Run("Timeout", func(t *testing.T) {
		hook := captureConvertLog(t)

		// A command stopped at its deadline is reported as a timeout, not as killed. It ignores SIGTERM, so the
		// SIGKILL sent at the deadline ends it.
		origGrace := proc.KillGrace
		t.Cleanup(func() { proc.KillGrace = origGrace })
		proc.KillGrace = 100 * time.Millisecond

		err := proc.Run(exec.Command("sh", "-c", `trap "" TERM; exec sleep 30`), 100*time.Millisecond)
		assert.ErrorIs(t, err, proc.ErrTimeout)
		assert.Empty(t, hook.AllEntries())

		LogConvertError(err, exec.Command("sleep", "30"), "example.jpg")
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.WarnLevel, hook.LastEntry().Level)
		assert.Equal(t, "convert: sleep did not finish example.jpg within the time allowed", hook.LastEntry().Message)
	})
	t.Run("Canceled", func(t *testing.T) {
		hook := captureConvertLog(t)

		// A command whose context is canceled is not reported as killed.
		ctx, cancel := context.WithCancel(context.Background())
		cmd := exec.CommandContext(ctx, "sleep", "30")
		time.AfterFunc(100*time.Millisecond, cancel)
		assert.Error(t, proc.Run(cmd, 0))
		assert.Empty(t, hook.AllEntries())
	})
	t.Run("Failed", func(t *testing.T) {
		hook := captureConvertLog(t)
		require.Error(t, proc.Run(exec.Command("sh", "-c", "exit 3"), time.Minute))
		assert.Empty(t, hook.AllEntries())
	})
}
