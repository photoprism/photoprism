package onnx

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	onnxruntime "github.com/yalue/onnxruntime_go"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/fs"
)

// Errors as the CUDA provider reports them, shortened to the part that is matched.
var (
	errCUDAOutOfMemory   = errors.New("error running network: cuda_call.cc:146 CudaCall CUDA failure 2: out of memory ; GPU=0 ; expr=cudaStreamCreateWithFlags(&stream, cudaStreamNonBlocking);")
	errCUBLASAllocFailed = errors.New("error running network: CUBLAS failure 3: the resource allocation failed ; GPU=0 ; expr=cublasCreate(&cublas_handle_);")
	errCUDNNInternal     = errors.New("error running network: CUDNN failure 4000: CUDNN_STATUS_INTERNAL_ERROR ; GPU=0")
)

// fallbackTestValues returns an input and an output tensor for the bundled embedding model.
func fallbackTestValues(t *testing.T) (inputs, outputs []onnxruntime.Value, output *onnxruntime.Tensor[float32]) {
	t.Helper()

	input, err := onnxruntime.NewEmptyTensor[float32](onnxruntime.NewShape(1, 3, 112, 112))
	require.NoError(t, err)
	t.Cleanup(func() { DestroyValue(input) })

	for i, data := 0, input.GetData(); i < len(data); i++ {
		data[i] = float32(i%251) / 251
	}

	output, err = onnxruntime.NewEmptyTensor[float32](onnxruntime.NewShape(1, 128))
	require.NoError(t, err)
	t.Cleanup(func() { DestroyValue(output) })

	return []onnxruntime.Value{input}, []onnxruntime.Value{output}, output
}

// newFallbackTestSession returns a CPU session of the bundled embedding model and its fallback.
func newFallbackTestSession(t *testing.T) (*onnxruntime.DynamicAdvancedSession, *CPUFallback) {
	t.Helper()

	requireRuntime(t, embeddingModelPath)
	inputName, outputName := embeddingGraph(t)
	settings := SessionSettings{Provider: ProviderCUDA, IntraOpThreads: 1, InterOpThreads: 1}

	cfg, err := NewSessionConfig(SessionSettings{IntraOpThreads: 1, InterOpThreads: 1})
	require.NoError(t, err)
	t.Cleanup(cfg.Destroy)

	session, err := cfg.NewSession(embeddingModelPath, []string{inputName}, []string{outputName}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { DestroySession(session) })

	fallback := NewCPUFallback(embeddingModelPath, nil, []string{inputName}, []string{outputName}, settings)
	t.Cleanup(fallback.Destroy)

	return session, fallback
}

// captureSystemLog records the system log for the duration of the test.
func captureSystemLog(t *testing.T) *test.Hook {
	t.Helper()

	orig := event.SystemLog
	logger, hook := test.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	event.SystemLog = logger
	t.Cleanup(func() { event.SystemLog = orig })

	return hook
}

// warnings counts the entries of hook at warning level.
func warnings(hook *test.Hook) (n int) {
	for _, entry := range hook.AllEntries() {
		if entry.Level == logrus.WarnLevel {
			n++
		}
	}

	return n
}

// countFallbackSessions counts the CPU sessions fallbacks create for the duration of the test.
func countFallbackSessions(t *testing.T) *atomic.Int32 {
	t.Helper()

	var count atomic.Int32
	orig := newCPUFallbackSession
	newCPUFallbackSession = func(f *CPUFallback) (*onnxruntime.DynamicAdvancedSession, error) {
		count.Add(1)
		return orig(f)
	}
	t.Cleanup(func() { newCPUFallbackSession = orig })

	return &count
}

func TestIsOutOfMemory(t *testing.T) {
	t.Run("CUDA", func(t *testing.T) {
		assert.True(t, IsOutOfMemory(errCUDAOutOfMemory))
	})
	t.Run("CUBLAS", func(t *testing.T) {
		assert.True(t, IsOutOfMemory(errCUBLASAllocFailed))
	})
	t.Run("CUDNN", func(t *testing.T) {
		assert.True(t, IsOutOfMemory(errors.New("CUDNN failure 4004: CUDNN_STATUS_INTERNAL_ERROR_DEVICE_ALLOCATION_FAILED")))
	})
	t.Run("Arena", func(t *testing.T) {
		// As the detector reported it on a full device.
		assert.True(t, IsOutOfMemory(errors.New("error running network: Non-zero status code returned while running Conv node. Name:'Conv_0' Status Message: bfc_arena.cc:360 void* onnxruntime::BFCArena::AllocateRawInternal(size_t, bool, onnxruntime::Stream*) Failed to allocate memory for requested buffer of size 6553600")))
	})
	t.Run("OtherErrors", func(t *testing.T) {
		assert.False(t, IsOutOfMemory(nil))
		assert.False(t, IsOutOfMemory(errCUDNNInternal))
		assert.False(t, IsOutOfMemory(errors.New("CUDA failure 100: no CUDA-capable device is detected")))
		assert.False(t, IsOutOfMemory(errors.New("CUDA failure 20: some other error")))
		assert.False(t, IsOutOfMemory(errors.New("CUBLAS failure 13: execution failed")))
		assert.False(t, IsOutOfMemory(errors.New("out of memory")))
	})
}

func TestCPUFallback_Run(t *testing.T) {
	t.Run("NilRunsSession", func(t *testing.T) {
		session, _ := newFallbackTestSession(t)
		inputs, outputs, output := fallbackTestValues(t)

		var fallback *CPUFallback
		require.NoError(t, fallback.Run(session, inputs, outputs))
		assert.NotZero(t, output.GetData()[0])
		assert.False(t, fallback.Loaded())
	})
	t.Run("OutOfMemoryRunsOnCPU", func(t *testing.T) {
		session, fallback := newFallbackTestSession(t)
		inputs, outputs, output := fallbackTestValues(t)
		require.NoError(t, session.Run(inputs, outputs))
		expected := append([]float32(nil), output.GetData()...)
		clear(output.GetData())

		fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { return errCUDAOutOfMemory })
		require.NoError(t, fallback.Run(session, inputs, outputs))
		assert.Equal(t, expected, output.GetData())
		assert.True(t, fallback.Loaded())
	})
	t.Run("GPUResultUsed", func(t *testing.T) {
		session, fallback := newFallbackTestSession(t)
		inputs, outputs, _ := fallbackTestValues(t)

		require.NoError(t, fallback.Run(session, inputs, outputs))
		assert.False(t, fallback.Loaded())
	})
	t.Run("OtherErrorReturned", func(t *testing.T) {
		session, fallback := newFallbackTestSession(t)
		inputs, outputs, _ := fallbackTestValues(t)

		fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { return errCUDNNInternal })
		assert.ErrorIs(t, fallback.Run(session, inputs, outputs), errCUDNNInternal)
		assert.False(t, fallback.Loaded())
	})
	t.Run("ConcurrentFallbacksCreateOneSession", func(t *testing.T) {
		count := countFallbackSessions(t)
		session, fallback := newFallbackTestSession(t)
		fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { return errCUBLASAllocFailed })

		var wg sync.WaitGroup
		errs := make(chan error, 16)
		for range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				inputs, outputs, _ := fallbackTestValues(t)
				errs <- fallback.Run(session, inputs, outputs)
			}()
		}
		wg.Wait()
		close(errs)

		for err := range errs {
			assert.NoError(t, err)
		}

		assert.Equal(t, int32(1), count.Load())
	})
	t.Run("WarnsOncePerInterval", func(t *testing.T) {
		providerLog := captureProviderLog(t)
		hook := captureSystemLog(t)
		session, fallback := newFallbackTestSession(t)
		inputs, outputs, _ := fallbackTestValues(t)
		fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { return errCUDAOutOfMemory })

		for range 3 {
			require.NoError(t, fallback.Run(session, inputs, outputs))
		}

		assert.Equal(t, 1, warnings(hook))
		assert.Contains(t, hook.LastEntry().Message, filepath.Base(embeddingModelPath))
		assert.Contains(t, hook.LastEntry().Message, "CUDA failure 2")

		// The warning goes to the system log only.
		assert.Zero(t, warnings(providerLog))

		// Once the interval has passed, the next fallback warns again.
		fallback.warnMu.Lock()
		fallback.warnedAt = time.Now().Add(-CPUFallbackWarnInterval)
		fallback.warnMu.Unlock()
		require.NoError(t, fallback.Run(session, inputs, outputs))
		assert.Equal(t, 2, warnings(hook))
	})
	t.Run("VerifiesChecksum", func(t *testing.T) {
		// The CPU session reads the file again, so it must still be the registered artifact.
		count := countFallbackSessions(t)
		session, fallback := newFallbackTestSession(t)
		inputs, outputs, _ := fallbackTestValues(t)
		fallback.info = &ModelInfo{SHA256: strings.Repeat("0", 64)}
		fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { return errCUDAOutOfMemory })

		err := fallback.Run(session, inputs, outputs)
		assert.ErrorIs(t, err, errCUDAOutOfMemory)
		assert.ErrorContains(t, err, "checksum")
		assert.False(t, fallback.Loaded())
		assert.Equal(t, int32(1), count.Load())
	})
	t.Run("MatchingChecksum", func(t *testing.T) {
		session, fallback := newFallbackTestSession(t)
		inputs, outputs, _ := fallbackTestValues(t)
		fallback.info = &ModelInfo{SHA256: fs.Sha256(embeddingModelPath)}
		fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { return errCUDAOutOfMemory })

		require.NoError(t, fallback.Run(session, inputs, outputs))
		assert.True(t, fallback.Loaded())
	})
	t.Run("CPURunFails", func(t *testing.T) {
		// The error names both why the CPU was used and why its run failed.
		session, fallback := newFallbackTestSession(t)
		inputs, _, _ := fallbackTestValues(t)
		fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { return errCUDAOutOfMemory })

		err := fallback.Run(session, inputs, []onnxruntime.Value{nil, nil})
		assert.ErrorIs(t, err, errCUDAOutOfMemory)
		assert.ErrorContains(t, err, "output")
	})
	t.Run("CreationFails", func(t *testing.T) {
		hook := captureSystemLog(t)
		session, fallback := newFallbackTestSession(t)
		fallback.modelPath = filepath.Join(t.TempDir(), "absent.onnx")
		inputs, outputs, _ := fallbackTestValues(t)
		fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { return errCUDAOutOfMemory })

		err := fallback.Run(session, inputs, outputs)
		assert.ErrorIs(t, err, errCUDAOutOfMemory)
		assert.False(t, fallback.Loaded())
		require.Equal(t, 1, warnings(hook))
		assert.Contains(t, hook.LastEntry().Message, "cannot run it on the cpu")

		// The failure is remembered rather than retried on every run.
		count := countFallbackSessions(t)
		assert.ErrorIs(t, fallback.Run(session, inputs, outputs), errCUDAOutOfMemory)
		assert.Equal(t, int32(0), count.Load())
	})
}

func TestCPUFallback_Destroy(t *testing.T) {
	t.Run("WaitsForRun", func(t *testing.T) {
		session, fallback := newFallbackTestSession(t)
		inputs, outputs, _ := fallbackTestValues(t)
		fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { return errCUDAOutOfMemory })
		require.NoError(t, fallback.Run(session, inputs, outputs))

		// A run on the CPU session holds the read lock while it runs.
		fallback.mu.RLock()
		destroyed := make(chan struct{})
		go func() {
			fallback.Destroy()
			close(destroyed)
		}()

		// TryRLock fails only once a writer waits, so this proves Destroy is blocked behind the run.
		deadline := time.Now().Add(10 * time.Second)
		for fallback.mu.TryRLock() {
			fallback.mu.RUnlock()
			if time.Now().After(deadline) {
				fallback.mu.RUnlock()
				<-destroyed
				t.Fatal("destroy did not wait for the run in progress")
			}
		}

		fallback.mu.RUnlock()
		<-destroyed
		assert.False(t, fallback.Loaded())
	})
	t.Run("LaterFallbacksFail", func(t *testing.T) {
		count := countFallbackSessions(t)
		session, fallback := newFallbackTestSession(t)
		inputs, outputs, _ := fallbackTestValues(t)
		fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { return errCUDAOutOfMemory })
		fallback.Destroy()

		err := fallback.Run(session, inputs, outputs)
		assert.ErrorIs(t, err, errCUDAOutOfMemory)
		assert.ErrorContains(t, err, "closed")
		assert.Equal(t, int32(0), count.Load())
	})
	t.Run("Nil", func(t *testing.T) {
		var fallback *CPUFallback
		fallback.Destroy()
	})
}

func TestNewCPUFallback(t *testing.T) {
	t.Run("RunsOnCPU", func(t *testing.T) {
		inputs, outputs := []string{"in"}, []string{"out"}
		settings := SessionSettings{Provider: ProviderCUDA, IntraOpThreads: 7, InterOpThreads: 2}
		fallback := NewCPUFallback("model.onnx", nil, inputs, outputs, settings)

		assert.Equal(t, SessionSettings{Provider: ProviderCPU, IntraOpThreads: 7, InterOpThreads: 2}, fallback.Settings())
		assert.False(t, fallback.Loaded())

		// The names are copied, so the caller may reuse its slices.
		inputs[0], outputs[0] = "x", "y"
		assert.Equal(t, []string{"in"}, fallback.inputNames)
		assert.Equal(t, []string{"out"}, fallback.outputNames)
	})
	t.Run("NilSettings", func(t *testing.T) {
		var fallback *CPUFallback
		assert.Equal(t, SessionSettings{}, fallback.Settings())
		assert.Nil(t, fallback.Info())
	})
	t.Run("Info", func(t *testing.T) {
		info := &ModelInfo{SHA256: "abc"}
		assert.Same(t, info, NewCPUFallback("model.onnx", info, nil, nil, SessionSettings{}).Info())
	})
}

func TestCPUFallback_Loaded(t *testing.T) {
	t.Run("Nil", func(t *testing.T) {
		var fallback *CPUFallback
		assert.False(t, fallback.Loaded())
	})
	t.Run("Lifecycle", func(t *testing.T) {
		session, fallback := newFallbackTestSession(t)
		inputs, outputs, _ := fallbackTestValues(t)
		assert.False(t, fallback.Loaded())

		fallback.SetGPURun(func(_, _ []onnxruntime.Value) error { return errCUDAOutOfMemory })
		require.NoError(t, fallback.Run(session, inputs, outputs))
		assert.True(t, fallback.Loaded())

		fallback.Destroy()
		assert.False(t, fallback.Loaded())
	})
}

func TestCPUFallback_cpuSession(t *testing.T) {
	t.Run("CreatedOnce", func(t *testing.T) {
		count := countFallbackSessions(t)
		_, fallback := newFallbackTestSession(t)

		first, err := fallback.cpuSession()
		require.NoError(t, err)
		second, err := fallback.cpuSession()
		require.NoError(t, err)

		assert.Same(t, first, second)
		assert.Equal(t, int32(1), count.Load())
	})
	t.Run("AfterDestroy", func(t *testing.T) {
		_, fallback := newFallbackTestSession(t)
		fallback.Destroy()

		session, err := fallback.cpuSession()
		assert.Nil(t, session)
		assert.ErrorContains(t, err, "closed")
	})
}

func TestCPUFallback_warn(t *testing.T) {
	t.Run("PerModel", func(t *testing.T) {
		// Each model warns on its own schedule, so one model falling back does not silence another.
		hook := captureSystemLog(t)
		first := NewCPUFallback("first.onnx", nil, nil, nil, SessionSettings{})
		second := NewCPUFallback("second.onnx", nil, nil, nil, SessionSettings{})

		for range 3 {
			first.warn(errCUDAOutOfMemory, nil)
			second.warn(errCUBLASAllocFailed, nil)
		}

		require.Len(t, hook.AllEntries(), 2)
		assert.Contains(t, hook.AllEntries()[0].Message, "first.onnx")
		assert.Contains(t, hook.AllEntries()[1].Message, "second.onnx")
	})
	t.Run("CPUFailed", func(t *testing.T) {
		hook := captureSystemLog(t)
		fallback := NewCPUFallback("model.onnx", nil, nil, nil, SessionSettings{})
		fallback.warn(errCUDAOutOfMemory, errors.New("no host memory"))

		require.Equal(t, 1, warnings(hook))
		assert.Contains(t, hook.LastEntry().Message, "cannot run it on the cpu (no host memory)")
	})
}
