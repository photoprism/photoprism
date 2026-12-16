package fs

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"math"
)

const (
	// tiffMaxEntries is the most IFD entries libtiff reads, which refuses directories with more.
	tiffMaxEntries = 4096
)

// TiffHeaderConfig returns the dimensions declared by the first IFD of a classic TIFF or BigTIFF file, so
// that its size is known even when the Go decoder does not support its encoding, e.g. 12-bit samples.
// The first ImageWidth and ImageLength tags count, as in libtiff, and signed values must be positive.
func TiffHeaderConfig(reader sizedReaderAt) (image.Config, error) {
	var header [16]byte

	if _, err := reader.ReadAt(header[:8], 0); err != nil {
		return image.Config{}, err
	}

	var order binary.ByteOrder

	switch {
	case bytes.Equal(header[:2], []byte("II")):
		order = binary.LittleEndian
	case bytes.Equal(header[:2], []byte("MM")):
		order = binary.BigEndian
	default:
		return image.Config{}, errUnsupportedImageFormat
	}

	// Classic TIFF stores 12-byte entries with 4-byte values, BigTIFF 20-byte entries with 8-byte values.
	var offset, entries int64
	var entrySize, countSize, valueSize int64

	switch order.Uint16(header[2:4]) {
	case 42:
		offset, entrySize, countSize, valueSize = int64(order.Uint32(header[4:8])), 12, 2, 4
	case 43:
		if _, err := reader.ReadAt(header[8:16], 8); err != nil {
			return image.Config{}, err
		} else if order.Uint16(header[4:6]) != 8 || order.Uint16(header[6:8]) != 0 || order.Uint64(header[8:16]) > math.MaxInt64 {
			return image.Config{}, errUnsupportedImageFormat
		}

		offset, entrySize, countSize, valueSize = int64(order.Uint64(header[8:16])), 20, 8, 8 //nolint:gosec // checked above
	default:
		return image.Config{}, errUnsupportedImageFormat
	}

	count := make([]byte, countSize)

	if _, err := reader.ReadAt(count, offset); err != nil {
		return image.Config{}, err
	} else if countSize == 2 {
		entries = int64(order.Uint16(count))
	} else {
		entries = int64(min(order.Uint64(count), tiffMaxEntries+1))
	}

	if entries > tiffMaxEntries {
		return image.Config{}, errUnsupportedImageFormat
	}

	block := make([]byte, entries*entrySize)

	if _, err := reader.ReadAt(block, offset+countSize); err != nil {
		return image.Config{}, err
	}

	var width, height int64

	for i := int64(0); i < entries && (width == 0 || height == 0); i++ {
		entry := block[i*entrySize : (i+1)*entrySize]
		tag := order.Uint16(entry[0:2])

		if tag != 256 && tag != 257 || tag == 256 && width != 0 || tag == 257 && height != 0 {
			continue
		}

		value, ok := tiffFirstValue(reader, order, entry[2:4], entry[4:4+valueSize], entry[4+valueSize:])

		switch {
		case !ok || value <= 0:
			return image.Config{}, errUnsupportedImageFormat
		case tag == 256:
			width = value
		default:
			height = value
		}
	}

	if width <= 0 || height <= 0 {
		return image.Config{}, errUnsupportedImageFormat
	}

	// Clamped, so that a 32-bit int cannot wrap to a negative size.
	width, height = min(width, math.MaxInt32), min(height, math.MaxInt32)

	return image.Config{Width: int(width), Height: int(height), ColorModel: color.RGBA64Model}, nil
}

// tiffFirstValue returns the first integer value of an IFD entry with the given type, count and value
// fields, reading it from its offset when the values do not fit into the entry.
func tiffFirstValue(reader sizedReaderAt, order binary.ByteOrder, typ, count, data []byte) (int64, bool) {
	var size int64

	switch order.Uint16(typ) {
	case 1, 6:
		size = 1
	case 3, 8:
		size = 2
	case 4, 9:
		size = 4
	case 16, 17:
		size = 8
	default:
		return 0, false
	}

	var n uint64

	if len(count) == 8 {
		n = order.Uint64(count)
	} else {
		n = uint64(order.Uint32(count))
	}

	if n == 0 {
		return 0, false
	}

	value := data[:size]

	if n > uint64(len(data))/uint64(size) {
		var offset uint64

		if len(data) == 8 {
			offset = order.Uint64(data)
		} else {
			offset = uint64(order.Uint32(data))
		}

		if offset > math.MaxInt64 {
			return 0, false
		}

		value = make([]byte, size)

		if _, err := reader.ReadAt(value, int64(offset)); err != nil {
			return 0, false
		}
	}

	// Signed types are converted as stored, so that negative values are refused.
	//nolint:gosec // see above
	switch order.Uint16(typ) {
	case 1:
		return int64(value[0]), true
	case 6:
		return int64(int8(value[0])), true
	case 3:
		return int64(order.Uint16(value)), true
	case 8:
		return int64(int16(order.Uint16(value))), true
	case 4:
		return int64(order.Uint32(value)), true
	case 9:
		return int64(int32(order.Uint32(value))), true
	case 16:
		return int64(min(order.Uint64(value), math.MaxInt64)), true
	default:
		return int64(order.Uint64(value)), true
	}
}
