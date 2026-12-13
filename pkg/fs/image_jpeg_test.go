package fs

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setMaxJpegScans changes MaxJpegScans for the duration of a test.
func setMaxJpegScans(t *testing.T, n int) {
	t.Helper()

	previous := MaxJpegScans
	MaxJpegScans = n
	t.Cleanup(func() { MaxJpegScans = previous })
}

// jpegScans returns a minimal JPEG stream with the given number of scans and entropy-coded data.
func jpegScans(scans int, data []byte) []byte {
	stream := []byte{0xFF, 0xD8}

	for range scans {
		stream = append(stream, 0xFF, 0xDA, 0x00, 0x02)
		stream = append(stream, data...)
	}

	return append(stream, 0xFF, 0xD9)
}

// TestCheckJpegScans verifies that the scans of a JPEG stream are counted without decoding it.
func TestCheckJpegScans(t *testing.T) {
	t.Run("Progressive", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join("testdata", "progressive.jpg"))
		require.NoError(t, err)
		require.Equal(t, 10, bytes.Count(data, []byte{0xFF, 0xDA}))
		assert.NoError(t, CheckJpegScans(bytes.NewReader(data)))
	})
	t.Run("Baseline", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join("testdata", "test.jpg"))
		require.NoError(t, err)
		assert.NoError(t, CheckJpegScans(bytes.NewReader(data)))
	})
	t.Run("AboveLimit", func(t *testing.T) {
		assert.ErrorIs(t, CheckJpegScans(bytes.NewReader(jpegScans(MaxJpegScans+1, nil))), ErrImageTooComplex)
		assert.NoError(t, CheckJpegScans(bytes.NewReader(jpegScans(MaxJpegScans, nil))))
	})
	t.Run("ProgressiveAboveLimit", func(t *testing.T) {
		setMaxJpegScans(t, 9)
		data, err := os.ReadFile(filepath.Join("testdata", "progressive.jpg"))
		require.NoError(t, err)
		assert.ErrorIs(t, CheckJpegScans(bytes.NewReader(data)), ErrImageTooComplex)
	})
	t.Run("EntropyCodedData", func(t *testing.T) {
		// Stuffed bytes, restart markers and fill bytes inside scan data are not counted as scans.
		data := []byte{0x12, 0xFF, 0x00, 0x34, 0xFF, 0xD0, 0x56, 0xFF, 0xFF, 0xD1, 0x78, 0xFF, 0xD7, 0x9A}
		setMaxJpegScans(t, 2)
		assert.NoError(t, CheckJpegScans(bytes.NewReader(jpegScans(2, data))))
		setMaxJpegScans(t, 1)
		assert.ErrorIs(t, CheckJpegScans(bytes.NewReader(jpegScans(2, data))), ErrImageTooComplex)
	})
	t.Run("NotJpeg", func(t *testing.T) {
		assert.NoError(t, CheckJpegScans(bytes.NewReader([]byte("\x89PNG\r\n\x1a\n"))))
		stream := jpegScans(MaxJpegScans+1, nil)
		assert.NoError(t, CheckJpegScans(bytes.NewReader(append([]byte{0x00, 0x00}, stream[2:]...))))
		assert.NoError(t, CheckJpegScans(bytes.NewReader(append([]byte{0xFF, 0xFB}, stream[2:]...))))
	})
	t.Run("AfterEndOfImage", func(t *testing.T) {
		// Data appended after EOI, such as the video of a motion photo, is not read.
		trailer := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2'}
		stream := append(append(jpegScans(1, nil), trailer...), jpegScans(MaxJpegScans+1, nil)[2:]...)
		assert.NoError(t, CheckJpegScans(bytes.NewReader(stream)))
	})
	t.Run("SecondStartOfImage", func(t *testing.T) {
		// A frame without EOI ends at the next SOI, e.g. in a Motion JPEG stream.
		first := jpegScans(1, nil)
		second := append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}, make([]byte, 70000)...)
		stream := append(append(first[:len(first)-2], second...), jpegScans(MaxJpegScans+1, nil)[2:]...)
		assert.NoError(t, CheckJpegScans(bytes.NewReader(stream)))
	})
	t.Run("SegmentPayload", func(t *testing.T) {
		// The markers of an embedded thumbnail are part of its segment and not read.
		thumbnail := jpegScans(1, nil)
		app1 := append([]byte{0xFF, 0xE1, byte((len(thumbnail) + 2) >> 8), byte(len(thumbnail) + 2)}, thumbnail...) //nolint:gosec // G115: the segment length is small
		stream := append(append([]byte{0xFF, 0xD8}, app1...), jpegScans(MaxJpegScans+1, nil)[2:]...)
		assert.ErrorIs(t, CheckJpegScans(bytes.NewReader(stream)), ErrImageTooComplex)
	})
	t.Run("ShortSegmentLength", func(t *testing.T) {
		for _, segment := range [][]byte{{0xFF, 0xFE, 0x00, 0x00}, {0xFF, 0xE1, 0x00, 0x01}, {0xFF, 0xFE, 0x00, 0x02}} {
			stream := jpegScans(MaxJpegScans+1, nil)
			stream = append(append(append([]byte{}, stream[:2]...), segment...), stream[2:]...)
			assert.ErrorIs(t, CheckJpegScans(bytes.NewReader(stream)), ErrImageTooComplex)
		}
	})
	t.Run("Temporary", func(t *testing.T) {
		setMaxJpegScans(t, 1)
		stream := jpegScans(1, []byte{0xFF, 0x01, 0xFF, 0xDA, 0x00, 0x02})
		assert.ErrorIs(t, CheckJpegScans(bytes.NewReader(stream)), ErrImageTooComplex)
		stream = jpegScans(1, []byte{0xFF, 0x01, 0x12})
		assert.NoError(t, CheckJpegScans(bytes.NewReader(stream)))
	})
	t.Run("Truncated", func(t *testing.T) {
		assert.NoError(t, CheckJpegScans(bytes.NewReader([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00})))
	})
	t.Run("Disabled", func(t *testing.T) {
		setMaxJpegScans(t, 0)
		assert.NoError(t, CheckJpegScans(bytes.NewReader(jpegScans(1000, nil))))
	})
	t.Run("Nil", func(t *testing.T) {
		assert.NoError(t, CheckJpegScans(nil))
	})
}

// TestCheckJpegScansFile verifies the file variant of CheckJpegScans.
func TestCheckJpegScansFile(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		assert.NoError(t, CheckJpegScansFile(filepath.Join("testdata", "progressive.jpg")))
	})
	t.Run("AboveLimit", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "scans.jpg")
		require.NoError(t, os.WriteFile(fileName, jpegScans(MaxJpegScans+1, nil), ModeFile))
		assert.ErrorIs(t, CheckJpegScansFile(fileName), ErrImageTooComplex)
	})
	t.Run("Missing", func(t *testing.T) {
		assert.Error(t, CheckJpegScansFile(filepath.Join(t.TempDir(), "missing.jpg")))
	})
}

// TestDecodeImageFileJpegScans verifies that the decoder checks the scans before decoding.
func TestDecodeImageFileJpegScans(t *testing.T) {
	fileName := filepath.Join("testdata", "progressive.jpg")

	t.Run("WithinLimit", func(t *testing.T) {
		img, format, err := DecodeImageFile(fileName)
		require.NoError(t, err)
		assert.Equal(t, "jpeg", format)
		assert.Equal(t, 64, img.Bounds().Dx())
	})
	t.Run("AboveLimit", func(t *testing.T) {
		setMaxJpegScans(t, 9)
		_, _, err := DecodeImageFile(fileName)
		assert.True(t, errors.Is(err, ErrImageTooComplex))
	})
}

// TestJpegFrameConfig verifies that the frame size is read from the JPEG frame header.
func TestJpegFrameConfig(t *testing.T) {
	t.Run("Arithmetic", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join("testdata", "arithmetic.jpg"))
		require.NoError(t, err)
		cfg, err := jpegFrameConfig(bytes.NewReader(data))
		require.NoError(t, err)
		assert.Equal(t, 64, cfg.Width)
		assert.Equal(t, 48, cfg.Height)
		assert.Equal(t, color.YCbCrModel, cfg.ColorModel)
	})
	t.Run("MatchesDecoder", func(t *testing.T) {
		for _, name := range []string{"test.jpg", "progressive.jpg", "CATYELLOW.jpg"} {
			data, err := os.ReadFile(filepath.Join("testdata", name)) //nolint:gosec // G304: test fixture path
			require.NoError(t, err)
			expected, err := jpeg.DecodeConfig(bytes.NewReader(data))
			require.NoError(t, err)
			cfg, err := jpegFrameConfig(bytes.NewReader(data))
			require.NoError(t, err, name)
			assert.Equal(t, expected.Width, cfg.Width, name)
			assert.Equal(t, expected.Height, cfg.Height, name)
		}
	})
	t.Run("Gray", func(t *testing.T) {
		stream := []byte{0xFF, 0xD8, 0xFF, 0xFF, 0xC0, 0x00, 0x0B, 0x08, 0x00, 0x30, 0x00, 0x40, 0x01, 0x01, 0x11, 0x00}
		cfg, err := jpegFrameConfig(bytes.NewReader(stream))
		require.NoError(t, err)
		assert.Equal(t, image.Config{Width: 64, Height: 48, ColorModel: color.GrayModel}, cfg)
	})
	t.Run("TablesBeforeFrame", func(t *testing.T) {
		// DHT and DAC carry no frame size, even though their marker codes are in the SOF range.
		stream := []byte{0xFF, 0xD8, 0xFF, 0xC4, 0x00, 0x08, 0x00, 0x10, 0x00, 0x20, 0x00, 0x40, 0xFF, 0xCC, 0x00, 0x04, 0x00, 0x10,
			0xFF, 0xC9, 0x00, 0x0B, 0x08, 0x00, 0x30, 0x00, 0x40, 0x01, 0x01, 0x11, 0x00}
		cfg, err := jpegFrameConfig(bytes.NewReader(stream))
		require.NoError(t, err)
		assert.Equal(t, 64, cfg.Width)
		assert.Equal(t, 48, cfg.Height)
	})
	t.Run("ExtraneousBytes", func(t *testing.T) {
		// Bytes between segments and a stuffed zero are skipped like libjpeg's next_marker does.
		stream := []byte{0xFF, 0xD8, 0x12, 0x34, 0xFF, 0x00, 0xFF, 0xC0, 0x00, 0x0B, 0x08, 0x00, 0x30, 0x00, 0x40, 0x01, 0x01, 0x11, 0x00}
		cfg, err := jpegFrameConfig(bytes.NewReader(stream))
		require.NoError(t, err)
		assert.Equal(t, 64, cfg.Width)
		assert.Equal(t, 48, cfg.Height)
	})
	t.Run("Invalid", func(t *testing.T) {
		for name, stream := range map[string][]byte{
			"NotJpeg":     []byte("\x89PNG\r\n\x1a\n"),
			"NoFrame":     jpegScans(1, nil),
			"ZeroHeight":  {0xFF, 0xD8, 0xFF, 0xC0, 0x00, 0x0B, 0x08, 0x00, 0x00, 0x00, 0x40, 0x01, 0x01, 0x11, 0x00},
			"ShortHeader": {0xFF, 0xD8, 0xFF, 0xC0, 0x00, 0x05, 0x08, 0x00, 0x30},
			"BadLength":   {0xFF, 0xD8, 0xFF, 0xC0, 0x00, 0x0C, 0x08, 0x00, 0x30, 0x00, 0x40, 0x01, 0x01, 0x11, 0x00, 0x00},
			"Components":  {0xFF, 0xD8, 0xFF, 0xC0, 0x00, 0x17, 0x08, 0x00, 0x30, 0x00, 0x40, 0x05},
			"Truncated":   {0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A},
			"NoMarker":    {0xFF, 0xD8, 0x12, 0x34},
			"StuffedOnly": {0xFF, 0xD8, 0xFF, 0x00, 0xFF, 0x00},
			"EmptyFrame":  append([]byte{0xFF, 0xD8, 0xFF, 0xC0, 0x00, 0x02}, jpegFrameStream(0xC0, 64, 48, 0x11)[2:]...),
		} {
			_, err := jpegFrameConfig(bytes.NewReader(stream))
			assert.Error(t, err, name)
		}
	})
}

// TestDecodeImageConfigFileArithmetic verifies that the size of a JPEG the Go decoder cannot read is
// taken from its frame header, while decoding it still fails.
func TestDecodeImageConfigFileArithmetic(t *testing.T) {
	fileName := filepath.Join("testdata", "arithmetic.jpg")
	cfg, format, err := DecodeImageConfigFile(fileName)
	require.NoError(t, err)
	assert.Equal(t, "jpeg", format)
	assert.Equal(t, 64, cfg.Width)
	assert.Equal(t, 48, cfg.Height)
	_, _, err = DecodeImageFile(fileName)
	assert.Error(t, err)
}

// setMaxDecodeBytes changes MaxDecodeBytes for the duration of a test.
func setMaxDecodeBytes(t *testing.T, n int64) {
	t.Helper()

	previous := MaxDecodeBytes
	MaxDecodeBytes = n
	t.Cleanup(func() { MaxDecodeBytes = previous })
}

// jpegFrameStream returns a JPEG stream with a frame header of the given marker, size and component
// sampling factors, followed by one empty scan and an EOI marker.
func jpegFrameStream(marker byte, width, height int, factors ...byte) []byte {
	length := 8 + 3*len(factors)
	//nolint:gosec // G115: test streams declare 16-bit sizes on purpose
	stream := []byte{0xFF, 0xD8, 0xFF, marker, byte(length >> 8), byte(length), 0x08,
		byte(height >> 8), byte(height), byte(width >> 8), byte(width), byte(len(factors))}

	for i, f := range factors {
		stream = append(stream, byte(i+1), f, 0x00) //nolint:gosec // G115: at most four components
	}

	return append(stream, 0xFF, 0xDA, 0x00, 0x02, 0xFF, 0xD9)
}

// readJpegFixture returns the contents of a JPEG file in testdata.
func readJpegFixture(t *testing.T, name string) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", name)) //nolint:gosec // G304: test fixture path
	require.NoError(t, err)

	return data
}

// allocBytes returns the bytes allocated while running fn.
func allocBytes(fn func()) int64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)

	return int64(after.TotalAlloc - before.TotalAlloc) //nolint:gosec // G115: a test allocates far less than 8 EiB
}

// TestReadJpegHeader verifies that the frame, scans and color transform are read from the markers.
func TestReadJpegHeader(t *testing.T) {
	t.Run("Progressive", func(t *testing.T) {
		h, err := readJpegHeader(bytes.NewReader(readJpegFixture(t, "progressive-422.jpg")), false)
		require.NoError(t, err)
		assert.Equal(t, byte(0xC2), h.Marker)
		assert.Equal(t, 1001, h.Width)
		assert.Equal(t, 753, h.Height)
		assert.Equal(t, []jpegComponent{{ID: 1, H: 2, V: 1}, {ID: 2, H: 1, V: 1, Tq: 1}, {ID: 3, H: 1, V: 1, Tq: 1}}, h.Components)
		assert.Greater(t, h.Scans, 1)
		assert.False(t, h.AdobeRGB)
	})
	t.Run("Baseline", func(t *testing.T) {
		var buf bytes.Buffer
		require.NoError(t, jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 64, 48)), nil))
		h, err := readJpegHeader(&buf, false)
		require.NoError(t, err)
		assert.Equal(t, byte(0xC0), h.Marker)
		assert.Equal(t, 1, h.Scans)
		assert.Len(t, h.Components, 3)
	})
	t.Run("EmbeddedThumbnail", func(t *testing.T) {
		// The baseline frame of the Exif thumbnail inside APP1 is not the frame of the image.
		h, err := readJpegHeader(bytes.NewReader(readJpegFixture(t, "test.jpg")), false)
		require.NoError(t, err)
		assert.Equal(t, byte(0xC2), h.Marker)
		assert.Equal(t, 7, h.Scans)
	})
	t.Run("AdobeRGB", func(t *testing.T) {
		h, err := readJpegHeader(bytes.NewReader(readJpegFixture(t, "progressive-rgb.jpg")), false)
		require.NoError(t, err)
		assert.True(t, h.AdobeRGB)
		assert.Equal(t, int('R'), h.Components[0].ID)
	})
	t.Run("JFIF", func(t *testing.T) {
		// The last APP0 and APP14 segments decide, as in the decoder.
		stream := jpegFrameStream(0xC0, 64, 48, 0x11, 0x11, 0x11)
		jfif := []byte{0xFF, 0xE0, 0x00, 0x07, 'J', 'F', 'I', 'F', 0}
		other := []byte{0xFF, 0xE0, 0x00, 0x07, 'J', 'F', 'X', 'X', 0}
		adobe := func(transform byte) []byte {
			return []byte{0xFF, 0xEE, 0x00, 0x0E, 'A', 'd', 'o', 'b', 'e', 0, 100, 0, 0, 0, 0, transform}
		}
		with := func(segments ...[]byte) jpegHeader {
			data := append([]byte{}, stream[:2]...)
			for _, s := range segments {
				data = append(data, s...)
			}
			return readJpegHeaderOf(t, append(data, stream[2:]...))
		}
		h := with(jfif, adobe(0))
		assert.True(t, h.JFIF)
		assert.True(t, h.AdobeRGB)
		assert.False(t, with(jfif, other).JFIF)
		assert.False(t, with(adobe(0), adobe(1)).AdobeRGB)
		assert.True(t, with(adobe(1), adobe(0)).AdobeRGB)
	})
	t.Run("AdobeAfterScan", func(t *testing.T) {
		// The decoder reads APP14 segments between scans too, so they are not only read before the frame.
		stream := jpegFrameStream(0xC2, 64, 48, 0x11, 0x11, 0x11)
		adobe := []byte{0xFF, 0xEE, 0x00, 0x0E, 'A', 'd', 'o', 'b', 'e', 0, 100, 0, 0, 0, 0, 0}
		stream = append(stream[:len(stream)-2], append(adobe, 0xFF, 0xD9)...)
		h, err := readJpegHeader(bytes.NewReader(stream), false)
		require.NoError(t, err)
		assert.True(t, h.AdobeRGB)
	})
	t.Run("UntilFrame", func(t *testing.T) {
		h, err := readJpegHeader(bytes.NewReader(readJpegFixture(t, "progressive-444.jpg")), true)
		require.NoError(t, err)
		assert.Equal(t, byte(0xC2), h.Marker)
		assert.Zero(t, h.Scans)
	})
	t.Run("InvalidFrameIsSkipped", func(t *testing.T) {
		// Five components are not decoded by Go, but scans after the frame header still count.
		stream := append(jpegFrameStream(0xC2, 64, 48, 0x11, 0x11, 0x11, 0x11, 0x11), jpegScans(3, nil)[2:]...)
		h, err := readJpegHeader(bytes.NewReader(stream), false)
		require.NoError(t, err)
		assert.Zero(t, h.Marker)
		assert.Equal(t, 1, h.Scans)
		_, err = readJpegHeader(bytes.NewReader(stream), true)
		assert.Error(t, err)
	})
	t.Run("SecondFrameIgnored", func(t *testing.T) {
		stream := jpegFrameStream(0xC0, 64, 48, 0x11)
		second := jpegFrameStream(0xC2, 4096, 4096, 0x11, 0x11, 0x11)
		stream = append(stream[:len(stream)-6], second[2:]...)
		h, err := readJpegHeader(bytes.NewReader(stream), false)
		require.NoError(t, err)
		assert.Equal(t, byte(0xC0), h.Marker)
		assert.Equal(t, 64, h.Width)
	})
	t.Run("Truncated", func(t *testing.T) {
		stream := jpegFrameStream(0xC2, 64, 48, 0x11, 0x11, 0x11)
		h, err := readJpegHeader(bytes.NewReader(stream[:10]), false)
		assert.Error(t, err)
		assert.Zero(t, h.Marker)
	})
	t.Run("EndsAfterFrame", func(t *testing.T) {
		stream := jpegFrameStream(0xC2, 64, 48, 0x11, 0x11, 0x11)
		h, err := readJpegHeader(bytes.NewReader(stream[:len(stream)-6]), false)
		assert.ErrorIs(t, err, io.EOF)
		assert.Equal(t, byte(0xC2), h.Marker)
	})
	t.Run("NotJpeg", func(t *testing.T) {
		_, err := readJpegHeader(bytes.NewReader([]byte("\x89PNG\r\n\x1a\n")), false)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
}

// TestIsJpegFrameMarker verifies that table markers in the frame range are not taken for frame headers.
func TestIsJpegFrameMarker(t *testing.T) {
	for _, marker := range []byte{0xC0, 0xC1, 0xC2, 0xC3, 0xC9, 0xCF} {
		assert.True(t, isJpegFrameMarker(marker), marker)
	}
	for _, marker := range []byte{0xC4, 0xC8, 0xCC, 0xDA, 0xBF, 0xD0} {
		assert.False(t, isJpegFrameMarker(marker), marker)
	}
}

// TestJpegHeader_parseFrame verifies that a frame header is read from its segment payload.
func TestJpegHeader_parseFrame(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		var h jpegHeader
		require.NoError(t, h.parseFrame(0xC2, []byte{0x08, 0x00, 0x30, 0x00, 0x40, 0x01, 0x01, 0x22, 0x00}))
		assert.Equal(t, jpegHeader{Marker: 0xC2, Precision: 8, Width: 64, Height: 48, Components: []jpegComponent{{ID: 1, H: 2, V: 2}}}, h)
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		for name, payload := range map[string][]byte{
			"Short":      {0x08, 0x00, 0x30},
			"Length":     {0x08, 0x00, 0x30, 0x00, 0x40, 0x01, 0x01, 0x22},
			"Components": {0x08, 0x00, 0x30, 0x00, 0x40, 0x00},
			"TooMany":    append([]byte{0x08, 0x00, 0x30, 0x00, 0x40, 0x05}, make([]byte, 15)...),
		} {
			var h jpegHeader
			assert.ErrorIs(t, h.parseFrame(0xC0, payload), errUnsupportedImageFormat, name)
			assert.Zero(t, h.Marker, name)
		}
	})
}

// TestJpegHeader_Progressive verifies that only SOF2 frames are progressive.
func TestJpegHeader_Progressive(t *testing.T) {
	assert.True(t, jpegHeader{Marker: 0xC2}.Progressive())
	assert.False(t, jpegHeader{Marker: 0xC0}.Progressive())
	assert.False(t, jpegHeader{Marker: 0xC6}.Progressive())
}

// TestJpegHeader_DecodeBytes verifies that the estimate matches what image/jpeg allocates.
func TestJpegHeader_DecodeBytes(t *testing.T) {
	t.Run("MatchesDecoder", func(t *testing.T) {
		gray, ycbcr := new(bytes.Buffer), new(bytes.Buffer)
		require.NoError(t, jpeg.Encode(gray, image.NewGray(image.Rect(0, 0, 1001, 753)), nil))
		require.NoError(t, jpeg.Encode(ycbcr, image.NewRGBA(image.Rect(0, 0, 1001, 753)), nil))
		samples := map[string][]byte{"baseline-gray": gray.Bytes(), "baseline-420": ycbcr.Bytes()}
		for _, name := range []string{"progressive-444", "progressive-422", "progressive-gray", "progressive-cmyk", "progressive-rgb", "progressive-flex", "progressive-mixed", "progressive"} {
			samples[name] = readJpegFixture(t, name+".jpg")
		}
		for name, data := range samples {
			h, err := readJpegHeader(bytes.NewReader(data), false)
			require.NoError(t, err, name)
			estimate := h.DecodeBytes()
			var decodeErr error
			allocated := allocBytes(func() { _, decodeErr = jpeg.Decode(bytes.NewReader(data)) })
			require.NoError(t, decodeErr, name)
			// The planes account for all but the decoder state, which the overhead covers.
			assert.LessOrEqual(t, allocated, estimate, name)
			assert.InDelta(t, allocated, estimate-decodeOverhead, float64(allocated)/50+64*1024, name)
		}
	})
	t.Run("Progressive", func(t *testing.T) {
		baseline := readJpegHeaderOf(t, jpegFrameStream(0xC0, 12240, 12240, 0x11, 0x11, 0x11))
		progressive := readJpegHeaderOf(t, jpegFrameStream(0xC2, 12240, 12240, 0x11, 0x11, 0x11))
		assert.Equal(t, int64(12240*12240*3+decodeOverhead), baseline.DecodeBytes())
		assert.Equal(t, baseline.DecodeBytes()+3*1530*1530*jpegBlockBytes, progressive.DecodeBytes())
	})
	t.Run("Subsampled", func(t *testing.T) {
		h := readJpegHeaderOf(t, jpegFrameStream(0xC0, 12240, 12240, 0x22, 0x11, 0x11))
		assert.Equal(t, int64(12240*12240+2*6120*6120+decodeOverhead), h.DecodeBytes())
	})
	t.Run("Padded", func(t *testing.T) {
		// Planes are allocated in whole blocks.
		h := readJpegHeaderOf(t, jpegFrameStream(0xC0, 1001, 753, 0x11))
		assert.Equal(t, int64(1008*760+decodeOverhead), h.DecodeBytes())
	})
	t.Run("NotDecoded", func(t *testing.T) {
		assert.Zero(t, readJpegHeaderOf(t, jpegFrameStream(0xC9, 12240, 12240, 0x11, 0x11, 0x11)).DecodeBytes())
		assert.Zero(t, readJpegHeaderOf(t, jpegFrameStream(0xC2, 12240, 12240, 0x11, 0x11)).DecodeBytes())
		assert.Zero(t, jpegHeader{}.DecodeBytes())
	})
	t.Run("NotDecodable", func(t *testing.T) {
		// Frames Go rejects keep the decoder's own error rather than a size refusal.
		assert.Zero(t, readJpegHeaderOf(t, jpegFrameStream(0xC2, 64, 48, 0x00, 0xFF, 0x11)).DecodeBytes())
		h := readJpegHeaderOf(t, jpegFrameStream(0xC1, 12240, 12240, 0x11, 0x11, 0x11))
		h.Precision = 12
		assert.Zero(t, h.DecodeBytes())
	})
	t.Run("ColorConversion", func(t *testing.T) {
		// Either an Adobe transform of 0 or R, G and B component identifiers make Go convert to RGBA.
		ycbcr := readJpegHeaderOf(t, jpegFrameStream(0xC0, 64, 48, 0x11, 0x11, 0x11))
		adobe := ycbcr
		adobe.AdobeRGB = true
		ids := ycbcr
		ids.Components = []jpegComponent{{ID: 'R', H: 1, V: 1}, {ID: 'G', H: 1, V: 1}, {ID: 'B', H: 1, V: 1}}
		assert.Equal(t, ycbcr.DecodeBytes()+4*64*48, adobe.DecodeBytes())
		assert.Equal(t, ycbcr.DecodeBytes()+4*64*48, ids.DecodeBytes())
		// A JFIF header makes Go decode three components as YCbCr either way.
		adobe.JFIF, ids.JFIF = true, true
		assert.Equal(t, ycbcr.DecodeBytes(), adobe.DecodeBytes())
		assert.Equal(t, ycbcr.DecodeBytes(), ids.DecodeBytes())
	})
	t.Run("LargestFrame", func(t *testing.T) {
		h := readJpegHeaderOf(t, jpegFrameStream(0xC2, 65535, 65535, 0x44, 0x11, 0x11))
		assert.Greater(t, h.DecodeBytes(), int64(65535*65535*(1+4)))
	})
}

// readJpegHeaderOf returns the header of a JPEG stream.
func readJpegHeaderOf(t *testing.T, stream []byte) jpegHeader {
	t.Helper()

	h, err := readJpegHeader(bytes.NewReader(stream), false)
	require.NoError(t, err)

	return h
}

// TestJpegChromaBytes verifies that a chroma plane is subsampled only for ratios image.YCbCr supports.
func TestJpegChromaBytes(t *testing.T) {
	f := func(factors ...int64) [][2]int64 {
		result := make([][2]int64, 0, len(factors)/2)
		for i := 0; i < len(factors); i += 2 {
			result = append(result, [2]int64{factors[i], factors[i+1]})
		}
		return result
	}
	assert.Equal(t, int64(64*32), jpegChromaBytes(f(1, 1, 1, 1, 1, 1), 64, 32, 1, 1))
	assert.Equal(t, int64(32*16), jpegChromaBytes(f(2, 2, 1, 1, 1, 1), 64, 32, 2, 2))
	assert.Equal(t, int64(32*32), jpegChromaBytes(f(2, 1, 1, 1, 1, 1), 64, 32, 2, 1))
	assert.Equal(t, int64(16*16), jpegChromaBytes(f(4, 2, 1, 1, 1, 1), 64, 32, 4, 2))
	assert.Equal(t, int64(64*16), jpegChromaBytes(f(1, 2, 1, 1, 1, 1), 64, 32, 1, 2))
	assert.Equal(t, int64(16*32), jpegChromaBytes(f(4, 1, 1, 1, 1, 1), 64, 32, 4, 1))
	t.Run("Flex", func(t *testing.T) {
		assert.Equal(t, int64(64*32), jpegChromaBytes(f(1, 1, 2, 2, 2, 2), 64, 32, 2, 2))
		assert.Equal(t, int64(64*32), jpegChromaBytes(f(2, 2, 1, 1, 2, 1), 64, 32, 2, 2))
		assert.Equal(t, int64(64*32), jpegChromaBytes(f(4, 4, 1, 1, 1, 1), 64, 32, 4, 4))
		// The first component does not have the largest vertical factor, so Go expands chroma to full size.
		assert.Equal(t, int64(64*32), jpegChromaBytes(f(2, 1, 1, 2, 1, 2), 64, 32, 2, 2))
	})
}

// TestCheckJpegDecode verifies that a JPEG is refused when its decode is estimated to exceed the budget.
func TestCheckJpegDecode(t *testing.T) {
	baseline := jpegFrameStream(0xC0, 12240, 12240, 0x11, 0x11, 0x11)
	progressive := jpegFrameStream(0xC2, 12240, 12240, 0x11, 0x11, 0x11)
	t.Run("BaselineAtLimit", func(t *testing.T) {
		setMaxDecodeBytes(t, 1<<30)
		estimate, err := CheckJpegDecode(bytes.NewReader(baseline))
		assert.NoError(t, err)
		assert.Equal(t, readJpegHeaderOf(t, baseline).DecodeBytes(), estimate)
	})
	t.Run("ProgressiveAboveBudget", func(t *testing.T) {
		setMaxDecodeBytes(t, 1<<30)
		estimate, err := CheckJpegDecode(bytes.NewReader(progressive))
		assert.ErrorIs(t, err, ErrImageTooLarge)
		assert.ErrorContains(t, err, "12240x12240 progressive JPEG needs an estimated 2145 MiB to decode, 1024 MiB available")
		assert.Equal(t, readJpegHeaderOf(t, progressive).DecodeBytes(), estimate)
	})
	t.Run("Disabled", func(t *testing.T) {
		setMaxDecodeBytes(t, 0)
		estimate, err := CheckJpegDecode(bytes.NewReader(progressive))
		assert.NoError(t, err)
		assert.Positive(t, estimate)
		// Without either limit, the stream is not read at all.
		setMaxJpegScans(t, 0)
		estimate, err = CheckJpegDecode(bytes.NewReader(progressive))
		assert.NoError(t, err)
		assert.Zero(t, estimate)
	})
	t.Run("Scans", func(t *testing.T) {
		setMaxJpegScans(t, 2)
		_, err := CheckJpegDecode(bytes.NewReader(jpegScans(3, nil)))
		assert.ErrorIs(t, err, ErrImageTooComplex)
	})
	t.Run("UnreadableFrame", func(t *testing.T) {
		// Without a frame header, nothing is estimated and the stream is left to the decoder.
		setMaxDecodeBytes(t, 1)
		estimate, err := CheckJpegDecode(bytes.NewReader(jpegScans(1, nil)))
		assert.NoError(t, err)
		assert.Zero(t, estimate)
	})
	t.Run("Nil", func(t *testing.T) {
		estimate, err := CheckJpegDecode(nil)
		assert.NoError(t, err)
		assert.Zero(t, estimate)
	})
	t.Run("NotDecodable", func(t *testing.T) {
		setMaxDecodeBytes(t, 1<<30)
		estimate, err := CheckJpegDecode(bytes.NewReader(jpegFrameStream(0xC9, 12240, 12240, 0x11, 0x11, 0x11)))
		assert.NoError(t, err)
		assert.Zero(t, estimate)
	})
}

// TestDecodeImageFileJpegMemory verifies that a JPEG is decoded only within the decode memory budget.
func TestDecodeImageFileJpegMemory(t *testing.T) {
	fileName := filepath.Join("testdata", "progressive-444.jpg")
	t.Run("WithinBudget", func(t *testing.T) {
		img, format, err := DecodeImageFile(fileName)
		require.NoError(t, err)
		assert.Equal(t, "jpeg", format)
		assert.Equal(t, 1001, img.Bounds().Dx())
	})
	t.Run("AboveBudget", func(t *testing.T) {
		setMaxDecodeBytes(t, 4<<20)
		_, _, err := DecodeImageFile(fileName)
		assert.ErrorIs(t, err, ErrImageTooLarge)
		assert.ErrorContains(t, err, "1001x753 progressive JPEG")
		_, _, err = DecodeImageData(readJpegFixture(t, "progressive-444.jpg"))
		assert.ErrorIs(t, err, ErrImageTooLarge)
		// A baseline encoding of the same size needs less memory and still decodes.
		var buf bytes.Buffer
		require.NoError(t, jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1001, 753)), nil))
		_, _, err = DecodeImageData(buf.Bytes())
		assert.NoError(t, err)
	})
	t.Run("RefusedBeforeDecoding", func(t *testing.T) {
		setMaxDecodeBytes(t, 4<<20)
		data := readJpegFixture(t, "progressive-444.jpg")
		var err error
		allocated := allocBytes(func() { _, _, err = DecodeImageData(data) })
		require.ErrorIs(t, err, ErrImageTooLarge)
		// A full decode of this file allocates about 12 MiB.
		assert.Less(t, allocated, int64(2<<20))
	})
	t.Run("CollectsBeforeLargeDecode", func(t *testing.T) {
		previous := MinDecodeCollectBytes
		MinDecodeCollectBytes = 1
		// Automatic collections are paused, so that only the decode path can start one.
		gcPercent := debug.SetGCPercent(-1)
		t.Cleanup(func() { MinDecodeCollectBytes = previous; debug.SetGCPercent(gcPercent) })
		// The 12 MiB estimate exceeds an eighth of the 64 MiB budget.
		setMaxDecodeBytes(t, 64<<20)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, _, err := DecodeImageFile(fileName)
		runtime.ReadMemStats(&after)
		require.NoError(t, err)
		assert.Greater(t, after.NumGC, before.NumGC)
	})
	t.Run("ConfigStillReadable", func(t *testing.T) {
		setMaxDecodeBytes(t, 4<<20)
		cfg, _, err := DecodeImageConfigFile(fileName)
		require.NoError(t, err)
		assert.Equal(t, 753, cfg.Height)
	})
}

// TestJpegHeader_Decodable verifies that only frame headers Go's image/jpeg accepts are decodable.
func TestJpegHeader_Decodable(t *testing.T) {
	for _, factors := range [][]byte{{0x11}, {0x22, 0x11, 0x11}, {0x11, 0x22, 0x22}, {0x21, 0x12, 0x12}, {0x11, 0x11, 0x11, 0x11}, {0x22, 0x11, 0x11, 0x22}} {
		assert.True(t, readJpegHeaderOf(t, jpegFrameStream(0xC2, 64, 48, factors...)).Decodable(), factors)
	}
	for _, factors := range [][]byte{{0x31}, {0x13, 0x11, 0x11}, {0x42, 0x31, 0x11}, {0x22, 0x11, 0x11, 0x11}, {0x22, 0x22, 0x11, 0x22}, {0x11, 0x11}, {0x05}} {
		assert.False(t, readJpegHeaderOf(t, jpegFrameStream(0xC2, 64, 48, factors...)).Decodable(), factors)
	}
	t.Run("Marker", func(t *testing.T) {
		assert.True(t, readJpegHeaderOf(t, jpegFrameStream(0xC1, 64, 48, 0x11)).Decodable())
		assert.False(t, readJpegHeaderOf(t, jpegFrameStream(0xC3, 64, 48, 0x11)).Decodable())
	})
	t.Run("Precision", func(t *testing.T) {
		h := readJpegHeaderOf(t, jpegFrameStream(0xC0, 64, 48, 0x11))
		h.Precision = 12
		assert.False(t, h.Decodable())
	})
	t.Run("Tables", func(t *testing.T) {
		h := readJpegHeaderOf(t, jpegFrameStream(0xC0, 64, 48, 0x11))
		h.Components[0].Tq = 4
		assert.False(t, h.Decodable())
	})
	t.Run("RepeatedIdentifier", func(t *testing.T) {
		h := readJpegHeaderOf(t, jpegFrameStream(0xC0, 64, 48, 0x11, 0x11, 0x11))
		h.Components[2].ID = h.Components[0].ID
		assert.False(t, h.Decodable())
	})
}

// TestJpegHeader_DecodableMatchesDecoder verifies that Decodable accepts exactly the frame headers that
// image/jpeg accepts, so that a decoder change cannot leave frames without an estimate.
func TestJpegHeader_DecodableMatchesDecoder(t *testing.T) {
	check := func(marker byte, factors ...byte) {
		stream := jpegFrameStream(marker, 64, 48, factors...)
		// The same frame at 12-bit precision must be rejected by both.
		precision := append([]byte{}, stream...)
		precision[6] = 12
		if _, err := jpeg.DecodeConfig(bytes.NewReader(precision)); err == nil {
			t.Errorf("marker %X factors %X: decoder accepts 12-bit precision", marker, factors)
		}
		_, err := jpeg.DecodeConfig(bytes.NewReader(stream))
		h, _ := readJpegHeader(bytes.NewReader(stream), false)
		if (err == nil) != h.Decodable() {
			t.Errorf("marker %X factors %X: decoder error %v, decodable %t", marker, factors, err, h.Decodable())
		}
	}
	values := make([]byte, 0, 36)
	for h := byte(0); h <= 5; h++ {
		for v := byte(0); v <= 5; v++ {
			values = append(values, h<<4|v)
		}
	}
	for _, marker := range []byte{0xC0, 0xC1, 0xC2, 0xC3} {
		for _, a := range values {
			check(marker, a)
		}
	}
	for _, a := range values {
		for _, b := range values {
			for _, c := range values {
				check(0xC2, a, b, c)
			}
		}
	}
	quad := []byte{0x11, 0x12, 0x21, 0x22, 0x14, 0x41, 0x44, 0x13}
	for _, a := range quad {
		for _, b := range quad {
			for _, c := range quad {
				for _, d := range quad {
					check(0xC2, a, b, c, d)
				}
			}
		}
	}
}
