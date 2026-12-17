package fs

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Record signatures and lengths of the ZIP format, as archive/zip reads them.
const (
	zipDirHeaderSig = 0x02014b50
	zipDirHeaderLen = 46
	zipDirEndSig    = 0x06054b50
	zipDirEndLen    = 22
	zipDir64LocSig  = 0x07064b50
	zipDir64LocLen  = 20
	zipDir64EndSig  = 0x06064b50
	zipDir64EndLen  = 56
	zipDirEndSearch = 65 * 1024
)

// ErrZipEntryLimit is returned when an archive has more entries than Unzip extracts.
var ErrZipEntryLimit = errors.New("zip entry limit exceeded")

// zipEntryLimitError returns ErrZipEntryLimit with the limit.
func zipEntryLimitError(limit int) error {
	return fmt.Errorf("%w (%d)", ErrZipEntryLimit, limit)
}

// checkZipEntries returns ErrZipEntryLimit if the central directory of an archive declares or holds more than
// limit entries. It finds the directory and counts its records as archive/zip does, without keeping them.
func checkZipEntries(r io.ReaderAt, size int64, limit int) error {
	if limit <= 0 {
		return nil
	}

	exceeded := zipEntryLimitError(limit)
	records, offsets := zipDirectory(r, size)

	if records > uint64(limit) { //nolint:gosec // limit is positive
		return exceeded
	}

	for _, offset := range offsets {
		if zipDirRecords(r, offset, size, limit) > limit {
			return exceeded
		}
	}

	return nil
}

// zipDirRecords counts the central directory records from offset up to the first invalid one, as archive/zip
// reads them, and stops counting above limit.
func zipDirRecords(r io.ReaderAt, offset, size int64, limit int) (n int) {
	buf := bufio.NewReader(io.NewSectionReader(r, offset, size-offset))
	header := make([]byte, zipDirHeaderLen)

	for ; n <= limit; n++ {
		if _, err := io.ReadFull(buf, header); err != nil || binary.LittleEndian.Uint32(header) != zipDirHeaderSig {
			return n
		}

		skip := int(binary.LittleEndian.Uint16(header[28:])) + int(binary.LittleEndian.Uint16(header[30:])) +
			int(binary.LittleEndian.Uint16(header[32:]))

		if _, err := buf.Discard(skip); err != nil {
			return n
		}
	}

	return n
}

// zipDirectory returns the declared number of entries and the offsets at which archive/zip may read the central
// directory of an archive: one, or two if it may use a base offset of 0, and none if it finds no directory.
func zipDirectory(r io.ReaderAt, size int64) (records uint64, offsets []int64) {
	var buf []byte
	var endOffset int64

	for i, n := range []int64{1024, zipDirEndSearch} {
		n = min(n, size)
		buf = make([]byte, n)

		if _, err := r.ReadAt(buf, size-n); err != nil && !errors.Is(err, io.EOF) {
			return 0, nil
		}

		if p := zipDirEndIndex(buf); p >= 0 {
			buf, endOffset = buf[p:], size-n+int64(p)
			break
		} else if i == 1 || n == size {
			return 0, nil
		}
	}

	records = uint64(binary.LittleEndian.Uint16(buf[10:]))
	dirSize := uint64(binary.LittleEndian.Uint32(buf[12:]))
	dirOffset := uint64(binary.LittleEndian.Uint32(buf[16:]))

	if records == 0xffff || dirSize == 0xffffffff || dirOffset == 0xffffffff {
		loc := make([]byte, zipDir64LocLen)

		if locOffset := endOffset - zipDir64LocLen; locOffset < 0 {
			// Not a zip64 file.
		} else if _, err := r.ReadAt(loc, locOffset); err != nil {
			return 0, nil
		} else if end64 := int64(binary.LittleEndian.Uint64(loc[8:])); end64 >= 0 && //nolint:gosec // a negative offset is ignored, as archive/zip does
			binary.LittleEndian.Uint32(loc) == zipDir64LocSig && binary.LittleEndian.Uint32(loc[4:]) == 0 &&
			binary.LittleEndian.Uint32(loc[16:]) == 1 {
			end := make([]byte, zipDir64EndLen)
			endOffset = end64

			if _, err = r.ReadAt(end, endOffset); err != nil || binary.LittleEndian.Uint32(end) != zipDir64EndSig {
				return 0, nil
			}

			records = binary.LittleEndian.Uint64(end[32:])
			dirSize = binary.LittleEndian.Uint64(end[40:])
			dirOffset = binary.LittleEndian.Uint64(end[48:])
		}
	}

	if dirSize > 1<<63-1 || dirOffset > 1<<63-1 {
		return 0, nil
	}

	base := endOffset - int64(dirSize) - int64(dirOffset) //nolint:gosec // bounded above

	if offset := base + int64(dirOffset); offset < 0 || offset >= size { //nolint:gosec // bounded above
		return 0, nil
	} else if base > 0 {
		// archive/zip uses a base offset of 0 instead if it finds a valid record there.
		return records, []int64{offset, int64(dirOffset)} //nolint:gosec // bounded above
	} else {
		return records, []int64{offset}
	}
}

// zipDirEndIndex returns the index of the last end of central directory record in b whose comment fits in b,
// or -1 if the last one found does not fit or there is none.
func zipDirEndIndex(b []byte) int {
	for i := len(b) - zipDirEndLen; i >= 0; i-- {
		if binary.LittleEndian.Uint32(b[i:]) == zipDirEndSig {
			if n := int(binary.LittleEndian.Uint16(b[i+zipDirEndLen-2:])); n+zipDirEndLen+i > len(b) {
				return -1
			}

			return i
		}
	}

	return -1
}
