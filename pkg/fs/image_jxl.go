package fs

import (
	"bytes"
	"image"
	"image/color"
	"math"
)

// jxlContainer is the signature box of a JPEG XL file in the ISO BMFF container format.
var jxlContainer = []byte{0, 0, 0, 0x0C, 'J', 'X', 'L', ' ', 0x0D, 0x0A, 0x87, 0x0A}

// jxlRatios lists the aspect ratios a JPEG XL size header encodes as numerator and denominator.
var jxlRatios = [8][2]uint64{{0, 0}, {1, 1}, {12, 10}, {4, 3}, {3, 2}, {16, 9}, {5, 4}, {2, 1}}

// JxlHeaderConfig returns the image size declared by the size header of a JPEG XL codestream, either bare
// or in the first jxlc or jxlp box of the container format.
func JxlHeaderConfig(reader sizedReaderAt) (image.Config, error) {
	head := make([]byte, 12)

	if n, err := reader.ReadAt(head, 0); n < 11 {
		return image.Config{}, err
	}

	var stream []byte

	switch {
	case head[0] == 0xFF && head[1] == 0x0A:
		stream = head
	case bytes.Equal(head, jxlContainer):
		read := func(buf []byte, offset int64) error {
			_, err := reader.ReadAt(buf, offset)
			return err
		}

		// Boxes after the first codestream box are not read.
		box, found, err := heifFind(read, 12, reader.Size(), "jxlc", "jxlp")

		if err != nil {
			return image.Config{}, err
		} else if !found {
			return image.Config{}, errUnsupportedImageFormat
		}

		// Partial codestream boxes start with a sequence index.
		skip := int64(0)

		if box.Type == "jxlp" {
			skip = 4
		}

		if box.Size-box.Header < skip+11 {
			return image.Config{}, errUnsupportedImageFormat
		}

		stream = make([]byte, 11)

		if err = read(stream, box.Start+box.Header+skip); err != nil {
			return image.Config{}, err
		}
	}

	if len(stream) < 2 || stream[0] != 0xFF || stream[1] != 0x0A {
		return image.Config{}, errUnsupportedImageFormat
	}

	width, height, ok := jxlSize(stream[2:])

	if !ok || width == 0 || height == 0 {
		return image.Config{}, errUnsupportedImageFormat
	}

	return image.Config{Width: int(min(width, math.MaxInt32)), Height: int(min(height, math.MaxInt32)), ColorModel: color.RGBA64Model}, nil
}

// jxlSize decodes the size header that follows the codestream signature, a bit stream read from the least
// significant bit of each byte.
func jxlSize(data []byte) (width, height uint64, ok bool) {
	// The longest size header has 68 bits.
	if len(data) < 9 {
		return 0, 0, false
	}

	pos := uint(0)

	// read returns the next n bits.
	read := func(n uint) (v uint64) {
		for i := uint(0); i < n; i, pos = i+1, pos+1 {
			v |= uint64(data[pos/8]>>(pos%8)&1) << i
		}

		return v
	}

	// size reads a dimension stored with one of four bit lengths.
	size := func() uint64 {
		return read([4]uint{9, 13, 18, 30}[read(2)]) + 1
	}

	div8 := read(1) == 1

	if div8 {
		height = (read(5) + 1) * 8
	} else {
		height = size()
	}

	ratio := read(3)

	switch {
	case ratio != 0:
		width = height * jxlRatios[ratio][0] / jxlRatios[ratio][1]
	case div8:
		width = (read(5) + 1) * 8
	default:
		width = size()
	}

	return width, height, true
}
