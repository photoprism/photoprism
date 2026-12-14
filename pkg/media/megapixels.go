package media

import "math"

// Megapixels returns width x height in megapixels, rounded, computed in floating point so the product cannot overflow,
// and limited to the range of int.
func Megapixels(width, height int) int {
	mp := math.Round(float64(width) * float64(height) / 1000000)

	switch {
	case mp >= math.MaxInt:
		return math.MaxInt
	case mp <= math.MinInt:
		return math.MinInt
	default:
		return int(mp)
	}
}
