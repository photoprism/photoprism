package activity

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRecorder_Next(t *testing.T) {
	// queued returns a running recorder with n entries of the given size.
	queued := func(n, size int) *recorder {
		r := newRecorder(testOptions(t))
		r.state = stateRunning
		r.queued = time.Now()

		for range n {
			r.queue = append(r.queue, &item{size: size})
			r.bytes += size
		}

		return r
	}

	t.Run("Empty", func(t *testing.T) {
		wait, ok := queued(0, 0).next()

		assert.Negative(t, wait)
		assert.False(t, ok)
	})
	t.Run("WaitsForMore", func(t *testing.T) {
		r := queued(1, 1)
		wait, _ := r.next()

		assert.Positive(t, wait)
		assert.LessOrEqual(t, wait, writeDelay)
		assert.Empty(t, r.pending)

		r.queued = time.Now().Add(-writeDelay)
		wait, ok := r.next()

		assert.Zero(t, wait)
		assert.True(t, ok)
		assert.Len(t, r.pending, 1)
	})
	t.Run("Batch", func(t *testing.T) {
		r := queued(batchSize+20, 1)
		_, ok := r.next()

		assert.True(t, ok)
		assert.Len(t, r.pending, batchSize)
		assert.Len(t, r.queue, 20)

		// Nothing is added while entries are pending.
		_, ok = r.next()

		assert.True(t, ok)
		assert.Len(t, r.pending, batchSize)
	})
	t.Run("BatchBytes", func(t *testing.T) {
		r := queued(batchSize, batchBytes/2)
		_, _ = r.next()
		assert.Len(t, r.pending, 2)

		r = queued(batchSize, batchBytes+1)
		_, _ = r.next()
		assert.Len(t, r.pending, 1)
	})
	t.Run("Gap", func(t *testing.T) {
		// Lost entries are recorded even if no other entry follows.
		r := queued(0, 0)
		r.addLost(newItem(testEntry("lost")))
		r.status.LastFailure = time.Now()

		wait, ok := r.next()

		assert.Positive(t, wait)
		assert.False(t, ok)

		r.status.LastFailure = time.Now().Add(-maxRetryDelay)
		wait, ok = r.next()

		assert.Zero(t, wait)
		assert.True(t, ok)
	})
	t.Run("Closing", func(t *testing.T) {
		r := queued(1, 1)
		r.state = stateClosing

		wait, ok := r.next()

		assert.Zero(t, wait)
		assert.True(t, ok)

		r.settle(r.waiting())
		assert.Zero(t, r.bytes)

		_, ok = r.next()

		assert.False(t, ok)
		assert.Equal(t, stateClosed, r.state)
	})
}

func TestRecorder_Settle(t *testing.T) {
	r := newRecorder(testOptions(t))
	a, b := &item{size: 3}, &item{size: 5}
	r.pending, r.bytes = []*item{a, b}, 8

	r.settle(nil)
	require.Len(t, r.waiting(), 2)
	assert.True(t, r.isPending(a))
	r.settle([]*item{a, {size: 7}})
	assert.False(t, r.isPending(a))
	assert.Equal(t, []*item{b}, r.waiting())
	assert.Equal(t, 5, r.bytes)
}
