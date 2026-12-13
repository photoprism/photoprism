package env

import (
	"testing"

	"github.com/pbnjay/memory"
	"github.com/stretchr/testify/assert"
)

const (
	testMiB = uint64(1) << 20
	testGiB = uint64(1) << 30
)

func TestCombineMemory(t *testing.T) {
	t.Run("NoLimit", func(t *testing.T) {
		assert.Equal(t, Memory{Total: 16 * testGiB, Free: 8 * testGiB, Source: MemorySourceHost}, combineMemory(16*testGiB, 8*testGiB, cgroupMemory{}))
	})
	t.Run("LimitAtHostTotal", func(t *testing.T) {
		cg := cgroupMemory{Limit: 16 * testGiB, Headroom: testGiB, HeadroomKnown: true, Version: 2}
		assert.Equal(t, Memory{Total: 16 * testGiB, Free: 8 * testGiB, Source: MemorySourceHost}, combineMemory(16*testGiB, 8*testGiB, cg))
	})
	t.Run("LimitAboveHostTotal", func(t *testing.T) {
		cg := cgroupMemory{Limit: 32 * testGiB, Headroom: testGiB, HeadroomKnown: true, Version: 2}
		assert.Equal(t, Memory{Total: 16 * testGiB, Free: 8 * testGiB, Source: MemorySourceHost}, combineMemory(16*testGiB, 8*testGiB, cg))
	})
	t.Run("V2Limit", func(t *testing.T) {
		cg := cgroupMemory{Limit: 900 * testMiB, Headroom: 800 * testMiB, HeadroomKnown: true, Version: 2}
		assert.Equal(t, Memory{Total: 900 * testMiB, Free: 800 * testMiB, Source: MemorySourceCgroupV2}, combineMemory(16*testGiB, 8*testGiB, cg))
	})
	t.Run("V1Limit", func(t *testing.T) {
		cg := cgroupMemory{Limit: 2 * testGiB, Headroom: testGiB, HeadroomKnown: true, Version: 1}
		assert.Equal(t, Memory{Total: 2 * testGiB, Free: testGiB, Source: MemorySourceCgroupV1}, combineMemory(16*testGiB, 8*testGiB, cg))
	})
	t.Run("HostFreeLowerThanHeadroom", func(t *testing.T) {
		cg := cgroupMemory{Limit: 4 * testGiB, Headroom: 3 * testGiB, HeadroomKnown: true, Version: 2}
		assert.Equal(t, Memory{Total: 4 * testGiB, Free: testGiB, Source: MemorySourceCgroupV2}, combineMemory(16*testGiB, testGiB, cg))
	})
	t.Run("HeadroomUnknown", func(t *testing.T) {
		cg := cgroupMemory{Limit: 4 * testGiB, Version: 2}
		assert.Equal(t, Memory{Total: 4 * testGiB, Free: 4 * testGiB, Source: MemorySourceCgroupV2}, combineMemory(16*testGiB, 8*testGiB, cg))
		assert.Equal(t, Memory{Total: 4 * testGiB, Free: testGiB, Source: MemorySourceCgroupV2}, combineMemory(16*testGiB, testGiB, cg))
	})
	t.Run("HeadroomExhausted", func(t *testing.T) {
		cg := cgroupMemory{Limit: 4 * testGiB, Headroom: 0, HeadroomKnown: true, Version: 2}
		assert.Equal(t, Memory{Total: 4 * testGiB, Free: 1, Source: MemorySourceCgroupV2}, combineMemory(16*testGiB, 8*testGiB, cg))
	})
	t.Run("HostUnknown", func(t *testing.T) {
		cg := cgroupMemory{Limit: 4 * testGiB, Headroom: 3 * testGiB, HeadroomKnown: true, Version: 2}
		assert.Equal(t, Memory{Total: 4 * testGiB, Free: 3 * testGiB, Source: MemorySourceCgroupV2}, combineMemory(0, 0, cg))
	})
	t.Run("HostUnknownNoLimit", func(t *testing.T) {
		assert.Equal(t, Memory{Source: MemorySourceHost}, combineMemory(0, 0, cgroupMemory{}))
	})
}

func TestTotalMemory(t *testing.T) {
	assert.Positive(t, TotalMemory())
	if memory.TotalMemory() > 0 {
		assert.LessOrEqual(t, TotalMemory(), memory.TotalMemory())
	}
}

func TestFreeMemory(t *testing.T) {
	assert.LessOrEqual(t, FreeMemory(), TotalMemory())
}

func TestDetectMemory(t *testing.T) {
	m := DetectMemory()
	host := memory.TotalMemory()

	assert.NotEmpty(t, m.Source)

	if m.Source == MemorySourceHost {
		assert.Equal(t, host, m.Total)
	} else {
		assert.Less(t, m.Total, host)
		assert.Positive(t, m.Total)
	}

	assert.LessOrEqual(t, m.Free, m.Total)
	assert.Equal(t, m.Total, TotalMemory())
	assert.LessOrEqual(t, FreeMemory(), m.Total)
}
