package mutex

import (
	"context"
	"sync"
	"sync/atomic"

	"golang.org/x/sync/semaphore"
)

// uploadWorkerPool holds the processing slots for a limit and counts those in use.
type uploadWorkerPool struct {
	sem   *semaphore.Weighted
	limit int
	busy  atomic.Int64
}

// uploadWorkers holds the slots of the uploads being processed; a new limit replaces the pool, and
// requests holding a slot of the previous one release it there.
var uploadWorkers struct {
	mu   sync.Mutex
	pool *uploadWorkerPool
}

// uploadWorkerSlots returns the pool for the limit, which must be positive.
func uploadWorkerSlots(limit int) *uploadWorkerPool {
	uploadWorkers.mu.Lock()
	defer uploadWorkers.mu.Unlock()

	if uploadWorkers.pool == nil || uploadWorkers.pool.limit != limit {
		uploadWorkers.pool = &uploadWorkerPool{sem: semaphore.NewWeighted(int64(limit)), limit: limit}
	}

	return uploadWorkers.pool
}

// AcquireUploadWorker takes one of limit slots to process an upload, waiting for one to become free
// unless the context is done first, and returns a function that releases the slot once.
func AcquireUploadWorker(ctx context.Context, limit int) (release func(), err error) {
	pool := uploadWorkerSlots(max(limit, 1))

	// A free slot is taken even if the context is done, so only requests over the limit are refused.
	if !pool.sem.TryAcquire(1) {
		log.Debugf("upload: waiting for a free processing slot (limit %d)", pool.limit)

		if err = pool.sem.Acquire(ctx, 1); err != nil {
			return nil, err
		}
	}

	pool.busy.Add(1)

	return uploadWorkerRelease(pool), nil
}

// uploadWorkerRelease returns a function that frees one slot of the pool once.
func uploadWorkerRelease(pool *uploadWorkerPool) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			pool.busy.Add(-1)
			pool.sem.Release(1)
		})
	}
}

// UploadWorkersBusy returns the number of slots in use for the limit, or 0 if no slots exist for it.
func UploadWorkersBusy(limit int) int {
	uploadWorkers.mu.Lock()
	defer uploadWorkers.mu.Unlock()

	if pool := uploadWorkers.pool; pool != nil && pool.limit == max(limit, 1) {
		return int(pool.busy.Load())
	}

	return 0
}
