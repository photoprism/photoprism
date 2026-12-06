package onnx

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// acquireAll takes every GPU run slot of l and returns the function that releases them.
func acquireAll(l *RunLimit) func() {
	releases := make([]func(), 0, GPURunsPerSession)

	for range GPURunsPerSession {
		releases = append(releases, l.Acquire(ProviderCUDA))
	}

	return func() {
		for _, release := range releases {
			release()
		}
	}
}

func TestRunLimit_Acquire(t *testing.T) {
	t.Run("GPURunsBounded", func(t *testing.T) {
		var l RunLimit
		releaseAll := acquireAll(&l)

		acquired := make(chan struct{})
		go func() {
			release := l.Acquire(ProviderCUDA)
			close(acquired)
			release()
		}()

		select {
		case <-acquired:
			t.Fatal("run beyond the limit did not wait")
		case <-time.After(50 * time.Millisecond):
		}

		releaseAll()

		select {
		case <-acquired:
		case <-time.After(10 * time.Second):
			t.Fatal("waiting run did not start once slots were released")
		}
	})
	t.Run("GPURunsUpToLimit", func(t *testing.T) {
		var l RunLimit
		done := make(chan struct{})
		go func() {
			acquireAll(&l)()
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("runs within the limit waited")
		}
	})
	t.Run("CPUUnbounded", func(t *testing.T) {
		var l RunLimit
		releaseAll := acquireAll(&l)
		defer releaseAll()

		done := make(chan struct{})
		go func() {
			for range 2 * GPURunsPerSession {
				defer l.Acquire(ProviderCPU)()
			}
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("cpu run waited for gpu run slots")
		}
	})
	t.Run("UnsetProviderBounded", func(t *testing.T) {
		// Only a session known to run on the CPU is unbounded.
		var l RunLimit
		release := l.Acquire("")
		defer release()

		require.NotNil(t, l.slots)
		assert.Len(t, l.slots, 1)
	})
	t.Run("ReleaseOnce", func(t *testing.T) {
		// Releasing twice frees one slot, not a slot held by another run.
		var l RunLimit
		held := l.Acquire(ProviderCUDA)
		release := l.Acquire(ProviderCUDA)
		release()
		release()

		assert.Len(t, l.slots, 1)
		held()
		assert.Empty(t, l.slots)
	})
}
