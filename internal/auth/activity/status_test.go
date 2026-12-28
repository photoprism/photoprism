package activity

import (
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRecorder_Status(t *testing.T) {
	t.Run("Failed", func(t *testing.T) {
		hook := captureLog(t)
		r := newRecorder(Options{})

		r.failed(errLost)
		r.failed(errLost)
		assert.False(t, r.currentStatus().Recording)
		assert.False(t, r.currentStatus().LastFailure.IsZero())
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.ErrorLevel, hook.LastEntry().Level)

		// A new failure is reported at once.
		r.succeeded(0)
		assert.True(t, r.currentStatus().Recording)
		assert.True(t, r.currentStatus().LastWrite.IsZero())
		r.failed(errLost)
		assert.Len(t, logMessages(hook, "recording failed"), 2)
		r.succeeded(1)
		assert.False(t, r.currentStatus().LastWrite.IsZero())
	})
	t.Run("Stalled", func(t *testing.T) {
		r := newRecorder(Options{})

		r.setWriting(time.Now())
		assert.True(t, r.currentStatus().Recording)
		r.setWriting(time.Now().Add(-stalledAfter))
		assert.False(t, r.currentStatus().Recording)
		r.setWriting(time.Time{})
		assert.True(t, r.currentStatus().Recording)
	})
}
