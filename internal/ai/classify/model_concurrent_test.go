package classify

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
