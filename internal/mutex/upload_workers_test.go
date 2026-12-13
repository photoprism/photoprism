package mutex

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/semaphore"
)

// TestAcquireUploadWorker verifies that uploads beyond the limit wait for a slot or for their context.
func TestAcquireUploadWorker(t *testing.T) {
	t.Run("Limit", func(t *testing.T) {
		const limit = 2
		var releases []func()
		for range limit {
			release, err := AcquireUploadWorker(context.Background(), limit)
			require.NoError(t, err)
			releases = append(releases, release)
		}
		assert.Equal(t, limit, UploadWorkersBusy(limit))
		acquired := make(chan func(), 1)
		go func() {
			release, err := AcquireUploadWorker(context.Background(), limit)
			assert.NoError(t, err)
			acquired <- release
		}()
		select {
		case <-acquired:
			t.Fatal("an upload beyond the limit must wait")
		case <-time.After(50 * time.Millisecond):
		}
		releases[0]()
		releases[0]()
		select {
		case release := <-acquired:
			assert.Equal(t, limit, UploadWorkersBusy(limit), "releasing twice must free one slot only")
			release()
		case <-time.After(10 * time.Second):
			t.Fatal("a waiting upload must get the released slot")
		}
		releases[1]()
		assert.Zero(t, UploadWorkersBusy(limit))
	})
	t.Run("Canceled", func(t *testing.T) {
		release, err := AcquireUploadWorker(context.Background(), 1)
		require.NoError(t, err)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, waitErr := AcquireUploadWorker(ctx, 1)
			done <- waitErr
		}()
		require.Eventually(t, uploadWorkerWaits, 10*time.Second, time.Millisecond)
		cancel()
		select {
		case err = <-done:
			assert.ErrorIs(t, err, context.Canceled)
		case <-time.After(10 * time.Second):
			t.Fatal("a canceled upload must stop waiting")
		}
		assert.Equal(t, 1, UploadWorkersBusy(1), "a canceled upload must not free a slot it did not take")
		release()
		assert.Zero(t, UploadWorkersBusy(1))
	})
	t.Run("CanceledBefore", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		release, err := AcquireUploadWorker(ctx, 1)
		require.NoError(t, err, "a free slot must be taken even if the context is done")
		assert.Equal(t, 1, UploadWorkersBusy(1))
		_, err = AcquireUploadWorker(ctx, 1)
		assert.ErrorIs(t, err, context.Canceled, "an upload over the limit must not wait if the context is done")
		release()
		assert.Zero(t, UploadWorkersBusy(1))
	})
	t.Run("LimitChanged", func(t *testing.T) {
		release, err := AcquireUploadWorker(context.Background(), 1)
		require.NoError(t, err)
		other, err := AcquireUploadWorker(context.Background(), 3)
		require.NoError(t, err)
		release()
		assert.Equal(t, 1, UploadWorkersBusy(3), "a slot of the previous limit must be released there")
		other()
		assert.Zero(t, UploadWorkersBusy(3))
	})
	t.Run("InvalidLimit", func(t *testing.T) {
		release, err := AcquireUploadWorker(context.Background(), 0)
		require.NoError(t, err)
		assert.Equal(t, 1, UploadWorkersBusy(0))
		release()
	})
}

// TestUploadWorkersBusy verifies that the slots in use are counted for the current limit only.
func TestUploadWorkersBusy(t *testing.T) {
	release, err := AcquireUploadWorker(context.Background(), 4)
	require.NoError(t, err)
	assert.Equal(t, 1, UploadWorkersBusy(4))
	assert.Zero(t, UploadWorkersBusy(3), "another limit has no slots")
	assert.Equal(t, 1, UploadWorkersBusy(4), "counting must not replace the slots")
	release()
	assert.Zero(t, UploadWorkersBusy(4))
}

// TestUploadWorkerSlots verifies that the pool is kept for a limit and replaced for another.
func TestUploadWorkerSlots(t *testing.T) {
	t.Run("Same", func(t *testing.T) {
		assert.Same(t, uploadWorkerSlots(2), uploadWorkerSlots(2))
		assert.Equal(t, 2, uploadWorkerSlots(2).limit)
	})
	t.Run("Changed", func(t *testing.T) {
		before := uploadWorkerSlots(2)
		after := uploadWorkerSlots(5)
		assert.NotSame(t, before, after)
		assert.Equal(t, 5, after.limit)
	})
}

// TestUploadWorkerRelease verifies that a release frees one slot only, however often it is called.
func TestUploadWorkerRelease(t *testing.T) {
	pool := &uploadWorkerPool{sem: semaphore.NewWeighted(2), limit: 2}
	require.True(t, pool.sem.TryAcquire(2))
	pool.busy.Store(2)
	release := uploadWorkerRelease(pool)
	release()
	release()
	assert.Equal(t, int64(1), pool.busy.Load())
	assert.True(t, pool.sem.TryAcquire(1), "one slot must be free")
	assert.False(t, pool.sem.TryAcquire(1), "only one slot must be freed")
}

// uploadWorkerWaits reports whether a goroutine is blocked waiting for an upload slot.
func uploadWorkerWaits() bool {
	buf := make([]byte, 8<<20)
	stacks := string(buf[:runtime.Stack(buf, true)])
	for _, stack := range strings.Split(stacks, "\n\n") {
		if strings.Contains(stack, "[select]") && strings.Contains(stack, "mutex.AcquireUploadWorker(") {
			return true
		}
	}
	return false
}

// TestAcquireUploadWorker_Log verifies that only an upload that has to wait for a slot is logged.
func TestAcquireUploadWorker_Log(t *testing.T) {
	logger, hook := logtest.NewNullLogger()
	logger.SetLevel(logrus.DebugLevel)
	saved := log
	log = logger
	t.Cleanup(func() { log = saved })
	release, err := AcquireUploadWorker(context.Background(), 1)
	require.NoError(t, err)
	assert.Empty(t, hook.AllEntries(), "a free slot must be taken without a log entry")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, waitErr := AcquireUploadWorker(ctx, 1)
		done <- waitErr
	}()
	require.Eventually(t, uploadWorkerWaits, 10*time.Second, time.Millisecond)
	require.Len(t, hook.AllEntries(), 1, "an upload must be logged when it starts to wait")
	assert.Equal(t, logrus.DebugLevel, hook.LastEntry().Level)
	assert.Equal(t, "upload: waiting for a free processing slot (limit 1)", hook.LastEntry().Message)
	cancel()
	assert.ErrorIs(t, <-done, context.Canceled)
	release()
	assert.Len(t, hook.AllEntries(), 1)
}
