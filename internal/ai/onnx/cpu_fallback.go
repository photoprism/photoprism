package onnx

import (
	"errors"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	onnxruntime "github.com/yalue/onnxruntime_go"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
)

// outOfMemory matches the runtime errors of an allocation that failed: CUDA error 2
// (cudaErrorMemoryAllocation), cuBLAS status 3 (CUBLAS_STATUS_ALLOC_FAILED), the cuDNN 9 device
// allocation status, and the runtime's memory arena when it cannot grow.
var outOfMemory = regexp.MustCompile(`CUDA failure 2:|CUBLAS failure 3:|CUDNN_STATUS_INTERNAL_ERROR_DEVICE_ALLOCATION_FAILED|Failed to allocate memory for requested buffer of size`)

// CPUFallbackWarnInterval is how often a model may log that it runs on the CPU fallback.
const CPUFallbackWarnInterval = time.Minute

// newCPUFallbackSession creates the CPU session of a fallback from the verified model file, and
// is a variable so tests can count calls.
var newCPUFallbackSession = func(f *CPUFallback) (*onnxruntime.DynamicAdvancedSession, error) {
	if err := f.info.VerifyChecksum(f.modelPath); err != nil {
		return nil, err
	}

	cfg, err := NewSessionConfig(f.settings)

	if err != nil {
		return nil, err
	}

	defer cfg.Destroy()

	return cfg.NewSession(f.modelPath, f.inputNames, f.outputNames, nil)
}

// IsOutOfMemory reports whether err is a run that failed because the device had no memory left.
func IsOutOfMemory(err error) bool {
	return err != nil && outOfMemory.MatchString(err.Error())
}

// CPUFallback runs the inputs of a GPU session again on a CPU session of the same model when the
// device has no memory left, so the run still returns a result. The CPU session is created on
// the first such failure and kept; the GPU session stays the one every run tries first.
type CPUFallback struct {
	modelPath   string
	info        *ModelInfo
	inputNames  []string
	outputNames []string
	settings    SessionSettings
	once        sync.Once
	mu          sync.RWMutex
	session     *onnxruntime.DynamicAdvancedSession
	err         error
	warnMu      sync.Mutex
	warnedAt    time.Time
	gpuRun      func(inputs, outputs []onnxruntime.Value) error
}

// NewCPUFallback returns the CPU fallback of a GPU session, which keeps the thread settings of
// the session it backs. Nothing is loaded until a run needs it; the file is then verified against
// info, unless info is nil or has no checksum.
func NewCPUFallback(modelPath string, info *ModelInfo, inputNames, outputNames []string, settings SessionSettings) *CPUFallback {
	settings.Provider = ProviderCPU

	return &CPUFallback{
		modelPath:   modelPath,
		info:        info,
		inputNames:  append([]string(nil), inputNames...),
		outputNames: append([]string(nil), outputNames...),
		settings:    settings,
	}
}

// SetGPURun replaces the GPU run of the session the fallback backs. Intended for tests.
func (f *CPUFallback) SetGPURun(run func(inputs, outputs []onnxruntime.Value) error) {
	f.gpuRun = run
}

// Run runs the inputs on the session and, if f is not nil and the device has no memory left,
// on the CPU session instead. Other errors are returned as they are. A nil f runs the session.
func (f *CPUFallback) Run(session *onnxruntime.DynamicAdvancedSession, inputs, outputs []onnxruntime.Value) error {
	if f == nil {
		return session.Run(inputs, outputs)
	}

	var err error

	if f.gpuRun != nil {
		err = f.gpuRun(inputs, outputs)
	} else {
		err = session.Run(inputs, outputs)
	}

	if !IsOutOfMemory(err) {
		return err
	}

	// Held while running, so Destroy waits for a run on the CPU session in progress.
	f.mu.RLock()
	defer f.mu.RUnlock()

	cpu, cpuErr := f.cpuSession()

	f.warn(err, cpuErr)

	if cpuErr != nil {
		return errors.Join(err, cpuErr)
	}

	if cpuErr = cpu.Run(inputs, outputs); cpuErr != nil {
		return errors.Join(err, cpuErr)
	}

	return nil
}

// cpuSession creates the CPU session once and returns it, or why it could not be created.
// The caller holds the read lock, which Destroy takes for writing.
func (f *CPUFallback) cpuSession() (*onnxruntime.DynamicAdvancedSession, error) {
	f.once.Do(func() {
		f.session, f.err = newCPUFallbackSession(f)
	})

	if f.session == nil && f.err == nil {
		return nil, errors.New("cpu fallback session was closed")
	}

	return f.session, f.err
}

// warn records a run the device had no memory for in the system log, at most once per
// CPUFallbackWarnInterval, naming why the CPU session could not run it if cpuErr is set.
func (f *CPUFallback) warn(reason, cpuErr error) {
	f.warnMu.Lock()
	defer f.warnMu.Unlock()

	if !f.warnedAt.IsZero() && time.Since(f.warnedAt) < CPUFallbackWarnInterval {
		return
	}

	f.warnedAt = time.Now()
	name := clean.Log(filepath.Base(f.modelPath))

	if cpuErr != nil {
		event.SystemWarn([]string{"onnx", "device has no memory left for %s (%s)", "cannot run it on the %s (%s)"},
			name, providerError(reason), ProviderCPU, providerError(cpuErr))
		return
	}

	event.SystemWarn([]string{"onnx", "device has no memory left for %s (%s)", "running on the %s until it has"},
		name, providerError(reason), ProviderCPU)
}

// Settings returns the session settings the CPU session is created with.
func (f *CPUFallback) Settings() SessionSettings {
	if f == nil {
		return SessionSettings{}
	}

	return f.settings
}

// Info returns the model description the file is verified against, or nil if it is not.
func (f *CPUFallback) Info() *ModelInfo {
	if f == nil {
		return nil
	}

	return f.info
}

// Loaded reports whether the CPU session exists.
func (f *CPUFallback) Loaded() bool {
	if f == nil {
		return false
	}

	f.mu.RLock()
	defer f.mu.RUnlock()

	return f.session != nil
}

// Destroy releases the CPU session after any run on it has finished. Later fallbacks fail
// rather than load it again, since the session it backs is closed as well.
func (f *CPUFallback) Destroy() {
	if f == nil {
		return
	}

	// A fallback that never loaded cannot load after this.
	f.once.Do(func() {})

	f.mu.Lock()
	defer f.mu.Unlock()

	DestroySession(f.session)
	f.session = nil
}
