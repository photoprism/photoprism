package media

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMegapixels(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, 0, Megapixels(0, 0))
		assert.Equal(t, 12, Megapixels(4000, 3000))
		assert.Equal(t, 150, Megapixels(12240, 12240))
	})
	t.Run("Large", func(t *testing.T) {
		// A product above the range of int64 is not wrapped around.
		assert.Equal(t, 18446744073710, Megapixels(1<<32, 1<<32))
	})
	t.Run("Limit", func(t *testing.T) {
		assert.Equal(t, math.MaxInt, Megapixels(math.MaxInt, math.MaxInt))
		assert.Equal(t, math.MinInt, Megapixels(math.MaxInt, math.MinInt))
	})
	t.Run("Negative", func(t *testing.T) {
		assert.Equal(t, -12, Megapixels(-4000, 3000))
	})
}
