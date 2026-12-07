package mutex

import (
	"context"
	"sync"
)

// uploadWorkers holds the slots of the uploads being processed; a new limit replaces the channel, and
// requests holding a slot of the previous one release it there.
var uploadWorkers struct {
	mu    sync.Mutex
	slots chan struct{}
}

// uploadWorkerSlots returns the slots for the limit, which must be positive.
func uploadWorkerSlots(limit int) chan struct{} {
	uploadWorkers.mu.Lock()
	defer uploadWorkers.mu.Unlock()

	if uploadWorkers.slots == nil || cap(uploadWorkers.slots) != limit {
		uploadWorkers.slots = make(chan struct{}, limit)
	}

	return uploadWorkers.slots
}

// AcquireUploadWorker takes one of limit slots to process an upload, waiting for one to become free
// unless the context is done first, and returns a function that releases the slot once.
func AcquireUploadWorker(ctx context.Context, limit int) (release func(), err error) {
	slots := uploadWorkerSlots(max(limit, 1))

	// A free slot is taken even if the context is done, so only requests over the limit are refused.
	select {
	case slots <- struct{}{}:
		return uploadWorkerRelease(slots), nil
	default:
	}

	log.Debugf("upload: waiting for a free processing slot (limit %d)", cap(slots))

	select {
	case slots <- struct{}{}:
		return uploadWorkerRelease(slots), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// uploadWorkerRelease returns a function that frees one slot of the channel once.
func uploadWorkerRelease(slots chan struct{}) func() {
	var once sync.Once
	return func() { once.Do(func() { <-slots }) }
}

// UploadWorkersBusy returns the number of slots in use for the limit, or 0 if no slots exist for it.
func UploadWorkersBusy(limit int) int {
	uploadWorkers.mu.Lock()
	defer uploadWorkers.mu.Unlock()

	if slots := uploadWorkers.slots; slots != nil && cap(slots) == max(limit, 1) {
		return len(slots)
	}

	return 0
}
