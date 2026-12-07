package env

import (
	"math"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/assert"
)

// unsetGoMemoryLimit removes the runtime memory limit for a test and restores the previous one afterwards.
func unsetGoMemoryLimit(t *testing.T) {
	t.Helper()
	prev := debug.SetMemoryLimit(math.MaxInt64)
	t.Cleanup(func() { debug.SetMemoryLimit(prev) })
}

func TestGoMemoryLimit(t *testing.T) {
	t.Run("CgroupV2", func(t *testing.T) {
		assert.Equal(t, int64(810*testMiB), GoMemoryLimit(Memory{Total: 900 * testMiB, Source: MemorySourceCgroupV2}))
	})
	t.Run("CgroupV1", func(t *testing.T) {
		assert.Equal(t, int64(1800*testMiB), GoMemoryLimit(Memory{Total: 2000 * testMiB, Source: MemorySourceCgroupV1}))
	})
	t.Run("Rounding", func(t *testing.T) {
		assert.Equal(t, int64(89), GoMemoryLimit(Memory{Total: 99, Source: MemorySourceCgroupV2}))
		assert.Equal(t, int64(900000000090), GoMemoryLimit(Memory{Total: 1000000000100, Source: MemorySourceCgroupV2}))
	})
	t.Run("Large", func(t *testing.T) {
		assert.Equal(t, int64(math.MaxInt64), GoMemoryLimit(Memory{Total: math.MaxUint64, Source: MemorySourceCgroupV2}))
	})
	t.Run("Host", func(t *testing.T) {
		assert.Equal(t, int64(0), GoMemoryLimit(Memory{Total: 16 * testGiB, Source: MemorySourceHost}))
	})
	t.Run("UnknownSource", func(t *testing.T) {
		assert.Equal(t, int64(0), GoMemoryLimit(Memory{Total: 16 * testGiB}))
	})
	t.Run("NoMemory", func(t *testing.T) {
		assert.Equal(t, int64(0), GoMemoryLimit(Memory{Source: MemorySourceCgroupV2}))
	})
}

func TestSetGoMemoryLimit(t *testing.T) {
	limited := Memory{Total: 900 * testMiB, Free: 800 * testMiB, Source: MemorySourceCgroupV2}

	t.Run("ContainerLimit", func(t *testing.T) {
		unsetGoMemoryLimit(t)
		t.Setenv("GOMEMLIMIT", "")
		assert.Equal(t, int64(810*testMiB), SetGoMemoryLimit(limited))
		assert.Equal(t, int64(810*testMiB), debug.SetMemoryLimit(-1))
	})
	t.Run("Host", func(t *testing.T) {
		unsetGoMemoryLimit(t)
		t.Setenv("GOMEMLIMIT", "")
		assert.Equal(t, int64(0), SetGoMemoryLimit(Memory{Total: 16 * testGiB, Free: 8 * testGiB, Source: MemorySourceHost}))
		assert.Equal(t, int64(math.MaxInt64), debug.SetMemoryLimit(-1))
	})
	t.Run("Environment", func(t *testing.T) {
		for _, value := range []string{"2GiB", "off"} {
			unsetGoMemoryLimit(t)
			t.Setenv("GOMEMLIMIT", value)
			assert.Equal(t, int64(0), SetGoMemoryLimit(limited), value)
			assert.Equal(t, int64(math.MaxInt64), debug.SetMemoryLimit(-1), value)
		}
	})
	t.Run("ProgramLimit", func(t *testing.T) {
		unsetGoMemoryLimit(t)
		t.Setenv("GOMEMLIMIT", "")
		debug.SetMemoryLimit(int64(2 * testGiB))
		assert.Equal(t, int64(0), SetGoMemoryLimit(limited))
		assert.Equal(t, int64(2*testGiB), debug.SetMemoryLimit(-1))
	})
	t.Run("RestoresLimit", func(t *testing.T) {
		before := debug.SetMemoryLimit(-1)
		t.Run("Set", func(t *testing.T) {
			unsetGoMemoryLimit(t)
			t.Setenv("GOMEMLIMIT", "")
			SetGoMemoryLimit(limited)
		})
		assert.Equal(t, before, debug.SetMemoryLimit(-1))
	})
}
