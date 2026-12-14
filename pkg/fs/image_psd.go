package fs

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"io"
	"math"
)

// PsdHeaderConfig returns the dimensions declared by the header of a Photoshop document (PSD) or large
// document (PSB), which the Go decoders do not support.
func PsdHeaderConfig(reader io.ReaderAt) (image.Config, error) {
	var header [22]byte

	if _, err := reader.ReadAt(header[:], 0); err != nil {
		return image.Config{}, err
	} else if !bytes.Equal(header[:4], []byte("8BPS")) {
		return image.Config{}, errUnsupportedImageFormat
	}

	if version := binary.BigEndian.Uint16(header[4:6]); version != 1 && version != 2 {
		return image.Config{}, errUnsupportedImageFormat
	}

	height, width := int64(binary.BigEndian.Uint32(header[14:18])), int64(binary.BigEndian.Uint32(header[18:22]))

	if width <= 0 || height <= 0 || width > math.MaxInt32 || height > math.MaxInt32 {
		return image.Config{}, errUnsupportedImageFormat
	}

	return image.Config{Width: int(width), Height: int(height), ColorModel: color.RGBA64Model}, nil
}
