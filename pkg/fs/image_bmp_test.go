package fs

import (
	"bytes"
	"encoding/binary"
	"image"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/image/bmp"
)

// bmpInfoHeader returns the file and 40-byte info header of a BMP with the given geometry, bit depth
// and compression, followed by data.
func bmpInfoHeader(width, height int32, bits uint16, compression uint32, data []byte) []byte {
	le := binary.LittleEndian
	out := []byte{'B', 'M'}
	out = le.AppendUint32(out, uint32(54+len(data)))
	out = le.AppendUint32(out, 0)
	out = le.AppendUint32(out, 54)
	out = le.AppendUint32(out, 40)
	out = le.AppendUint32(out, uint32(width))
	out = le.AppendUint32(out, uint32(height))
	out = le.AppendUint16(out, 1)
	out = le.AppendUint16(out, bits)
	out = le.AppendUint32(out, compression)
	out = append(out, make([]byte, 20)...)
	return append(out, data...)
}

// bmpCoreHeader returns the file and 12-byte core header of a BMP with 16-bit dimensions.
func bmpCoreHeader(width, height uint16) []byte {
	le := binary.LittleEndian
	out := []byte{'B', 'M'}
	out = le.AppendUint32(out, 26)
	out = le.AppendUint32(out, 0)
	out = le.AppendUint32(out, 26)
	out = le.AppendUint32(out, 12)
	out = le.AppendUint16(out, width)
	out = le.AppendUint16(out, height)
	out = le.AppendUint16(out, 1)
	return le.AppendUint16(out, 24)
}

// TestBmpHeaderConfig verifies that BMP dimensions are read from the headers for every compression.
func TestBmpHeaderConfig(t *testing.T) {
	t.Run("Rle8", func(t *testing.T) {
		cfg, err := BmpHeaderConfig(bytes.NewReader(bmpInfoHeader(13000, 13000, 8, 1, []byte{0, 1})))
		require.NoError(t, err)
		assert.Equal(t, 13000, cfg.Width)
		assert.Equal(t, 13000, cfg.Height)
		assert.NotNil(t, cfg.ColorModel)
	})
	t.Run("TopDown", func(t *testing.T) {
		cfg, err := BmpHeaderConfig(bytes.NewReader(bmpInfoHeader(320, -240, 4, 2, nil)))
		require.NoError(t, err)
		assert.Equal(t, 320, cfg.Width)
		assert.Equal(t, 240, cfg.Height)
	})
	t.Run("MinHeight", func(t *testing.T) {
		cfg, err := BmpHeaderConfig(bytes.NewReader(bmpInfoHeader(1, -2147483648, 24, 0, nil)))
		require.NoError(t, err)
		assert.Equal(t, 1, cfg.Width)
		assert.Equal(t, math.MaxInt32, cfg.Height)
	})
	t.Run("InfoHeaderSizes", func(t *testing.T) {
		for _, size := range []uint32{16, 52, 56, 64, 108, 124} {
			data := bmpInfoHeader(1200, 800, 8, 1, nil)
			binary.LittleEndian.PutUint32(data[14:18], size)
			cfg, err := BmpHeaderConfig(bytes.NewReader(data))
			require.NoError(t, err, size)
			assert.Equal(t, 1200, cfg.Width, size)
			assert.Equal(t, 800, cfg.Height, size)
		}
	})
	t.Run("CoreHeader", func(t *testing.T) {
		cfg, err := BmpHeaderConfig(bytes.NewReader(bmpCoreHeader(65535, 2)))
		require.NoError(t, err)
		assert.Equal(t, 65535, cfg.Width)
		assert.Equal(t, 2, cfg.Height)
	})
	t.Run("Encoded", func(t *testing.T) {
		var buf bytes.Buffer
		require.NoError(t, bmp.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 7, 5))))
		cfg, err := BmpHeaderConfig(bytes.NewReader(buf.Bytes()))
		require.NoError(t, err)
		assert.Equal(t, 7, cfg.Width)
		assert.Equal(t, 5, cfg.Height)
	})
	t.Run("ZeroWidth", func(t *testing.T) {
		_, err := BmpHeaderConfig(bytes.NewReader(bmpInfoHeader(0, 10, 8, 1, nil)))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("NegativeWidth", func(t *testing.T) {
		_, err := BmpHeaderConfig(bytes.NewReader(bmpInfoHeader(-10, 10, 8, 1, nil)))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("ZeroHeight", func(t *testing.T) {
		_, err := BmpHeaderConfig(bytes.NewReader(bmpCoreHeader(10, 0)))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("InvalidHeaderSize", func(t *testing.T) {
		data := bmpInfoHeader(10, 10, 8, 1, nil)
		binary.LittleEndian.PutUint32(data[14:18], 13)
		_, err := BmpHeaderConfig(bytes.NewReader(data))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("Truncated", func(t *testing.T) {
		_, err := BmpHeaderConfig(bytes.NewReader(bmpInfoHeader(10, 10, 8, 1, nil)[:24]))
		assert.Error(t, err)
		_, err = BmpHeaderConfig(bytes.NewReader([]byte("BM")))
		assert.Error(t, err)
	})
	t.Run("NoSignature", func(t *testing.T) {
		data := bmpInfoHeader(10, 10, 8, 1, nil)
		data[0] = 'X'
		_, err := BmpHeaderConfig(bytes.NewReader(data))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
}

// TestDecodeImageConfigData_Bmp verifies that the dimensions and limits apply to BMP variants the Go
// decoder does not support.
func TestDecodeImageConfigData_Bmp(t *testing.T) {
	t.Run("Rle8", func(t *testing.T) {
		cfg, format, err := DecodeImageConfigData(bmpInfoHeader(13000, 13000, 8, 1, []byte{0, 1}))
		require.NoError(t, err)
		assert.Equal(t, "bmp", format)
		assert.Equal(t, 13000, cfg.Width)
		assert.Equal(t, 13000, cfg.Height)
	})
	t.Run("Rle4", func(t *testing.T) {
		cfg, _, err := DecodeImageConfigData(bmpInfoHeader(640, 480, 4, 2, []byte{0, 1}))
		require.NoError(t, err)
		assert.Equal(t, 640, cfg.Width)
		assert.Equal(t, 480, cfg.Height)
	})
	t.Run("DecodeAboveLimit", func(t *testing.T) {
		_, _, err := DecodeImageData(bmpInfoHeader(20000, 20000, 8, 1, []byte{0, 1}))
		assert.ErrorIs(t, err, ErrImageTooLarge)
	})
	t.Run("DecodeUnsupported", func(t *testing.T) {
		_, _, err := DecodeImageData(bmpInfoHeader(64, 64, 8, 1, []byte{0, 1}))
		assert.Error(t, err)
		assert.NotErrorIs(t, err, ErrImageTooLarge)
	})
}
