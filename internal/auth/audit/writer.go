package audit

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
)

// logTargets is the number of targets named per line when a lost entry is copied to the system log.
const logTargets = 100

var (
	// retryDelay is how long the writer waits before it tries again, doubled after each attempt.
	retryDelay = 100 * time.Millisecond
	// maxRetryDelay limits the time between two attempts.
	maxRetryDelay = 10 * time.Second
	// closeGrace is how long close waits for a write that is still running after the timeout.
	closeGrace = 500 * time.Millisecond
)

// writeBatch writes a batch in one transaction and returns the number of entries written. Tests replace it.
var writeBatch = commitBatch

// setRunning lets record queue the entries for the writer.
func (r *recorder) setRunning() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.state != stateDirect {
		return errors.New("already started")
	}

	r.state = stateRunning

	// Without the database, nothing can be recorded either, which is noticed although there is no entry.
	entity.SetUnavailableHandler(func() { r.probe(true) })

	return nil
}

// run writes queued entries until the recorder is closed.
func (r *recorder) run() {
	var delay time.Duration

	for r.take() {
		if err := r.flush(); err == nil {
			delay = 0
			continue
		}

		r.saveGap()

		delay = min(max(2*delay, retryDelay), maxRetryDelay)
		r.pause(delay)
	}

	if r.hasGap() || r.headError() != nil {
		_ = r.write(nil)
	}

	r.saveGap()
}

// pause waits before the next attempt, which is not delayed any longer once the writer has to stop.
func (r *recorder) pause(delay time.Duration) {
	select {
	case <-r.closing:
		time.Sleep(retryDelay)
	case <-time.After(delay):
	}
}

// close lets the writer write the queued entries and stop. After the timeout, the remaining ones are lost.
func (r *recorder) close(timeout time.Duration) {
	r.mu.Lock()

	if r.state != stateRunning {
		r.mu.Unlock()
		return
	}

	r.state = stateClosing
	r.stopRepeating()
	r.mu.Unlock()
	entity.SetUnavailableHandler(nil)
	close(r.closing)
	r.cancel()

	// A check that is running stops before its next query.
	checked := make(chan struct{})

	go func() {
		r.background.Wait()
		close(checked)
	}()

	expired := time.After(timeout)

	select {
	case <-r.done:
		select {
		case <-checked:
		case <-expired:
		}

		return
	case <-expired:
	}

	// The pending entries are known only while no write is running.
	if r.lockWrites(closeGrace) {
		defer r.writeMu.Unlock()
	}

	r.mu.Lock()
	r.state = stateClosed
	r.abandoned = true
	lost := slices.Concat(r.pending, r.queue)
	r.pending, r.queue, r.bytes = nil, nil, 0
	r.mu.Unlock()

	r.lose(errClosed, lost...)
	r.saveGap()
}

// lockWrites waits until no write is running and prevents new ones, or returns false after the timeout.
func (r *recorder) lockWrites(timeout time.Duration) bool {
	for deadline := time.Now().Add(timeout); ; time.Sleep(10 * time.Millisecond) {
		if r.writeMu.TryLock() {
			return true
		} else if time.Now().After(deadline) {
			return false
		}
	}
}

// flush writes the pending entries. If the database is unavailable, it returns an error and the entries stay pending.
// If it refuses the batch for another reason, they are written one by one, and only those it refuses are lost.
func (r *recorder) flush() error {
	batch := r.waiting()

	if err := r.write(batch); err == nil || unavailable(err) {
		return err
	}

	for _, it := range batch {
		if !r.isPending(it) {
			return nil
		}

		err := r.write([]*item{it})

		if err == nil {
			continue
		} else if unavailable(err) {
			return err
		}

		// An entry is refused only if the database accepts a write without it.
		if probeErr := r.write(nil); probeErr != nil {
			return probeErr
		}

		if r.isPending(it) {
			r.settle([]*item{it})
			r.lose(err, it)
		}
	}

	if r.hasGap() {
		_ = r.write(nil)
	}

	return nil
}

// write writes a batch, which can be empty, and updates the recording status.
func (r *recorder) write(batch []*item) error {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()

	r.setWriting(time.Now())
	defer r.endWriting()

	var n int

	err := entity.RetryLock("store entries", func() (writeErr error) {
		n, writeErr = writeBatch(r, batch)
		return writeErr
	})

	if err != nil {
		r.failed(err)
		return err
	}

	r.settle(batch)

	// The entries are stored, but the loss of the last ones could not be noticed without the head file.
	if headErr := r.headError(); headErr != nil {
		r.written(n)
		r.failed(headErr)
	} else {
		r.succeeded(n)
	}

	return nil
}

// setWriting sets the time at which the running write was started.
func (r *recorder) setWriting(t time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.writing = t
	r.stalled = time.AfterFunc(time.Until(t.Add(stalledAfter)), func() {
		r.mu.Lock()
		defer r.mu.Unlock()

		r.publishStatus()
	})
}

// endWriting remembers when the last write has ended.
func (r *recorder) endWriting() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.stalled.Stop()
	r.writing, r.attempted = time.Time{}, time.Now()
	r.publishStatus()
}

// writeDirect writes an entry, which is lost if that fails.
func (r *recorder) writeDirect(it *item) {
	batch := []*item{it}
	err := r.write(batch)

	// If the connection was lost during the commit, another attempt finds out whether the entry was stored.
	if err != nil && r.isAttempted() {
		time.Sleep(retryDelay)

		err = r.write(batch)
	}

	// Another write may have found out in the meantime that the entry was stored.
	if err != nil && !r.isStored(it) {
		r.lose(err, it)
		r.saveGap()
	}
}

// isStored reports whether the entry was written.
func (r *recorder) isStored(it *item) bool {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()

	return it.stored
}

// isAttempted reports whether the last batch may have been committed although its transaction failed.
func (r *recorder) isAttempted() bool {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()

	return r.attempt != nil
}

// unavailable reports whether entries could not be written for a reason other than their content.
func unavailable(err error) bool {
	return errors.Is(err, errUnavailable) || entity.IsUnavailableError(err)
}

// lose counts entries that are not recorded, and copies them to the system log without the changed values.
func (r *recorder) lose(reason error, items ...*item) {
	for _, it := range items {
		r.addLost(it)

		r.mu.Lock()
		r.status.Failures++
		r.status.LastFailure = time.Now().UTC()
		r.mu.Unlock()

		logLost(reason, it)
	}
}

// logLost copies a lost entry to the system log.
func logLost(reason error, it *item) {
	e := it.event
	targets := make([]string, len(it.targets))

	for i, t := range it.targets {
		if targets[i] = clean.Log(t.TargetUID); len(it.fields[i]) > 0 {
			targets[i] += " " + clean.LogQuote(strings.Join(it.fields[i], " "))
		}
	}

	for i := 0; i == 0 || i < len(targets); i += logTargets {
		event.SystemWarn([]string{"audit", "lost entry", "%s", "%s/%s", "%s", "user %s", "%s", "client %s", "%s",
			"session %s", "ip %s", "path %s", "targets %s", "%s"},
			e.EventTime.Format(time.RFC3339), e.Channel, e.Action, e.Outcome,
			clean.LogQuote(e.UserName), clean.LogQuote(e.UserUID), clean.LogQuote(e.ClientName), clean.LogQuote(e.ClientUID),
			clean.LogQuote(e.SessionRef), clean.LogQuote(e.ClientIP), logPath(e.Path),
			strings.Join(targets[i:min(i+logTargets, len(targets))], ", "), clean.Error(reason))
	}
}

// logPath returns a path for the system log, shortened in the middle so that the file name stays visible.
func logPath(s string) string {
	s = strings.NewReplacer("$", "?", "://", ":?").Replace(s)

	return clean.LogQuote(clean.ClipMiddle(s, clean.LengthLog/2))
}

// errUnavailable marks errors after which the entries are kept and tried again.
var errUnavailable = errors.New("recording is not possible")

// unavailableError returns an error after which the entries are kept and tried again.
func unavailableError(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{errUnavailable}, args...)...)
}
