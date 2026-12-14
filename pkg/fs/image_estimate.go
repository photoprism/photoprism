package fs

import (
	"bufio"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"

	"golang.org/x/image/tiff/lzw"
)

const (
	// tiffChunkBytes is the block size above which x/image/tiff reads uncompressed data in chunks.
	tiffChunkBytes = 10 * MB
	// tiffReaderBytes covers the decompressor x/image/tiff creates for each compressed block.
	tiffReaderBytes = 48 * KB
	// webpLosslessBytes is the most memory per pixel a lossless WebP decode allocates, including a
	// color indexing transform that bundles pixels and the subsampled transform and entropy images.
	webpLosslessBytes = 7
)

// sizedReaderAt is a reader with a known size, so that values a header declares can be checked
// against it before they are read.
type sizedReaderAt interface {
	io.ReaderAt
	Size() int64
}

// imageDecodeBytes estimates the memory the native decoder of a format other than JPEG needs for the
// image, the total it allocates including buffers it drops along the way, and a description for errors.
func imageDecodeBytes(reader sizedReaderAt, format imageFormat, cfg image.Config) (estimate, allocated int64, desc string) {
	pixels := int64(max(cfg.Width, 0)) * int64(max(cfg.Height, 0))
	geometry := fmt.Sprintf("%dx%d", cfg.Width, cfg.Height)

	// No estimate below exceeds 256 bytes per pixel, and the TIFF block count is bounded, so larger
	// geometries are charged one byte per pixel, which every decoder needs at least.
	if pixels > math.MaxInt64/256 {
		return pixels, pixels, geometry
	}

	switch format {
	case imageFormatPNG:
		estimate, desc = pngDecodeBytes(reader, cfg), geometry+" PNG"
	case imageFormatGIF:
		// An interlaced frame is reordered through a second buffer.
		estimate, desc = 2*pixels, geometry+" GIF"
	case imageFormatBMP:
		estimate, desc = pixels*colorModelBytes(cfg.ColorModel), geometry+" BMP"
	case imageFormatTIFF:
		estimate, allocated = tiffDecodeBytes(reader, cfg)
		return estimate + decodeOverhead, allocated + decodeOverhead, geometry + " TIFF"
	case imageFormatWEBP:
		estimate, desc = webpDecodeBytes(reader, cfg), geometry+" WebP"
	default:
		return 0, 0, geometry
	}

	return estimate + decodeOverhead, estimate + decodeOverhead, desc
}

// colorModelBytes returns the bytes per pixel of the image type a decoder returns for a color model,
// assuming 8 bytes for models it does not know.
func colorModelBytes(model color.Model) int64 {
	switch model {
	case color.GrayModel, color.AlphaModel:
		return 1
	case color.Gray16Model, color.Alpha16Model:
		return 2
	case color.RGBAModel, color.NRGBAModel, color.CMYKModel:
		return 4
	case color.YCbCrModel:
		return 3
	}

	if _, ok := model.(color.Palette); ok {
		return 1
	}

	return 8
}

// pngDecodeBytes estimates the output image of Go's image/png decoder from the IHDR chunk and the
// presence of a tRNS chunk, doubled for interlaced images, which are decoded pass by pass.
func pngDecodeBytes(reader sizedReaderAt, cfg image.Config) int64 {
	width, height := int64(max(cfg.Width, 0)), int64(max(cfg.Height, 0))

	var ihdr [13]byte
	if _, err := reader.ReadAt(ihdr[:], 16); err != nil {
		return 0
	}

	depth, colorType, interlaced := int64(ihdr[8]), ihdr[9], ihdr[12] != 0
	transparent := pngHasTransparency(reader)

	// Output bytes per pixel by color type, as in readImagePass.
	var perPixel int64

	switch {
	case colorType == 3:
		perPixel = 1
	case colorType == 0 && !transparent && depth == 16:
		perPixel = 2
	case colorType == 0 && !transparent:
		perPixel = 1
	case depth == 16:
		perPixel = 8
	default:
		perPixel = 4
	}

	total := width * height * perPixel

	if interlaced {
		total *= 2
	}

	// Measured allocations exceed the output planes by up to 6% for 16-bit images.
	total += total / 8

	// Two rows of raw samples with their filter byte.
	samples := int64(1)

	switch colorType {
	case 2:
		samples = 3
	case 4:
		samples = 2
	case 6:
		samples = 4
	}

	total += 2 * (1 + (width*samples*max(depth, 1)+7)/8)

	return total
}

// pngHasTransparency reports whether a tRNS chunk precedes the image data of a PNG stream, reading only
// the chunk headers in order, as the decoder does.
func pngHasTransparency(reader sizedReaderAt) bool {
	r := bufio.NewReader(io.NewSectionReader(reader, 8, max(reader.Size()-8, 0)))

	var chunk [8]byte

	for {
		if _, err := io.ReadFull(r, chunk[:]); err != nil {
			return false
		}

		switch string(chunk[4:8]) {
		case "tRNS":
			return true
		case "IDAT", "IEND":
			return false
		}

		if _, err := r.Discard(int(binary.BigEndian.Uint32(chunk[:4])) + 4); err != nil {
			return false
		}
	}
}

// tiffLayout describes the strips or tiles of the first image in a TIFF file.
type tiffLayout struct {
	BlockWidth, BlockHeight int64
	Blocks                  int64
	BitsPerPixel            int64
	Compression             uint32
	order                   binary.ByteOrder
	offsets, counts         []byte // IFD entries of the block offsets and byte counts the decoder reads.
}

// tiffDecodeBytes estimates what x/image/tiff needs: the output image, a decompressor per block, and
// a buffer that grows to about four times the largest decompressed block, or six times for PackBits.
// Buffers and decompressors dropped between blocks count up to the size of the output, where the
// garbage collector reclaims them, and in full in the total allocated, which it also returns.
func tiffDecodeBytes(reader sizedReaderAt, cfg image.Config) (estimate, allocated int64) {
	width, height := int64(max(cfg.Width, 0)), int64(max(cfg.Height, 0))
	output := width * height * colorModelBytes(cfg.ColorModel)

	layout, err := readTiffLayout(reader, width, height)

	// Without a layout to estimate from, the file is left to the decoder.
	if err != nil {
		return 0, 0
	}

	// The decoder keeps the offset and byte count of every block as a uint.
	output += layout.Blocks * 16
	block := (layout.BlockWidth*layout.BitsPerPixel + 7) / 8 * layout.BlockHeight

	// Uncompressed blocks are read into a new buffer each time, in chunks above tiffChunkBytes. For a
	// compression it does not support, the decoder allocates the output before it reports the error.
	switch layout.Compression {
	case 3, 4, 5, 8, 32946, 32773:
	case 0, 1:
		chunked := int64(0)

		if block >= tiffChunkBytes {
			chunked = 3 * block
		}

		dropped := (layout.Blocks - 1) * block

		return output + block + min(dropped, output) + chunked, output + block + dropped + chunked
	default:
		return output, output
	}

	growth, discarded, dropped := int64(4), int64(0), int64(0)

	if layout.Compression == 32773 {
		// PackBits allocates a new buffer for every block.
		growth, dropped = 6, 6*(layout.Blocks-1)
		discarded = min(dropped, output/max(block, 1)+1)
	}

	readers := layout.Blocks * tiffReaderBytes
	charge := func(b int64) (int64, int64) {
		return output + (growth+discarded)*b + min(readers, output+tiffReaderBytes), output + (growth+dropped)*b + readers
	}

	// A deflate, LZW or PackBits block decompresses to as many bytes as its stream holds, up to the
	// decoder's limit of 8 bytes per pixel. It is measured only if that limit does not fit the budget.
	switch layout.Compression {
	case 5, 8, 32946, 32773:
		limit := layout.BlockWidth * layout.BlockHeight * 8

		if worst, _ := charge(limit); MaxDecodeBytes <= 0 || worst <= MaxDecodeBytes {
			return charge(limit)
		} else if declared, _ := charge(block); declared > MaxDecodeBytes {
			return charge(block)
		} else if measured, measureErr := tiffMeasureBlocks(reader, layout, limit); measureErr != nil {
			return charge(block)
		} else {
			block = max(block, measured)
		}
	}

	return charge(block)
}

// tiffMeasureBlocks returns the most bytes a deflate, LZW or PackBits block of the layout decompresses
// to, up to limit, without keeping the data.
func tiffMeasureBlocks(reader sizedReaderAt, layout tiffLayout, limit int64) (int64, error) {
	offsets := tiffValues(reader, layout.order, layout.offsets, layout.Blocks)
	counts := tiffValues(reader, layout.order, layout.counts, layout.Blocks)

	if int64(len(offsets)) < layout.Blocks || int64(len(counts)) < layout.Blocks {
		return 0, errUnsupportedImageFormat
	}

	var largest int64
	var inflate io.ReadCloser

	for i := range layout.Blocks {
		section := io.NewSectionReader(reader, int64(offsets[i]), int64(counts[i]))

		var n int64

		switch layout.Compression {
		case 5:
			r := lzw.NewReader(section, lzw.MSB, 8)
			n, _ = io.Copy(io.Discard, io.LimitReader(r, limit))
			_ = r.Close()
		case 32773:
			n = packBitsBytes(bufio.NewReader(section), limit)
		default:
			var err error

			if inflate == nil {
				inflate, err = zlib.NewReader(section)
			} else {
				err = inflate.(zlib.Resetter).Reset(section, nil)
			}

			if err == nil {
				n, _ = io.Copy(io.Discard, io.LimitReader(inflate, limit))
			}
		}

		largest = max(largest, n)
	}

	return largest, nil
}

// packBitsBytes returns how many bytes a PackBits stream decodes to, stopping once it exceeds limit.
func packBitsBytes(r *bufio.Reader, limit int64) (n int64) {
	for n <= limit {
		b, err := r.ReadByte()

		if err != nil {
			return n
		}

		switch code := int64(int8(b)); { //nolint:gosec // G115: PackBits codes are signed bytes
		case code >= 0:
			if _, err = r.Discard(int(code + 1)); err != nil {
				return n
			}

			n += code + 1
		case code == -128:
		default:
			if _, err = r.ReadByte(); err != nil {
				return n
			}

			n += 1 - code
		}
	}

	return n
}

// readTiffLayout reads the block size, bits per pixel and compression of the first IFD of a classic
// TIFF file, using the defaults x/image/tiff applies to missing tags.
func readTiffLayout(reader sizedReaderAt, width, height int64) (layout tiffLayout, err error) {
	var header [8]byte
	if _, err = reader.ReadAt(header[:], 0); err != nil {
		return layout, err
	}

	order, ok := tiffByteOrder(header[:])
	if !ok {
		return layout, errUnsupportedImageFormat
	}

	layout.order = order

	offset := int64(order.Uint32(header[4:8]))

	var count [2]byte
	if _, err = reader.ReadAt(count[:], offset); err != nil {
		return layout, err
	}

	entries := make([]byte, 12*int(order.Uint16(count[:])))
	if _, err = reader.ReadAt(entries, offset+2); err != nil {
		return layout, err
	}

	samples, bits, rowsPerStrip, tileWidth, tileHeight := int64(1), int64(1), int64(0), int64(0), int64(0)
	var stripOffsets, stripCounts, tileOffsets, tileCounts []byte

	for e := 0; e+12 <= len(entries); e += 12 {
		entry := entries[e : e+12]
		value := uint32(0)

		if values := tiffValues(reader, order, entry, 1); len(values) > 0 {
			value = values[0]
		}

		// The decoder counts samples by the values of BitsPerSample, and accepts at most four of 16 bits.
		switch order.Uint16(entry[0:2]) {
		case 258:
			bits, samples = min(int64(value), 16), min(int64(order.Uint32(entry[4:8])), 4)
		case 259:
			layout.Compression = value
		case 273:
			stripOffsets = entry
		case 324:
			tileOffsets = entry
		case 278:
			rowsPerStrip = int64(value)
		case 279:
			stripCounts = entry
		case 325:
			tileCounts = entry
		case 322:
			tileWidth = int64(value)
		case 323:
			tileHeight = int64(value)
		}
	}

	layout.BitsPerPixel = max(samples, 1) * max(bits, 1)
	layout.BlockWidth, layout.BlockHeight = width, height

	// The decoder reads tile arrays for tiled images and strip arrays otherwise, and refuses tiles more
	// than 16 pixels wider or higher than the image once they exceed 1024.
	if tileWidth > 0 {
		layout.BlockWidth = min(tileWidth, max(width, 1024)+16)
		layout.BlockHeight = min(max(tileHeight, 0), max(height, 1024)+16)
		layout.offsets, layout.counts = tileOffsets, tileCounts
	} else {
		if rowsPerStrip > 0 && rowsPerStrip < height {
			layout.BlockHeight = rowsPerStrip
		}

		layout.offsets, layout.counts = stripOffsets, stripCounts
	}

	// The decoder refuses tiles below 8x8 and block counts above math.MaxInt32/4.
	if tileWidth > 0 && (layout.BlockWidth < 8 || layout.BlockHeight < 8) || layout.BlockWidth <= 0 || layout.BlockHeight <= 0 {
		return layout, errUnsupportedImageFormat
	}

	layout.Blocks = ((width + layout.BlockWidth - 1) / layout.BlockWidth) * ((height + layout.BlockHeight - 1) / layout.BlockHeight)

	if layout.Blocks > math.MaxInt32/4 {
		return layout, errUnsupportedImageFormat
	}

	return layout, nil
}

// tiffValues returns up to n BYTE, SHORT or LONG values of an IFD entry, reading them from their offset
// when they do not fit into the entry, or none for other types.
func tiffValues(reader sizedReaderAt, order binary.ByteOrder, entry []byte, n int64) []uint32 {
	if len(entry) < 12 || n <= 0 {
		return nil
	}

	typ, count := order.Uint16(entry[2:4]), int64(order.Uint32(entry[4:8]))

	var size int64

	switch typ {
	case 1:
		size = 1
	case 3:
		size = 2
	case 4:
		size = 4
	default:
		return nil
	}

	// Whether the values are stored inline depends on all of them, not on the ones read.
	inline := count*size <= 4
	count = min(count, n)
	data := entry[8:12]

	if !inline {
		// Values that would extend past the end of the reader are not allocated.
		if int64(order.Uint32(entry[8:12]))+count*size > reader.Size() {
			return nil
		}

		data = make([]byte, count*size)
		if _, err := reader.ReadAt(data, int64(order.Uint32(entry[8:12]))); err != nil {
			return nil
		}
	}

	values := make([]uint32, 0, count)

	for i := range count {
		switch size {
		case 1:
			values = append(values, uint32(data[i]))
		case 2:
			values = append(values, uint32(order.Uint16(data[2*i:])))
		default:
			values = append(values, order.Uint32(data[4*i:]))
		}
	}

	return values
}

// webpDecodeBytes estimates what x/image/webp allocates: 4:2:0 planes padded to macroblocks for a
// lossy frame, plus an alpha plane and its lossless decode, or webpLosslessBytes per pixel. Without a
// frame chunk, it returns the lossy planes every frame type needs.
func webpDecodeBytes(reader sizedReaderAt, cfg image.Config) int64 {
	width, height := int64(max(cfg.Width, 0)), int64(max(cfg.Height, 0))
	lossless := width * height * webpLosslessBytes
	lossy := (width + 15) / 16 * 16 * ((height + 15) / 16 * 16) * 3 / 2
	alpha := width*height + lossless

	// Chunk headers are read in order, as the decoder does, skipping each payload and its padding.
	r := bufio.NewReader(io.NewSectionReader(reader, 12, max(reader.Size()-12, 0)))

	var chunk [8]byte
	hasAlpha := false

	for {
		if _, err := io.ReadFull(r, chunk[:]); err != nil {
			return lossy
		}

		switch string(chunk[:4]) {
		case "VP8 ":
			if hasAlpha {
				return lossy + alpha
			}

			return lossy
		case "VP8L":
			return lossless
		case "ALPH":
			hasAlpha = true
		}

		size := int64(binary.LittleEndian.Uint32(chunk[4:8]))

		if _, err := r.Discard(int(size + size%2)); err != nil {
			return lossy
		}
	}
}
