package fs

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/assert"
)

// bmpHeader returns the start of a BMP with the given signature, header size and compression, followed by data.
func bmpHeader(signature string, size, compression uint32, data []byte) []byte {
	out := bmpInfoHeader(32, 32, 24, compression, data)
	copy(out, signature)
	binary.LittleEndian.PutUint32(out[14:18], size)
	return out
}

// TestCheckBmpImage verifies that embedded images are detected in every header ImageMagick reads them from.
func TestCheckBmpImage(t *testing.T) {
	array := func(n int, data []byte) []byte {
		return append(bytes.Repeat(append([]byte("BA"), make([]byte, 12)...), n), data...)
	}

	t.Run("Embedded", func(t *testing.T) {
		for _, compression := range []uint32{4, 5} {
			for _, size := range []uint32{16, 20, 40, 48, 52, 56, 64, 78, 108, 124, 128} {
				assert.ErrorIs(t, CheckBmpImage(bytes.NewReader(bmpHeader("BM", size, compression, nil))), ErrBmpCompression, "size %d", size)
			}
			for _, signature := range []string{"bm", "Bm", "CI", "ci"} {
				assert.ErrorIs(t, CheckBmpImage(bytes.NewReader(bmpHeader(signature, 40, compression, nil))), ErrBmpCompression, signature)
			}
			for _, n := range []int{1, 2, 15} {
				assert.ErrorIs(t, CheckBmpImage(bytes.NewReader(array(n, bmpHeader("BM", 40, compression, nil)))), ErrBmpCompression, "%d arrays", n)
			}
		}
	})
	t.Run("TooManyArrays", func(t *testing.T) {
		assert.ErrorIs(t, CheckBmpImage(bytes.NewReader(array(16, bmpHeader("BM", 40, 0, nil)))), errUnsupportedImageFormat)
	})
	t.Run("OtherCompression", func(t *testing.T) {
		for _, compression := range []uint32{0, 1, 2, 3, 6, 11, 12, 13} {
			for _, size := range []uint32{16, 40, 52, 56, 64, 108, 124} {
				assert.NoError(t, CheckBmpImage(bytes.NewReader(bmpHeader("BM", size, compression, nil))), "size %d, compression %d", size, compression)
			}
			assert.NoError(t, CheckBmpImage(bytes.NewReader(array(1, bmpHeader("BM", 40, compression, nil)))))
		}
	})
	t.Run("CoreHeader", func(t *testing.T) {
		// The core header has no compression, so these bytes are pixels.
		assert.NoError(t, CheckBmpImage(bytes.NewReader(append(bmpCoreHeader(8, 8), 5, 0, 0, 0, 5, 0, 0, 0, 5, 0, 0, 0))))
		assert.NoError(t, CheckBmpImage(bytes.NewReader(bmpHeader("BM", 12, 5, nil))))
	})
	t.Run("OtherFormat", func(t *testing.T) {
		assert.NoError(t, CheckBmpImage(bytes.NewReader(nil)))
		assert.NoError(t, CheckBmpImage(bytes.NewReader([]byte("BM"))))
		assert.NoError(t, CheckBmpImage(bytes.NewReader(bmpHeader("BM", 40, 5, nil)[:30])))
		assert.NoError(t, CheckBmpImage(bytes.NewReader(bmpHeader("8B", 40, 5, nil))))
	})
}

func TestIsBmpImage(t *testing.T) {
	for s, expected := range map[string]bool{"BM": true, "bm": true, "Ci": true, "BA": false, "CM": false, "BI": false, "\x02\x0d": false} {
		assert.Equal(t, expected, isBmpImage([]byte(s)), s)
	}
}

func TestIsBmpSignature(t *testing.T) {
	for _, s := range []string{"BM", "bm", "BA", "CI", "CP", "IC", "PI", "PT", "BM6"} {
		assert.True(t, IsBmpSignature([]byte(s)), s)
	}
	for _, s := range []string{"", "B", "8BPS", "GIF89a", "II*", "%!PS"} {
		assert.False(t, IsBmpSignature([]byte(s)), s)
	}
}

// bmpPlain returns a 24-bit BMP image with gap bytes between its header and its pixels.
func bmpPlain(width, height int32, gap int) []byte {
	size := int(width*3+3) / 4 * 4 * int(max(height, -height))
	out := bmpInfoHeader(width, height, 24, 0, make([]byte, gap+size))
	binary.LittleEndian.PutUint32(out[10:14], uint32(54+gap)) //nolint:gosec // small test image
	return out
}

// bmpRle8 returns an 8-bit run-length encoded BMP image of the given size, followed by data.
func bmpRle8(width, height int32, data []byte) []byte {
	out := bmpInfoHeader(width, height, 8, 1, append(make([]byte, 1024), data...))
	binary.LittleEndian.PutUint32(out[10:14], 54+1024)
	return out
}

// bmpPng returns a BMP image with the given plane count whose pixel data is stored as PNG.
func bmpPng(planes, bits uint16) []byte {
	out := bmpInfoHeader(32, 32, bits, 5, []byte("\x89PNG\r\n\x1a\n"))
	binary.LittleEndian.PutUint16(out[26:28], planes)
	return out
}

// TestCheckBmpImages verifies that the images of a BMP file are found where ImageMagick reads them.
func TestCheckBmpImages(t *testing.T) {
	maxPixels := MaxImagePixels
	t.Cleanup(func() { MaxImagePixels = maxPixels })

	// check verifies that the images of a file are supported up to exactly the given number of pixels.
	check := func(t *testing.T, pixels int, parts ...[]byte) {
		t.Helper()
		data := bytes.Join(parts, nil)
		MaxImagePixels = pixels
		assert.NoError(t, CheckBmpImages(bytes.NewReader(data), int64(len(data))))
		MaxImagePixels = pixels - 1
		assert.ErrorIs(t, CheckBmpImages(bytes.NewReader(data), int64(len(data))), ErrImageTooLarge)
	}

	// refuse verifies that a file has an image with an unsupported compression.
	refuse := func(t *testing.T, parts ...[]byte) {
		t.Helper()
		data := bytes.Join(parts, nil)
		MaxImagePixels = 0
		assert.ErrorIs(t, CheckBmpImages(bytes.NewReader(data), int64(len(data))), ErrBmpCompression)
	}

	first, second := bmpPlain(32, 32, 0), bmpPlain(50, -40, 16)

	t.Run("Single", func(t *testing.T) {
		check(t, 1024, first)
		check(t, 1024, first, []byte("other data"))
		refuse(t, bmpPng(1, 24))
	})
	t.Run("BehindPixels", func(t *testing.T) {
		check(t, 1024+2000, first, second)
		check(t, 1024+2000+1024, first, second, first)
		refuse(t, first, second, bmpPng(1, 24))
	})
	t.Run("OtherOffset", func(t *testing.T) {
		// Only the position behind the pixels is read.
		check(t, 1024, first, []byte{0}, second)
		check(t, 1024, first, []byte{0}, bmpPng(1, 24))
		check(t, 1024, first[:len(first)-1], second)
	})
	t.Run("Embedded", func(t *testing.T) {
		// The plane count and color depth do not matter for an embedded image, but its data does.
		refuse(t, first, bmpPng(0, 0))
		refuse(t, first, bmpPng(7, 13))
		check(t, 1024, first, bmpInfoHeader(32, 32, 24, 5, make([]byte, 100)))
		jpeg := bmpInfoHeader(32, 32, 24, 4, []byte{0xFF, 0xD8, 0xFF, 0xE0})
		refuse(t, first, jpeg)
		for size, offset := range map[uint32]int{16: 34, 40: 54, 52: 122, 64: 122, 108: 122, 124: 138} {
			data := make([]byte, 160)
			copy(data, bmpHeader("ci", size, 5, nil))
			copy(data[offset:], "\x89PNG\r\n\x1a\n")
			refuse(t, first, data)
		}
	})
	t.Run("Array", func(t *testing.T) {
		array := func(next int, image []byte) []byte {
			out := binary.LittleEndian.AppendUint32([]byte("BA\x00\x00\x00\x00"), uint32(next)) //nolint:gosec // small test file
			return append(append(out, 0, 0, 0, 0), image...)
		}
		gap := make([]byte, 7)
		next := 14 + len(first) + len(gap)
		check(t, 1024+2000, array(next, first), gap, second)
		check(t, 1024, array(next+1, first), gap, second)
		refuse(t, array(next, first), gap, bmpPng(1, 24))
		// An offset that leads back to an image that was counted.
		check(t, 1024, array(0, first))
		check(t, 1024, array(14, first))
		// Without an offset, the next image follows the pixels, whose offset refers to the array header.
		for _, headers := range []int{1, 3} {
			list := bytes.Repeat(array(0, nil), headers)
			inner := bmpPlain(32, 32, 14*headers)
			image := append(bytes.Clone(list), inner[:54]...)
			image = append(image, make([]byte, 96*32)...)
			check(t, 1024+1024+2000, first, image, second)
			refuse(t, first, image, bmpPng(1, 24))
			check(t, 1024+1024, first, image, make([]byte, 14*headers), second)
			rle := append(bytes.Clone(list), bmpRle8(32, 32, []byte{0, 1})...)
			binary.LittleEndian.PutUint32(rle[14*headers+10:], uint32(14*headers+54+1024)) //nolint:gosec // small test file
			check(t, 1024+1024+2000, first, rle, second)
			refuse(t, first, rle, bmpPng(1, 24))
		}
		// An array header that leads back to itself.
		check(t, 1024, first, array(len(first), []byte("other data")))
		check(t, 1024+1024, first, array(len(first), first))
		// The offset in the last array header is used.
		last := len(first) + 28 + len(first) + len(gap)
		check(t, 1024+1024+2000, first, array(5, nil), array(last, first), gap, second)
		MaxImagePixels = 0
		for n, expected := range map[int]error{bmpMaxArrayHeaders - 1: nil, bmpMaxArrayHeaders: errUnsupportedImageFormat} {
			data := bytes.Join([][]byte{first, bytes.Repeat(array(0, nil), n), first}, nil)
			assert.ErrorIs(t, CheckBmpImages(bytes.NewReader(data), int64(len(data))), expected, "%d array headers", n)
		}
		// The next image of an array may be run-length encoded, and have no successor of its own.
		check(t, 1024+2500, array(next, first), gap, array(0, bmpRle8(50, 50, []byte{0, 1})))
	})
	t.Run("Profile", func(t *testing.T) {
		v5 := append(bmpPlain(32, 32, 84), make([]byte, 200)...)
		binary.LittleEndian.PutUint32(v5[14:18], 124)
		binary.LittleEndian.PutUint32(v5[126:130], 124+96*32)
		binary.LittleEndian.PutUint32(v5[130:134], 200)
		check(t, 1024+2000, v5, second)
		refuse(t, v5, bmpPng(1, 24))
	})
	t.Run("OffsetInHeader", func(t *testing.T) {
		// Versions of ImageMagick read the pixels at the offset or behind the header.
		overlap := bmpPlain(32, 32, 0)
		binary.LittleEndian.PutUint32(overlap[10:14], 44)
		check(t, 1024+2000, overlap, second)
		check(t, 1024+2000, overlap[:len(overlap)-10], second)
		// An image that one version finds behind an array header, and another without it.
		binary.LittleEndian.PutUint32(overlap[10:14], 40)
		array := append([]byte("BA\x00\x00\x00\x00\x01"), make([]byte, 7)...)
		shared := bytes.Join([][]byte{overlap[:len(overlap)-14], array}, nil)
		check(t, 1024+2000+1024, shared, second, first)
		refuse(t, shared, second, bmpPng(1, 24))
	})
	t.Run("RunLength", func(t *testing.T) {
		// The end of the data is not known, so an image may follow at any offset behind the palette. The file is
		// searched in parts, and a header may start in one and end in the next.
		rle := bmpRle8(32, 32, nil)
		for _, offset := range []int{2, 3, 1000, 65397, 65398, 65399, 65400, 65470, 65490, 65510, 65530, 65534, 65535, 65536, 130797, 130798, 130799, 131072} {
			check(t, 1024+2000, rle, make([]byte, offset), second)
			check(t, 1024+65536, rle, make([]byte, offset), bmpRle8(256, 256, nil)[:54])
			refuse(t, rle, make([]byte, offset), bmpPng(3, 7))
		}
		check(t, 1024+2000+1024, rle, second, rle)
		short := bmpRle8(32, 32, nil)[:50]
		binary.LittleEndian.PutUint32(short[10:14], 44)
		check(t, 1024+2000, short, second)
		rle4 := bmpInfoHeader(32, 32, 4, 2, make([]byte, 64))
		check(t, 1024+2000, rle4, second)
		refuse(t, rle4, []byte{1, 2, 3}, bmpPng(1, 24))
		check(t, 1024+64, rle, bmpCoreHeader(8, 8), make([]byte, 24*8))
	})
	t.Run("NumberOfImages", func(t *testing.T) {
		MaxImagePixels = 0
		data := bytes.Repeat(first, bmpMaxImages)
		assert.NoError(t, CheckBmpImages(bytes.NewReader(data), int64(len(data))))
		data = append(data, first...)
		assert.ErrorIs(t, CheckBmpImages(bytes.NewReader(data), int64(len(data))), ErrImageTooLarge)
		data = append(bmpRle8(32, 32, nil), bytes.Repeat(bmpInfoHeader(32, 32, 24, 5, nil), 10*bmpMaxImages+1)...)
		assert.ErrorIs(t, CheckBmpImages(bytes.NewReader(data), int64(len(data))), ErrBmpCompression)
	})
	t.Run("OtherFormat", func(t *testing.T) {
		MaxImagePixels = 1
		for _, data := range [][]byte{nil, []byte("B"), []byte("BM"), append([]byte("8BPS"), first...)} {
			assert.NoError(t, CheckBmpImages(bytes.NewReader(data), int64(len(data))))
		}
		assert.NoError(t, CheckBmpImages(failingReaderAt{}, 1000))
	})
	t.Run("DarkPixels", func(t *testing.T) {
		// Dark pixels consist of zeros and small values, like most header fields. With these seeds, some of them
		// look like the start of a header, as they do behind the first image of a run-length encoded file.
		MaxImagePixels = 150000000
		for _, seed := range []uint64{8, 127} {
			rng := rand.New(rand.NewPCG(seed, 0)) //nolint:gosec // test data
			pixels := make([]byte, 1000*700*3)
			for i := range pixels {
				if v := rng.Uint32(); v&3 == 0 {
					pixels[i] = byte((v >> 8) % 100)
				}
			}
			for name, data := range map[string][]byte{"uncompressed": bmpInfoHeader(1000, 700, 24, 0, pixels), "run-length encoded": bmpRle8(1000, 700, pixels)} {
				assert.NoError(t, CheckBmpImages(bytes.NewReader(data), int64(len(data))), "seed %d, %s", seed, name)
			}
		}
	})
}

// failingReaderAt starts like a BMP file and then returns errors.
type failingReaderAt struct{}

// ReadAt returns a signature for a short read, and an error otherwise.
func (failingReaderAt) ReadAt(p []byte, _ int64) (int, error) {
	if len(p) > 2 {
		return 0, errors.New("read error")
	}

	return copy(p, "BM"), io.EOF
}

// TestParseBmpImage verifies the fields read from the headers of each kind.
func TestParseBmpImage(t *testing.T) {
	header := func(data []byte) []byte { return append(data, make([]byte, bmpHeaderBytes)...)[:bmpHeaderBytes] }

	img, ok := parseBmpImage(header(bmpInfoHeader(40, -30, 24, 3, nil)))
	assert.True(t, ok)
	assert.Equal(t, bmpImage{width: 40, height: 30, headerSize: 40, dataOffset: 54, planes: 1, bits: 24, compression: 3}, img)

	img, ok = parseBmpImage(header(bmpCoreHeader(40, 0xFFE2)))
	assert.True(t, ok)
	assert.Equal(t, bmpImage{width: 40, height: 30, headerSize: 12, dataOffset: 26, planes: 1, bits: 24}, img)

	img, _ = parseBmpImage(header(bmpCoreHeader(0xFFD8, 30)))
	assert.Equal(t, int64(-40), img.width)

	// The number of colors is not read from a 16-byte header, and the profile only from one of version 5.
	for size, expected := range map[uint32][2]int64{16: {0, 0}, 40: {7, 0}, 108: {7, 0}, 109: {7, 14 + 300 + 5}, 124: {7, 14 + 300 + 5}} {
		data := header(bmpHeader("BM", size, 0, nil))
		binary.LittleEndian.PutUint32(data[46:], 7)
		binary.LittleEndian.PutUint32(data[126:], 300)
		binary.LittleEndian.PutUint32(data[130:], 5)
		img, ok = parseBmpImage(data)
		assert.True(t, ok)
		assert.Equal(t, expected, [2]int64{int64(img.colors), img.profileEnd}, "size %d", size)
	}

	_, ok = parseBmpImage(header([]byte("BA")))
	assert.False(t, ok)
}

// TestBmpImage_ends verifies the size of rows and where the next image may start.
func TestBmpImage_ends(t *testing.T) {
	for bits, size := range map[uint16]int64{1: 8, 4: 20, 8: 36, 16: 68, 24: 100, 32: 132, 64: 264} {
		img := bmpImage{width: 33, height: 2, headerSize: 40, dataOffset: 100, bits: bits}
		assert.Equal(t, size, img.rowBytes(), "%d bits", bits)
		assert.Equal(t, []int64{1000 + 100 + 2*size}, img.ends(1000), "%d bits", bits)
	}

	img := bmpImage{width: 33, height: 2, headerSize: 40, dataOffset: 50, bits: 8, profileEnd: 500}
	assert.Equal(t, []int64{1000 + 50 + 72, 1000 + 54 + 72, 1500}, img.ends(1000))

	img = bmpImage{width: 33, height: 2, bits: 4, compression: bmpCompressionRle4}
	assert.Equal(t, int64(36), img.rowBytes())
}

// TestBmpImage_supported verifies the conditions for images that are not embedded.
func TestBmpImage_supported(t *testing.T) {
	valid := bmpImage{width: 40, height: 30, headerSize: 40, dataOffset: 54, planes: 1, bits: 24}
	assert.True(t, valid.supported(4000))

	for name, change := range map[string]func(*bmpImage){
		"Width":       func(i *bmpImage) { i.width = -40 },
		"Height":      func(i *bmpImage) { i.height = 0 },
		"Planes":      func(i *bmpImage) { i.planes = 2 },
		"Bits":        func(i *bmpImage) { i.bits = 12 },
		"Colors":      func(i *bmpImage) { i.bits, i.colors = 8, 257 },
		"Rle8":        func(i *bmpImage) { i.compression = bmpCompressionRle8 },
		"Rle4":        func(i *bmpImage) { i.bits, i.compression = 8, bmpCompressionRle4 },
		"Bitfields":   func(i *bmpImage) { i.bits, i.compression = 8, bmpCompressionBitfields },
		"Compression": func(i *bmpImage) { i.compression = 11 },
		"Size":        func(i *bmpImage) { i.height = 1 << 31 },
	} {
		img := valid
		change(&img)
		assert.False(t, img.supported(4000), name)
	}

	// The decoded rows take less than 256 times the size of the file plus one byte.
	large := bmpImage{width: 1024, height: 1000, planes: 1, bits: 8}
	assert.True(t, large.supported(3999))
	assert.False(t, large.supported(3998))

	for bits, compressions := range map[uint16][]uint32{1: {0}, 4: {0, 2}, 8: {0, 1}, 16: {0, 3, 6}, 24: {0, 3, 6}, 32: {0, 3, 6}, 64: {0, 3, 6}} {
		for _, compression := range compressions {
			img := valid
			img.bits, img.compression = bits, compression
			assert.True(t, img.supported(4000), "%d bits, compression %d", bits, compression)
		}
	}
}
