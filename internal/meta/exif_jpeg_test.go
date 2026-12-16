package meta

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	jpegstructure "github.com/dsoprea/go-jpeg-image-structure/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/fs"
)

// jpegSegmentAt returns the start and end offsets of the first segment with the given marker
// before the scan data of a JPEG file.
func jpegSegmentAt(t *testing.T, data []byte, marker byte) (start, end int) {
	t.Helper()

	for i := 2; i+4 <= len(data); {
		require.Equal(t, byte(0xff), data[i], "marker expected at %d", i)
		end = i + 2 + (int(data[i+2])<<8 | int(data[i+3]))

		if data[i+1] == marker {
			return i, end
		} else if data[i+1] == jpegstructure.MARKER_SOS {
			break
		}

		i = end
	}

	t.Fatalf("no %02x marker found", marker)
	return 0, 0
}

// assertSameAsParseFile checks that parseJpegSegments accepts and refuses the same files as
// JpegMediaParser.ParseFile and returns the same Exif block.
func assertSameAsParseFile(t *testing.T, fileName string) {
	t.Helper()

	want, wantErr := jpegstructure.NewJpegMediaParser().ParseFile(fileName)
	got, gotErr := parseJpegSegments(fileName)

	require.Equal(t, wantErr != nil, gotErr != nil, "%s: ParseFile error %v, parseJpegSegments error %v", fileName, wantErr, gotErr)

	if wantErr != nil {
		return
	}

	_, wantExif, wantExifErr := want.(*jpegstructure.SegmentList).Exif()
	_, gotExif, gotExifErr := got.Exif()

	assert.Equal(t, wantExifErr != nil, gotExifErr != nil, fileName)
	assert.Equal(t, wantExif, gotExif, fileName)
}

func TestParseJpegSegments(t *testing.T) {
	t.Run("Testdata", func(t *testing.T) {
		files, err := filepath.Glob("testdata/*.[jJ][pP][gG]")
		require.NoError(t, err)
		require.NotEmpty(t, files)

		for _, fileName := range files {
			assertSameAsParseFile(t, fileName)
		}
	})
	t.Run("ExifFound", func(t *testing.T) {
		sl, err := parseJpegSegments("testdata/photoshop.jpg")
		require.NoError(t, err)
		_, rawExif, err := sl.Exif()
		require.NoError(t, err)
		assert.NotEmpty(t, rawExif)
	})
	t.Run("NotFound", func(t *testing.T) {
		_, err := parseJpegSegments("testdata/not-found.jpg")
		assert.Error(t, err)
	})

	src, err := os.ReadFile("testdata/photoshop.jpg")
	require.NoError(t, err)
	sos, scan := jpegSegmentAt(t, src, jpegstructure.MARKER_SOS)
	app1, app1End := jpegSegmentAt(t, src, jpegstructure.MARKER_APP1)
	dir := t.TempDir()

	noEOI := func(b []byte) []byte { return bytes.ReplaceAll(b, jpegEOI, []byte{0, 0}) }
	concat := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

	small, err := os.ReadFile("testdata/gps_zero_denominator.jpg")
	require.NoError(t, err)
	require.Less(t, len(small), jpegReadChunk)

	// A comment segment of the maximum length and fill bytes, so that a segment exceeds one read.
	largeSegment := concat([]byte{0xff, 0xfe, 0xff, 0xff}, bytes.Repeat([]byte{'x'}, 0xffff-2), bytes.Repeat([]byte{0xff}, 70000))

	shapes := map[string][]byte{
		"SmallWithTrailingData": concat(small, noEOI(bytes.Repeat([]byte{0xff, 0x01, 0xd9}, 1000))),
		"LargeSegment":          concat(src[:app1], largeSegment, src[app1:]),
		"EndsInSegment":         src[:app1+20],
		"Empty":                 {},
		"StartOfImageOnly":      src[:2],
		"NotJpeg":               []byte("not a jpeg file"),
		"HeaderOnly":            src[:sos],
		"HeaderAndEOI":          concat(src[:sos], jpegEOI),
		"EndsAtSOSMarker":       src[:sos+2],
		"EndsAfterSOS":          src[:scan],
		"EndsInScanData":        src[:scan+1],
		"Truncated":             src[:len(src)/2],
		"TrailingData":          concat(src, noEOI(bytes.Repeat([]byte{0xff, 0x01, 0xd9}, 50000))),
		"TrailingWithoutEOI":    concat(noEOI(src), make([]byte, 3*jpegReadChunk)),
		"EOIBeforeLongTail":     concat(src, make([]byte, 3*jpegReadChunk)),
		"ExifAfterScan":         concat(src[:app1], src[app1End:scan], src[app1:app1End], src[scan:]),
	}

	for name, data := range shapes {
		t.Run(name, func(t *testing.T) {
			fileName := filepath.Join(dir, name+".jpg")
			require.NoError(t, os.WriteFile(fileName, data, 0o600))
			assertSameAsParseFile(t, fileName)
		})
	}

	t.Run("SegmentLimit", func(t *testing.T) {
		tem := []byte{0xff, 0x01}
		fileName := filepath.Join(dir, "segment-limit.jpg")
		require.NoError(t, os.WriteFile(fileName, concat(src[:2], bytes.Repeat(tem, jpegMaxSegments-100), src[2:]), 0o600))
		sl, err := parseJpegSegments(fileName)
		require.NoError(t, err)
		_, rawExif, err := sl.Exif()
		require.NoError(t, err)
		assert.NotEmpty(t, rawExif)

		fileName = filepath.Join(dir, "too-many-segments.jpg")
		require.NoError(t, os.WriteFile(fileName, concat(src[:2], bytes.Repeat(tem, jpegMaxSegments), src[2:]), 0o600))
		sl, err = parseJpegSegments(fileName)
		assert.ErrorContains(t, err, errJpegSegments.Error())
		assert.Len(t, sl.Segments(), jpegMaxSegments+1)
	})
	t.Run("TooLarge", func(t *testing.T) {
		maxBytes := ExifMaxFileBytes
		t.Cleanup(func() { ExifMaxFileBytes = maxBytes })
		ExifMaxFileBytes = int64(len(src)) - 1
		_, err := parseJpegSegments("testdata/photoshop.jpg")
		assert.True(t, errors.Is(err, ErrExifFileTooLarge), "%v", err)
	})
	t.Run("UnboundedScanData", func(t *testing.T) {
		fileName := filepath.Join(dir, "unbounded.jpg")
		require.NoError(t, os.WriteFile(fileName, concat(src[:scan], make([]byte, 3*jpegReadChunk)), 0o600))
		_, err := parseJpegSegments(fileName)
		assert.True(t, errors.Is(err, errJpegUnbounded), "%v", err)
	})
	t.Run("ScanDataNotBuffered", func(t *testing.T) {
		const scanBytes = 8 << 20

		// The second file has trailing data after its EOI marker, so the scan data is searched in chunks.
		for i, tail := range [][]byte{nil, make([]byte, 2*jpegReadChunk)} {
			fileName := filepath.Join(dir, fmt.Sprintf("large-scan-%d.jpg", i))
			require.NoError(t, os.WriteFile(fileName, concat(src[:scan], make([]byte, scanBytes), jpegEOI, tail), 0o600))

			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			rawExif, err := RawExif(fileName, fs.ImageJpeg, false)
			runtime.ReadMemStats(&after)

			require.NoError(t, err)
			assert.NotEmpty(t, rawExif)
			assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(scanBytes/8))
		}
	})
}

// countingReaderAt counts the bytes read from a byte slice.
type countingReaderAt struct {
	*bytes.Reader
	read int
}

// ReadAt implements io.ReaderAt.
func (r *countingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	n, err := r.Reader.ReadAt(p, off)
	r.read += n
	return n, err
}

// failingReaderAt returns an error for every read.
type failingReaderAt struct{}

// ReadAt implements io.ReaderAt.
func (failingReaderAt) ReadAt([]byte, int64) (int, error) {
	return 0, errors.New("read failed")
}

func TestJpegScanDataEnds(t *testing.T) {
	check := func(data []byte, offset int64) (bool, error) {
		return jpegScanDataEnds(bytes.NewReader(data), offset, int64(len(data)))
	}

	t.Run("EmptyRange", func(t *testing.T) {
		ok, err := check([]byte{1, 2, 3}, 3)
		assert.NoError(t, err)
		assert.True(t, ok)
	})
	t.Run("EOIAtEnd", func(t *testing.T) {
		data := append(make([]byte, 5*jpegReadChunk), jpegEOI...)
		r := &countingReaderAt{Reader: bytes.NewReader(data)}
		ok, err := jpegScanDataEnds(r, 10, int64(len(data)))
		assert.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, jpegReadChunk, r.read)
	})
	t.Run("EOIBeforeTail", func(t *testing.T) {
		data := append(append(make([]byte, jpegReadChunk), jpegEOI...), make([]byte, 3*jpegReadChunk)...)
		ok, err := check(data, 10)
		assert.NoError(t, err)
		assert.True(t, ok)
	})
	t.Run("EOIAcrossChunks", func(t *testing.T) {
		data := make([]byte, 4*jpegReadChunk)
		data[jpegReadChunk-1], data[jpegReadChunk] = 0xff, jpegstructure.MARKER_EOI
		ok, err := check(data, 0)
		assert.NoError(t, err)
		assert.True(t, ok)
	})
	t.Run("EOIAtOffset", func(t *testing.T) {
		data := append(append(make([]byte, 100), jpegEOI...), make([]byte, 100)...)
		ok, err := check(data, 100)
		assert.NoError(t, err)
		assert.True(t, ok)
	})
	t.Run("EOIBeforeOffset", func(t *testing.T) {
		data := append(append(make([]byte, jpegReadChunk), jpegEOI...), make([]byte, jpegReadChunk/2)...)
		ok, err := check(data, jpegReadChunk+1)
		assert.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("NoEOI", func(t *testing.T) {
		data := bytes.Repeat([]byte{0xff, 0x00, 0xd9}, 2*jpegReadChunk)
		ok, err := check(data, 0)
		assert.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("ReadError", func(t *testing.T) {
		ok, err := jpegScanDataEnds(failingReaderAt{}, 0, 10)
		assert.Error(t, err)
		assert.False(t, ok)
	})
	t.Run("TailReadError", func(t *testing.T) {
		ok, err := jpegScanDataEnds(failingReaderAt{}, 0, 4*jpegReadChunk)
		assert.Error(t, err)
		assert.False(t, ok)
	})
}

func TestJpegSegmentCounter_HandleSegment(t *testing.T) {
	t.Run("WithinLimit", func(t *testing.T) {
		c := &jpegSegmentCounter{}
		for i := 0; i < jpegMaxSegments; i++ {
			require.NoError(t, c.HandleSegment(0x01, "TEM", i, false))
		}
	})
	t.Run("AboveLimit", func(t *testing.T) {
		c := &jpegSegmentCounter{count: jpegMaxSegments}
		assert.ErrorIs(t, c.HandleSegment(0x01, "TEM", jpegMaxSegments, false), errJpegSegments)
	})
}

func TestJpegGrowBuffer(t *testing.T) {
	t.Run("Doubles", func(t *testing.T) {
		buf := jpegGrowBuffer(make([]byte, jpegReadChunk), 8*jpegReadChunk)
		assert.Len(t, buf, jpegReadChunk)
		assert.GreaterOrEqual(t, cap(buf), 2*jpegReadChunk)
		assert.Less(t, cap(buf), 3*jpegReadChunk)
	})
	t.Run("FileSize", func(t *testing.T) {
		// slices.Grow may round up to a size class, so the bound allows for it.
		buf := jpegGrowBuffer(make([]byte, jpegReadChunk), jpegReadChunk+100)
		assert.GreaterOrEqual(t, cap(buf), jpegReadChunk+100)
		assert.Less(t, cap(buf), jpegReadChunk+jpegReadChunk/2)
	})
	t.Run("AtLeastOneByte", func(t *testing.T) {
		buf := jpegGrowBuffer(make([]byte, jpegReadChunk), jpegReadChunk)
		assert.Greater(t, cap(buf), jpegReadChunk)
	})
}
