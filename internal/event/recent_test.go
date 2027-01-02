package event

import (
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRecent_First(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	t.Run("OncePerInterval", func(t *testing.T) {
		r := NewRecent(RepeatInterval, 10)

		assert.True(t, r.firstAt("a", now))
		assert.False(t, r.firstAt("a", now.Add(23*time.Hour)))
		assert.True(t, r.firstAt("b", now.Add(23*time.Hour)))

		// Seeing a key again does not extend its time.
		assert.True(t, r.firstAt("a", now.Add(24*time.Hour)))
		assert.False(t, r.firstAt("b", now.Add(24*time.Hour)))
	})
	t.Run("Limit", func(t *testing.T) {
		r := NewRecent(RepeatInterval, 2)

		for i := range 5 {
			assert.True(t, r.firstAt(strconv.Itoa(i), now))
		}

		assert.Len(t, r.keys, 2)
		assert.Equal(t, 2, r.order.Len())
		assert.False(t, r.firstAt("4", now))
		assert.True(t, r.firstAt("0", now))
	})
	t.Run("Concurrent", func(t *testing.T) {
		r := NewRecent(RepeatInterval, 10)

		var first atomic.Int32
		var wg sync.WaitGroup

		for range 50 {
			wg.Go(func() {
				if r.First("a") {
					first.Add(1)
				}
			})
		}

		wg.Wait()
		assert.Equal(t, int32(1), first.Load())
	})
}

func TestRecent_Forget(t *testing.T) {
	r := NewRecent(RepeatInterval, 10)

	assert.True(t, r.First("a"))
	assert.True(t, r.First("b"))
	r.Forget("a")
	r.Forget("missing")
	assert.True(t, r.First("a"))
	assert.False(t, r.First("b"))
}

func TestRecent_Seen(t *testing.T) {
	r := NewRecent(RepeatInterval, 10)

	assert.False(t, r.Seen("a"))
	assert.True(t, r.First("a"), "it is not remembered")
	assert.True(t, r.Seen("a"))
	r.firstAt("b", time.Now().Add(-RepeatInterval))
	assert.False(t, r.Seen("b"), "it has expired")
}

func TestRecent_Reset(t *testing.T) {
	r := NewRecent(RepeatInterval, 10)

	assert.True(t, r.First("a"))
	r.Reset()
	assert.True(t, r.First("a"))
	assert.False(t, r.First("a"))
}
