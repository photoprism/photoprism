package thumb

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFocus_Origin(t *testing.T) {
	t.Run("UpperThird", func(t *testing.T) {
		left, top := FocusUpperThird.Origin(900, 1200, 900, 300)
		assert.Equal(t, 0, left)
		assert.Equal(t, 250, top)
	})
	t.Run("Custom", func(t *testing.T) {
		left, top := Focus{X: 0.25, Y: 0.75}.Origin(1200, 1200, 300, 300)
		assert.Equal(t, 150, left)
		assert.Equal(t, 750, top)
	})
	t.Run("Clamped", func(t *testing.T) {
		left, top := Focus{X: 0, Y: 1}.Origin(1200, 1200, 300, 300)
		assert.Equal(t, 0, left)
		assert.Equal(t, 900, top)
	})
}

func TestFocusOffset(t *testing.T) {
	t.Run("Centered", func(t *testing.T) {
		assert.Equal(t, 250, focusOffset(1200, 300, FocusUpperThird.Y))
		assert.Equal(t, 300, focusOffset(1200, 600, FocusUpperThird.X))
	})
	t.Run("ClampedToStart", func(t *testing.T) {
		assert.Equal(t, 0, focusOffset(400, 333, FocusUpperThird.Y))
	})
	t.Run("ClampedToEnd", func(t *testing.T) {
		assert.Equal(t, 100, focusOffset(400, 300, 0.9))
	})
	t.Run("NoSmallerThanLength", func(t *testing.T) {
		assert.Equal(t, 0, focusOffset(300, 300, FocusUpperThird.Y))
		assert.Equal(t, 0, focusOffset(300, 400, FocusUpperThird.Y))
	})
	t.Run("OutOfRange", func(t *testing.T) {
		assert.Equal(t, 0, focusOffset(400, 100, -2))
		assert.Equal(t, 300, focusOffset(400, 100, 7))
		assert.Equal(t, 0, focusOffset(400, 100, math.Inf(-1)))
		assert.Equal(t, 300, focusOffset(400, 100, math.Inf(1)))
		assert.Equal(t, 150, focusOffset(400, 100, math.NaN()))
	})
}

func TestFillBox(t *testing.T) {
	t.Run("WidthBound", func(t *testing.T) {
		w, h, ok := fillBox(3000, 4000, 1500, 500)
		assert.True(t, ok)
		assert.Equal(t, 1500, w)
		assert.Equal(t, 2000, h)
	})
	t.Run("HeightBound", func(t *testing.T) {
		w, h, ok := fillBox(6000, 1000, 1500, 500)
		assert.True(t, ok)
		assert.Equal(t, 3000, w)
		assert.Equal(t, 500, h)
	})
	t.Run("Covers", func(t *testing.T) {
		for _, c := range [][2]int{{1499, 500}, {1501, 500}, {999, 333}, {4500, 1501}, {7, 3}} {
			w, h, ok := fillBox(c[0], c[1], 1000, 333)
			assert.True(t, ok)
			assert.GreaterOrEqual(t, w, 1000, "%v", c)
			assert.GreaterOrEqual(t, h, 333, "%v", c)
		}
	})
	t.Run("InvalidDimensions", func(t *testing.T) {
		_, _, ok := fillBox(0, 100, 10, 10)
		assert.False(t, ok)
		_, _, ok = fillBox(100, 100, 10, -1)
		assert.False(t, ok)
	})
}
