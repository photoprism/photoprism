package classify

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"

	onnxruntime "github.com/yalue/onnxruntime_go"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/onnx"
	"github.com/photoprism/photoprism/pkg/env"
)

// concurrentTestImages reads the sample images the concurrency tests classify.
func concurrentTestImages(t *testing.T) [][]byte {
	t.Helper()

	var images [][]byte

	for _, name := range []string{"dog_orange.jpg", "cat_224.jpeg", "cat_720.jpeg", "zebra_green_brown.jpg"} {
		data, err := os.ReadFile(filepath.Join(samplesPath, name)) //nolint:gosec // bundled test fixture
		require.NoError(t, err)
		images = append(images, data)
	}

	return images
}

// holdGPURuns takes every GPU run slot of l and returns the function that releases them.
func holdGPURuns(l *onnx.RunLimit) func() {
	releases := make([]func(), 0, onnx.GPURunsPerSession)

	for range onnx.GPURunsPerSession {
		releases = append(releases, l.Acquire(onnx.ProviderCUDA))
	}

	return func() {
		for _, release := range releases {
			release()
		}
	}
}

func TestModelConcurrentRuns(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping ONNX model integration test in short mode")
	}

	images := concurrentTestImages(t)

	t.Run("SameResults", func(t *testing.T) {
		model := requireRegisteredModel(t, DefaultModelName())
		t.Cleanup(func() { _ = model.Close() })

		expected := make([]Labels, len(images))
		for i, data := range images {
			result, err := model.Run(data, 10)
			require.NoError(t, err)
			expected[i] = result
		}

		var wg sync.WaitGroup
		errs := make(chan error, 14*len(images))
		for w := 0; w < 14; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				for i := range images {
					index := (i + w) % len(images)
					result, err := model.Run(images[index], 10)
					switch {
					case err != nil:
						errs <- err
					case !reflect.DeepEqual(expected[index], result):
						errs <- fmt.Errorf("image %d: concurrent result differs", index)
					}
				}
			}(w)
		}
		wg.Wait()
		close(errs)

		for err := range errs {
			assert.NoError(t, err)
		}
	})
	t.Run("SharedLock", func(t *testing.T) {
		// A run does not wait for another one, so it completes while a reader holds the lock.
		model := requireRegisteredModel(t, DefaultModelName())
		t.Cleanup(func() { _ = model.Close() })
		_, err := model.Run(images[0], 10)
		require.NoError(t, err)

		model.mutex.RLock()
		done := make(chan error, 1)
		go func() {
			_, runErr := model.Run(images[0], 10)
			done <- runErr
		}()

		select {
		case runErr := <-done:
			model.mutex.RUnlock()
			assert.NoError(t, runErr)
		case <-time.After(30 * time.Second):
			model.mutex.RUnlock()
			<-done
			t.Fatal("run waited for another reader")
		}
	})
	t.Run("GPURunsLimited", func(t *testing.T) {
		// A run on a GPU waits while the test holds every run slot of the session.
		model := requireRegisteredModel(t, DefaultModelName())
		t.Cleanup(func() { _ = model.Close() })
		require.Equal(t, onnx.ProviderCPU, model.sessionProvider)
		// A run on the CPU, timed first, sets how long a run that does not wait would take.
		started := time.Now()
		require.NoError(t, func() error { _, runErr := model.Run(images[0], 10); return runErr }())
		grace := max(200*time.Millisecond, 5*time.Since(started))

		model.mutex.Lock()
		model.sessionProvider = onnx.ProviderCUDA
		model.mutex.Unlock()

		release := holdGPURuns(&model.runLimit)
		done := make(chan error, 1)
		go func() { done <- func() error { _, runErr := model.Run(images[0], 10); return runErr }() }()

		select {
		case runErr := <-done:
			release()
			t.Fatalf("run did not wait for a free run slot: %v", runErr)
		case <-time.After(grace):
		}

		release()

		select {
		case runErr := <-done:
			assert.NoError(t, runErr)
		case <-time.After(30 * time.Second):
			t.Fatal("run did not start once the run slots were released")
		}

		// The run gave its slot back, so every slot can be taken again.
		reacquired := make(chan struct{})
		go func() {
			holdGPURuns(&model.runLimit)()
			close(reacquired)
		}()

		select {
		case <-reacquired:
		case <-time.After(10 * time.Second):
			t.Fatal("run did not release its slot")
		}
	})
	t.Run("CPURunsUnlimited", func(t *testing.T) {
		// A run on the CPU does not wait for the GPU run slots.
		model := requireRegisteredModel(t, DefaultModelName())
		t.Cleanup(func() { _ = model.Close() })
		require.Equal(t, onnx.ProviderCPU, model.sessionProvider)
		release := holdGPURuns(&model.runLimit)
		done := make(chan error, 1)
		go func() { done <- func() error { _, runErr := model.Run(images[0], 10); return runErr }() }()

		select {
		case runErr := <-done:
			release()
			assert.NoError(t, runErr)
		case <-time.After(30 * time.Second):
			release()
			<-done
			t.Fatal("cpu run waited for the gpu run slots")
		}
	})
	t.Run("CloseWhileRunning", func(t *testing.T) {
		// Runs in flight finish or report the close, and later runs report it too.
		model := requireRegisteredModel(t, DefaultModelName())
		t.Cleanup(func() { _ = model.Close() })

		var wg sync.WaitGroup
		stop := make(chan struct{})
		started := make(chan struct{}, 8)
		errs := make(chan error, 1024)
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				for j := 0; ; j++ {
					select {
					case <-stop:
						return
					default:
					}
					_, err := model.Run(images[(i+j)%len(images)], 10)
					if j == 0 {
						started <- struct{}{}
					}
					if err != nil {
						select {
						case errs <- err:
						default:
						}
					}
				}
			}(i)
		}

		for i := 0; i < 8; i++ {
			<-started
		}

		err := model.Close()
		close(stop)
		wg.Wait()
		require.NoError(t, err)
		close(errs)

		for runErr := range errs {
			assert.ErrorContains(t, runErr, "closed")
		}

		_, err = model.Run(images[0], 10)
		assert.ErrorContains(t, err, "model is closed")
	})
	t.Run("CloseWaitsForRuns", func(t *testing.T) {
		model := requireRegisteredModel(t, DefaultModelName())
		_, err := model.Run(images[0], 10)
		require.NoError(t, err)

		model.mutex.RLock()
		closed := make(chan error, 1)
		go func() { closed <- model.Close() }()

		// TryRLock fails only once a writer waits, so this proves Close is blocked behind the held run.
		deadline := time.Now().Add(10 * time.Second)
		for model.mutex.TryRLock() {
			model.mutex.RUnlock()
			if time.Now().After(deadline) {
				model.mutex.RUnlock()
				<-closed
				t.Fatal("close did not wait for the run in progress")
			}
			runtime.Gosched()
		}

		model.mutex.RUnlock()
		require.NoError(t, <-closed)
		assert.False(t, model.ModelLoaded())

		_, err = model.Run(images[0], 10)
		assert.ErrorContains(t, err, "model is closed")
	})
}

func TestModelSessionProvider(t *testing.T) {
	t.Run("CPU", func(t *testing.T) {
		model := requireRegisteredModel(t, DefaultModelName())
		t.Cleanup(func() { _ = model.Close() })
		assert.Equal(t, onnx.ProviderCPU, model.sessionProvider)
		assert.Nil(t, model.cpuFallback)
	})
	t.Run("AppliedProvider", func(t *testing.T) {
		// The run limit follows the provider the session was loaded with, which is the CPU after a fall back.
		model := NewRegisteredModel(modelsPath, DefaultModelName(), onnx.ProviderCUDA, false)
		require.NotNil(t, model)
		if _, err := os.Stat(model.modelPath); err != nil {
			t.Skipf("classify: model %s is not installed", DefaultModelName())
		}
		require.NoError(t, model.Init())
		t.Cleanup(func() { _ = model.Close() })

		applied, err := onnx.NewSessionConfig(onnx.SessionSettings{Provider: onnx.ProviderCUDA})
		require.NoError(t, err)
		t.Cleanup(applied.Destroy)

		assert.Equal(t, onnx.ProviderCUDA, model.Provider())
		assert.Equal(t, applied.Provider, model.sessionProvider)
		assert.Equal(t, applied.Provider != onnx.ProviderCPU, model.cpuFallback != nil)

		if model.cpuFallback != nil {
			expected := onnx.SessionSettings{Provider: onnx.ProviderCPU, IntraOpThreads: max(env.CPUs()/2, 1), InterOpThreads: 1}
			assert.Equal(t, expected, model.cpuFallback.Settings())
			assert.Same(t, model.meta, model.cpuFallback.Info())
		}
	})
}

func TestModelCPUFallback(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping ONNX model integration test in short mode")
	}

	images := concurrentTestImages(t)
	gpuErr := errors.New("error running network: CUDA failure 719: unspecified launch failure ; GPU=0")

	// useFallback labels a CPU-loaded model as GPU and gives it a CPU fallback whose GPU run fails.
	useFallback := func(t *testing.T, model *Model) *onnx.CPUFallback {
		t.Helper()
		fallback := onnx.NewCPUFallback(model.modelPath, model.meta, []string{model.meta.Input.Name}, []string{model.meta.Output.Name}, onnx.SessionSettings{IntraOpThreads: 1, InterOpThreads: 1})
		fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { return gpuErr })
		model.mutex.Lock()
		model.sessionProvider = onnx.ProviderCUDA
		model.cpuFallback = fallback
		model.mutex.Unlock()
		return fallback
	}

	t.Run("SameResults", func(t *testing.T) {
		model := requireRegisteredModel(t, DefaultModelName())
		t.Cleanup(func() { _ = model.Close() })

		expected := make([]Labels, len(images))
		for i, data := range images {
			result, err := model.Run(data, 10)
			require.NoError(t, err)
			expected[i] = result
		}

		fallback := useFallback(t, model)
		for i, data := range images {
			result, err := model.Run(data, 10)
			require.NoError(t, err)
			assert.Equal(t, expected[i], result, "image %d", i)
		}
		assert.True(t, fallback.Loaded())
	})
	t.Run("CloseWithFallbacksInFlight", func(t *testing.T) {
		model := requireRegisteredModel(t, DefaultModelName())
		t.Cleanup(func() { _ = model.Close() })
		fallback := useFallback(t, model)

		var wg sync.WaitGroup
		stop := make(chan struct{})
		started := make(chan struct{}, 8)
		errs := make(chan error, 1024)
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				for j := 0; ; j++ {
					select {
					case <-stop:
						return
					default:
					}
					_, err := model.Run(images[(i+j)%len(images)], 10)
					if j == 0 {
						started <- struct{}{}
					}
					if err != nil {
						select {
						case errs <- err:
						default:
						}
					}
				}
			}(i)
		}

		for i := 0; i < 8; i++ {
			<-started
		}

		require.True(t, fallback.Loaded())
		err := model.Close()
		close(stop)
		wg.Wait()
		require.NoError(t, err)
		close(errs)

		for runErr := range errs {
			assert.ErrorContains(t, runErr, "closed")
		}

		assert.False(t, fallback.Loaded())
		_, err = model.Run(images[0], 10)
		assert.ErrorContains(t, err, "model is closed")
	})
	t.Run("PanicReleasesLock", func(t *testing.T) {
		// Run recovers a panicking run, which must not keep the read lock that Close waits for.
		model := requireRegisteredModel(t, DefaultModelName())
		fallback := useFallback(t, model)
		fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { panic("test gpu run") })

		_, runErr := model.Run(images[0], 10)
		assert.ErrorContains(t, runErr, "inference panic")

		done := make(chan error, 1)
		go func() { done <- model.Close() }()

		select {
		case closeErr := <-done:
			require.NoError(t, closeErr)
		case <-time.After(10 * time.Second):
			t.Fatal("close is blocked: the panicked run still holds the read lock")
		}
	})
}
