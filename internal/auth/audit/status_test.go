package audit

import (
	"database/sql/driver"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
)

// expireAttempt makes the last write look like a while ago.
func expireAttempt() {
	r := current.Load()

	r.mu.Lock()
	defer r.mu.Unlock()

	r.attempted = r.attempted.Add(-probeInterval)
}

func TestProbe(t *testing.T) {
	t.Run("Outage", func(t *testing.T) {
		// The status changes and recovers although there is no entry.
		var failing atomic.Bool

		startChain(t, 1)
		replaceWriteBatch(t, func(r *recorder, batch []*item) (int, error) {
			if failing.Load() {
				return 0, errLost
			}

			return commitBatch(r, batch)
		})
		startWriter(t)
		failing.Store(true)

		Probe(10 * time.Second)
		assert.True(t, CurrentStatus().Recording, "the last write was just now")

		expireAttempt()
		Probe(10 * time.Second)
		assert.False(t, CurrentStatus().Recording)
		assert.Zero(t, CurrentStatus().Failures)

		failing.Store(false)
		expireAttempt()
		Probe(10 * time.Second)
		assert.True(t, CurrentStatus().Recording)
		assert.Len(t, findEvents(t), 1)
		assert.Equal(t, Result{Checked: 1}, verifyChain(t))
	})
	t.Run("Timeout", func(t *testing.T) {
		// A database that does not answer delays the caller only until the timeout, and is probed once.
		var n atomic.Int32

		release := make(chan struct{})

		startChain(t, 0)
		replaceWriteBatch(t, func(*recorder, []*item) (int, error) {
			n.Add(1)
			<-release
			return 0, errLost
		})
		startWriter(t)

		for range 3 {
			Probe(10 * time.Millisecond)
		}

		assert.EqualValues(t, 1, n.Load())
		close(release)
		require.Eventually(t, func() bool { return !CurrentStatus().Recording }, 10*time.Second, time.Millisecond)
	})
	t.Run("Closed", func(t *testing.T) {
		var n atomic.Int32

		startChain(t, 1)
		require.NoError(t, Start())
		Close(10 * time.Second)
		replaceWriteBatch(t, func(*recorder, []*item) (int, error) { n.Add(1); return 0, nil })
		expireAttempt()
		Probe(10 * time.Second)
		assert.Zero(t, n.Load())
	})
	t.Run("EntryWaiting", func(t *testing.T) {
		// A write without entries does not hide that those that are waiting cannot be written.
		var empty atomic.Int32

		startChain(t, 0)
		replaceWriteBatch(t, func(_ *recorder, batch []*item) (int, error) {
			if len(batch) == 0 {
				empty.Add(1)
				return 0, nil
			}

			return 0, errLost
		})
		startWriter(t)
		activity.Record(testEntry("waiting"))
		require.Eventually(t, func() bool { return !CurrentStatus().Recording }, 10*time.Second, time.Millisecond)

		for range 20 {
			expireAttempt()
			Probe(10 * time.Second)
			assert.False(t, CurrentStatus().Recording)
		}

		assert.Zero(t, empty.Load())
	})
	t.Run("Off", func(t *testing.T) {
		resetLog(t)
		Probe(10 * time.Second)
		assert.Equal(t, Status{}, CurrentStatus())
	})
}

func TestRecorder_Status(t *testing.T) {
	t.Run("Failed", func(t *testing.T) {
		hook := captureLog(t)
		r := newRecorder(testOptions(t))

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
	t.Run("Breaks", func(t *testing.T) {
		captureLog(t)

		r := newRecorder(testOptions(t))

		r.addBreak(Break{Reason: ReasonHead}, 5)
		r.addBreak(Break{Reason: ReasonHead}, 9)
		assert.EqualValues(t, 2, r.currentStatus().Breaks)
		assert.Equal(t, 1, r.breaksAfter(5))
		r.dropBreaks(1)
		assert.False(t, r.currentStatus().Integrity)
		r.dropBreaks(1)
		assert.True(t, r.currentStatus().Integrity)
	})
	t.Run("Stalled", func(t *testing.T) {
		r := newRecorder(testOptions(t))

		r.setWriting(time.Now())
		assert.True(t, r.currentStatus().Recording)
		r.setWriting(time.Now().Add(-stalledAfter))
		assert.False(t, r.currentStatus().Recording)
		r.endWriting()
		assert.True(t, r.currentStatus().Recording)
	})
}

// captureStatus returns a function that waits for a published status, and one that returns those that are left.
func captureStatus(t *testing.T) (next func() any, rest func() int) {
	t.Helper()

	s := event.Subscribe(StatusEvent)
	t.Cleanup(func() { event.Unsubscribe(s) })

	return func() any {
		select {
		case msg := <-s.Receiver:
			assert.Len(t, msg.Fields, 1, "only the status")
			return msg.Fields["recording"]
		case <-time.After(10 * time.Second):
			return "timeout"
		}
	}, func() int { return len(s.Receiver) }
}

func TestRecorder_PublishStatus(t *testing.T) {
	t.Run("Changes", func(t *testing.T) {
		captureLog(t)
		r := newRecorder(testOptions(t))
		next, rest := captureStatus(t)

		r.succeeded(1)
		assert.Zero(t, rest(), "nothing has changed")
		r.failed(errLost)
		r.failed(errLost)
		assert.Equal(t, false, next())
		r.succeeded(0)
		r.succeeded(0)
		assert.Equal(t, true, next())
		assert.Zero(t, rest())
	})
	t.Run("Repeated", func(t *testing.T) {
		// A subscriber can miss a message, so that a failure is repeated, and its end once.
		delay := repeatStatusAfter
		repeatStatusAfter = 20 * time.Millisecond
		t.Cleanup(func() { repeatStatusAfter = delay })
		captureLog(t)
		r := newRecorder(testOptions(t))
		next, rest := captureStatus(t)

		// Only a server has subscribers.
		r.failed(errLost)
		assert.Equal(t, false, next())
		r.succeeded(0)
		assert.Equal(t, true, next())
		assert.Nil(t, r.repeat)

		require.NoError(t, r.setRunning())
		close(r.done)
		r.failed(errLost)

		for range 3 {
			assert.Equal(t, false, next())
		}

		r.succeeded(0)

		for status := next(); status != true; status = next() {
			require.Equal(t, false, status)
		}

		assert.Equal(t, true, next())
		time.Sleep(5 * repeatStatusAfter)
		assert.Zero(t, rest())

		// It ends when the writer is closed.
		r.failed(errLost)
		assert.Equal(t, false, next())
		r.close(time.Second)

		for rest() > 0 {
			next()
		}

		time.Sleep(5 * repeatStatusAfter)
		assert.Zero(t, rest())
	})
	t.Run("Stalled", func(t *testing.T) {
		r := newRecorder(testOptions(t))
		next, rest := captureStatus(t)

		r.setWriting(time.Now().Add(-stalledAfter + 20*time.Millisecond))
		assert.Equal(t, false, next())
		r.endWriting()
		assert.Equal(t, true, next())

		// A write that ends in time changes nothing.
		r.setWriting(time.Now().Add(-stalledAfter + 20*time.Millisecond))
		r.endWriting()
		time.Sleep(50 * time.Millisecond)
		assert.Zero(t, rest())
	})
	t.Run("OtherStatement", func(t *testing.T) {
		// A statement of anyone that cannot reach the database is enough, also right after an entry was written.
		var failing atomic.Bool

		startChain(t, 1)
		replaceWriteBatch(t, func(r *recorder, batch []*item) (int, error) {
			if failing.Load() {
				return 0, errLost
			}

			return commitBatch(r, batch)
		})
		startWriter(t)
		activity.Record(testEntry("written"))
		r := current.Load()
		require.Eventually(t, func() bool {
			r.mu.Lock()
			defer r.mu.Unlock()

			return !r.status.LastWrite.IsZero() && r.writing.IsZero() && len(r.pending) == 0
		}, 10*time.Second, time.Millisecond)

		const name = "test:unavailable"
		require.NoError(t, entity.Db().Callback().Query().Before("gorm:query").Register(name, func(db *gorm.DB) { _ = db.AddError(driver.ErrBadConn) }))
		t.Cleanup(func() { _ = entity.Db().Callback().Query().Remove(name) })
		next, _ := captureStatus(t)
		failing.Store(true)
		_ = entity.Db().Find(&[]entity.AuditEvent{}).Error
		assert.Equal(t, false, next())
	})
	t.Run("RecoversWithoutEntry", func(t *testing.T) {
		var failing atomic.Bool

		delay := maxRetryDelay
		maxRetryDelay = 20 * time.Millisecond

		startChain(t, 1)
		t.Cleanup(func() { Close(10 * time.Second); maxRetryDelay = delay })
		replaceWriteBatch(t, func(r *recorder, batch []*item) (int, error) {
			if failing.Load() {
				return 0, errLost
			}

			return commitBatch(r, batch)
		})
		startWriter(t)
		next, _ := captureStatus(t)
		failing.Store(true)
		expireAttempt()
		Probe(10 * time.Second)
		assert.Equal(t, false, next())
		failing.Store(false)
		assert.Equal(t, true, next(), "nobody has requested the status or recorded anything")
		assert.True(t, CurrentStatus().Recording)
		assert.Len(t, findEvents(t), 1)
	})
}
