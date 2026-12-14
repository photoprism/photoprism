package fs

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeTiff writes a TIFF file whose first IFD has the given tags.
func writeTiff(t *testing.T, fileName string, order binary.AppendByteOrder, bigTiff bool, tags ...uint16) {
	t.Helper()

	var b []byte

	switch {
	case order == binary.AppendByteOrder(binary.LittleEndian):
		b = append(b, 'I', 'I')
	default:
		b = append(b, 'M', 'M')
	}

	if bigTiff {
		b = order.AppendUint16(b, 43)
		b = order.AppendUint16(b, 8)
		b = order.AppendUint16(b, 0)
		b = order.AppendUint64(b, 16)
		b = order.AppendUint64(b, uint64(len(tags)))
		for _, tag := range tags {
			b = order.AppendUint16(b, tag)
			b = append(b, make([]byte, 18)...)
		}
		b = order.AppendUint64(b, 0)
	} else {
		b = order.AppendUint16(b, 42)
		b = order.AppendUint32(b, 8)
		b = order.AppendUint16(b, uint16(len(tags))) //nolint:gosec // test input
		for _, tag := range tags {
			b = order.AppendUint16(b, tag)
			b = append(b, make([]byte, 10)...)
		}
		b = order.AppendUint32(b, 0)
	}

	require.NoError(t, os.WriteFile(fileName, b, ModeFile))
}

func TestCheckRawFile(t *testing.T) {
	dir := t.TempDir()

	t.Run("Dng", func(t *testing.T) {
		assert.NoError(t, CheckRawFile(filepath.Join("..", "..", "assets", "samples", "canon_eos_6d.dng")))
	})
	t.Run("DngTags", func(t *testing.T) {
		for name, order := range map[string]binary.AppendByteOrder{"le.dng": binary.LittleEndian, "be.dng": binary.BigEndian} {
			fileName := filepath.Join(dir, name)
			writeTiff(t, fileName, order, false, 0x0100, dngVersionTag)
			assert.NoError(t, CheckRawFile(fileName), name)
		}
	})
	t.Run("BigTiffDng", func(t *testing.T) {
		fileName := filepath.Join(dir, "big.dng")
		writeTiff(t, fileName, binary.LittleEndian, true, dngVersionTag)
		assert.NoError(t, CheckRawFile(fileName))
	})
	t.Run("TiffNamedDng", func(t *testing.T) {
		fileName := filepath.Join(dir, "tiff.dng")
		writeTiff(t, fileName, binary.LittleEndian, false, 0x0100, 0x0101)
		assert.ErrorIs(t, CheckRawFile(fileName), ErrRawContent)
	})
	t.Run("TextNamedDng", func(t *testing.T) {
		fileName := filepath.Join(dir, "text.dng")
		require.NoError(t, os.WriteFile(fileName, []byte("not a raw file\n"), ModeFile))
		assert.ErrorIs(t, CheckRawFile(fileName), ErrRawContent)
	})
	t.Run("JpegNamedDng", func(t *testing.T) {
		assert.ErrorIs(t, CheckRawFile(copyNamed(t, filepath.Join("testdata", "directory", "example.jpg"), filepath.Join(dir, "jpeg.dng"))), ErrRawContent)
	})
	t.Run("TruncatedDng", func(t *testing.T) {
		fileName := filepath.Join(dir, "short.dng")
		require.NoError(t, os.WriteFile(fileName, []byte("II*\x00\xff\xff\x00\x00"), ModeFile))
		assert.ErrorIs(t, CheckRawFile(fileName), ErrRawContent)
	})
	t.Run("BigEndianBigTiffDng", func(t *testing.T) {
		fileName := filepath.Join(dir, "big-be.dng")
		writeTiff(t, fileName, binary.BigEndian, true, 0x0100, dngVersionTag)
		assert.NoError(t, CheckRawFile(fileName))
	})
	t.Run("HugeCount", func(t *testing.T) {
		fileName := filepath.Join(dir, "huge.dng")
		b := []byte("II+\x00\x08\x00\x00\x00\x10\x00\x00\x00\x00\x00\x00\x00")
		b = binary.LittleEndian.AppendUint64(b, 1<<63)
		require.NoError(t, os.WriteFile(fileName, b, ModeFile))
		assert.ErrorIs(t, CheckRawFile(fileName), ErrRawContent)
	})
	t.Run("OffsetPastEnd", func(t *testing.T) {
		fileName := filepath.Join(dir, "past.dng")
		require.NoError(t, os.WriteFile(fileName, []byte("II*\x00\x00\x00\x01\x00padding-bytes"), ModeFile))
		assert.ErrorIs(t, CheckRawFile(fileName), ErrRawContent)
	})
	t.Run("TextNamedCr2", func(t *testing.T) {
		fileName := filepath.Join(dir, "text.cr2")
		require.NoError(t, os.WriteFile(fileName, []byte("not a raw file\n"), ModeFile))
		assert.ErrorIs(t, CheckRawFile(fileName), ErrRawContent)
	})
	t.Run("TextTypesNamedNef", func(t *testing.T) {
		// Formats the detector derives from plain text are text as well.
		for name, data := range map[string]string{
			"json.nef": `{"a": 1}`,
			"ppm.nef":  "P3\n1 1\n255\n0 0 0\n",
			"kml.nef":  `<?xml version="1.0"?><kml xmlns="http://www.opengis.net/kml/2.2"></kml>`,
			"svg.nef":  `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>`,
		} {
			fileName := filepath.Join(dir, name)
			require.NoError(t, os.WriteFile(fileName, []byte(data), ModeFile))
			assert.ErrorIs(t, CheckRawFile(fileName), ErrRawContent, name)
		}
	})
	t.Run("BinaryNamedNef", func(t *testing.T) {
		fileName := filepath.Join(dir, "binary.nef")
		require.NoError(t, os.WriteFile(fileName, []byte("\x00not text"), ModeFile))
		assert.NoError(t, CheckRawFile(fileName))
	})
	t.Run("TiffNamedCr2", func(t *testing.T) {
		fileName := filepath.Join(dir, "tiff.cr2")
		writeTiff(t, fileName, binary.LittleEndian, false, 0x0100)
		assert.NoError(t, CheckRawFile(fileName))
	})
	t.Run("Missing", func(t *testing.T) {
		err := CheckRawFile(filepath.Join(dir, "missing.dng"))
		assert.ErrorIs(t, err, os.ErrNotExist)
		assert.NotErrorIs(t, err, ErrRawContent)
	})
}

// copyNamed copies a file to a new name and returns it.
func copyNamed(t *testing.T, src, dst string) string {
	t.Helper()
	require.NoError(t, Copy(src, dst, false))
	return dst
}

func TestHasDngVersion(t *testing.T) {
	dir := t.TempDir()

	// hasDngVersion opens a file and reports whether it has the DNGVersion tag.
	hasDngVersion := func(fileName string) bool {
		f, err := os.Open(fileName) //nolint:gosec // test file
		require.NoError(t, err)
		defer f.Close()
		return hasDngVersion(f)
	}

	t.Run("Found", func(t *testing.T) {
		fileName := filepath.Join(dir, "found.dng")
		writeTiff(t, fileName, binary.BigEndian, false, 0x0100, 0x0101, dngVersionTag)
		assert.True(t, hasDngVersion(fileName))
	})
	t.Run("NotFound", func(t *testing.T) {
		fileName := filepath.Join(dir, "missing-tag.dng")
		writeTiff(t, fileName, binary.BigEndian, true, 0x0100)
		assert.False(t, hasDngVersion(fileName))
	})
	t.Run("NoTiff", func(t *testing.T) {
		assert.False(t, hasDngVersion(filepath.Join("testdata", "directory", "example.jpg")))
	})
}

func TestCheckRawContent(t *testing.T) {
	t.Run("Text", func(t *testing.T) {
		assert.ErrorIs(t, CheckRawContent("a.nef", "text/plain; charset=utf-8"), ErrRawContent)
		assert.ErrorIs(t, CheckRawContent("a.nef", "application/json"), ErrRawContent)
		assert.ErrorIs(t, CheckRawContent("a.cr2", "image/x-portable-pixmap"), ErrRawContent)
	})
	t.Run("Binary", func(t *testing.T) {
		assert.NoError(t, CheckRawContent("a.nef", "image/tiff"))
		assert.NoError(t, CheckRawContent("a.raw", "image/jpeg"))
		assert.NoError(t, CheckRawContent("a.nef", "application/octet-stream"))
		assert.NoError(t, CheckRawContent("a.nef", ""))
	})
	t.Run("Dng", func(t *testing.T) {
		// A DNG is checked by content, whatever its media type.
		assert.NoError(t, CheckRawContent(filepath.Join("..", "..", "assets", "samples", "canon_eos_6d.dng"), "text/plain"))
		assert.ErrorIs(t, CheckRawContent(filepath.Join(t.TempDir(), "tiff.dng"), "image/dng"), os.ErrNotExist)
	})
}

func TestIsTextType(t *testing.T) {
	t.Run("Text", func(t *testing.T) {
		for _, mimeType := range []string{"text/plain", "text/html", "application/json", "application/rss+xml", "image/svg+xml", "image/x-portable-bitmap", "text/plain; charset=utf-8"} {
			assert.True(t, isTextType(mimeType), mimeType)
		}
	})
	t.Run("Other", func(t *testing.T) {
		for _, mimeType := range []string{"", "application/octet-stream", "image/tiff", "image/jpeg", "image/x-canon-cr2", "unknown/type"} {
			assert.False(t, isTextType(mimeType), mimeType)
		}
	})
}
