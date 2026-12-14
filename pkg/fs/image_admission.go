package fs

import (
	"context"
	"errors"
	"sync"
	"time"

	"golang.org/x/sync/semaphore"
)

// MinDecodeAdmitBytes is the estimate up to which a decode runs without waiting for the budget.
var MinDecodeAdmitBytes int64 = 32 * MB

// DecodeWaitTimeout is how long a decode waits for memory that other decodes hold.
var DecodeWaitTimeout = 3 * time.Minute

// ErrDecodeBusy is returned when a decode could not be admitted within DecodeWaitTimeout.
var ErrDecodeBusy = errors.New("timed out waiting for decode memory")

// decodeSlots bounds the estimated memory of decodes that run at the same time to MaxDecodeBytes.
var decodeSlots struct {
	mu   sync.Mutex
	sem  *semaphore.Weighted
	size int64
}

// AcquireDecode waits until a decode estimated to need estimate bytes fits next to the decodes already
// running, and returns the function that releases its share; calling it again does nothing. Decodes up
// to MinDecodeAdmitBytes pass at once, as do all decodes without a budget, and one above it runs alone.
func AcquireDecode(estimate int64) (release func(), err error) {
	size := MaxDecodeBytes

	if size <= 0 || estimate <= MinDecodeAdmitBytes {
		return func() {}, nil
	}

	decodeSlots.mu.Lock()

	if decodeSlots.sem == nil || decodeSlots.size != size {
		decodeSlots.sem, decodeSlots.size = semaphore.NewWeighted(size), size
	}

	sem, weight := decodeSlots.sem, min(estimate, size)
	decodeSlots.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), DecodeWaitTimeout)
	defer cancel()

	if err = sem.Acquire(ctx, weight); err != nil {
		return func() {}, ErrDecodeBusy
	}

	var once sync.Once

	return func() { once.Do(func() { sem.Release(weight) }) }, nil
}

// BeginDecode admits a decode with AcquireDecode, then collects garbage with PrepareDecode, and returns
// the function that ends it. allocated is the total the decoder is estimated to allocate.
func BeginDecode(estimate, allocated int64) (end func(), err error) {
	if end, err = AcquireDecode(estimate); err != nil {
		return end, err
	}

	PrepareDecode(max(estimate, allocated))

	return end, nil
}
