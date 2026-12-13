package photoprism

import (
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
	maxPixels := fs.MaxImagePixels
	t.Cleanup(func() { fs.MaxImagePixels = maxPixels })
	fs.MaxImagePixels = 600000000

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
		f, err := NewMediaFile(filepath.Join(config.TestConfig().SamplesPath(), "iphone_7.heic"))
		require.NoError(t, err)
		fs.MaxImagePixels = 100
		assert.NoError(t, f.CheckPixelBudget())
		fs.MaxImagePixels = 600000000
	})
	t.Run("NativeAboveBudget", func(t *testing.T) {
		f, err := NewMediaFile("testdata/flash.jpg")
		require.NoError(t, err)
		fs.MaxImagePixels = 100
		assert.ErrorIs(t, f.CheckPixelBudget(), fs.ErrImageTooLarge)
		fs.MaxImagePixels = 600000000
	})
	t.Run("Raw", func(t *testing.T) {
		f, err := NewMediaFile(filepath.Join(config.TestConfig().SamplesPath(), "canon_eos_6d.dng"))
		require.NoError(t, err)
		fs.MaxImagePixels = 100
		assert.NoError(t, f.CheckPixelBudget())
		fs.MaxImagePixels = 600000000
	})
	t.Run("Video", func(t *testing.T) {
		f, err := NewMediaFile(filepath.Join(config.TestConfig().SamplesPath(), "gopher-video.mp4"))
		require.NoError(t, err)
		fs.MaxImagePixels = 100
		assert.NoError(t, f.CheckPixelBudget())
		fs.MaxImagePixels = 600000000
	})
	t.Run("Disabled", func(t *testing.T) {
		f, err := NewMediaFile(writeTiff12Bit(t, t.TempDir(), 25000, 25000))
		require.NoError(t, err)
		fs.MaxImagePixels = 0
		assert.NoError(t, f.CheckPixelBudget())
		fs.MaxImagePixels = 600000000
	})
}
