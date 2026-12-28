package activity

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
	Integrity   bool      // No break was found or is recorded.
	Failures    uint64    // Entries lost since the start of the process.
	Queued      uint64    // Entries waiting to be written.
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
	result.Queued = uint64(len(r.queue) + len(r.pending)) //nolint:gosec // lengths are not negative

	return result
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

// succeeded reports that n entries were written, or that the database accepts writes again if n is 0.
func (r *recorder) succeeded(n int) {
	r.mu.Lock()
	resumed := r.failing
	r.failing = false

	if n > 0 {
		r.status.LastWrite = time.Now().UTC()
	}

	r.mu.Unlock()

	if resumed {
		event.SystemInfo([]string{"audit", "recording resumed"})
	}
}
