package meta

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	pngstructure "github.com/dsoprea/go-png-image-structure/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pngChunk returns a PNG chunk of the given type and data with its CRC.
func pngChunk(chunkType string, data []byte) []byte {
	b := make([]byte, 8, 12+len(data))
	binary.BigEndian.PutUint32(b, uint32(len(data))) //nolint:gosec // test data
	copy(b[4:], chunkType)
	b = append(b, data...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:]))
}

// pngChunks splits a PNG file into its signature and chunks.
func pngChunks(t *testing.T, data []byte) [][]byte {
	t.Helper()
	result := [][]byte{data[:8]}
	for i := 8; i+12 <= len(data); {
		n := 12 + int(binary.BigEndian.Uint32(data[i:]))
		result = append(result, data[i:i+n])
		i += n
	}
	return result
}

// assertSamePngExif verifies that parsePngExif accepts and refuses a file as PngMediaParser.ParseFile does,
// and returns the same Exif block.
func assertSamePngExif(t *testing.T, fileName string) {
	t.Helper()

	want, wantErr := pngstructure.NewPngMediaParser().ParseFile(fileName)
	got, gotErr := parsePngExif(fileName)

	require.Equal(t, wantErr == nil, gotErr == nil, "parse: want %v, got %v", wantErr, gotErr)

	if wantErr != nil {
		return
	}

	_, wantExif, wantErr := want.(*pngstructure.ChunkSlice).Exif()
	_, gotExif, gotErr := got.Exif()

	assert.Equal(t, wantErr == nil, gotErr == nil, "exif: want %v, got %v", wantErr, gotErr)
	assert.Equal(t, wantExif, gotExif)
}

func TestParsePngExif(t *testing.T) {
	src, err := os.ReadFile("testdata/screenshot.png")
	require.NoError(t, err)

	chunks := pngChunks(t, src)
	signature, rest := chunks[0], chunks[1:]
	var exifData []byte
	var withoutExif [][]byte

	for _, c := range rest {
		if string(c[4:8]) == pngstructure.EXifChunkType {
			exifData = c[8 : len(c)-4]
		} else {
			withoutExif = append(withoutExif, c)
		}
	}

	require.NotEmpty(t, exifData, "the test file must hold an eXIf chunk")

	concat := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	join := func(cs [][]byte) []byte { return bytes.Join(cs, nil) }
	header, body := join(withoutExif[:1]), join(withoutExif[1:])
	exif := pngChunk(pngstructure.EXifChunkType, exifData)

	badCrc := func(b []byte) []byte {
		c := bytes.Clone(b)
		c[len(c)-1] ^= 0xff
		return c
	}

	idat := 0
	for i, c := range withoutExif {
		if string(c[4:8]) == "IDAT" {
			idat = i
		}
	}

	shapes := map[string][]byte{
		"Original":          src,
		"FirstChunkNotIhdr": concat(signature, body, exif, header),
		"ExifAfterImage":    concat(signature, header, join(withoutExif[1:len(withoutExif)-1]), exif, withoutExif[len(withoutExif)-1]),
		"EmptyExifFirst":    concat(signature, header, pngChunk(pngstructure.EXifChunkType, nil), exif, body),
		"ExifHugeLength":    concat(signature, header, []byte{0x7f, 0xff, 0xff, 0xff, 'e', 'X', 'I', 'f'}, body),
		"NoExif":            concat(signature, header, body),
		"TwoExif":           concat(signature, header, exif, pngChunk(pngstructure.EXifChunkType, []byte("other")), body),
		"ExifBadCrc":        concat(signature, header, badCrc(exif), body),
		"ImageBadCrc":       concat(signature, header, exif, join(withoutExif[1:idat]), badCrc(withoutExif[idat]), join(withoutExif[idat+1:])),
		"Truncated":         src[:len(src)/2],
		"TruncatedExif":     concat(signature, header, exif[:len(exif)-6]),
		"TrailingData":      concat(src, []byte{1, 2, 3}),
		"HugeLength":        concat(signature, header, exif, []byte{0x7f, 0xff, 0xff, 0xff, 'z', 'z', 'z', 'z'}, body),
		"SignatureOnly":     signature,
		"Short":             src[:5],
		"Empty":             {},
		"NotPng":            []byte("not a png file at all"),
		"LargeImageData":    concat(signature, header, exif, pngChunk("IDAT", bytes.Repeat([]byte{1}, 3*pngReadBuffer)), join(withoutExif[idat+1:])),
	}

	dir := t.TempDir()

	for name, data := range shapes {
		t.Run(name, func(t *testing.T) {
			fileName := filepath.Join(dir, name+".png")
			require.NoError(t, os.WriteFile(fileName, data, 0o600))
			assertSamePngExif(t, fileName)
		})
	}

	t.Run("Testdata", func(t *testing.T) {
		files, globErr := filepath.Glob("testdata/*.png")
		require.NoError(t, globErr)
		require.NotEmpty(t, files)

		for _, fileName := range files {
			assertSamePngExif(t, fileName)
		}
	})
	t.Run("Missing", func(t *testing.T) {
		_, err := parsePngExif(filepath.Join(dir, "missing.png"))
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("TooLarge", func(t *testing.T) {
		maxBytes := ExifMaxFileBytes
		t.Cleanup(func() { ExifMaxFileBytes = maxBytes })
		ExifMaxFileBytes = int64(len(src)) - 1
		_, err := parsePngExif(filepath.Join(dir, "Original.png"))
		assert.ErrorIs(t, err, ErrExifFileTooLarge)
	})
	t.Run("DeclaredLengthNotAllocated", func(t *testing.T) {
		// An eXIf chunk longer than the rest of the file is read without allocating its declared length.
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := parsePngExif(filepath.Join(dir, "ExifHugeLength.png"))
		runtime.ReadMemStats(&after)
		require.NoError(t, err)
		assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(1<<20))
	})
}
