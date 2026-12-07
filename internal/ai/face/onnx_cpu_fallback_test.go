package face

import (
	"errors"
	"image"
	"path/filepath"
	"sync"
	"testing"
	"time"

	onnxruntime "github.com/yalue/onnxruntime_go"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/onnx"
)

// errTestGPURun is a failed GPU run, here a device fault rather than an allocation failure.
var errTestGPURun = errors.New("error running network: CUDA failure 719: unspecified launch failure ; GPU=0")

// failingGPUFallback returns a CPU fallback for the model whose GPU run fails.
func failingGPUFallback(modelPath string, inputNames, outputNames []string) *onnx.CPUFallback {
	fallback := onnx.NewCPUFallback(modelPath, nil, inputNames, outputNames, onnx.SessionSettings{IntraOpThreads: 1, InterOpThreads: 1})
	fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { return errTestGPURun })

	return fallback
}

// panickingGPUFallback returns a CPU fallback for the model whose GPU run panics.
func panickingGPUFallback(modelPath string, inputNames, outputNames []string) *onnx.CPUFallback {
	fallback := onnx.NewCPUFallback(modelPath, nil, inputNames, outputNames, onnx.SessionSettings{IntraOpThreads: 1, InterOpThreads: 1})
	fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { panic("test gpu run") })

	return fallback
}

// requireClosesAfterPanic runs fn, which must panic, and requires closeFn to get the write lock afterwards.
// If it cannot, the read lock the run kept is released with rUnlock, so the test cleanup does not block.
func requireClosesAfterPanic(t *testing.T, fn func(), closeFn func() error, rUnlock func()) {
	t.Helper()
	assert.Panics(t, fn)

	done := make(chan error, 1)
	go func() { done <- closeFn() }()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		rUnlock()
		<-done
		t.Fatal("close is blocked: the panicked run still holds the read lock")
	}
}

// runWhileClosing runs fn from eight goroutines until close returns, and returns the run errors.
func runWhileClosing(t *testing.T, fn func(i int) error, closeFn func() error) []error {
	t.Helper()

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
				err := fn(i + j)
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

	require.NoError(t, closeFn())
	close(stop)
	wg.Wait()
	close(errs)

	var result []error
	for err := range errs {
		result = append(result, err)
	}

	return result
}

func TestONNXEngineCPUFallback(t *testing.T) {
	fileNames, err := filepath.Glob(filepath.Join("testdata", "*.jpg"))
	require.NoError(t, err)
	require.NotEmpty(t, fileNames)

	t.Run("CPUSessionHasNone", func(t *testing.T) {
		engine := newTestONNXEngine(t, 1)
		assert.Nil(t, engine.cpuFallback)
	})
	t.Run("GPUSessionHasOne", func(t *testing.T) {
		engine, err := NewONNXEngine(ONNXOptions{ModelPath: detectorModelPath, Threads: 3, Provider: onnx.ProviderCUDA})
		if err != nil {
			t.Skipf("faces: skipping detector-dependent test: %s", err)
		}
		t.Cleanup(func() { _ = engine.Close() })
		o := engine.(*onnxEngine)
		requireProviderApplied(t, o.provider, onnx.ProviderCUDA)

		require.NotNil(t, o.cpuFallback)
		assert.Equal(t, onnx.SessionSettings{Provider: onnx.ProviderCPU, IntraOpThreads: 3, InterOpThreads: InterOpThreads}, o.cpuFallback.Settings())
		// The detector accepts other exports at load, so its fallback has nothing to verify against.
		assert.Nil(t, o.cpuFallback.Info())
	})
	t.Run("SameResults", func(t *testing.T) {
		engine := newTestONNXEngine(t, 1)
		expected := make([]Faces, len(fileNames))
		for i, fileName := range fileNames {
			expected[i], err = engine.Detect(fileName, 20)
			require.NoError(t, err)
		}

		fallback := failingGPUFallback(detectorModelPath, []string{engine.inputName}, engine.outputNames)
		engine.provider = onnx.ProviderCUDA
		engine.cpuFallback = fallback

		for i, fileName := range fileNames {
			faces, detectErr := engine.Detect(fileName, 20)
			require.NoError(t, detectErr)
			assert.Equal(t, expected[i], faces, fileName)
		}
		assert.True(t, fallback.Loaded())
	})
	t.Run("CloseWithFallbacksInFlight", func(t *testing.T) {
		engine := newTestONNXEngine(t, 1)
		fallback := failingGPUFallback(detectorModelPath, []string{engine.inputName}, engine.outputNames)
		engine.provider = onnx.ProviderCUDA
		engine.cpuFallback = fallback

		errs := runWhileClosing(t, func(i int) error {
			_, detectErr := engine.Detect(fileNames[i%len(fileNames)], 20)
			return detectErr
		}, func() error {
			require.True(t, fallback.Loaded())
			return engine.Close()
		})

		for _, runErr := range errs {
			assert.ErrorContains(t, runErr, "closed while detecting")
		}

		assert.False(t, fallback.Loaded())
		assert.Nil(t, engine.cpuFallback)
	})
	t.Run("PanicReleasesLock", func(t *testing.T) {
		engine := newTestONNXEngine(t, 1)
		engine.provider = onnx.ProviderCUDA
		engine.cpuFallback = panickingGPUFallback(detectorModelPath, []string{engine.inputName}, engine.outputNames)

		requireClosesAfterPanic(t, func() { _, _ = engine.Detect(fileNames[0], 20) }, engine.Close, engine.sessionMu.RUnlock)
	})
}

func TestONNXEmbedderCPUFallback(t *testing.T) {
	// newFallbackEmbedder returns an embedder labeled as GPU with a fallback whose GPU run fails.
	newFallbackEmbedder := func(t *testing.T) (*onnxEmbedder, *onnx.CPUFallback, []image.Image) {
		t.Helper()
		embedder := newTestONNXEmbedder(t, ModelSFace)
		crops := concurrentTestCrops(t, embedder)
		e := embedder.(*onnxEmbedder)
		modelPath := e.model.FilePath(embeddingModelsPath)
		graph, err := onnx.Inspect(modelPath, nil)
		require.NoError(t, err)
		fallback := failingGPUFallback(modelPath, []string{graph.Input.Name}, []string{graph.Output.Name})
		return e, fallback, crops
	}

	t.Run("CPUSessionHasNone", func(t *testing.T) {
		embedder := newTestONNXEmbedder(t, ModelSFace)
		assert.Nil(t, embedder.(*onnxEmbedder).cpuFallback)
	})
	t.Run("GPUSessionHasOne", func(t *testing.T) {
		m := FindEmbeddingModel(ModelSFace)
		require.NotNil(t, m)
		if !m.Installed(embeddingModelsPath) {
			t.Skipf("faces: %s is not installed", ModelSFace)
		}
		embedder, err := NewONNXEmbedder(EmbedderSettings{Name: ModelSFace, Model: m, ModelPath: m.FilePath(embeddingModelsPath), Threads: 3, Provider: onnx.ProviderCUDA})
		require.NoError(t, err)
		t.Cleanup(func() { _ = embedder.Close() })
		e := embedder.(*onnxEmbedder)
		requireProviderApplied(t, e.provider, onnx.ProviderCUDA)

		require.NotNil(t, e.cpuFallback)
		assert.Equal(t, onnx.SessionSettings{Provider: onnx.ProviderCPU, IntraOpThreads: 3, InterOpThreads: InterOpThreads}, e.cpuFallback.Settings())
		assert.Same(t, m.ONNX, e.cpuFallback.Info())
	})
	t.Run("SameResults", func(t *testing.T) {
		e, fallback, crops := newFallbackEmbedder(t)
		expected := make([]Embeddings, len(crops))
		for i, crop := range crops {
			expected[i] = e.Run(crop)
			require.False(t, expected[i].Empty())
		}

		e.provider = onnx.ProviderCUDA
		e.cpuFallback = fallback

		for i, crop := range crops {
			result := e.Run(crop)
			require.False(t, result.Empty(), "crop %d", i)
			assert.Equal(t, expected[i], result, "crop %d", i)
		}
		assert.True(t, fallback.Loaded())
	})
	t.Run("CloseWithFallbacksInFlight", func(t *testing.T) {
		e, fallback, crops := newFallbackEmbedder(t)
		e.provider = onnx.ProviderCUDA
		e.cpuFallback = fallback

		errs := runWhileClosing(t, func(i int) error {
			if !e.Run(crops[i%len(crops)]).Empty() {
				return nil
			}
			// An empty result is expected only once the embedder is closed.
			e.mutex.RLock()
			defer e.mutex.RUnlock()
			if e.session != nil {
				return errors.New("no vector from an open embedder")
			}
			return errors.New("closed")
		}, func() error {
			require.True(t, fallback.Loaded())
			return e.Close()
		})

		for _, runErr := range errs {
			assert.ErrorContains(t, runErr, "closed")
		}

		assert.False(t, fallback.Loaded())
		assert.True(t, e.Run(crops[0]).Empty())
	})
	t.Run("PanicReleasesLock", func(t *testing.T) {
		e, _, crops := newFallbackEmbedder(t)
		modelPath := e.model.FilePath(embeddingModelsPath)
		graph, err := onnx.Inspect(modelPath, nil)
		require.NoError(t, err)
		e.provider = onnx.ProviderCUDA
		e.cpuFallback = panickingGPUFallback(modelPath, []string{graph.Input.Name}, []string{graph.Output.Name})

		requireClosesAfterPanic(t, func() { e.Run(crops[0]) }, e.Close, e.mutex.RUnlock)
	})
}
