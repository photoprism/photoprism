package photoprism

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/pkg/fs"
)

// testBmp returns a BMP image of 40x30 pixels with the given header size, color depth and compression. The rest
// is the part of the header behind the first 40 bytes, and the palette.
func testBmp(size, bits, compression uint32, rest, pixels []byte) []byte {
	le := binary.LittleEndian
	offset := 54 + len(rest)
	b := le.AppendUint32([]byte("BM"), uint32(offset+len(pixels))) //nolint:gosec // small test image

	for _, v := range []uint32{0, uint32(offset), size, 40, 30, 1 | bits<<16, compression, uint32(len(pixels)), 0, 0, 0, 0} { //nolint:gosec // see above
		b = le.AppendUint32(b, v)
	}

	return append(append(b, rest...), pixels...)
}

// testPngBmp returns a BMP image whose pixel data is stored as PNG.
func testPngBmp(t *testing.T) []byte {
	t.Helper()

	var data bytes.Buffer
	require.NoError(t, png.Encode(&data, image.NewGray(image.Rect(0, 0, 40, 30))))

	return testBmp(40, 0, 5, nil, data.Bytes())
}

// TestConvert_ToImage_Bmp converts BMP files of every kind ImageMagick reads, and checks that files with an
// unsupported compression are refused under any name.
func TestConvert_ToImage_Bmp(t *testing.T) {
	cnf := config.NewMinimalTestConfig(t.TempDir())
	require.NoError(t, cnf.CreateDirectories())
	previous := Config()
	SetConfig(cnf)
	t.Cleanup(func() { SetConfig(previous) })
	convert := NewConvert(cnf)

	if !cnf.ImageMagickEnabled() || !cnf.VectorEnabled() {
		t.Skip("ImageMagick and vector graphics support must be enabled")
	}

	newFile := func(t *testing.T, name string, data []byte) *MediaFile {
		t.Helper()
		fileName := filepath.Join(cnf.OriginalsPath(), name)
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		mf, err := NewMediaFile(fileName)
		require.NoError(t, err)
		return mf
	}

	palette := func(colors, size int) (b []byte) {
		for i := range colors {
			b = append(b, bytes.Repeat([]byte{byte(i * 255 / (colors - 1))}, 3)...) //nolint:gosec // at most 255
			b = append(b, make([]byte, size-3)...)
		}
		return b
	}

	row24 := bytes.Repeat([]byte{0x10, 0x80, 0xF0}, 40)
	row32 := bytes.Repeat([]byte{0x10, 0x80, 0xF0, 0xFF}, 40*30)
	rle8 := append(bytes.Repeat([]byte{40, 7, 0, 0}, 30), 0, 1)
	rle4 := append(bytes.Repeat([]byte{40, 0x7A, 0, 0}, 30), 0, 1)
	masks := []byte{0, 0, 0xFF, 0, 0, 0xFF, 0, 0, 0xFF, 0, 0, 0, 0, 0, 0, 0xFF}
	rows := func(row []byte) []byte { return bytes.Repeat(row, 30) }
	topDown := testBmp(40, 24, 0, nil, rows(row24))
	binary.LittleEndian.PutUint32(topDown[22:26], 0xFFFFFFE2)   // -30
	copy(topDown[54:], bytes.Repeat([]byte{0xFF, 0, 0}, 40*15)) // the upper half is blue
	core := append([]byte("BM\xAA\x0E\x00\x00\x00\x00\x00\x00\x1A\x00\x00\x00\x0C\x00\x00\x00\x28\x00\x1E\x00\x01\x00\x18\x00"), rows(row24)...)
	binary.LittleEndian.PutUint32(core[2:6], uint32(len(core))) //nolint:gosec // small test image

	// The color of the first pixel, which is compared with a tolerance for the JPEG compression.
	type rgb struct{ r, g, b uint8 }
	orange, gray, blue := rgb{0xF0, 0x80, 0x10}, rgb{7, 7, 7}, rgb{0, 0, 0xFF}
	colors := map[string]rgb{"1bit": {}, "4bit": {0x55, 0x55, 0x55}, "8bit": {0x5A, 0x5A, 0x5A}, "16bit": {0xFF, 0, 0xFF},
		"rle8": gray, "rle4": {0x77, 0x77, 0x77}, "os2v2rle8": gray, "topdown": blue}

	for name, data := range map[string][]byte{
		"1bit":      testBmp(40, 1, 0, palette(2, 4), rows([]byte{0x5A, 0x5A, 0x5A, 0x5A, 0x5A, 0, 0, 0})),
		"4bit":      testBmp(40, 4, 0, palette(16, 4), rows(bytes.Repeat([]byte{0x5A}, 20))),
		"8bit":      testBmp(40, 8, 0, palette(256, 4), rows(bytes.Repeat([]byte{0x5A}, 40))),
		"16bit":     testBmp(40, 16, 0, nil, rows(bytes.Repeat([]byte{0x1F, 0x7C}, 40))),
		"24bit":     testBmp(40, 24, 0, nil, rows(row24)),
		"32bit":     testBmp(40, 32, 0, nil, row32),
		"rle8":      testBmp(40, 8, 1, palette(256, 4), rle8),
		"rle4":      testBmp(40, 4, 2, palette(16, 4), rle4),
		"bitfields": testBmp(40, 32, 3, masks[:12], row32),
		"v3":        testBmp(56, 32, 3, masks, row32),
		"v4":        testBmp(108, 32, 3, append(bytes.Clone(masks), make([]byte, 52)...), row32),
		"v5":        testBmp(124, 32, 3, append(bytes.Clone(masks), make([]byte, 68)...), row32),
		"topdown":   topDown,
		"os2v1":     core,
		"os2v2":     testBmp(64, 24, 0, make([]byte, 24), rows(row24)),
		"os2v2rle8": testBmp(64, 8, 1, append(make([]byte, 24), palette(256, 4)...), rle8),
	} {
		t.Run(name, func(t *testing.T) {
			img, err := convert.ToImage(newFile(t, name+".bmp", data), false)
			require.NoError(t, err)
			assert.Equal(t, 40, img.Width())
			assert.Equal(t, 30, img.Height())

			expected, ok := colors[name]
			if !ok {
				expected = orange
			}
			preview, _, err := fs.DecodeImageFile(img.FileName())
			require.NoError(t, err)
			// A light and a dark pixel alternate in the image with 1 bit.
			r, g, b, _ := preview.At(0, 0).RGBA()
			for i, v := range []uint32{r, g, b} {
				assert.InDelta(t, []uint8{expected.r, expected.g, expected.b}[i], v>>8, 60, "%v", []uint32{r >> 8, g >> 8, b >> 8})
			}
		})
	}

	t.Run("Embedded", func(t *testing.T) {
		data := testPngBmp(t)
		array := append(append([]byte("BA"), make([]byte, 12)...), data...)
		binary.LittleEndian.PutUint32(array[16:20], uint32(len(array))) //nolint:gosec // small test image

		for _, ext := range []string{".bmp", ".psd", ".psb", ".cin", ".ai", ".ps", ".eps", ".ept", ".tif", ".gif", ".webp", ".mpo", ".avif", ".heic", ".jxl", ".svg"} {
			for prefix, content := range map[string][]byte{"embedded": data, "array": array} {
				mf := newFile(t, prefix+ext, content)
				_, err := convert.ToImage(mf, false)
				assert.ErrorIs(t, err, fs.ErrBmpCompression, mf.BaseName())
				assert.NotContains(t, err.Error(), cnf.OriginalsPath())
				assert.False(t, mf.HasPreviewImage(), mf.BaseName())

				names, cleanup, err := convert.TempPreviews(mf)
				assert.ErrorIs(t, err, fs.ErrBmpCompression, mf.BaseName())
				assert.Empty(t, names)
				if cleanup != nil {
					cleanup()
				}
			}
		}
	})
	t.Run("Images", func(t *testing.T) {
		plain := testBmp(40, 24, 0, nil, rows(row24))
		other := testBmp(40, 8, 0, palette(256, 4), rows(bytes.Repeat([]byte{0x5A}, 40)))
		img, err := convert.ToImage(newFile(t, "images.bmp", bytes.Join([][]byte{plain, other}, nil)), false)
		require.NoError(t, err)
		assert.Equal(t, 40, img.Width())
		_, err = convert.ToImage(newFile(t, "images-png.bmp", bytes.Join([][]byte{plain, testPngBmp(t)}, nil)), false)
		assert.ErrorIs(t, err, fs.ErrBmpCompression)
		setMaxImagePixels(t, 2000)
		_, err = convert.ToImage(newFile(t, "images-large.bmp", bytes.Join([][]byte{plain, other}, nil)), false)
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
	})
	t.Run("FirstImage", func(t *testing.T) {
		// An existing PNG preview is replaced by a PNG image, for which the layers are flattened.
		first := testBmp(40, 24, 0, nil, rows(row24))
		data := append(bytes.Clone(first), testPngBmp(t)...)
		binary.LittleEndian.PutUint32(data[2:6], uint32(len(data)))                       //nolint:gosec // small test image
		binary.LittleEndian.PutUint32(data[len(first)+2:len(first)+6], uint32(len(data))) //nolint:gosec // see above

		mf := newFile(t, "first.cin", data)

		jpegCmds, _, err := convert.JpegConvertCmds(mf, filepath.Join(cnf.SidecarPath(), "first.cin.jpg"), "")
		require.NoError(t, err)
		require.Len(t, jpegCmds, 1)
		assert.Contains(t, jpegCmds[0].Cmd.Args, mf.FileName()+"[0]")

		pngName := filepath.Join(cnf.SidecarPath(), "first.cin.png")
		var preview bytes.Buffer
		require.NoError(t, png.Encode(&preview, image.NewGray(image.Rect(0, 0, 8, 8))))
		require.NoError(t, os.WriteFile(pngName, preview.Bytes(), fs.ModeFile))

		img, err := convert.ToImage(mf, true)
		require.NoError(t, err)
		assert.Equal(t, pngName, img.FileName())
		assert.Equal(t, 40, img.Width())
		assert.Equal(t, 30, img.Height())
	})
}

func TestMagickImageName(t *testing.T) {
	dir := t.TempDir()

	write := func(name, data string) string {
		fileName := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(fileName, []byte(data), fs.ModeFile))
		return fileName
	}

	t.Run("Bmp", func(t *testing.T) {
		for _, data := range []string{"BM1234", "BA1234", "ci1234"} {
			fileName := write("bmp.psd", data)
			assert.Equal(t, fileName+"[0]", magickImageName(fileName), data)
		}
	})
	t.Run("Other", func(t *testing.T) {
		for _, data := range []string{"8BPS", "II*", "B", ""} {
			fileName := write("other.psd", data)
			assert.Equal(t, fileName, magickImageName(fileName), data)
		}
		missing := filepath.Join(dir, "missing.psd")
		assert.Equal(t, missing, magickImageName(missing))
	})
}

func TestFileHead(t *testing.T) {
	fileName := filepath.Join(t.TempDir(), "head.txt")
	require.NoError(t, os.WriteFile(fileName, []byte("abcdef"), fs.ModeFile))

	assert.Equal(t, []byte("abc"), fileHead(fileName, 3))
	assert.Equal(t, []byte("abcdef"), fileHead(fileName, 64))
	assert.Empty(t, fileHead(filepath.Join(t.TempDir(), "missing.txt"), 3))
}

func TestMediaFile_checkBmpImage(t *testing.T) {
	for name, refused := range map[string]bool{"image.bmp": true, "image.cin": true, "vector.ps": true, "raw.nef": false, "video.mp4": false} {
		fileName := filepath.Join(t.TempDir(), name)
		require.NoError(t, os.WriteFile(fileName, testPngBmp(t), fs.ModeFile))
		f, err := NewMediaFile(fileName)
		require.NoError(t, err)
		if refused {
			assert.ErrorIs(t, f.checkBmpImage(), fs.ErrBmpCompression, name)
		} else {
			assert.NoError(t, f.checkBmpImage(), name)
		}
		require.NoError(t, os.Remove(fileName))
		assert.NoError(t, f.checkBmpImage(), name)
	}
}
