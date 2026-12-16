package clean

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAltitude(t *testing.T) {
	t.Run("Zero", func(t *testing.T) {
		assert.Equal(t, 0, Altitude(0.0))
	})
	t.Run("Negative", func(t *testing.T) {
		assert.Equal(t, -1234, Altitude(-1234.2))
	})
	t.Run("Positive", func(t *testing.T) {
		assert.Equal(t, 9234, Altitude(9234.4))
	})
	t.Run("TooLarge", func(t *testing.T) {
		assert.Equal(t, 0, Altitude(4294967284))
	})
	t.Run("TooSmall", func(t *testing.T) {
		assert.Equal(t, 0, Altitude(-4294967284))
	})
	t.Run("BelowSeaLevel", func(t *testing.T) {
		assert.Equal(t, -430, Altitude(-430.9))
	})
	t.Run("AtLimits", func(t *testing.T) {
		assert.Equal(t, 15000000, Altitude(15000000))
		assert.Equal(t, -15000000, Altitude(-15000000))
	})
	t.Run("JustOutsideLimits", func(t *testing.T) {
		assert.Equal(t, 0, Altitude(15000000.5))
		assert.Equal(t, 0, Altitude(-15000000.5))
	})
	t.Run("NaN", func(t *testing.T) {
		assert.Equal(t, 0, Altitude(math.NaN()))
	})
	t.Run("PositiveInfinity", func(t *testing.T) {
		assert.Equal(t, 0, Altitude(math.Inf(1)))
	})
	t.Run("NegativeInfinity", func(t *testing.T) {
		assert.Equal(t, 0, Altitude(math.Inf(-1)))
	})
}
