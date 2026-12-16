package fs

import (
	"errors"
	"fmt"
	"math"
	"runtime"
)

// DefaultDecodeBytes is the decode memory budget used when none is configured.
const DefaultDecodeBytes int64 = 4 * GB

// ErrImageTooLarge is returned when an image exceeds MaxImagePixels or MaxDecodeBytes.
var ErrImageTooLarge = errors.New("image resolution exceeds the supported limit")

// MaxDecodeBytes limits the memory a single decode is estimated to need, which depends on the
// encoding and not only on the pixel count. Set to 0 to disable the check.
var MaxDecodeBytes = DefaultDecodeBytes

// MinDecodeCollectBytes is the smallest decode estimate before which PrepareDecode collects garbage.
var MinDecodeCollectBytes int64 = 64 * MB

// MaxImagePixels limits the number of pixels decoders are asked to materialize, counted over
// all frames that are read. The geometry is validated before the pixel data, so an image is
// only decoded at a resolution the configured limit allows. Set to 0 to disable the check.
var MaxImagePixels = 150000000

// ExceedsPixelBudget returns ErrImageTooLarge when the given geometry exceeds MaxImagePixels.
// Frames below one count as a single frame, so that a format reporting no frame count is
// bounded by its own geometry rather than skipped.
func ExceedsPixelBudget(width, height, frames int) error {
	if MaxImagePixels <= 0 {
		return nil
	}

	if width <= 0 || height <= 0 {
		return nil
	}

	if frames < 1 {
		frames = 1
	}

	budget := int64(MaxImagePixels)

	// Counted in 64-bit and one factor at a time, since three plausible dimensions multiply to
	// more than an int64 holds and a wrapped product would read as a small positive number.
	pixels := int64(width) * int64(height)

	if pixels > budget || pixels > math.MaxInt64/int64(frames) {
		return fmt.Errorf("%w (%dx%d, %d frames)", ErrImageTooLarge, width, height, frames)
	}

	if pixels*int64(frames) > budget {
		return fmt.Errorf("%w (%dx%d, %d frames)", ErrImageTooLarge, width, height, frames)
	}

	return nil
}

// ExceedsDecodeBudget returns ErrImageTooLarge when the estimated memory of decoding the image
// described by desc exceeds MaxDecodeBytes.
func ExceedsDecodeBudget(estimate int64, desc string) error {
	if MaxDecodeBytes <= 0 || estimate <= MaxDecodeBytes {
		return nil
	}

	// The estimate is rounded up and the budget down, so the two never read as equal.
	needs := estimate/MB + min(estimate%MB, 1)

	return fmt.Errorf("%w (%s needs an estimated %d MiB to decode, %d MiB available)", ErrImageTooLarge, desc, needs, MaxDecodeBytes/MB)
}

// DecodeCollectBytes returns the decode estimate above which PrepareDecode collects garbage: an eighth
// of MaxDecodeBytes, and at least MinDecodeCollectBytes.
func DecodeCollectBytes() int64 {
	return max(MaxDecodeBytes/8, MinDecodeCollectBytes)
}

// PrepareDecode collects garbage before a decode estimated to need more than DecodeCollectBytes, so its
// buffers reuse those of a previous decode the caller has dropped instead of adding to the peak memory.
func PrepareDecode(estimate int64) {
	if estimate > DecodeCollectBytes() {
		runtime.GC()
	}
}
