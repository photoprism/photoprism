package onnx

import (
	"context"
	"sync"

	"golang.org/x/sync/semaphore"
)

// GPURunsPerSession is how many runs of one session may execute at once on a GPU provider.
// Each concurrent run holds device memory until the session is destroyed, while more than a
// few runs at once barely raise the throughput of the bundled models.
const GPURunsPerSession = 4

// RunLimit bounds the concurrent runs of one session on a GPU execution provider and leaves
// runs on the CPU unbounded. The zero value is ready to use.
type RunLimit struct {
	once sync.Once
	sem  *semaphore.Weighted
}

// Acquire waits for a free run slot of a GPU session and returns the function that releases
// it. A run on the CPU returns at once; release must be called either way, and calling it
// again does nothing.
func (l *RunLimit) Acquire(provider Provider) (release func()) {
	if provider == ProviderCPU {
		return func() {}
	}

	l.once.Do(func() { l.sem = semaphore.NewWeighted(GPURunsPerSession) })
	sem := l.sem

	// Acquire fails only when its context is done, which a background context never is; a release
	// without a slot would free one that another run holds, so a failed acquire releases nothing.
	if err := sem.Acquire(context.Background(), 1); err != nil {
		return func() {}
	}

	var released sync.Once

	return func() { released.Do(func() { sem.Release(1) }) }
}
