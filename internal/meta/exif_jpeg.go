package meta

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	jpegstructure "github.com/dsoprea/go-jpeg-image-structure/v2"
)

// jpegReadChunk is the number of bytes read at a time while splitting JPEG segments.
const jpegReadChunk = 64 << 10

// errJpegEmpty is returned for a JPEG file without content.
var errJpegEmpty = errors.New("file is empty")

// errJpegUnbounded is returned when the scan data of a JPEG file ends without an EOI marker.
var errJpegUnbounded = errors.New("scan-data is unbounded; EOI not encountered before EOF")

// errJpegSegments is returned when a JPEG file has more than jpegMaxSegments segments.
var errJpegSegments = errors.New("too many segments")

// jpegEOI is the end-of-image marker.
var jpegEOI = []byte{0xff, jpegstructure.MARKER_EOI}

// jpegMaxSegments limits the number of segments read from one file. Common files have no more than
// a few hundred before their first scan, and each segment adds a fixed amount of memory.
const jpegMaxSegments = 1 << 16

// jpegSegmentCounter is a splitter visitor that stops the split after jpegMaxSegments segments.
type jpegSegmentCounter struct {
	count int
}

var _ jpegstructure.SegmentVisitor = (*jpegSegmentCounter)(nil)

// HandleSegment implements jpegstructure.SegmentVisitor.
func (c *jpegSegmentCounter) HandleSegment(byte, string, int, bool) error {
	if c.count++; c.count > jpegMaxSegments {
		return errJpegSegments
	}

	return nil
}

// parseJpegSegments returns the segments of a JPEG file up to its first scan, without
// buffering the compressed image data. The splitter merges everything from the first scan
// up to the next EOI marker into one block, so no segment the Exif lookup uses follows it.
// Files are refused where JpegMediaParser.ParseFile refuses them, and above the segment limit.
func parseJpegSegments(fileName string) (sl *jpegstructure.SegmentList, err error) {
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("%v", e)
		}
	}()

	f, err := os.Open(fileName) //nolint:gosec // callers pass the path of a media file to be indexed
	if err != nil {
		return nil, err
	}

	defer f.Close()

	stat, err := f.Stat()

	switch {
	case err != nil:
		return nil, err
	case stat.Size() == 0:
		return nil, errJpegEmpty
	case stat.Size() > ExifMaxFileBytes:
		return nil, ErrExifFileTooLarge
	}

	js := jpegstructure.NewJpegSplitter(&jpegSegmentCounter{})
	buf := make([]byte, 0, jpegReadChunk)

	var offset int64
	var atEOF bool

	for {
		if len(buf) > 0 || atEOF {
			advance, _, splitErr := js.Split(buf, atEOF)

			if errors.Is(splitErr, io.EOF) {
				// The splitter stops at the EOI marker and ignores trailing data.
				return js.Segments(), nil
			} else if splitErr != nil {
				return js.Segments(), splitErr
			}

			if advance > 0 {
				buf = append(buf[:0], buf[advance:]...)
				offset += int64(advance)
			}

			if js.MarkerId() == jpegstructure.MARKER_SOS {
				if ok, scanErr := jpegScanDataEnds(f, offset, stat.Size()); scanErr != nil {
					return js.Segments(), scanErr
				} else if !ok {
					return js.Segments(), errJpegUnbounded
				}

				return js.Segments(), nil
			}
		}

		if atEOF {
			return js.Segments(), nil
		}

		if len(buf) == cap(buf) {
			buf = jpegGrowBuffer(buf, stat.Size())
		}

		n, readErr := f.Read(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]

		if errors.Is(readErr, io.EOF) {
			atEOF = true
		} else if readErr != nil {
			return js.Segments(), readErr
		}
	}
}

// jpegGrowBuffer doubles the capacity of a full buffer when a segment does not fit, but not past
// the file size, and by at least one byte.
func jpegGrowBuffer(buf []byte, size int64) []byte {
	return slices.Grow(buf, int(max(min(int64(cap(buf)), size-int64(len(buf))), 1)))
}

// jpegScanDataEnds reports whether the scan data from offset to the end of the file is
// empty or contains an EOI marker, checking the last chunk first and then the whole range.
func jpegScanDataEnds(f io.ReaderAt, offset, size int64) (bool, error) {
	if offset >= size {
		return true, nil
	}

	buf := make([]byte, jpegReadChunk)

	if tail := size - int64(len(buf)); tail >= offset {
		if n, err := f.ReadAt(buf, tail); err != nil && !errors.Is(err, io.EOF) {
			return false, err
		} else if bytes.Contains(buf[:n], jpegEOI) {
			return true, nil
		}
	}

	// Keep the last byte of each chunk, since a marker may span two chunks.
	var carry int

	for pos := offset; ; {
		n, err := f.ReadAt(buf[carry:], pos)

		switch {
		case bytes.Contains(buf[:carry+n], jpegEOI):
			return true, nil
		case errors.Is(err, io.EOF), err == nil && n == 0:
			return false, nil
		case err != nil:
			return false, err
		}

		pos += int64(n)
		buf[0] = buf[carry+n-1]
		carry = 1
	}
}
