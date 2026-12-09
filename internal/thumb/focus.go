package thumb

import (
	"math"
)

// Focus is a focal point given as fractions of the width and height of the upright image.
type Focus struct {
	X float64
	Y float64
}

// FocusUpperThird is the default focal point of ResampleFillFocus, used for cover.
var FocusUpperThird = Focus{X: 0.5, Y: 1.0 / 3}

// Origin returns the top-left corner of a width x height crop of a srcWidth x srcHeight image that
// centers the focal point where the image allows.
func (f Focus) Origin(srcWidth, srcHeight, width, height int) (left, top int) {
	return focusOffset(srcWidth, width, f.X), focusOffset(srcHeight, height, f.Y)
}

// focusOffset returns the start of a crop of length size that centers the focus, a fraction of length,
// clamped so that the crop stays within length. A focus that is not a number counts as 0.5.
func focusOffset(length, size int, focus float64) int {
	if size >= length {
		return 0
	} else if math.IsNaN(focus) {
		focus = 0.5
	}

	focus = min(max(focus, 0), 1)

	return min(max(int(math.Round(float64(length)*focus-float64(size)/2)), 0), length-size)
}

// fillBox returns the smallest size with the aspect of a w x h image that covers width x height,
// or false if a dimension is not positive.
func fillBox(w, h, width, height int) (boxWidth, boxHeight int, ok bool) {
	if w <= 0 || h <= 0 || width <= 0 || height <= 0 {
		return 0, 0, false
	}

	scale := math.Max(float64(width)/float64(w), float64(height)/float64(h))

	return max(width, int(math.Ceil(float64(w)*scale))), max(height, int(math.Ceil(float64(h)*scale))), true
}
