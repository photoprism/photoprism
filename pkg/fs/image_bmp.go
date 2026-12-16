package fs

import (
	"encoding/binary"
	"image"
	"image/color"
	"io"
	"math"
)

const (
	// bmpCoreHeaderSize is the size of the OS/2 1.x core header, which stores 16-bit dimensions.
	bmpCoreHeaderSize = 12
	// bmpMinInfoHeaderSize is the smallest header that stores 32-bit dimensions, an OS/2 2.x header.
	bmpMinInfoHeaderSize = 16
)

// BmpHeaderConfig returns the dimensions declared by the file and DIB headers of a BMP image for every
// compression, so that its size is known even when the Go decoder does not support its encoding.
func BmpHeaderConfig(reader io.ReaderAt) (image.Config, error) {
	var header [26]byte

	if _, err := reader.ReadAt(header[:18], 0); err != nil {
		return image.Config{}, err
	} else if !isBMPHeader(header[:]) {
		return image.Config{}, errUnsupportedImageFormat
	}

	le := binary.LittleEndian

	var width, height int64

	switch size := le.Uint32(header[14:18]); {
	case size == bmpCoreHeaderSize:
		if _, err := reader.ReadAt(header[18:22], 18); err != nil {
			return image.Config{}, err
		}

		width, height = int64(le.Uint16(header[18:20])), int64(le.Uint16(header[20:22]))
	case size >= bmpMinInfoHeaderSize:
		if _, err := reader.ReadAt(header[18:26], 18); err != nil {
			return image.Config{}, err
		}

		// A negative height stores the rows top-down.
		width, height = int64(int32(le.Uint32(header[18:22]))), int64(int32(le.Uint32(header[22:26]))) //nolint:gosec // signed fields
		height = max(height, -height)
	default:
		return image.Config{}, errUnsupportedImageFormat
	}

	if width <= 0 || height <= 0 {
		return image.Config{}, errUnsupportedImageFormat
	}

	// Clamped, so that a 32-bit int cannot wrap to a negative size.
	width, height = min(width, math.MaxInt32), min(height, math.MaxInt32)

	return image.Config{Width: int(width), Height: int(height), ColorModel: color.RGBAModel}, nil
}
