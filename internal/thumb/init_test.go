package thumb

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/pkg/env"
)

func TestInit(t *testing.T) {
	t.Run("Defaults", func(t *testing.T) {
		Init(0, 0, LibVips)
		assert.Equal(t, DefaultCacheMem, MaxCacheMem)
		assert.Equal(t, DefaultWorkers, NumWorkers)
		assert.Equal(t, LibVips, Library)
	})
	t.Run("FourGiB", func(t *testing.T) {
		Init(4*GiB, 16, LibVips)
		assert.Equal(t, 512*MiB, MaxCacheMem)
		assert.Equal(t, 16, NumWorkers)
		assert.Equal(t, LibVips, Library)
	})
	t.Run("OneGiB", func(t *testing.T) {
		Init(GiB, 3, LibVips)
		assert.Equal(t, 256*MiB, MaxCacheMem)
		assert.Equal(t, 3, NumWorkers)
		assert.Equal(t, LibVips, Library)
	})
	t.Run("LowMemory", func(t *testing.T) {
		Init(100*MiB, 3, LibVips)
		assert.Equal(t, 64*MiB, MaxCacheMem)
		assert.Equal(t, 1, NumWorkers)
		assert.Equal(t, LibVips, Library)
	})
	t.Run("NoHeadroomLeft", func(t *testing.T) {
		// A container at its memory limit reports one byte free, which counts as low memory.
		Init(1, 3, LibVips)
		assert.Equal(t, 64*MiB, MaxCacheMem)
		assert.Equal(t, 1, NumWorkers)
	})
	t.Run("LegacyLibImagingFallsBackToVips", func(t *testing.T) {
		Init(env.FreeMemory(), env.CPUs(), "imaging")
		assert.GreaterOrEqual(t, MaxCacheMem, 64*MiB)
		assert.GreaterOrEqual(t, NumWorkers, 1)
		assert.Equal(t, LibVips, Library)
	})
	t.Run("Dynamic", func(t *testing.T) {
		Init(env.FreeMemory(), env.CPUs(), LibVips)
		assert.GreaterOrEqual(t, MaxCacheMem, 64*MiB)
		assert.GreaterOrEqual(t, NumWorkers, 1)
		assert.Equal(t, LibVips, Library)
	})
}
