package meta

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestData_CodecAvc(t *testing.T) {
	t.Run("True", func(t *testing.T) {
		data := Data{
			Codec: "avc1",
		}

		assert.Equal(t, true, data.CodecAvc())
	})
	t.Run("False", func(t *testing.T) {
		data := Data{
			Codec: "heic",
		}

		assert.Equal(t, false, data.CodecAvc())
	})
}

func TestFrameRate(t *testing.T) {
	t.Run("SingleNumber", func(t *testing.T) {
		assert.Equal(t, 50.0, FrameRate("50"))
		assert.Equal(t, 29.97, FrameRate("29.97"))
		assert.Equal(t, 119.88, FrameRate(" 119.88 "))
		assert.Equal(t, 0.5, FrameRate("0.5"))
		assert.Equal(t, float64(maxFrameRate), FrameRate("1000"))
	})
	t.Run("SpaceFraction", func(t *testing.T) {
		assert.Equal(t, 50.0, FrameRate("50000 1000"))
		assert.Equal(t, 50.0, FrameRate(" 50000   1000 "))
		assert.InDelta(t, 29.97003, FrameRate("30000 1001"), 0.0001)
		assert.Equal(t, 0.5, FrameRate("1 2"))
	})
	t.Run("SlashFraction", func(t *testing.T) {
		assert.Equal(t, 50.0, FrameRate("50000/1000"))
		assert.InDelta(t, 29.97003, FrameRate("30000 / 1001"), 0.0001)
	})
	t.Run("Implausible", func(t *testing.T) {
		for _, s := range []string{"1000.1", "1001", "24000", "50000", "90000", "500001000", "1000000 1", "1000000/1"} {
			assert.Zero(t, FrameRate(s), s)
		}
	})
	t.Run("ZeroAndNegative", func(t *testing.T) {
		for _, s := range []string{"", "   ", "0", "0.0", "0 1000", "50000 0", "50000/0", "-50", "-50000 1000", "50000 -1000", "-50000 -1000", "-50000/-1000"} {
			assert.Zero(t, FrameRate(s), s)
		}
	})
	t.Run("MalformedAndNonFinite", func(t *testing.T) {
		for _, s := range []string{"50/", "/50", "/", "1/2/3", "50000 1000 2", "abc", "50 fps", "NaN", "Inf", "+Inf", "-Inf", "1e308 1e-308", "1e-308 1e308"} {
			assert.Zero(t, FrameRate(s), s)
		}
	})
}
