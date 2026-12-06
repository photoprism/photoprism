package onnx

import "sync"

// GPURunsPerSession is how many runs of one session may execute at once on a GPU provider.
// Each concurrent run holds device memory until the session is destroyed, while more than a
// few runs at once barely raise the throughput of the bundled models.
const GPURunsPerSession = 4

// RunLimit bounds the concurrent runs of one session on a GPU execution provider and leaves
// runs on the CPU unbounded. The zero value is ready to use.
type RunLimit struct {
	once  sync.Once
	slots chan struct{}
}

// Acquire waits for a free run slot of a GPU session and returns the function that releases
// it. A run on the CPU returns at once; release must be called either way.
func (l *RunLimit) Acquire(provider Provider) (release func()) {
	if provider == ProviderCPU {
		return func() {}
	}

	l.once.Do(func() { l.slots = make(chan struct{}, GPURunsPerSession) })
	l.slots <- struct{}{}

	var released sync.Once

	return func() { released.Do(func() { <-l.slots }) }
}
