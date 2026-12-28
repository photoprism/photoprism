package activity

import (
	"errors"
	"slices"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	// queueSize is the number of entries that can wait to be written.
	queueSize = 4096
	// queueBytes is the memory waiting entries can use before the changed values of further large ones are left out.
	queueBytes = 64 << 20
	// maxQueueBytes is the memory waiting entries can use before further large ones are lost.
	maxQueueBytes = 256 << 20
	// smallItemBytes is the size up to which an entry is queued completely, however large the others are.
	smallItemBytes = 64 << 10
	// batchSize is the number of entries written in one transaction.
	batchSize = 100
	// batchBytes is the size at which a batch takes no further entry.
	batchBytes = 16 << 20
)

// writeDelay is how long an entry waits at most for others that can be written with it.
var writeDelay = 250 * time.Millisecond

var (
	// errQueueFull is the reason an entry is lost because too many are waiting.
	errQueueFull = errors.New("queue is full")
	// errClosed is the reason an entry is lost because the server is shutting down.
	errClosed = errors.New("server is shutting down")
)

// state is the state of a recorder.
type state int

const (
	stateDirect  state = iota // Entries are written by Record, as in a command.
	stateRunning              // Entries are queued for the writer.
	stateClosing              // The writer stops once the queue is empty.
	stateClosed               // Entries are lost.
)

// recorder writes entries, and queues them if its writer was started.
type recorder struct {
	opt     Options
	wake    chan struct{} // Tells the writer that an entry was queued.
	closing chan struct{} // Is closed when the writer has to stop.
	done    chan struct{} // Is closed when the writer has stopped.

	// writeMu serializes the writes of this process, and mu protects the fields below.
	writeMu sync.Mutex
	mu      sync.Mutex

	state         state
	queue         []*item   // Entries the writer has not taken yet.
	pending       []*item   // Entries the writer has taken, until they are written or lost.
	bytes         int       // Size of the entries in queue and pending.
	queued        time.Time // Time when the first entry in queue was added.
	gap           gap       // Lost entries that were not recorded yet.
	writing       time.Time // Start of the write that is running, if any.
	failing       bool
	status        Status
	failedWarning *rate.Sometimes
}

// newRecorder returns a recorder that writes entries directly until it is started.
func newRecorder(opt Options) *recorder {
	return &recorder{
		opt:     opt,
		wake:    make(chan struct{}, 1),
		closing: make(chan struct{}),
		done:    make(chan struct{}),
	}
}

// running reports whether the writer was started, also if it has stopped since.
func (r *recorder) running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.state != stateDirect
}

// record queues an entry, or writes it if the writer was not started.
func (r *recorder) record(it *item) {
	r.mu.Lock()

	var reason error

	switch {
	case r.state == stateDirect:
		r.mu.Unlock()
		r.writeDirect(it)
		return
	case r.state == stateClosed:
		reason = errClosed
	case len(r.queue)+len(r.pending) >= queueSize:
		reason = errQueueFull
	default:
		if it.size > smallItemBytes && r.bytes+it.size > queueBytes {
			it.omitValues()
		}

		if it.size > smallItemBytes && r.bytes+it.size > maxQueueBytes {
			reason = errQueueFull
			break
		}

		if len(r.queue) == 0 {
			r.queued = time.Now()
		}

		r.queue = append(r.queue, it)
		r.bytes += it.size
	}

	r.mu.Unlock()

	if reason != nil {
		if errors.Is(reason, errQueueFull) {
			r.failed(reason)
		}

		r.lose(reason, it)
		return
	}

	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// take waits for entries and moves a batch to pending, unless entries are still pending. It returns false once the
// writer has to stop, which is when the queue is empty after close was called.
func (r *recorder) take() bool {
	for {
		wait, ok := r.next()

		if wait == 0 {
			return ok
		}

		var timeout <-chan time.Time

		if wait > 0 {
			timeout = time.After(wait)
		}

		select {
		case <-r.wake:
		case <-timeout:
		case <-r.closing:
		}
	}
}

// next moves a batch to pending if one is due, and otherwise returns how long to wait for it, or -1 without a limit.
// If there is nothing to wait for, it reports whether entries are pending.
func (r *recorder) next() (wait time.Duration, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	switch {
	case r.state == stateClosed:
		return 0, false
	case len(r.pending) > 0:
		return 0, true
	case len(r.queue) == 0 && r.state == stateClosing:
		r.state = stateClosed
		return 0, false
	case len(r.queue) == 0 && r.gap.Count > 0:
		// Lost entries are recorded even if no other entry follows.
		if wait = maxRetryDelay - time.Since(r.status.LastFailure); wait > 0 {
			return wait, false
		}

		return 0, true
	case len(r.queue) == 0:
		return -1, false
	case len(r.queue) < batchSize && r.state == stateRunning:
		if wait = writeDelay - time.Since(r.queued); wait > 0 {
			return wait, false
		}
	}

	n, size := 0, 0

	for n < len(r.queue) && n < batchSize && (n == 0 || size+r.queue[n].size <= batchBytes) {
		size += r.queue[n].size
		n++
	}

	r.pending = slices.Clone(r.queue[:n])
	r.queue = slices.Delete(r.queue, 0, n)

	return 0, true
}

// settle removes entries from pending that were written or lost.
func (r *recorder) settle(batch []*item) {
	if len(batch) == 0 {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.pending = slices.DeleteFunc(r.pending, func(it *item) bool {
		if !slices.Contains(batch, it) {
			return false
		}

		r.bytes -= it.size

		return true
	})
}

// isPending reports whether an entry still has to be written, which is not the case once close has given it up.
func (r *recorder) isPending(it *item) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	return slices.Contains(r.pending, it)
}

// waiting returns the entries that are pending.
func (r *recorder) waiting() []*item {
	r.mu.Lock()
	defer r.mu.Unlock()

	return slices.Clone(r.pending)
}
