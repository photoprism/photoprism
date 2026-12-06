package face

import (
	"fmt"
	"image"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// concurrentTestCrops returns aligned face crops of several test images for the given embedder.
func concurrentTestCrops(t *testing.T, embedder Embedder) []image.Image {
	t.Helper()

	width, height := embedder.CropSize()

	var crops []image.Image

	for _, name := range []string{"1.jpg", "2.jpg", "6.jpg"} {
		img, f := detectTestFace(t, filepath.Join("testdata", name))
		crop, err := AlignedCrop(img, f, width, height)
		require.NoError(t, err)
		crops = append(crops, crop)
	}

	return crops
}

func TestONNXEmbedderConcurrentRuns(t *testing.T) {
	t.Run("SameResults", func(t *testing.T) {
		embedder := newTestONNXEmbedder(t, ModelSFace)
		crops := concurrentTestCrops(t, embedder)

		expected := make([]Embeddings, len(crops))
		for i, crop := range crops {
			expected[i] = embedder.Run(crop)
			require.False(t, expected[i].Empty())
		}

		var wg sync.WaitGroup
		errs := make(chan error, 14*len(crops))
		for w := 0; w < 14; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				for i := range crops {
					index := (i + w) % len(crops)
					result := embedder.Run(crops[index])
					switch {
					case result.Empty():
						errs <- fmt.Errorf("crop %d: no embedding", index)
					case expected[index][0].Dist(result[0]) > 0.0001:
						errs <- fmt.Errorf("crop %d: concurrent embedding differs by %f", index, expected[index][0].Dist(result[0]))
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
		embedder := newTestONNXEmbedder(t, ModelSFace)
		crops := concurrentTestCrops(t, embedder)
		e := embedder.(*onnxEmbedder)

		e.mutex.RLock()
		done := make(chan Embeddings, 1)
		go func() { done <- embedder.Run(crops[0]) }()

		select {
		case result := <-done:
			e.mutex.RUnlock()
			assert.False(t, result.Empty())
		case <-time.After(30 * time.Second):
			e.mutex.RUnlock()
			<-done
			t.Fatal("run waited for another reader")
		}
	})
	t.Run("CloseWhileRunning", func(t *testing.T) {
		// Runs in flight finish before the session is destroyed; later runs return no embedding.
		embedder := newTestONNXEmbedder(t, ModelSFace)
		crops := concurrentTestCrops(t, embedder)

		var wg sync.WaitGroup
		stop := make(chan struct{})
		started := make(chan struct{}, 8)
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
					_ = embedder.Run(crops[(i+j)%len(crops)])
					if j == 0 {
						started <- struct{}{}
					}
				}
			}(i)
		}

		for i := 0; i < 8; i++ {
			<-started
		}

		closeErr := embedder.Close()
		close(stop)
		wg.Wait()
		require.NoError(t, closeErr)
		assert.True(t, embedder.Run(crops[0]).Empty(), "a closed embedder returns no embedding")
	})
	t.Run("CloseWaitsForRuns", func(t *testing.T) {
		embedder := newTestONNXEmbedder(t, ModelSFace)
		crops := concurrentTestCrops(t, embedder)
		e := embedder.(*onnxEmbedder)

		e.mutex.RLock()
		closed := make(chan error, 1)
		go func() { closed <- embedder.Close() }()

		// TryRLock fails only once a writer waits, so this proves Close is blocked behind the held run.
		deadline := time.Now().Add(10 * time.Second)
		for e.mutex.TryRLock() {
			e.mutex.RUnlock()
			if time.Now().After(deadline) {
				e.mutex.RUnlock()
				<-closed
				t.Fatal("close did not wait for the run in progress")
			}
			runtime.Gosched()
		}

		e.mutex.RUnlock()
		require.NoError(t, <-closed)
		assert.True(t, embedder.Run(crops[0]).Empty(), "a closed embedder returns no embedding")
	})
}
