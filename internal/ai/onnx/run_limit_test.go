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

		require.NotNil(t, l.sem)
		require.True(t, l.sem.TryAcquire(GPURunsPerSession-1))
		assert.False(t, l.sem.TryAcquire(1))
		l.sem.Release(GPURunsPerSession - 1)
	})
	t.Run("ReleaseOnce", func(t *testing.T) {
		// Releasing twice frees one slot, not a slot held by another run.
		var l RunLimit
		held := l.Acquire(ProviderCUDA)
		release := l.Acquire(ProviderCUDA)
		release()
		release()

		// One slot is still held.
		require.True(t, l.sem.TryAcquire(GPURunsPerSession-1))
		assert.False(t, l.sem.TryAcquire(1))
		l.sem.Release(GPURunsPerSession - 1)

		held()
		require.True(t, l.sem.TryAcquire(GPURunsPerSession))
		l.sem.Release(GPURunsPerSession)
	})
	t.Run("ConcurrentFirstUse", func(t *testing.T) {
		// Runs that start at once on a zero value share one limit; the race detector checks the setup.
		var l RunLimit
		start := make(chan struct{})
		acquired := make(chan func(), 2*GPURunsPerSession)

		for range 2 * GPURunsPerSession {
			go func() {
				<-start
				acquired <- l.Acquire(ProviderCUDA)
			}()
		}

		close(start)

		releases := make([]func(), 0, 2*GPURunsPerSession)
		for range GPURunsPerSession {
			releases = append(releases, <-acquired)
		}

		select {
		case release := <-acquired:
			release()
			t.Fatal("more runs than the limit started at once")
		case <-time.After(50 * time.Millisecond):
		}

		for range GPURunsPerSession {
			releases[0]()

			select {
			case release := <-acquired:
				releases = append(releases[1:], release)
			case <-time.After(10 * time.Second):
				t.Fatal("waiting run did not start once a slot was released")
			}
		}

		for _, release := range releases {
			release()
		}
	})
	t.Run("ZeroValueCPUCreatesNothing", func(t *testing.T) {
		var l RunLimit
		l.Acquire(ProviderCPU)()
		assert.Nil(t, l.sem)
	})
}
