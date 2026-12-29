package audit

import (
	"time"

	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
)

// Status is the current recording status.
type Status struct {
	Recording   bool      // Recording is switched on, and the last attempt to write did not fail.
	Checked     bool      // The entries were checked at least once.
	Entries     uint64    // Entries that the last completed check has read.
	Integrity   bool      // No break was found or is recorded.
	Failures    uint64    // Entries lost since the start of the process.
	Queued      uint64    // Entries waiting to be written.
	Retention   int       // Days after which entries are removed, or -1 if they are kept forever.
	Breaks      uint64    // Breaks that were found or are recorded.
	LastWrite   time.Time // Last time entries were written.
	LastFailure time.Time // Last failed attempt to write.
	LastCheck   time.Time // Last completed check.
}

// currentStatus returns the current status.
func (r *recorder) currentStatus() Status {
	r.mu.Lock()
	defer r.mu.Unlock()

	result := r.status
	result.Recording = !r.failing && (r.writing.IsZero() || time.Since(r.writing) < stalledAfter)
	result.Retention = retentionDays(r.opt.Retention)
	result.Queued = uint64(len(r.queue) + len(r.pending)) //nolint:gosec // lengths are not negative

	return result
}

// probeInterval is the time after which the outcome of the last write no longer tells whether entries can be written.
const probeInterval = 10 * time.Second

// Probe finds out whether entries can be written by a write without any, unless one was attempted recently, and waits
// for the outcome until the timeout. Otherwise, the status is that of the last entry, which can be long ago, as almost
// no action succeeds without the database.
func Probe(timeout time.Duration) {
	r := current.Load()

	if r == nil {
		return
	}

	select {
	case <-r.probe():
	case <-time.After(timeout):
	}
}

// probe starts a write without entries if necessary, and returns a channel that is closed once it has ended.
func (r *recorder) probe() <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()

	done := make(chan struct{})

	// While entries are waiting, the writer finds out itself, and a write without them must not report a success.
	if r.state > stateRunning || r.probing || !r.writing.IsZero() || len(r.queue)+len(r.pending) > 0 ||
		time.Since(r.attempted) < probeInterval {
		close(done)
		return done
	}

	r.probing = true

	// The lock ensures that close waits for it.
	r.background.Go(func() {
		defer close(done)

		event.Safe(func() { _ = r.write(nil) })

		r.mu.Lock()
		r.probing = false
		r.mu.Unlock()
	})

	return done
}

// stalledAfter is the time after which a write that has not returned counts as failed.
var stalledAfter = 30 * time.Second

// failed reports that entries could not be written, at once and then at most once per interval.
func (r *recorder) failed(err error) {
	r.mu.Lock()
	first := !r.failing
	r.failing = true
	r.status.LastFailure = time.Now().UTC()

	if first {
		r.failedWarning = &rate.Sometimes{Interval: event.RateLimitWarnInterval}
	}

	warning := r.failedWarning
	r.mu.Unlock()

	event.SystemErrorSometimes(warning, []string{"audit", "recording failed", "%s"}, clean.Error(err))
}

// written updates the time of the last write if n entries were written.
func (r *recorder) written(n int) {
	if n == 0 {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.status.LastWrite = time.Now().UTC()
}

// addBreak updates the integrity status for a break that a writer has found and recorded with the ID.
func (r *recorder) addBreak(b Break, id uint) {
	r.mu.Lock()
	r.breakIDs = append(r.breakIDs, id)
	r.status.Breaks++
	r.status.Integrity = false
	r.mu.Unlock()

	event.SystemError([]string{"audit", "recorded break", "%s", "entries %d to %d"}, b.Reason, b.First, b.Last)
}

// breaksAfter returns how many breaks writers of this process have recorded after the ID.
func (r *recorder) breaksAfter(id uint) (n int) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, breakID := range r.breakIDs {
		if breakID > id {
			n++
		}
	}

	return n
}

// succeeded reports that n entries were written, or that the database accepts writes again if n is 0.
func (r *recorder) succeeded(n int) {
	r.mu.Lock()
	resumed := r.failing
	r.failing = false

	r.mu.Unlock()
	r.written(n)

	if resumed {
		event.SystemInfo([]string{"audit", "recording resumed"})
	}
}
