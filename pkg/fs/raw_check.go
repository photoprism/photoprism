package fs

import (
	"encoding/binary"
	"errors"
	"io"
	"os"

	"github.com/gabriel-vasile/mimetype"

	"github.com/photoprism/photoprism/pkg/http/header"
)

// ErrRawContent is returned when the content of a RAW file does not match its extension.
var ErrRawContent = errors.New("content that does not match its raw format")

// dngVersionTag is the TIFF tag that every DNG file has in its first IFD.
const dngVersionTag = 0xC612

// maxTiffEntries limits the IFD entries read to find a tag.
const maxTiffEntries = 4096

// CheckRawFile returns ErrRawContent if the content of a RAW file does not match its extension: a DNG file must be
// a TIFF file whose first IFD has the DNGVersion tag, and other RAW files must not have a media type derived from text.
func CheckRawFile(fileName string) error {
	mimeType := ""

	if FileType(fileName) != ImageDng {
		if mime, err := mimetype.DetectFile(fileName); err == nil && mime != nil {
			mimeType = mime.String()
		}
	}

	return CheckRawContent(fileName, mimeType)
}

// CheckRawContent works like CheckRawFile, but takes the media type detected from the content of a file that
// is not a DNG, so that it is not read again. A DNG file that cannot be opened returns the error of the open.
func CheckRawContent(fileName, mimeType string) error {
	if FileType(fileName) == ImageDng {
		f, err := os.Open(fileName) //nolint:gosec // the caller checks the file it names
		if err != nil {
			return err
		}

		defer f.Close()

		if hasDngVersion(f) {
			return nil
		}

		return ErrRawContent
	} else if isTextType(mimeType) {
		return ErrRawContent
	}

	return nil
}

// isTextType reports whether the detector derives a media type from plain text, e.g. JSON, XML or ASCII PNM.
func isTextType(mimeType string) bool {
	if mimeType == "" {
		return false
	}

	for mime := mimetype.Lookup(BaseType(mimeType)); mime != nil; mime = mime.Parent() {
		if mime.Is(BaseType(header.ContentTypeText)) {
			return true
		}
	}

	return false
}

// hasDngVersion reports whether a file is a TIFF or BigTIFF file whose first IFD has the DNGVersion tag.
func hasDngVersion(f io.ReaderAt) bool {
	head := make([]byte, 16)

	if _, err := f.ReadAt(head, 0); err != nil {
		return false
	}

	var order binary.ByteOrder

	switch string(head[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return false
	}

	// Classic TIFF has 12-byte entries with a 2-byte count, BigTIFF 20-byte entries with an 8-byte count.
	var offset int64
	var countLen, entryLen int

	switch order.Uint16(head[2:]) {
	case 42:
		offset, countLen, entryLen = int64(order.Uint32(head[4:])), 2, 12
	case 43:
		if order.Uint16(head[4:]) != 8 {
			return false
		}

		offset, countLen, entryLen = int64(order.Uint64(head[8:])), 8, 20 //nolint:gosec // checked below
	default:
		return false
	}

	if offset < 8 {
		return false
	}

	countBuf := make([]byte, countLen)

	if _, err := f.ReadAt(countBuf, offset); err != nil {
		return false
	}

	var count uint64

	if countLen == 2 {
		count = uint64(order.Uint16(countBuf))
	} else {
		count = order.Uint64(countBuf)
	}

	entries := make([]byte, int(min(count, maxTiffEntries))*entryLen)

	if _, err := f.ReadAt(entries, offset+int64(countLen)); err != nil {
		return false
	}

	for i := 0; i+entryLen <= len(entries); i += entryLen {
		if order.Uint16(entries[i:]) == dngVersionTag {
			return true
		}
	}

	return false
}
