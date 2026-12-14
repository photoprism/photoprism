package fs

import (
	"runtime"
	"runtime/debug"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// admitted runs fn in a goroutine and returns a channel that is closed when fn returns.
func admitted(fn func()) <-chan struct{} {
	done := make(chan struct{})

	go func() {
		fn()
		close(done)
	}()

	return done
}

// requireWaiting fails if done is closed within a short grace period.
func requireWaiting(t *testing.T, done <-chan struct{}) {
	t.Helper()

	select {
	case <-done:
		t.Fatal("expected the decode to wait")
	case <-time.After(50 * time.Millisecond):
	}
}

// requireDone fails if done is not closed in time.
func requireDone(t *testing.T, done <-chan struct{}) {
	t.Helper()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("expected the decode to be admitted")
	}
}

// setMinDecodeCollectBytes changes MinDecodeCollectBytes for the duration of a test.
func setMinDecodeCollectBytes(t *testing.T, n int64) {
	t.Helper()

	previous := MinDecodeCollectBytes
	MinDecodeCollectBytes = n
	t.Cleanup(func() { MinDecodeCollectBytes = previous })
}

// setMinDecodeAdmitBytes changes MinDecodeAdmitBytes for the duration of a test.
func setMinDecodeAdmitBytes(t *testing.T, n int64) {
	t.Helper()

	previous := MinDecodeAdmitBytes
	MinDecodeAdmitBytes = n
	t.Cleanup(func() { MinDecodeAdmitBytes = previous })
}

// setDecodeWaitTimeout changes DecodeWaitTimeout for the duration of a test.
func setDecodeWaitTimeout(t *testing.T, d time.Duration) {
	t.Helper()

	previous := DecodeWaitTimeout
	DecodeWaitTimeout = d
	t.Cleanup(func() { DecodeWaitTimeout = previous })
}

// acquireAndRelease acquires and releases a share, ignoring a wait that timed out.
func acquireAndRelease(estimate int64) {
	if release, err := AcquireDecode(estimate); err == nil {
		release()
	}
}

// hold acquires a share of the decode budget within a short time and releases it at the end of the
// test unless the returned function released it before.
func hold(t *testing.T, estimate int64) (release func()) {
	t.Helper()

	var err error
	requireDone(t, admitted(func() { release, err = AcquireDecode(estimate) }))
	require.NoError(t, err)
	t.Cleanup(release)

	return release
}

// TestAcquireDecode verifies that decodes above MinDecodeAdmitBytes share MaxDecodeBytes.
func TestAcquireDecode(t *testing.T) {
	setMinDecodeAdmitBytes(t, 8*MB)
	setMaxDecodeBytes(t, 64*MB)
	t.Run("SmallPassesAtOnce", func(t *testing.T) {
		release := hold(t, 64*MB)
		// The positive control: a larger decode waits for the held budget.
		large := admitted(func() { acquireAndRelease(40 * MB) })
		requireWaiting(t, large)
		requireDone(t, admitted(func() { acquireAndRelease(8 * MB) }))
		release()
		requireDone(t, large)
	})
	t.Run("BelowTheCollectThreshold", func(t *testing.T) {
		// Admission does not depend on whether garbage is collected first.
		setMinDecodeCollectBytes(t, 1<<40)
		release := hold(t, 64*MB)
		waiting := admitted(func() { acquireAndRelease(9 * MB) })
		requireWaiting(t, waiting)
		release()
		requireDone(t, waiting)
	})
	t.Run("LargeWaitsForMemory", func(t *testing.T) {
		first := hold(t, 40*MB)
		second := admitted(func() { acquireAndRelease(40 * MB) })
		requireWaiting(t, second)
		first()
		requireDone(t, second)
		// Two decodes that fit together run at the same time.
		hold(t, 30*MB)
		hold(t, 30*MB)
	})
	t.Run("AboveTheBudgetRunsAlone", func(t *testing.T) {
		release := hold(t, 256*MB)
		next := admitted(func() { acquireAndRelease(9 * MB) })
		requireWaiting(t, next)
		release()
		requireDone(t, next)
	})
	t.Run("ReleaseTwice", func(t *testing.T) {
		first := hold(t, 40*MB)
		first()
		first()
		// A second release must not free a share another decode holds.
		hold(t, 40*MB)
		waiting := admitted(func() { acquireAndRelease(40 * MB) })
		requireWaiting(t, waiting)
	})
	t.Run("Timeout", func(t *testing.T) {
		setDecodeWaitTimeout(t, 20*time.Millisecond)
		hold(t, 64*MB)
		release, err := AcquireDecode(40 * MB)
		assert.ErrorIs(t, err, ErrDecodeBusy)
		require.NotNil(t, release)
		release()
	})
	t.Run("Disabled", func(t *testing.T) {
		setMaxDecodeBytes(t, 0)
		hold(t, 1<<40)
		hold(t, 1<<40)
	})
	t.Run("BudgetChanged", func(t *testing.T) {
		hold(t, 64*MB)
		// A new budget starts a new semaphore; the old share is released where it was taken.
		setMaxDecodeBytes(t, 128*MB)
		hold(t, 100*MB)
	})
}

// TestBeginDecode verifies that a large decode is admitted before it collects garbage.
func TestBeginDecode(t *testing.T) {
	setMinDecodeCollectBytes(t, 1)
	setMinDecodeAdmitBytes(t, 8*MB)
	setMaxDecodeBytes(t, 64*MB)
	gcPercent := debug.SetGCPercent(-1)
	t.Cleanup(func() { debug.SetGCPercent(gcPercent) })
	numGC := func() uint32 {
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		return stats.NumGC
	}
	release := hold(t, 64*MB)
	before := numGC()
	var end func()
	var err error
	begun := admitted(func() { end, err = BeginDecode(16*MB, 32*MB) })
	requireWaiting(t, begun)
	assert.Equal(t, before, numGC())
	release()
	requireDone(t, begun)
	require.NoError(t, err)
	t.Cleanup(end)
	assert.Greater(t, numGC(), before)
	waiting := admitted(func() { acquireAndRelease(60 * MB) })
	requireWaiting(t, waiting)
	end()
	requireDone(t, waiting)
	t.Run("Small", func(t *testing.T) {
		before := numGC()
		smallEnd, smallErr := BeginDecode(MB, MB)
		require.NoError(t, smallErr)
		smallEnd()
		assert.Equal(t, before, numGC())
	})
	t.Run("Timeout", func(t *testing.T) {
		setDecodeWaitTimeout(t, 20*time.Millisecond)
		hold(t, 64*MB)
		before := numGC()
		_, beginErr := BeginDecode(40*MB, 40*MB)
		assert.ErrorIs(t, beginErr, ErrDecodeBusy)
		assert.Equal(t, before, numGC())
	})
}

// TestDecodeImageData_WaitsForMemory verifies that a large decode waits while the budget is held.
func TestDecodeImageData_WaitsForMemory(t *testing.T) {
	setMinDecodeAdmitBytes(t, 8*MB)
	// The 12 MiB estimate of the fixture exceeds the 8 MiB floor.
	setMaxDecodeBytes(t, 64*MB)
	data := readJpegFixture(t, "progressive-444.jpg")
	release := hold(t, 64*MB)
	var err error
	done := admitted(func() { _, _, err = DecodeImageData(data) })
	requireWaiting(t, done)
	release()
	requireDone(t, done)
	require.NoError(t, err)
	t.Run("Timeout", func(t *testing.T) {
		setDecodeWaitTimeout(t, 20*time.Millisecond)
		hold(t, 64*MB)
		_, _, decodeErr := DecodeImageData(data)
		assert.ErrorIs(t, decodeErr, ErrDecodeBusy)
	})
}

// TestAcquireDecode_Concurrent verifies that shares are taken and released safely from many goroutines.
func TestAcquireDecode_Concurrent(t *testing.T) {
	setMinDecodeAdmitBytes(t, 8*MB)
	setMaxDecodeBytes(t, 64*MB)
	var wg sync.WaitGroup
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			acquireAndRelease(20 * MB)
		}()
	}
	requireDone(t, admitted(wg.Wait))
	hold(t, 64*MB)
}
