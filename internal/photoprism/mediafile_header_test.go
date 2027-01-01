package photoprism

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/pkg/fs"
)

// writeTiff12Bit writes the header of a 12-bit gray TIFF of width x height, which the Go decoder does
// not support, to a file in dir.
func writeTiff12Bit(t *testing.T, dir string, width, height uint32) string {
	t.Helper()

	le := binary.LittleEndian
	data := []byte{'I', 'I', 42, 0}
	data = le.AppendUint32(data, 8)
	data = le.AppendUint16(data, 9)

	for _, entry := range [][2]uint32{{256, width}, {257, height}, {258, 12}, {259, 1}, {262, 1}, {273, 8}, {277, 1}, {278, height}, {279, 1}} {
		data = le.AppendUint16(data, uint16(entry[0]))
		data = le.AppendUint16(data, 4)
		data = le.AppendUint32(data, 1)
		data = le.AppendUint32(data, entry[1])
	}

	data = le.AppendUint32(data, 0)
	fileName := filepath.Join(dir, "12bit.tif")
	require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))

	return fileName
}

// writePsd writes the header of a Photoshop document of width x height to a file in dir.
func writePsd(t *testing.T, dir string, width, height uint32) string {
	t.Helper()

	be := binary.BigEndian
	data := []byte("8BPS")
	data = be.AppendUint16(data, 1)
	data = append(data, make([]byte, 6)...)
	data = be.AppendUint16(data, 3)
	data = be.AppendUint32(data, height)
	data = be.AppendUint32(data, width)
	data = be.AppendUint16(data, 8)
	data = be.AppendUint16(data, 3)
	fileName := filepath.Join(dir, "image.psd")
	require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))

	return fileName
}

// setMaxImagePixels changes fs.MaxImagePixels until the test ends.
func setMaxImagePixels(t *testing.T, n int) {
	t.Helper()

	previous := fs.MaxImagePixels
	fs.MaxImagePixels = n
	t.Cleanup(func() { fs.MaxImagePixels = previous })
}

// writeHeic writes a HEIC whose primary image and second top-level image have the given sizes to a file in dir.
func writeHeic(t *testing.T, dir string, primary, second [2]uint32) string {
	t.Helper()

	be := binary.BigEndian
	box := func(typ string, content ...[]byte) []byte {
		data := bytes.Join(content, nil)
		return append(append(be.AppendUint32(nil, uint32(8+len(data))), typ...), data...)
	}
	full := func(typ string, version byte, content ...[]byte) []byte {
		return box(typ, append([][]byte{{version, 0, 0, 0}}, content...)...)
	}
	ispe := func(size [2]uint32) []byte {
		return full("ispe", 0, be.AppendUint32(be.AppendUint32(nil, size[0]), size[1]))
	}

	ipma := be.AppendUint32(nil, 2)
	ipma = append(ipma, 0, 1, 1, 0x81, 0, 2, 1, 0x82)
	infe := func(id byte) []byte {
		return full("infe", 2, []byte{0, id, 0, 0}, []byte("hvc1"), []byte{0})
	}
	meta := full("meta", 0,
		full("pitm", 0, []byte{0, 1}),
		full("iinf", 0, []byte{0, 2}, infe(1), infe(2)),
		box("iprp", box("ipco", ispe(primary), ispe(second)), full("ipma", 0, ipma)))
	data := append(box("ftyp", []byte("heic"), []byte{0, 0, 0, 0}, []byte("mif1")), meta...)

	fileName := filepath.Join(dir, "image.heic")
	require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))

	return fileName
}

func TestMediaFile_headerInfo(t *testing.T) {
	t.Run("TopLevelImages", func(t *testing.T) {
		f, err := NewMediaFile(writeHeic(t, t.TempDir(), [2]uint32{4000, 3000}, [2]uint32{20000, 20000}))
		require.NoError(t, err)
		cfg, pixels, err := f.headerInfo()
		require.NoError(t, err)
		assert.Equal(t, 4000, cfg.Width)
		assert.Equal(t, 3000, cfg.Height)
		assert.Equal(t, int64(4000*3000+20000*20000), pixels)
	})
	t.Run("SingleImage", func(t *testing.T) {
		f, err := NewMediaFile(writeTiff12Bit(t, t.TempDir(), 640, 480))
		require.NoError(t, err)
		_, pixels, err := f.headerInfo()
		require.NoError(t, err)
		assert.Equal(t, int64(640*480), pixels)
	})
	t.Run("NoHeaderReader", func(t *testing.T) {
		f, err := NewMediaFile("testdata/flash.jpg")
		require.NoError(t, err)
		_, _, err = f.headerInfo()
		assert.ErrorIs(t, err, errNoHeaderReader)
	})
}

func TestMediaFile_headerConfig(t *testing.T) {
	t.Run("Tiff", func(t *testing.T) {
		f, err := NewMediaFile(writeTiff12Bit(t, t.TempDir(), 25000, 20000))
		require.NoError(t, err)
		cfg, err := f.headerConfig()
		require.NoError(t, err)
		assert.Equal(t, 25000, cfg.Width)
		assert.Equal(t, 20000, cfg.Height)
		assert.Equal(t, 500, f.Megapixels())
	})
	t.Run("Psd", func(t *testing.T) {
		f, err := NewMediaFile(writePsd(t, t.TempDir(), 25000, 25000))
		require.NoError(t, err)
		cfg, err := f.headerConfig()
		require.NoError(t, err)
		assert.Equal(t, 25000, cfg.Width)
		assert.Equal(t, 25000, cfg.Height)
	})
	t.Run("Heic", func(t *testing.T) {
		f, err := NewMediaFile(filepath.Join(config.TestConfig().SamplesPath(), "iphone_15_pro.heic"))
		require.NoError(t, err)
		cfg, pixels, err := f.headerInfo()
		require.NoError(t, err)
		// The image spatial extents describe the coded image, before a rotation (irot) applies.
		assert.Equal(t, 4032, cfg.Width)
		assert.Equal(t, 3024, cfg.Height)
		// The primary image is a grid, so its tiles count as well.
		assert.Greater(t, pixels, int64(2*4032*3024))
		assert.Equal(t, 12, f.Megapixels())
	})
	t.Run("JpegXL", func(t *testing.T) {
		f, err := NewMediaFile(filepath.Join(config.TestConfig().SamplesPath(), "dice.jxl"))
		require.NoError(t, err)
		cfg, err := f.headerConfig()
		require.NoError(t, err)
		assert.Equal(t, 800, cfg.Width)
		assert.Equal(t, 600, cfg.Height)
	})
	t.Run("Jpeg", func(t *testing.T) {
		f, err := NewMediaFile("testdata/flash.jpg")
		require.NoError(t, err)
		_, err = f.headerConfig()
		assert.ErrorIs(t, err, errNoHeaderReader)
	})
	t.Run("Missing", func(t *testing.T) {
		f, err := NewMediaFile(writeTiff12Bit(t, t.TempDir(), 640, 480))
		require.NoError(t, err)
		require.NoError(t, os.Remove(f.FileName()))
		_, err = f.headerConfig()
		assert.Error(t, err)
	})
}

func TestMediaFile_CheckPixelBudget(t *testing.T) {
	setMaxImagePixels(t, 600000000)

	t.Run("UnsupportedTiffAboveBudget", func(t *testing.T) {
		f, err := NewMediaFile(writeTiff12Bit(t, t.TempDir(), 25000, 25000))
		require.NoError(t, err)
		assert.ErrorIs(t, f.CheckPixelBudget(), fs.ErrImageTooLarge)
	})
	t.Run("UnsupportedTiffWithinBudget", func(t *testing.T) {
		f, err := NewMediaFile(writeTiff12Bit(t, t.TempDir(), 20000, 20000))
		require.NoError(t, err)
		assert.NoError(t, f.CheckPixelBudget())
	})
	t.Run("PsdAboveBudget", func(t *testing.T) {
		f, err := NewMediaFile(writePsd(t, t.TempDir(), 25000, 25000))
		require.NoError(t, err)
		assert.ErrorIs(t, f.CheckPixelBudget(), fs.ErrImageTooLarge)
	})
	t.Run("UnreadableTiffHeader", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "broken.tif")
		require.NoError(t, os.WriteFile(fileName, []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 0, 0}, fs.ModeFile))
		f, err := NewMediaFile(fileName)
		require.NoError(t, err)
		err = f.CheckPixelBudget()
		assert.Error(t, err)
		assert.NotErrorIs(t, err, fs.ErrImageTooLarge)
	})
	t.Run("NoHeaderReader", func(t *testing.T) {
		f, err := NewMediaFile("testdata/star.avifs")
		require.NoError(t, err)
		setMaxImagePixels(t, 100)
		assert.NoError(t, f.CheckPixelBudget())
	})
	t.Run("HeicTopLevelImagesAboveBudget", func(t *testing.T) {
		f, err := NewMediaFile(writeHeic(t, t.TempDir(), [2]uint32{4000, 3000}, [2]uint32{20000, 30000}))
		require.NoError(t, err)
		err = f.CheckPixelBudget()
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.Contains(t, err.Error(), "pixels in all images")
	})
	t.Run("HeicAboveBudget", func(t *testing.T) {
		f, err := NewMediaFile(filepath.Join(config.TestConfig().SamplesPath(), "iphone_7.heic"))
		require.NoError(t, err)
		assert.NoError(t, f.CheckPixelBudget())
		setMaxImagePixels(t, 12000000)
		assert.ErrorIs(t, f.CheckPixelBudget(), fs.ErrImageTooLarge)
	})
	t.Run("AvifAboveBudget", func(t *testing.T) {
		f, err := NewMediaFile(filepath.Join(config.TestConfig().SamplesPath(), "fox.profile0.8bpc.yuv420.avif"))
		require.NoError(t, err)
		assert.NoError(t, f.CheckPixelBudget())
		setMaxImagePixels(t, 900000)
		assert.ErrorIs(t, f.CheckPixelBudget(), fs.ErrImageTooLarge)
	})
	t.Run("JpegXLAboveBudget", func(t *testing.T) {
		f, err := NewMediaFile(filepath.Join(config.TestConfig().SamplesPath(), "dice.jxl"))
		require.NoError(t, err)
		assert.NoError(t, f.CheckPixelBudget())
		setMaxImagePixels(t, 400000)
		assert.ErrorIs(t, f.CheckPixelBudget(), fs.ErrImageTooLarge)
	})
	t.Run("UnreadableHeic", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "broken.heic")
		require.NoError(t, os.WriteFile(fileName, []byte{0, 0, 0, 16, 'f', 't', 'y', 'p', 'h', 'e', 'i', 'c', 0, 0, 0, 0}, fs.ModeFile))
		f, err := NewMediaFile(fileName)
		require.NoError(t, err)
		err = f.CheckPixelBudget()
		assert.Error(t, err)
		assert.NotErrorIs(t, err, fs.ErrImageTooLarge)
	})
	t.Run("NativeAboveBudget", func(t *testing.T) {
		f, err := NewMediaFile("testdata/flash.jpg")
		require.NoError(t, err)
		setMaxImagePixels(t, 100)
		assert.ErrorIs(t, f.CheckPixelBudget(), fs.ErrImageTooLarge)
	})
	t.Run("Raw", func(t *testing.T) {
		f, err := NewMediaFile(filepath.Join(config.TestConfig().SamplesPath(), "canon_eos_6d.dng"))
		require.NoError(t, err)
		setMaxImagePixels(t, 100)
		assert.NoError(t, f.CheckPixelBudget())
	})
	t.Run("Video", func(t *testing.T) {
		f, err := NewMediaFile(filepath.Join(config.TestConfig().SamplesPath(), "gopher-video.mp4"))
		require.NoError(t, err)
		setMaxImagePixels(t, 100)
		assert.NoError(t, f.CheckPixelBudget())
	})
	t.Run("Disabled", func(t *testing.T) {
		f, err := NewMediaFile(writeTiff12Bit(t, t.TempDir(), 25000, 25000))
		require.NoError(t, err)
		setMaxImagePixels(t, 0)
		assert.NoError(t, f.CheckPixelBudget())
	})
	t.Run("BmpCompression", func(t *testing.T) {
		setMaxImagePixels(t, 0)
		for name, refused := range map[string]bool{"image.bmp": true, "image.psd": true, "vector.eps": true, "document.pdf": true, "raw.nef": false, "video.mp4": false} {
			fileName := filepath.Join(t.TempDir(), name)
			require.NoError(t, os.WriteFile(fileName, testPngBmp(t), fs.ModeFile))
			f, err := NewMediaFile(fileName)
			require.NoError(t, err)
			if refused {
				assert.ErrorIs(t, f.CheckPixelBudget(), fs.ErrBmpCompression, name)
			} else {
				assert.NoError(t, f.CheckPixelBudget(), name)
			}
		}
	})
}
