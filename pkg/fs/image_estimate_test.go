package fs

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/color/palette"
	"image/gif"
	"image/png"
	"io"
	"math"
	"runtime"
	"runtime/debug"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/image/bmp"
)

// tiffSpec describes a TIFF stream built by tiffStream.
type tiffSpec struct {
	Width, Height, Bits, Samples int
	RowsPerStrip, TileWidth      int
	Compression                  uint16
	BigEndian                    bool
	Inflate                      int    // Decompressed bytes per pixel of each block, 0 for the declared size.
	DecoyTiles                   bool   // Add tile arrays to a strip image, pointing at a block of the declared size.
	InflateLast                  bool   // Inflate only the last block.
	SamplesTag                   uint32 // Value of SamplesPerPixel, 0 to omit the tag.
}

// tiffStream returns a little-endian TIFF stream with zero pixel data laid out in strips or square tiles.
func tiffStream(t *testing.T, s tiffSpec) []byte {
	t.Helper()

	blockW, blockH, across, down := s.Width, s.Height, 1, 1

	if s.TileWidth > 0 {
		blockW, blockH = s.TileWidth, s.TileWidth
		across, down = (s.Width+blockW-1)/blockW, (s.Height+blockH-1)/blockH
	} else if s.RowsPerStrip > 0 {
		blockH = s.RowsPerStrip
		down = (s.Height + blockH - 1) / blockH
	}

	rowBytes := (blockW*s.Samples*s.Bits + 7) / 8
	buf := bytes.NewBuffer(make([]byte, 8))
	var offsets, counts []uint32

	for j := 0; j < down; j++ {
		for i := 0; i < across; i++ {
			rows := blockH
			if s.TileWidth == 0 && (j+1)*blockH > s.Height {
				rows = s.Height - j*blockH
			}

			raw := make([]byte, rowBytes*rows)
			if s.Inflate > 0 && (!s.InflateLast || len(offsets) == across*down-1) {
				raw = make([]byte, blockW*rows*s.Inflate)
			}
			offsets = append(offsets, uint32(buf.Len())) //nolint:gosec // G115: test stream

			switch s.Compression {
			case 8:
				w := zlib.NewWriter(buf)
				_, err := w.Write(raw)
				require.NoError(t, err)
				require.NoError(t, w.Close())
			case 32773:
				// A run of 128 zero bytes per two bytes, and a literal for the remainder.
				for n := len(raw); n > 0; n -= 128 {
					if n >= 128 {
						buf.Write([]byte{0x81, 0})
					} else {
						buf.WriteByte(byte(n - 1))
						buf.Write(make([]byte, n))
					}
				}
			default:
				buf.Write(raw)
			}

			counts = append(counts, uint32(buf.Len())-offsets[len(offsets)-1]) //nolint:gosec // G115: test stream
		}
	}

	var le binary.ByteOrder = binary.LittleEndian
	if s.BigEndian {
		le = binary.BigEndian
	}
	array := func(values []uint32) uint32 {
		offset := uint32(buf.Len()) //nolint:gosec // G115: test stream
		for _, v := range values {
			_ = binary.Write(buf, le, v)
		}
		return offset
	}

	type entry struct {
		Tag, Type uint16
		Count     uint32
		Value     uint32
	}

	bitsValue := uint32(s.Bits) //nolint:gosec // G115: test stream
	if s.Samples > 2 {
		bitsValue = uint32(buf.Len()) //nolint:gosec // G115: test stream
		for range s.Samples {
			_ = binary.Write(buf, le, uint16(s.Bits)) //nolint:gosec // G115: test stream
		}
	}

	photometric := uint32(2)
	if s.Samples == 1 {
		photometric = 1
	}

	offsetTag, countTag := uint16(273), uint16(279)
	if s.TileWidth > 0 {
		offsetTag, countTag = 324, 325
	}

	blockValue := func(values []uint32) uint32 {
		if len(values) == 1 {
			return values[0]
		}
		return array(values)
	}

	n := uint32(len(offsets)) //nolint:gosec // G115: test stream
	entries := []entry{
		{256, 4, 1, uint32(s.Width)},           //nolint:gosec // G115: test stream
		{257, 4, 1, uint32(s.Height)},          //nolint:gosec // G115: test stream
		{258, 3, uint32(s.Samples), bitsValue}, //nolint:gosec // G115: test stream
		{259, 3, 1, uint32(max(s.Compression, 1))},
		{262, 3, 1, photometric},
		{offsetTag, 4, n, blockValue(offsets)},
		{countTag, 4, n, blockValue(counts)},
	}

	if s.SamplesTag > 0 {
		entries = append(entries, entry{277, 4, 1, s.SamplesTag})
	}

	if s.DecoyTiles {
		decoy := uint32(buf.Len()) //nolint:gosec // G115: test stream
		w := zlib.NewWriter(buf)
		_, err := w.Write(make([]byte, rowBytes*blockH))
		require.NoError(t, err)
		require.NoError(t, w.Close())
		size := uint32(buf.Len()) - decoy //nolint:gosec // G115: test stream
		decoys, sizes := make([]uint32, n), make([]uint32, n)
		for i := range decoys {
			decoys[i], sizes[i] = decoy, size
		}
		entries = append(entries, entry{324, 4, n, blockValue(decoys)}, entry{325, 4, n, blockValue(sizes)})
	}

	if s.TileWidth > 0 {
		entries = append(entries, entry{322, 4, 1, uint32(s.TileWidth)}, entry{323, 4, 1, uint32(s.TileWidth)}) //nolint:gosec // G115: test stream
	} else if s.RowsPerStrip > 0 {
		entries = append(entries, entry{278, 4, 1, uint32(s.RowsPerStrip)}) //nolint:gosec // G115: test stream
	}

	slices.SortFunc(entries, func(a, b entry) int { return int(a.Tag) - int(b.Tag) })
	ifd := uint32(buf.Len())                        //nolint:gosec // G115: test stream
	_ = binary.Write(buf, le, uint16(len(entries))) //nolint:gosec // G115: test stream

	for _, e := range entries {
		_ = binary.Write(buf, le, e.Tag)
		_ = binary.Write(buf, le, e.Type)
		_ = binary.Write(buf, le, e.Count)

		if e.Type == 3 && e.Count == 1 {
			_ = binary.Write(buf, le, uint16(e.Value)) //nolint:gosec // G115: test stream
			_ = binary.Write(buf, le, uint16(0))
		} else {
			_ = binary.Write(buf, le, e.Value)
		}
	}

	_ = binary.Write(buf, le, uint32(0))
	data := buf.Bytes()
	copy(data, []byte{'I', 'I', 0x2a, 0})
	if s.BigEndian {
		copy(data, []byte{'M', 'M', 0, 0x2a})
	}
	le.PutUint32(data[4:8], ifd)

	return data
}

// pngWithChunk returns a PNG stream with a chunk inserted before its image data.
func pngWithChunk(t *testing.T, data []byte, name string, payload []byte) []byte {
	t.Helper()

	i := bytes.Index(data, []byte("IDAT")) - 4
	require.Positive(t, i)

	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(payload))) //nolint:gosec // G115: test stream
	chunk = append(chunk, name...)
	chunk = append(chunk, payload...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(append([]byte(name), payload...)))

	return append(append(append([]byte{}, data[:i]...), chunk...), data[i:]...)
}

// encodeImage returns img encoded with fn.
func encodeImage(t *testing.T, img image.Image, fn func(io.Writer, image.Image) error) []byte {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, fn(&buf, img))

	return buf.Bytes()
}

// estimateOf returns the decode estimate and allocated total of an image stream against the given budget.
func estimateOf(t *testing.T, data []byte, budget int64) (int64, int64) {
	t.Helper()

	previous := MaxDecodeBytes
	MaxDecodeBytes = budget
	defer func() { MaxDecodeBytes = previous }()

	reader := io.NewSectionReader(bytes.NewReader(data), 0, int64(len(data)))
	format, err := detectImageFormat(reader)
	require.NoError(t, err)
	cfg, _, err := decodeConfig(reader, format)
	require.NoError(t, err)
	estimate, allocated, _ := imageDecodeBytes(reader, format, cfg)

	return estimate, allocated
}

// TestImageDecodeBytes verifies that the estimate covers what the native decoders allocate.
func TestImageDecodeBytes(t *testing.T) {
	setMaxDecodeBytes(t, 0)
	rect := image.Rect(0, 0, 1001, 753)
	gray := encodeImage(t, image.NewGray(rect), png.Encode)
	samples := map[string][]byte{
		"png-gray":        gray,
		"png-gray-trns":   pngWithChunk(t, gray, "tRNS", []byte{0, 0x80}),
		"png-gray16":      encodeImage(t, image.NewGray16(rect), png.Encode),
		"png-gray16-trns": pngWithChunk(t, encodeImage(t, image.NewGray16(rect), png.Encode), "tRNS", []byte{0, 0x80}),
		"gif-interlaced":  readJpegFixture(t, "decode-interlaced.gif"),
		"tiff-inflating":  tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 8, Samples: 1, Compression: 8, Inflate: 8}),
		"tiff-decoy":      tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 8, Samples: 1, Compression: 8, Inflate: 8, DecoyTiles: true}),
		"tiff-bilevel":    tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 1, Samples: 1, Compression: 8, Inflate: 8}),
		"tiff-motorola":   tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 8, Samples: 3, Compression: 8, BigEndian: true}),
		"png-rgb":         encodeImage(t, image.NewRGBA(rect), png.Encode),
		"png-rgba16":      encodeImage(t, image.NewNRGBA64(rect), png.Encode),
		"png-paletted":    encodeImage(t, image.NewPaletted(rect, palette.Plan9), png.Encode),
		"png-interlaced":  readJpegFixture(t, "decode-interlaced.png"),
		"gif":             encodeImage(t, image.NewPaletted(rect, palette.Plan9), func(w io.Writer, m image.Image) error { return gif.Encode(w, m, nil) }),
		"bmp-rgb":         encodeImage(t, image.NewRGBA(rect), bmp.Encode),
		"bmp-gray":        encodeImage(t, image.NewGray(rect), bmp.Encode),
		"tiff-deflate":    tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 8, Samples: 3, Compression: 8}),
		"tiff-deflate16":  tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 16, Samples: 3, Compression: 8}),
		"tiff-gray":       tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 8, Samples: 1, Compression: 8}),
		"tiff-strips":     tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 8, Samples: 3, Compression: 8, RowsPerStrip: 16}),
		"tiff-tiles":      tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 8, Samples: 3, Compression: 8, TileWidth: 128}),
		"tiff-tiles16":    tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 8, Samples: 3, Compression: 8, TileWidth: 16}),
		"tiff-packbits":   tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 8, Samples: 3, Compression: 32773}),
		"tiff-lzw":        readJpegFixture(t, "decode-lzw.tif"),
		"tiff-none":       tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 8, Samples: 3}),
		"tiff-none-large": tiffStream(t, tiffSpec{Width: 2001, Height: 2001, Bits: 8, Samples: 3}),
		"tiff-none-strip": tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 8, Samples: 3, RowsPerStrip: 16}),
		"webp-lossy":      readJpegFixture(t, "decode-lossy.webp"),
		"webp-alpha":      readJpegFixture(t, "decode-alpha.webp"),
		"webp-lossless":   readJpegFixture(t, "decode-lossless.webp"),
	}
	for name, data := range samples {
		var decodeErr error
		allocated := allocBytes(func() { _, _, decodeErr = DecodeImageData(data) })
		require.NoError(t, decodeErr, name)
		// A budget just below the allocation makes compressed TIFF blocks be measured.
		estimate, total := estimateOf(t, data, allocated-1)
		assert.LessOrEqual(t, allocated, total, name)
		// Garbage dropped between many small blocks counts up to the output in the estimate.
		if name == "tiff-tiles16" {
			assert.Less(t, estimate, total, name)
			assert.LessOrEqual(t, float64(total), float64(allocated)*1.4+2*MB, name)
			continue
		}
		assert.Equal(t, total, estimate, name)
		t.Logf("%s: allocated %d, estimated %d (%.2fx)", name, allocated, estimate, float64(estimate)/float64(allocated))
		assert.LessOrEqual(t, allocated, estimate, name)
		// The lossless WebP bound assumes the most expensive transforms.
		limit := float64(allocated)*1.4 + 2*MB
		if name == "webp-lossless" || name == "webp-alpha" {
			limit = float64(allocated)*2 + 2*MB
		}
		assert.LessOrEqual(t, float64(estimate), limit, name)
	}
}

// TestColorModelBytes verifies the bytes per pixel of the image types the decoders return.
func TestColorModelBytes(t *testing.T) {
	assert.Equal(t, int64(1), colorModelBytes(color.GrayModel))
	assert.Equal(t, int64(2), colorModelBytes(color.Gray16Model))
	assert.Equal(t, int64(3), colorModelBytes(color.YCbCrModel))
	assert.Equal(t, int64(4), colorModelBytes(color.RGBAModel))
	assert.Equal(t, int64(4), colorModelBytes(color.NRGBAModel))
	assert.Equal(t, int64(8), colorModelBytes(color.RGBA64Model))
	assert.Equal(t, int64(1), colorModelBytes(color.Palette(palette.Plan9)))
	assert.Equal(t, int64(8), colorModelBytes(nil))
}

// TestPngDecodeBytes verifies that interlacing and transparency are taken from the header.
func TestPngDecodeBytes(t *testing.T) {
	rect := image.Rect(0, 0, 100, 100)
	gray := encodeImage(t, image.NewGray(rect), png.Encode)
	cfg := image.Config{Width: 100, Height: 100}
	plain := pngDecodeBytes(bytes.NewReader(gray), cfg)
	transparent := pngDecodeBytes(bytes.NewReader(pngWithChunk(t, gray, "tRNS", []byte{0, 1})), cfg)
	interlaced := append([]byte{}, gray...)
	interlaced[28] = 1
	assert.Equal(t, int64(10000+10000/8+2*101), plain)
	assert.Equal(t, int64(40000+40000/8+2*101), transparent)
	assert.Equal(t, int64(20000+20000/8+2*101), pngDecodeBytes(bytes.NewReader(interlaced), cfg))
	t.Run("Truncated", func(t *testing.T) {
		assert.Zero(t, pngDecodeBytes(bytes.NewReader(gray[:20]), cfg))
	})
	t.Run("Gray16Transparent", func(t *testing.T) {
		gray16 := encodeImage(t, image.NewGray16(rect), png.Encode)
		assert.Equal(t, int64(80000+80000/8+2*201), pngDecodeBytes(bytes.NewReader(pngWithChunk(t, gray16, "tRNS", []byte{0, 1})), cfg))
	})
}

// TestPngHasTransparency verifies that only a tRNS chunk before the image data counts.
func TestPngHasTransparency(t *testing.T) {
	gray := encodeImage(t, image.NewGray(image.Rect(0, 0, 8, 8)), png.Encode)
	assert.False(t, pngHasTransparency(bytes.NewReader(gray)))
	assert.True(t, pngHasTransparency(bytes.NewReader(pngWithChunk(t, gray, "tRNS", []byte{0, 1}))))
	assert.False(t, pngHasTransparency(bytes.NewReader(pngWithChunk(t, gray, "tEXt", []byte("a\x00b")))))
	assert.False(t, pngHasTransparency(bytes.NewReader(gray[:12])))
	t.Run("ManyChunks", func(t *testing.T) {
		// Every chunk before the image data is read, as the decoder does.
		many := gray
		for range 2000 {
			many = pngWithChunk(t, many, "tEXt", nil)
		}
		assert.False(t, pngHasTransparency(bytes.NewReader(many)))
		assert.True(t, pngHasTransparency(bytes.NewReader(pngWithChunk(t, many, "tRNS", []byte{0, 1}))))
	})
}

// TestReadTiffLayout verifies that strips, tiles and sample sizes are read from the first IFD.
func TestReadTiffLayout(t *testing.T) {
	read := func(s tiffSpec) tiffLayout {
		layout, err := readTiffLayout(bytes.NewReader(tiffStream(t, s)), int64(s.Width), int64(s.Height))
		require.NoError(t, err)
		require.NotNil(t, layout.order)
		require.Len(t, layout.offsets, 12)
		require.Len(t, layout.counts, 12)
		layout.order, layout.offsets, layout.counts = nil, nil, nil
		return layout
	}
	t.Run("SingleStrip", func(t *testing.T) {
		assert.Equal(t, tiffLayout{BlockWidth: 100, BlockHeight: 50, Blocks: 1, BitsPerPixel: 24, Compression: 8}, read(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 8}))
	})
	t.Run("Strips", func(t *testing.T) {
		assert.Equal(t, tiffLayout{BlockWidth: 100, BlockHeight: 16, Blocks: 4, BitsPerPixel: 48, Compression: 1}, read(tiffSpec{Width: 100, Height: 50, Bits: 16, Samples: 3, RowsPerStrip: 16}))
	})
	t.Run("Tiles", func(t *testing.T) {
		assert.Equal(t, tiffLayout{BlockWidth: 32, BlockHeight: 32, Blocks: 8, BitsPerPixel: 8, Compression: 8}, read(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 1, TileWidth: 32, Compression: 8}))
	})
	t.Run("BigEndian", func(t *testing.T) {
		assert.Equal(t, tiffLayout{BlockWidth: 100, BlockHeight: 16, Blocks: 4, BitsPerPixel: 24, Compression: 8}, read(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, RowsPerStrip: 16, Compression: 8, BigEndian: true}))
	})
	t.Run("SamplesFromBitsPerSample", func(t *testing.T) {
		// The decoder counts the BitsPerSample values and ignores SamplesPerPixel.
		expected := tiffLayout{BlockWidth: 100, BlockHeight: 50, Blocks: 1, BitsPerPixel: 48, Compression: 8}
		assert.Equal(t, expected, read(tiffSpec{Width: 100, Height: 50, Bits: 16, Samples: 3, Compression: 8, SamplesTag: 3}))
		assert.Equal(t, expected, read(tiffSpec{Width: 100, Height: 50, Bits: 16, Samples: 3, Compression: 8, SamplesTag: 0xFFFFFFFF}))
		assert.Equal(t, expected, read(tiffSpec{Width: 100, Height: 50, Bits: 16, Samples: 3, Compression: 8, SamplesTag: 1}))
	})
	t.Run("Invalid", func(t *testing.T) {
		_, err := readTiffLayout(bytes.NewReader([]byte("II*\x00\xff\xff\x00\x00")), 10, 10)
		assert.Error(t, err)
		_, err = readTiffLayout(bytes.NewReader([]byte("XX*\x00\x08\x00\x00\x00")), 10, 10)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
}

// TestTiffValues verifies that BYTE, SHORT and LONG values are read inline or from their offset.
func TestTiffValues(t *testing.T) {
	le := binary.LittleEndian
	data := []byte{0, 0, 0, 0, 7, 0, 9, 0, 11, 0}
	entry := func(typ uint16, count, value uint32) []byte {
		e := le.AppendUint16(nil, 258)
		e = le.AppendUint16(e, typ)
		e = le.AppendUint32(e, count)
		return le.AppendUint32(e, value)
	}
	read := func(e []byte, n int64) []uint32 { return tiffValues(bytes.NewReader(data), le, e, n) }
	assert.Equal(t, []uint32{8}, read(entry(3, 1, 8), 1))
	assert.Equal(t, []uint32{70000}, read(entry(4, 1, 70000), 1))
	assert.Equal(t, []uint32{7}, read(entry(3, 3, 4), 1))
	assert.Equal(t, []uint32{7, 9, 11}, read(entry(3, 3, 4), 5))
	assert.Equal(t, []uint32{8}, read(entry(1, 1, 8), 1))
	assert.Empty(t, read(entry(5, 1, 8), 1))
	assert.Empty(t, read(entry(3, 3, 100), 3))
	assert.Empty(t, read(entry(3, 1, 8), 0))
}

// TestTiffDecodeBytes verifies the buffer each compression adds to the output image.
func TestTiffDecodeBytes(t *testing.T) {
	cfg := image.Config{Width: 100, Height: 50, ColorModel: color.RGBAModel}
	estimate := func(s tiffSpec) int64 {
		estimate, _ := tiffDecodeBytes(bytes.NewReader(tiffStream(t, s)), cfg)
		return estimate
	}
	output, block, limit := int64(100*50*4+16), int64(100*50*3), int64(100*50*8)
	assert.Equal(t, output+block, estimate(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3}))
	pair := func(s tiffSpec) (int64, int64) { return tiffDecodeBytes(bytes.NewReader(tiffStream(t, s)), cfg) }
	t.Run("AllocatedEqualsEstimate", func(t *testing.T) {
		e, a := pair(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3})
		assert.Equal(t, e, a)
		setMaxDecodeBytes(t, 200000)
		e, a = pair(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 8, Inflate: 6})
		assert.Equal(t, output+4*100*50*6+tiffReaderBytes, e)
		assert.Equal(t, e, a)
	})
	t.Run("WorstCaseWithinBudget", func(t *testing.T) {
		assert.Equal(t, output+4*limit+tiffReaderBytes, estimate(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 8}))
		assert.Equal(t, output+6*limit+tiffReaderBytes, estimate(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 32773}))
	})
	t.Run("Measured", func(t *testing.T) {
		// Between the declared size and the decoder's limit.
		setMaxDecodeBytes(t, 200000)
		assert.Equal(t, output+4*block+tiffReaderBytes, estimate(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 8}))
		assert.Equal(t, output+6*block+tiffReaderBytes, estimate(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 32773}))
		assert.Equal(t, output+4*100*50*6+tiffReaderBytes, estimate(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 8, Inflate: 6, BigEndian: true}))
		// A stream that decompresses past the declared samples is charged for what it holds.
		assert.Equal(t, output+4*100*50*6+tiffReaderBytes, estimate(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 8, Inflate: 6}))
		// PackBits stops at the run that crosses the limit, as the decoder does.
		packBits := estimate(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 32773, Inflate: 9})
		assert.GreaterOrEqual(t, packBits, output+6*limit+tiffReaderBytes)
		assert.LessOrEqual(t, packBits, output+6*(limit+128)+tiffReaderBytes)
	})
	t.Run("PackBitsStrips", func(t *testing.T) {
		// Buffers of earlier blocks are garbage and charged up to the size of the output.
		spec := tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 32773, RowsPerStrip: 2}
		strip, blocks := int64(100*2*3), int64(25)
		stripOutput := int64(100*50*4) + blocks*16
		discarded := min(6*(blocks-1), stripOutput/strip+1)
		readers := min(blocks*tiffReaderBytes, stripOutput+tiffReaderBytes)
		assert.Equal(t, stripOutput+(6+discarded)*100*2*8+readers, estimate(spec))
		_, allocated := tiffDecodeBytes(bytes.NewReader(tiffStream(t, spec)), cfg)
		assert.Equal(t, stripOutput+6*blocks*100*2*8+blocks*tiffReaderBytes, allocated)
		// Between the declared size and the decoder's limit, so the strips are measured.
		setMaxDecodeBytes(t, 130000)
		assert.Equal(t, stripOutput+(6+discarded)*strip+readers, estimate(spec))
	})
	t.Run("UnreadableOffsets", func(t *testing.T) {
		// Blocks that cannot be measured are charged at their declared size, not refused at the limit.
		data := tiffStream(t, tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 8, RowsPerStrip: 16})
		layout, err := readTiffLayout(bytes.NewReader(data), 100, 50)
		require.NoError(t, err)
		// The offsets entry points past the end of the file.
		i := bytes.Index(data, layout.offsets)
		require.Positive(t, i)
		binary.LittleEndian.PutUint32(data[i+8:], uint32(len(data))) //nolint:gosec // G115: test stream
		// Between the declared size and the decoder's limit, so the blocks would be measured.
		setMaxDecodeBytes(t, 120000)
		e, _ := tiffDecodeBytes(bytes.NewReader(data), cfg)
		stripOutput := int64(100*50*4) + 4*16
		assert.Equal(t, stripOutput+4*100*16*3+stripOutput+tiffReaderBytes, e)
	})
	t.Run("ManySmallBlocks", func(t *testing.T) {
		// Decompressors and buffers dropped between blocks are reclaimed, so they count up to the
		// output in the estimate and in full in the total allocated.
		spec := tiffSpec{Width: 256, Height: 256, Bits: 8, Samples: 3, Compression: 5, TileWidth: 16}
		tiles := int64(256)
		tileOutput := int64(256*256*4) + tiles*16
		e, a := tiffDecodeBytes(bytes.NewReader(tiffStream(t, spec)), image.Config{Width: 256, Height: 256, ColorModel: color.RGBAModel})
		assert.Equal(t, tileOutput+4*16*16*8+tileOutput+tiffReaderBytes, e)
		assert.Equal(t, tileOutput+4*16*16*8+tiles*tiffReaderBytes, a)
		stripSpec := tiffSpec{Width: 256, Height: 256, Bits: 8, Samples: 3, RowsPerStrip: 1}
		e, a = tiffDecodeBytes(bytes.NewReader(tiffStream(t, stripSpec)), image.Config{Width: 256, Height: 256, ColorModel: color.RGBAModel})
		stripOutput := int64(256*256*4) + 256*16
		assert.Equal(t, stripOutput+256*3+min(255*256*3, stripOutput), e)
		assert.Equal(t, stripOutput+256*256*3, a)
	})
	t.Run("UnsupportedCompression", func(t *testing.T) {
		// The decoder allocates the output before it reports a compression it does not support.
		for _, compression := range []uint16{2, 6, 7, 34712} {
			e, a := tiffDecodeBytes(bytes.NewReader(tiffStream(t, tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: compression})), cfg)
			assert.Equal(t, output, e, compression)
			assert.Equal(t, output, a, compression)
		}
		data := tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 16, Samples: 3, Compression: 7})
		setMaxDecodeBytes(t, 4<<20)
		_, _, err := DecodeImageData(data)
		assert.ErrorIs(t, err, ErrImageTooLarge)
		setMaxDecodeBytes(t, 64<<20)
		_, _, err = DecodeImageData(data)
		require.Error(t, err)
		assert.NotErrorIs(t, err, ErrImageTooLarge)
		assert.ErrorContains(t, err, "compression value 7")
	})
	t.Run("DeclaredAboveBudget", func(t *testing.T) {
		// Blocks are not measured when their declared size alone exceeds the budget.
		setMaxDecodeBytes(t, output)
		assert.Equal(t, output+4*block+tiffReaderBytes, estimate(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 8, Inflate: 6}))
	})
	t.Run("Fallback", func(t *testing.T) {
		// Without a readable layout, nothing is estimated and the file is left to the decoder.
		fallback, allocated := tiffDecodeBytes(bytes.NewReader([]byte("II*\x00\xff\xff\x00\x00")), cfg)
		assert.Zero(t, fallback)
		assert.Zero(t, allocated)
	})
	t.Run("SamplesTagOutOfRange", func(t *testing.T) {
		hostile := estimate(tiffSpec{Width: 100, Height: 50, Bits: 16, Samples: 3, Compression: 32773, SamplesTag: 0xFFFFFFFF})
		assert.Equal(t, estimate(tiffSpec{Width: 100, Height: 50, Bits: 16, Samples: 3, Compression: 32773}), hostile)
	})
}

// TestWebpDecodeBytes verifies that lossy, alpha and lossless frames are told apart by their chunks.
func TestWebpDecodeBytes(t *testing.T) {
	cfg := image.Config{Width: 1001, Height: 753}
	lossy := int64(1008 * 768 * 3 / 2)
	lossless := int64(1001 * 753 * webpLosslessBytes)
	assert.Equal(t, lossy, webpDecodeBytes(bytes.NewReader(readJpegFixture(t, "decode-lossy.webp")), cfg))
	assert.Equal(t, lossy+1001*753+lossless, webpDecodeBytes(bytes.NewReader(readJpegFixture(t, "decode-alpha.webp")), cfg))
	assert.Equal(t, lossless, webpDecodeBytes(bytes.NewReader(readJpegFixture(t, "decode-lossless.webp")), cfg))
	assert.Equal(t, lossy, webpDecodeBytes(bytes.NewReader([]byte("RIFF")), cfg))
	t.Run("OddChunk", func(t *testing.T) {
		// Chunks are padded to an even size, so an odd unknown chunk is skipped with its padding byte.
		stream := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00"), make([]byte, 10)...)
		stream = append(stream, "XTRA\x03\x00\x00\x00abc\x00VP8L\x00\x00\x00\x00"...)
		assert.Equal(t, lossless, webpDecodeBytes(bytes.NewReader(stream), cfg))
	})
	t.Run("ManyChunks", func(t *testing.T) {
		stream := append([]byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00"), make([]byte, 10)...)
		for range 2000 {
			stream = append(stream, "XTRA\x00\x00\x00\x00"...)
		}
		stream = append(stream, "VP8L\x00\x00\x00\x00"...)
		assert.Equal(t, lossless, webpDecodeBytes(bytes.NewReader(stream), cfg))
	})
}

// TestCheckDecodeMemory verifies that every format is checked against the decode memory budget.
func TestCheckDecodeMemory(t *testing.T) {
	data := tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 16, Samples: 3, Compression: 8})
	t.Run("AboveBudget", func(t *testing.T) {
		setMaxDecodeBytes(t, 16<<20)
		_, _, err := DecodeImageData(data)
		assert.ErrorIs(t, err, ErrImageTooLarge)
		assert.ErrorContains(t, err, "1001x753 TIFF needs an estimated")
		var allocErr error
		allocated := allocBytes(func() { _, _, allocErr = DecodeImageData(data) })
		require.ErrorIs(t, allocErr, ErrImageTooLarge)
		assert.Less(t, allocated, int64(2<<20))
	})
	t.Run("WithinBudget", func(t *testing.T) {
		_, format, err := DecodeImageData(data)
		require.NoError(t, err)
		assert.Equal(t, "tiff", format)
	})
	t.Run("LeavesTheReaderAtTheStart", func(t *testing.T) {
		jpegData := readJpegFixture(t, "progressive-444.jpg")
		reader := io.NewSectionReader(bytes.NewReader(jpegData), 0, int64(len(jpegData)))
		cfg, _, err := decodeConfig(reader, imageFormatJPEG)
		require.NoError(t, err)
		_, err = reader.Seek(0, io.SeekStart)
		require.NoError(t, err)
		estimate, allocated, err := checkDecodeMemory(reader, imageFormatJPEG, cfg)
		require.NoError(t, err)
		assert.Positive(t, estimate)
		assert.Equal(t, estimate, allocated)
		pos, err := reader.Seek(0, io.SeekCurrent)
		require.NoError(t, err)
		assert.Zero(t, pos)
	})
	t.Run("CollectsByAllocation", func(t *testing.T) {
		// PackBits strips are charged up to the output, but every strip is allocated, which decides
		// whether garbage is collected first.
		strips := tiffStream(t, tiffSpec{Width: 1001, Height: 753, Bits: 8, Samples: 1, Compression: 32773, RowsPerStrip: 16})
		estimate, allocated, _ := imageDecodeBytes(bytes.NewReader(strips), imageFormatTIFF, image.Config{Width: 1001, Height: 753, ColorModel: color.GrayModel})
		require.Less(t, 2*estimate, allocated)
		previous := MinDecodeCollectBytes
		MinDecodeCollectBytes = (estimate + allocated) / 2
		setMaxDecodeBytes(t, 0)
		gcPercent := debug.SetGCPercent(-1)
		t.Cleanup(func() { MinDecodeCollectBytes = previous; debug.SetGCPercent(gcPercent) })
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, _, err := DecodeImageData(strips)
		runtime.ReadMemStats(&after)
		require.NoError(t, err)
		assert.Greater(t, after.NumGC, before.NumGC)
	})
	t.Run("CollectsBeforeLargeDecode", func(t *testing.T) {
		previous := MinDecodeCollectBytes
		MinDecodeCollectBytes = 1
		setMaxDecodeBytes(t, 64<<20)
		// Automatic collections are paused, so that only the decode path can start one.
		gcPercent := debug.SetGCPercent(-1)
		t.Cleanup(func() { MinDecodeCollectBytes = previous; debug.SetGCPercent(gcPercent) })
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, _, err := DecodeImageData(data)
		runtime.ReadMemStats(&after)
		require.NoError(t, err)
		assert.Greater(t, after.NumGC, before.NumGC)
	})
}

// TestImageDecodeBytes_Saturates verifies that geometries no decoder accepts are charged one byte per
// pixel instead of a product that could wrap.
func TestImageDecodeBytes_Saturates(t *testing.T) {
	cfg := image.Config{Width: math.MaxInt32, Height: math.MaxInt32}
	for _, format := range []imageFormat{imageFormatPNG, imageFormatGIF, imageFormatBMP, imageFormatTIFF, imageFormatWEBP} {
		estimate, _, _ := imageDecodeBytes(bytes.NewReader(nil), format, cfg)
		assert.Equal(t, int64(math.MaxInt32)*math.MaxInt32, estimate, format)
	}
	t.Run("PackBitsStrips", func(t *testing.T) {
		// One-bit single-row PackBits strips just below the threshold must not wrap either.
		data := tiffStream(t, tiffSpec{Width: 64, Height: 64, Bits: 1, Samples: 1, Compression: 32773, RowsPerStrip: 1})
		cfg := image.Config{Width: 1 << 30, Height: math.MaxInt64 / 256 >> 30, ColorModel: color.GrayModel}
		estimate, _, _ := imageDecodeBytes(bytes.NewReader(data), imageFormatTIFF, cfg)
		assert.Positive(t, estimate)
		assert.Less(t, estimate, int64(math.MaxInt64))
		estimate, _, _ = imageDecodeBytes(bytes.NewReader(data), imageFormatTIFF, image.Config{Width: 1 << 32, Height: 1<<25 - 1, ColorModel: color.GrayModel})
		assert.Equal(t, int64(1<<32)*(1<<25-1), estimate)
	})
	t.Run("Gif", func(t *testing.T) {
		estimate, allocated, desc := imageDecodeBytes(bytes.NewReader(nil), imageFormatGIF, image.Config{Width: 100, Height: 50})
		assert.Equal(t, int64(2*100*50+decodeOverhead), estimate)
		assert.Equal(t, estimate, allocated)
		assert.Equal(t, "100x50 GIF", desc)
	})
}

// TestPackBitsBytes verifies that PackBits runs and literals are counted up to the limit.
func TestPackBitsBytes(t *testing.T) {
	count := func(data []byte, limit int64) int64 {
		return packBitsBytes(bufio.NewReader(bytes.NewReader(data)), limit)
	}
	assert.Equal(t, int64(128+3+0), count([]byte{0x81, 0, 2, 'a', 'b', 'c', 0x80}, 1000))
	assert.Equal(t, int64(128), count([]byte{0x81, 0, 0x81, 0}, 100))
	assert.Equal(t, int64(0), count([]byte{5, 'a'}, 100))
	assert.Equal(t, int64(0), count(nil, 100))
}

// TestTiffMeasureBlocks verifies that the largest decompressed block is measured for each compression.
func TestTiffMeasureBlocks(t *testing.T) {
	measure := func(s tiffSpec) int64 {
		data := tiffStream(t, s)
		layout, err := readTiffLayout(bytes.NewReader(data), int64(s.Width), int64(s.Height))
		require.NoError(t, err)
		n, err := tiffMeasureBlocks(bytes.NewReader(data), layout, layout.BlockWidth*layout.BlockHeight*8)
		require.NoError(t, err)
		return n
	}
	assert.Equal(t, int64(100*16*3), measure(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 8, RowsPerStrip: 16}))
	assert.Equal(t, int64(100*50*3), measure(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 32773}))
	assert.Equal(t, int64(100*50*8), measure(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 1, Compression: 8, Inflate: 20}))
	// The largest block is the last one, so every block is read, through one reset decompressor.
	assert.Equal(t, int64(100*2*16), measure(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 1, Compression: 8, RowsPerStrip: 16, Inflate: 16, InflateLast: true}))
	assert.Equal(t, int64(100*2*16), measure(tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 1, Compression: 32773, RowsPerStrip: 16, Inflate: 16, InflateLast: true}))
	t.Run("LZW", func(t *testing.T) {
		data := readJpegFixture(t, "decode-lzw.tif")
		layout, err := readTiffLayout(bytes.NewReader(data), 1001, 753)
		require.NoError(t, err)
		require.Equal(t, uint32(5), layout.Compression)
		n, err := tiffMeasureBlocks(bytes.NewReader(data), layout, layout.BlockWidth*layout.BlockHeight*8)
		require.NoError(t, err)
		assert.Equal(t, int64(1001*753*6), n)
	})
	t.Run("MissingOffsets", func(t *testing.T) {
		data := tiffStream(t, tiffSpec{Width: 100, Height: 50, Bits: 8, Samples: 3, Compression: 8})
		layout, err := readTiffLayout(bytes.NewReader(data), 100, 50)
		require.NoError(t, err)
		layout.offsets = nil
		_, err = tiffMeasureBlocks(bytes.NewReader(data), layout, 100*50*8)
		assert.Error(t, err)
	})
}

// TestTiffByteOrder verifies that only classic TIFF headers are recognized.
func TestTiffByteOrder(t *testing.T) {
	order, ok := tiffByteOrder([]byte("II*\x00"))
	assert.True(t, ok)
	assert.Equal(t, binary.LittleEndian, order)
	order, ok = tiffByteOrder([]byte("MM\x00*"))
	assert.True(t, ok)
	assert.Equal(t, binary.BigEndian, order)
	_, ok = tiffByteOrder([]byte("II"))
	assert.False(t, ok)
	_, ok = tiffByteOrder([]byte("II+\x00"))
	assert.False(t, ok)
}

// TestTiffValues_DeclaredCount verifies that values are not allocated beyond the end of the reader.
func TestTiffValues_DeclaredCount(t *testing.T) {
	le := binary.LittleEndian
	entry := le.AppendUint16(nil, 273)
	entry = le.AppendUint16(entry, 4)
	entry = le.AppendUint32(entry, 1<<26)
	entry = le.AppendUint32(entry, 4)
	data := make([]byte, 4096)
	var values []uint32
	allocated := allocBytes(func() { values = tiffValues(bytes.NewReader(data), le, entry, 1<<26) })
	assert.Empty(t, values)
	assert.Less(t, allocated, int64(1<<20))
	assert.Len(t, tiffValues(bytes.NewReader(data), le, entry, 1023), 1023)
	t.Run("SmallTiles", func(t *testing.T) {
		layout, err := readTiffLayout(bytes.NewReader(tiffStream(t, tiffSpec{Width: 64, Height: 64, Bits: 8, Samples: 1, TileWidth: 7})), 64, 64)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
		assert.Zero(t, layout.Blocks)
		_, err = readTiffLayout(bytes.NewReader(tiffStream(t, tiffSpec{Width: 64, Height: 64, Bits: 8, Samples: 1, TileWidth: 8})), 64, 64)
		assert.NoError(t, err)
	})
	t.Run("TooManyBlocks", func(t *testing.T) {
		data := tiffStream(t, tiffSpec{Width: 64, Height: 64, Bits: 8, Samples: 1, RowsPerStrip: 1})
		_, err := readTiffLayout(bytes.NewReader(data), 64, math.MaxInt32/4+1)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
		layout, err := readTiffLayout(bytes.NewReader(data), 64, math.MaxInt32/4)
		require.NoError(t, err)
		assert.Equal(t, int64(math.MaxInt32/4), layout.Blocks)
	})
}
