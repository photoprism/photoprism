package fs

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	// bmpArrayHeaderSize is the size of an OS/2 bitmap array header, which precedes the header of an image.
	bmpArrayHeaderSize = 14
	// bmpMaxArrayHeaders is the number of consecutive array headers read; files have one at most.
	bmpMaxArrayHeaders = 16
	// bmpMaxImages is the number of images a BMP file may contain.
	bmpMaxImages = 100
	// bmpHeaderBytes is the size of the file header and the largest image header, that of version 5.
	bmpHeaderBytes = 138

	// Values of the compression field.
	bmpCompressionNone           = 0
	bmpCompressionRle8           = 1
	bmpCompressionRle4           = 2
	bmpCompressionBitfields      = 3
	bmpCompressionJpeg           = 4
	bmpCompressionPng            = 5
	bmpCompressionAlphaBitfields = 6
)

// ErrBmpCompression is returned for a BMP file whose pixel data is stored as a JPEG or PNG image.
var ErrBmpCompression = errors.New("bmp compression not supported")

// IsBmpSignature reports whether a file that starts with head is read as BMP by ImageMagick, which ignores
// the case and supports more signatures than BM.
func IsBmpSignature(head []byte) bool {
	switch bmpSignature(head) {
	case "BM", "BA", "CI", "CP", "IC", "PI", "PT":
		return true
	default:
		return false
	}
}

// bmpSignature returns the first two bytes in upper case, or an empty string if there are less.
func bmpSignature(b []byte) string {
	if len(b) < 2 {
		return ""
	}

	return strings.ToUpper(string(b[:2]))
}

// isBmpImage reports whether b starts with the signature BM or CI of an image, in any case.
func isBmpImage(b []byte) bool {
	first, second := b[0]|0x20, b[1]|0x20

	return first == 'b' && second == 'm' || first == 'c' && second == 'i'
}

// CheckBmpImage returns ErrBmpCompression if the first image of a BMP file is declared as an embedded JPEG or PNG
// image, and nil for other files. It follows ImageMagick, which reads the compression of every header but the
// core header alike, so OS/2 2.x files with 24-bit run-length encoding, which it cannot read, are included.
func CheckBmpImage(reader io.ReaderAt) error {
	header, _, _, err := readBmpHeader(reader, 0)

	if err != nil {
		return err
	} else if img, ok := parseBmpImage(header); ok && img.embedded() {
		return ErrBmpCompression
	}

	return nil
}

// readBmpHeader returns bmpHeaderBytes bytes, zero beyond the end of the file, from the image header at an offset
// or behind the array headers there, with its offset and that of the next image stated by the last array header.
func readBmpHeader(reader io.ReaderAt, offset int64) (header []byte, imageOffset, next int64, err error) {
	header = make([]byte, bmpHeaderBytes)

	for range bmpMaxArrayHeaders {
		clear(header)

		if _, err = reader.ReadAt(header, offset); err != nil && err != io.EOF { //nolint:errorlint // as documented
			return make([]byte, bmpHeaderBytes), offset, 0, nil //nolint:nilerr // reported by the decoder
		} else if bmpSignature(header) != "BA" {
			return header, offset, next, nil
		}

		next = int64(binary.LittleEndian.Uint32(header[6:10]))
		offset += bmpArrayHeaderSize
	}

	return nil, 0, 0, errUnsupportedImageFormat
}

// CheckBmpImages returns an error if CheckBmpImage does, if another image of a BMP file with the given size is
// stored as a JPEG or PNG image, or if the images together exceed MaxImagePixels or bmpMaxImages, and nil for
// other files. Libraries may load all images of a file, which it finds as ImageMagick does.
func CheckBmpImages(reader io.ReaderAt, fileSize int64) error {
	head := make([]byte, 2)

	if _, err := reader.ReadAt(head, 0); err != nil || !IsBmpSignature(head) {
		return nil //nolint:nilerr // too short for an image
	} else if err = CheckBmpImage(reader); err != nil {
		return err
	}

	c := bmpCheck{reader: reader, fileSize: fileSize, counted: make(map[int64]bool), read: make(map[int64]bool), searched: fileSize}

	for next := []int64{0}; len(next) > 0; next = next[1:] {
		found, err := c.image(next[0])

		if err != nil {
			return err
		}

		next = append(next, found...)
	}

	return nil
}

// bmpCheck adds up the images of a BMP file.
type bmpCheck struct {
	reader   io.ReaderAt
	fileSize int64
	counted  map[int64]bool // Offsets of the images that were counted.
	read     map[int64]bool // Offsets that were read, which may be those of array headers.
	pixels   int64
	embedded int   // Number of headers that declare an embedded image, without one behind them.
	searched int64 // Offset from which the file has been searched.
}

// image counts the image at an offset and returns the offsets at which ImageMagick may read the next one.
func (c *bmpCheck) image(offset int64) (next []int64, err error) {
	if c.read[offset] {
		return nil, nil
	}

	c.read[offset] = true
	header, imageOffset, array, err := readBmpHeader(c.reader, offset)

	if err != nil {
		return nil, err
	}

	img, ok := parseBmpImage(header)

	if !ok {
		return nil, nil
	} else if err = c.count(imageOffset, img); err != nil {
		return nil, err
	}

	// The offsets in the image header refer to the first array header, if there is one.
	switch {
	case !img.supported(c.fileSize):
		return nil, nil
	case array > 0:
		return []int64{array}, nil
	case img.compression == bmpCompressionRle8, img.compression == bmpCompressionRle4:
		// The size of run-length encoded data is only known after decoding it.
		return nil, c.search(offset + img.dataOffset)
	default:
		return img.ends(offset), nil
	}
}

// count adds an image to the total, unless it was counted or ImageMagick would not decode it, and returns an
// error if the file is not supported.
func (c *bmpCheck) count(offset int64, img bmpImage) error {
	if img.embedded() {
		data := make([]byte, 8)
		n, _ := c.reader.ReadAt(data, offset+img.embeddedOffset())

		// The number of reads is limited, as pixel data hardly ever gets here.
		if c.embedded++; isJPEGHeader(data[:n]) || IsPNGHeader(data[:n]) || c.embedded > 10*bmpMaxImages {
			return ErrBmpCompression
		}

		return nil
	} else if !img.supported(c.fileSize) || c.counted[offset] {
		return nil
	}

	c.counted[offset] = true
	c.pixels += img.width * img.height

	if len(c.counted) > bmpMaxImages {
		return fmt.Errorf("%w (more than %d images)", ErrImageTooLarge, bmpMaxImages)
	} else if MaxImagePixels > 0 && c.pixels > int64(MaxImagePixels) {
		return fmt.Errorf("%w (%d pixels in all images)", ErrImageTooLarge, c.pixels)
	}

	return nil
}

// search counts every image behind an offset, whatever precedes it.
func (c *bmpCheck) search(from int64) error {
	const size, overlap = 64 * 1024, bmpHeaderBytes - 1

	// The zero bytes at the end complete a header at the end of the file.
	buf := make([]byte, size+overlap)

	for offset := from; offset < c.searched; offset += size - overlap {
		n, readErr := c.reader.ReadAt(buf[:size], offset)
		clear(buf[n:])

		// The last bytes are read again with the next part of the file, if there is one.
		end := size - overlap

		if readErr != nil {
			end = n
		}

		for i := range end {
			if !isBmpImage(buf[i : i+2]) {
				continue
			} else if img, ok := parseBmpImage(buf[i : i+bmpHeaderBytes]); !ok {
				continue
			} else if err := c.count(offset+int64(i), img); err != nil {
				return err
			}
		}

		if readErr != nil {
			break
		}
	}

	c.searched = min(c.searched, from)

	return nil
}

// bmpImage contains the header fields of an image in a BMP file.
type bmpImage struct {
	width, height int64
	headerSize    int64
	dataOffset    int64
	profileEnd    int64
	planes, bits  uint16
	compression   uint32
	colors        uint32
}

// parseBmpImage returns the header fields of an image from bmpHeaderBytes bytes, and false if they do not start
// with the signature of an image. ImageMagick reads each header but the core header like one of Windows.
func parseBmpImage(b []byte) (img bmpImage, ok bool) {
	if !isBmpImage(b) {
		return img, false
	}

	le := binary.LittleEndian
	img.dataOffset, img.headerSize = int64(le.Uint32(b[10:14])), int64(le.Uint32(b[14:18]))

	if img.headerSize == bmpCoreHeaderSize {
		img.width, img.height = int64(int16(le.Uint16(b[18:20]))), int64(int16(le.Uint16(b[20:22]))) //nolint:gosec // signed fields
		img.planes, img.bits = le.Uint16(b[22:24]), le.Uint16(b[24:26])
	} else {
		img.width, img.height = int64(int32(le.Uint32(b[18:22]))), int64(int32(le.Uint32(b[22:26]))) //nolint:gosec // signed fields
		img.planes, img.bits, img.compression = le.Uint16(b[26:28]), le.Uint16(b[28:30]), le.Uint32(b[30:34])
	}

	// A negative height stores the rows top-down.
	img.height = max(img.height, -img.height)

	if img.headerSize != bmpCoreHeaderSize && img.headerSize > bmpMinInfoHeaderSize {
		img.colors = le.Uint32(b[46:50])
	}

	if data, size := int64(le.Uint32(b[126:130])), int64(le.Uint32(b[130:134])); img.headerSize > 108 && data > 0 && size > 0 {
		img.profileEnd = bmpArrayHeaderSize + data + size
	}

	return img, true
}

// embedded reports whether the pixel data is declared as a JPEG or PNG image.
func (img bmpImage) embedded() bool {
	return img.compression == bmpCompressionJpeg || img.compression == bmpCompressionPng
}

// embeddedOffset returns the offset of an embedded image, which ImageMagick reads behind the fields of the
// header it knows.
func (img bmpImage) embeddedOffset() int64 {
	switch {
	case img.headerSize <= bmpMinInfoHeaderSize:
		return 34
	case img.headerSize <= 40:
		return 54
	case img.headerSize <= 108:
		return 122
	default:
		return bmpHeaderBytes
	}
}

// supported reports whether the header meets the conditions under which ImageMagick decodes an image that is
// not embedded, as far as its versions have them in common.
func (img bmpImage) supported(fileSize int64) bool {
	if img.width <= 0 || img.height == 0 || img.planes != 1 {
		return false
	}

	switch img.bits {
	case 1, 4, 8:
		if img.colors > 1<<img.bits {
			return false
		}
	case 16, 24, 32, 64:
	default:
		return false
	}

	switch img.compression {
	case bmpCompressionNone:
	case bmpCompressionRle8:
		if img.bits != 8 {
			return false
		}
	case bmpCompressionRle4:
		if img.bits != 4 {
			return false
		}
	case bmpCompressionBitfields, bmpCompressionAlphaBitfields:
		if img.bits < 16 {
			return false
		}
	default:
		return false
	}

	// The decoded rows may take up to 256 times the size of the file.
	return img.rowBytes() <= (fileSize+1)*256/img.height
}

// rowBytes returns the size of a decoded row, for which run-length encoded pixels take a byte each.
func (img bmpImage) rowBytes() int64 {
	bits := int64(img.bits)

	if img.compression == bmpCompressionRle4 {
		bits = 8
	}

	return (img.width*bits + 31) / 32 * 4
}

// ends returns the offsets at which the next image may start after the pixels of an image at the given offset
// that are not run-length encoded: behind the pixels or the color profile. Versions of ImageMagick differ in how
// they read a data offset within the header.
func (img bmpImage) ends(offset int64) []int64 {
	size := img.rowBytes() * img.height
	result := []int64{offset + img.dataOffset + size}

	if start := bmpArrayHeaderSize + img.headerSize; img.dataOffset < start {
		result = append(result, offset+start+size)
	}

	if img.profileEnd > 0 {
		result = append(result, offset+img.profileEnd)
	}

	return result
}
