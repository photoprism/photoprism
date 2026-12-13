package env

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
)

// setMaxProcs sets GOMAXPROCS for the duration of a test and restores the previous value.
func setMaxProcs(t *testing.T, n int) {
	t.Helper()
	prev := runtime.GOMAXPROCS(n)
	t.Cleanup(func() { runtime.GOMAXPROCS(prev) })
}

func TestCPUs(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		assert.Equal(t, max(min(runtime.GOMAXPROCS(0), runtime.NumCPU()), 1), CPUs())
		assert.GreaterOrEqual(t, CPUs(), 1)
	})
	t.Run("FollowsGOMAXPROCS", func(t *testing.T) {
		if runtime.NumCPU() < 2 {
			t.Skip("requires at least 2 CPUs")
		}
		setMaxProcs(t, 2)
		assert.Equal(t, 2, CPUs())
	})
	t.Run("SingleProc", func(t *testing.T) {
		setMaxProcs(t, 1)
		assert.Equal(t, 1, CPUs())
	})
	t.Run("CappedAtNumCPU", func(t *testing.T) {
		setMaxProcs(t, runtime.NumCPU()*4)
		assert.Equal(t, runtime.NumCPU(), CPUs())
	})
}
