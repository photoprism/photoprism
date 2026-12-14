package fs

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
)

const (
	// heifMaxBoxes limits the boxes read in one box or file, and the item associations and references.
	heifMaxBoxes = 100000
	// heifMaxMetaBytes limits the size of the meta box, which holds item and property tables only.
	heifMaxMetaBytes = 16 * MB
)

// errHeifBoxLimit is returned when a box holds more than heifMaxBoxes boxes.
var errHeifBoxLimit = fmt.Errorf("%w: too many boxes", errUnsupportedImageFormat)

// heifImageTypes lists the item types of coded and derived images.
var heifImageTypes = []string{"hvc1", "hev1", "av01", "avc1", "vvc1", "jpeg", "j2k1", "unci", "mski", "grid", "iovl", "iden", "tmap"}

// heifUnlistedTypes lists image item types that libheif does not list as top-level images, so heif-dec does not
// write them.
var heifUnlistedTypes = []string{"hev1", "tmap"}

// heifDerivedTypes lists the item types of derived images, whose inputs are referenced with dimg.
var heifDerivedTypes = []string{"grid", "iovl", "iden", "tmap"}

// heifExternalCodings lists the item codings that are decoded by an external converter rather than in-process,
// with the bytes per pixel it was measured to use; all other codings are decoded in-process.
var heifExternalCodings = map[string]int64{"j2k1": 17, "avc1": 5, "vvc1": 5, "unci": 10}

// heifDecoderCodings lists what heif-dec was measured to need per pixel for codings decoded in-process when
// libvips fails; other in-process codings are charged heifDecoderBytesPerPixel.
var heifDecoderCodings = map[string]int64{"av01": 10}

// heifDecoderBytesPerPixel is the least memory per pixel charged for a file decoded by heif-dec.
const heifDecoderBytesPerPixel = 5

// HeifInfo describes the images a HEIF or AVIF file declares in its meta box.
type HeifInfo struct {
	Primary image.Config // Size of the primary image.
	Images  int          // Number of top-level images, which decoders may write to separate files.
	Pixels  int64        // Pixels decoders read for all top-level images, with their inputs and alpha.
	Codings []string     // Codings of all coded items, e.g. hvc1, av01, j2k1 or unci, sorted.
	Depth   int          // Largest bits per channel of the coded items, or 0 if none declares it.
	Index   int          // Position of the primary image among the Outputs in item ID order, from 1.
	Outputs int          // Number of top-level images libheif lists and heif-dec writes, e.g. hev1 and tmap not.
}

// ExternalDecode reports whether the images use a coding that is decoded by an external converter.
func (info HeifInfo) ExternalDecode() bool {
	return info.externalBytesPerPixel() > 0
}

// ExternalDecodeBytes returns the memory an external converter is estimated to need for the images, or 0 if
// they are decoded in-process. More than 8 bits per channel are measured to need about 2.3 times as much.
func (info HeifInfo) ExternalDecodeBytes() int64 {
	return info.decodeBytes(info.externalBytesPerPixel())
}

// DecodeBytes returns the memory heif-dec is estimated to need for the images, whichever coding they use:
// at least 5 bytes per pixel, the rate of the costliest coding, and 2.5 times that above 8 bits.
func (info HeifInfo) DecodeBytes() int64 {
	perPixel := int64(heifDecoderBytesPerPixel)

	for _, coding := range info.Codings {
		perPixel = max(perPixel, heifExternalCodings[coding], heifDecoderCodings[coding])
	}

	return info.decodeBytes(perPixel)
}

// decodeBytes returns the memory the images need at the given bytes per pixel, 2.5 times that above 8 bits.
func (info HeifInfo) decodeBytes(perPixel int64) int64 {
	bytes := heifMul(info.Pixels, perPixel)

	if info.Depth > 8 {
		bytes = heifMul(bytes/2, 5)
	}

	return bytes
}

// externalBytesPerPixel returns the largest bytes per pixel of the external codings, or 0 if none is used.
func (info HeifInfo) externalBytesPerPixel() (bytes int64) {
	for _, coding := range info.Codings {
		bytes = max(bytes, heifExternalCodings[coding])
	}

	return bytes
}

// heifItem holds what the meta box declares about an item.
type heifItem struct {
	Type          string
	Depth         int
	Hidden        bool
	Width, Height int64
	Ispe          bool
	Aux           string
}

// heifRef is an item reference: the item it starts from and the items it points to.
type heifRef struct {
	Type string
	From uint32
	To   []uint32
}

// heifExtent is the location of item data, in the file (method 0) or the idat box (method 1).
type heifExtent struct {
	Method         uint16
	Offset, Length uint64
}

// heifBox is a box header within a byte slice or file.
type heifBox struct {
	Type          string
	Start, Header int64
	Size          int64
}

// heifWalk calls fn with the header of each box between start and end until it returns false.
func heifWalk(read func([]byte, int64) error, start, end int64, fn func(heifBox) bool) error {
	header := make([]byte, 16)

	for n, offset := 0, start; offset+8 <= end; n++ {
		if n >= heifMaxBoxes {
			return errHeifBoxLimit
		} else if err := read(header[:8], offset); err != nil {
			return err
		}

		size, typ, headerSize := int64(binary.BigEndian.Uint32(header[:4])), string(header[4:8]), int64(8)

		switch size {
		case 0:
			size = end - offset
		case 1:
			if err := read(header[8:16], offset+8); err != nil {
				return err
			}

			large := binary.BigEndian.Uint64(header[8:16])

			if large > uint64(end-offset) { //nolint:gosec // offset is below end
				return errUnsupportedImageFormat
			}

			size, headerSize = int64(large), 16 //nolint:gosec // checked above
		}

		if size < headerSize || size > end-offset {
			return errUnsupportedImageFormat
		} else if !fn(heifBox{Type: typ, Start: offset, Header: headerSize, Size: size}) {
			return nil
		}

		offset += size
	}

	return nil
}

// heifBoxes returns the headers of the boxes between start and end.
func heifBoxes(read func([]byte, int64) error, start, end int64) (boxes []heifBox, err error) {
	err = heifWalk(read, start, end, func(box heifBox) bool {
		boxes = append(boxes, box)
		return true
	})

	if err != nil {
		return nil, err
	}

	return boxes, nil
}

// heifFind returns the first box of one of the given types between start and end, reading no box after it.
func heifFind(read func([]byte, int64) error, start, end int64, types ...string) (found heifBox, ok bool, err error) {
	err = heifWalk(read, start, end, func(box heifBox) bool {
		found, ok = box, slices.Contains(types, box.Type)
		return !ok
	})

	return found, ok && err == nil, err
}

// sliceReader returns a read function for heifWalk that reads from data.
func sliceReader(data []byte) func([]byte, int64) error {
	return func(buf []byte, offset int64) error {
		if offset < 0 || offset+int64(len(buf)) > int64(len(data)) {
			return errUnsupportedImageFormat
		}

		copy(buf, data[offset:])

		return nil
	}
}

// HeifHeader returns the size of the primary image and the pixels of all top-level images a HEIF or AVIF file
// declares in its meta box, whatever brand its file type box names. A derived image such as a grid counts with
// its canvas and inputs, and an image with its alpha image. Thumbnails, other auxiliary images and the inputs of
// derived images are no top-level images. Files that decoders could read differently are refused.
func HeifHeader(reader sizedReaderAt) (info HeifInfo, err error) {
	fileRead := func(buf []byte, offset int64) error {
		_, readErr := reader.ReadAt(buf, offset)
		return readErr
	}

	// Decoders stop at the first malformed top-level box, so the walk ends there without an error.
	var metas []heifBox
	var compact bool

	if walkErr := heifWalk(fileRead, 0, reader.Size(), func(box heifBox) bool {
		switch box.Type {
		case "meta":
			metas = append(metas, box)
		case "mini":
			compact = true
		}

		return true
	}); errors.Is(walkErr, errHeifBoxLimit) {
		return info, walkErr
	}

	if compact || len(metas) != 1 || metas[0].Size > heifMaxMetaBytes {
		return info, errUnsupportedImageFormat
	}

	meta := make([]byte, metas[0].Size-metas[0].Header)

	if err = fileRead(meta, metas[0].Start+metas[0].Header); err != nil {
		return info, err
	} else if len(meta) < 4 {
		return info, errUnsupportedImageFormat
	}

	// The meta box is a full box: version and flags precede its children.
	return heifMeta(meta[4:], fileRead)
}

// heifMeta parses the children of a meta box, reading item data stored in the file with fileRead.
func heifMeta(meta []byte, fileRead func([]byte, int64) error) (info HeifInfo, err error) {
	be := binary.BigEndian
	metaRead := sliceReader(meta)

	children, err := heifBoxes(metaRead, 0, int64(len(meta)))

	if err != nil {
		return info, err
	}

	// body returns the content of a box after its header.
	body := func(box heifBox) []byte {
		return meta[box.Start+box.Header : box.Start+box.Size]
	}

	var primary uint32
	counts := make(map[string]int)
	var items map[uint32]*heifItem
	var refs []heifRef
	var properties []heifBox
	var associations [][]byte
	var locations map[uint32][]heifExtent
	var idat []byte

	for _, box := range children {
		data := body(box)

		// Decoders use the first of two boxes of a kind, so a file with two could be read differently.
		if counts[box.Type]++; counts[box.Type] > 1 && slices.Contains([]string{"pitm", "iinf", "iref", "iloc", "idat", "iprp"}, box.Type) {
			return info, errUnsupportedImageFormat
		}

		switch box.Type {
		case "pitm":

			switch {
			case len(data) >= 6 && data[0] == 0:
				primary = uint32(be.Uint16(data[4:6]))
			case len(data) >= 8:
				primary = be.Uint32(data[4:8])
			default:
				return info, errUnsupportedImageFormat
			}
		case "iinf":
			if items, err = heifItemInfos(data); err != nil {
				return info, err
			}
		case "iref":
			if refs, err = heifReferences(data); err != nil {
				return info, err
			}
		case "iloc":
			if locations, err = heifLocations(data); err != nil {
				return info, err
			}
		case "idat":
			idat = data
		case "iprp":
			boxes, boxesErr := heifBoxes(metaRead, box.Start+box.Header, box.Start+box.Size)

			if boxesErr != nil {
				return info, boxesErr
			}

			ipcos := 0

			for _, child := range boxes {
				switch child.Type {
				case "ipco":
					if ipcos++; ipcos > 1 {
						return info, errUnsupportedImageFormat
					}

					if properties, err = heifBoxes(metaRead, child.Start+child.Header, child.Start+child.Size); err != nil {
						return info, err
					}
				case "ipma":
					associations = append(associations, body(child))
				}
			}
		}
	}

	if counts["pitm"] != 1 || counts["iinf"] != 1 {
		return info, errUnsupportedImageFormat
	}

	// Each item has one association entry, whose first ispe sets its size; auxC names the type of an auxiliary image,
	// and an item with more than one is refused, since decoders may read either.
	seen := make(map[uint32]bool)
	auxC := make(map[uint32]bool)

	for _, data := range associations {
		if err = heifAssociations(data, func(id uint32, indices []int) error {
			if seen[id] {
				return errUnsupportedImageFormat
			}

			seen[id] = true
			item := items[id]

			if item == nil {
				return nil
			}

			for _, index := range indices {
				if index < 1 || index > len(properties) {
					continue
				}

				property := body(properties[index-1])

				switch properties[index-1].Type {
				case "ispe":
					if item.Ispe {
						continue
					} else if len(property) < 12 {
						return errUnsupportedImageFormat
					}

					item.Width, item.Height, item.Ispe = int64(be.Uint32(property[4:8])), int64(be.Uint32(property[8:12])), true
				case "pixi":
					// Number of channels, then the bits per channel of each.
					if len(property) > 5 {
						for _, bits := range property[5:min(len(property), 5+int(property[4]))] {
							item.Depth = max(item.Depth, int(bits))
						}
					}
				case "hvcC":
					// The luma and chroma bit depths minus 8 of the HEVC configuration, in case pixi is missing.
					if len(property) > 18 {
						item.Depth = max(item.Depth, 8+int(property[17]&7), 8+int(property[18]&7))
					}
				case "av1C":
					// The high_bitdepth and twelve_bit flags of the AV1 configuration.
					if len(property) > 2 {
						switch {
						case property[2]&0x60 == 0x60:
							item.Depth = max(item.Depth, 12)
						case property[2]&0x40 != 0:
							item.Depth = max(item.Depth, 10)
						default:
							item.Depth = max(item.Depth, 8)
						}
					}
				case "auxC":
					if auxC[id] {
						return errUnsupportedImageFormat
					}

					auxC[id] = true

					if len(property) > 4 {
						item.Aux, _, _ = strings.Cut(string(property[4:]), "\x00")
					}
				}
			}

			return nil
		}); err != nil {
			return info, err
		}
	}

	return heifCount(items, refs, primary, func(id uint32) (int64, int64, error) {
		return heifCanvas(locations[id], idat, fileRead, items[id].Type)
	})
}

// heifCount returns the primary image size and the pixels of the top-level images of the items, reading the
// canvas of a grid or overlay with canvas.
func heifCount(items map[uint32]*heifItem, refs []heifRef, primary uint32, canvas func(uint32) (int64, int64, error)) (info HeifInfo, err error) {
	inputs := make(map[uint32][]uint32)
	alpha := make(map[uint32][]uint32)
	excluded := make(map[uint32]bool)

	for _, ref := range refs {
		from := items[ref.From]

		switch {
		case from == nil:
			continue
		case ref.From == primary && (ref.Type == "thmb" || ref.Type == "auxl"):
			// Decoders do not show a thumbnail or auxiliary image as the primary image, but another one.
			return info, errUnsupportedImageFormat
		case ref.Type == "thmb":
			excluded[ref.From] = true
		case ref.Type == "auxl":
			excluded[ref.From] = true

			// Decoders read alpha images with the images they belong to.
			if strings.Contains(from.Aux, "alpha") || strings.HasSuffix(from.Aux, "auxid:1") {
				for _, to := range ref.To {
					alpha[to] = append(alpha[to], ref.From)
				}
			}
		case ref.Type == "dimg" && slices.Contains(heifDerivedTypes, from.Type):
			inputs[ref.From] = append(inputs[ref.From], ref.To...)

			// Hidden inputs are read with the derived image only; visible ones, and the inputs of a tone
			// map (tmap), remain images of their own.
			for _, to := range ref.To {
				if input := items[to]; input != nil && input.Hidden && from.Type != "tmap" {
					excluded[to] = true
				}
			}
		}
	}

	memo := make(map[uint32]int64)
	visiting := make(map[uint32]bool)

	var cost func(id uint32) (int64, error)

	// cost returns the pixels decoders read for an item: its size or canvas, its inputs and its alpha images.
	cost = func(id uint32) (int64, error) {
		if pixels, ok := memo[id]; ok {
			return pixels, nil
		} else if visiting[id] {
			return 0, errUnsupportedImageFormat
		}

		item := items[id]

		if item == nil || !item.Ispe || item.Width <= 0 || item.Height <= 0 {
			return 0, errUnsupportedImageFormat
		}

		visiting[id] = true
		defer delete(visiting, id)

		pixels := heifMul(item.Width, item.Height)

		if item.Type == "grid" || item.Type == "iovl" {
			width, height, canvasErr := canvas(id)

			if canvasErr != nil {
				return 0, canvasErr
			}

			pixels = max(pixels, heifMul(width, height))
		}

		for _, list := range [][]uint32{inputs[id], alpha[id]} {
			for _, input := range list {
				n, inputErr := cost(input)

				if inputErr != nil {
					return 0, inputErr
				}

				pixels = heifAdd(pixels, n)
			}
		}

		memo[id] = pixels

		return pixels, nil
	}

	main := items[primary]

	if main == nil || !slices.Contains(heifImageTypes, main.Type) {
		return info, errUnsupportedImageFormat
	} else if info.Pixels, err = cost(primary); err != nil {
		return info, err
	}

	width, height := main.Width, main.Height

	if main.Type == "grid" || main.Type == "iovl" {
		if w, h, canvasErr := canvas(primary); canvasErr == nil && heifMul(w, h) > heifMul(width, height) {
			width, height = w, h
		}
	}

	info.Primary = image.Config{Width: int(min(width, math.MaxInt32)), Height: int(min(height, math.MaxInt32)), ColorModel: color.RGBA64Model}
	info.Images, info.Index, info.Outputs = 1, 1, 1

	for id, item := range items {
		if id == primary || item.Hidden || excluded[id] || !slices.Contains(heifImageTypes, item.Type) {
			continue
		}

		n, costErr := cost(id)

		if costErr != nil {
			return info, costErr
		}

		info.Images++
		info.Pixels = heifAdd(info.Pixels, n)

		// libheif lists the top-level images in item ID order, which heif-dec numbers their files by.
		if slices.Contains(heifUnlistedTypes, item.Type) {
			continue
		} else if info.Outputs++; id < primary {
			info.Index++
		}
	}

	// The codings of all coded items are recorded, whether or not decoders read them for these images.
	for _, item := range items {
		if !slices.Contains(heifImageTypes, item.Type) || slices.Contains(heifDerivedTypes, item.Type) {
			continue
		} else if !slices.Contains(info.Codings, item.Type) {
			info.Codings = append(info.Codings, item.Type)
		}

		info.Depth = max(info.Depth, item.Depth)
	}

	slices.Sort(info.Codings)

	return info, nil
}

// heifMul returns a * b, saturated at math.MaxInt64 / 2.
func heifMul(a, b int64) int64 {
	if a <= 0 || b <= 0 {
		return 0
	} else if a > (math.MaxInt64/2)/b {
		return math.MaxInt64 / 2
	}

	return a * b
}

// heifAdd returns a + b, saturated at math.MaxInt64 / 2.
func heifAdd(a, b int64) int64 {
	if a = max(a, 0); b > math.MaxInt64/2-min(a, math.MaxInt64/2) {
		return math.MaxInt64 / 2
	}

	return a + max(b, 0)
}

// heifCanvas returns the output size in the descriptor of a grid or overlay image (iovl), read from the data
// extents of the item location box (iloc) in the idat box or the file.
func heifCanvas(extents []heifExtent, idat []byte, fileRead func([]byte, int64) error, typ string) (width, height int64, err error) {
	if len(extents) == 0 {
		return 0, 0, errUnsupportedImageFormat
	}

	be := binary.BigEndian
	data := make([]byte, 20)
	extent := extents[0]
	n := min(uint64(len(data)), extent.Length)

	if extent.Length == 0 {
		n = uint64(len(data))
	}

	switch extent.Method {
	case 0:
		if extent.Offset > math.MaxInt64 || fileRead == nil {
			return 0, 0, errUnsupportedImageFormat
		}

		if err = fileRead(data[:n], int64(extent.Offset)); err != nil { //nolint:gosec // checked above
			return 0, 0, errUnsupportedImageFormat
		}
	case 1:
		if extent.Offset >= uint64(len(idat)) {
			return 0, 0, errUnsupportedImageFormat
		}

		n = min(n, uint64(len(idat))-extent.Offset)
		copy(data, idat[extent.Offset:extent.Offset+n])
	default:
		return 0, 0, errUnsupportedImageFormat
	}

	// A grid has two version and flag bytes and two count bytes, an overlay four 16-bit fill values instead.
	offset := uint64(4)

	if typ == "iovl" {
		offset = 10
	}

	size := uint64(2)

	if data[1]&1 != 0 {
		size = 4
	}

	if n < offset+2*size {
		return 0, 0, errUnsupportedImageFormat
	} else if size == 2 {
		return int64(be.Uint16(data[offset:])), int64(be.Uint16(data[offset+2:])), nil
	}

	return int64(be.Uint32(data[offset:])), int64(be.Uint32(data[offset+4:])), nil
}

// heifItemInfos returns the items of an item info box (iinf) with their type and hidden flag, refusing an item
// declared twice.
func heifItemInfos(data []byte) (map[uint32]*heifItem, error) {
	be := binary.BigEndian

	if len(data) < 6 {
		return nil, errUnsupportedImageFormat
	}

	offset := int64(6)

	if data[0] != 0 {
		offset = 8
	}

	entries, err := heifBoxes(sliceReader(data), offset, int64(len(data)))

	if err != nil {
		return nil, err
	}

	items := make(map[uint32]*heifItem, len(entries))

	for _, entry := range entries {
		e := data[entry.Start+entry.Header : entry.Start+entry.Size]

		if entry.Type != "infe" || len(e) < 4 {
			continue
		}

		version, flags := e[0], be.Uint32(e[0:4])&0xFFFFFF

		var id uint32
		var typ []byte

		switch {
		case version == 2 && len(e) >= 12:
			id, typ = uint32(be.Uint16(e[4:6])), e[8:12]
		case version >= 3 && len(e) >= 14:
			id, typ = be.Uint32(e[4:8]), e[10:14]
		case version >= 2:
			return nil, errUnsupportedImageFormat
		default:
			continue
		}

		if items[id] != nil {
			return nil, errUnsupportedImageFormat
		}

		items[id] = &heifItem{Type: string(typ), Hidden: flags&1 != 0}
	}

	return items, nil
}

// heifReferences returns the references of an item reference box (iref).
func heifReferences(data []byte) ([]heifRef, error) {
	be := binary.BigEndian

	if len(data) < 4 {
		return nil, errUnsupportedImageFormat
	}

	idSize := int64(2)

	if data[0] != 0 {
		idSize = 4
	}

	boxes, err := heifBoxes(sliceReader(data), 4, int64(len(data)))

	if err != nil {
		return nil, err
	}

	id := func(b []byte) uint32 {
		if idSize == 2 {
			return uint32(be.Uint16(b))
		}

		return be.Uint32(b)
	}

	refs := make([]heifRef, 0, len(boxes))
	total := 0

	for _, box := range boxes {
		r := data[box.Start+box.Header : box.Start+box.Size]

		if int64(len(r)) < idSize+2 {
			return nil, errUnsupportedImageFormat
		}

		from, count := id(r), int64(be.Uint16(r[idSize:idSize+2]))

		if int64(len(r)) < idSize+2+count*idSize {
			return nil, errUnsupportedImageFormat
		} else if total += int(count); total > heifMaxBoxes {
			return nil, errUnsupportedImageFormat
		}

		ref := heifRef{Type: box.Type, From: from, To: make([]uint32, count)}

		for i := int64(0); i < count; i++ {
			ref.To[i] = id(r[idSize+2+i*idSize:])
		}

		refs = append(refs, ref)
	}

	return refs, nil
}

// heifLocations returns the data extents of the items in an item location box (iloc).
func heifLocations(data []byte) (map[uint32][]heifExtent, error) {
	be := binary.BigEndian

	if len(data) < 8 {
		return nil, errUnsupportedImageFormat
	}

	version := data[0]
	offsetSize, lengthSize, baseSize, indexSize := uint64(data[4]>>4), uint64(data[4]&15), uint64(data[5]>>4), uint64(0)

	if version == 1 || version == 2 {
		indexSize = uint64(data[5] & 15)
	}

	pos := uint64(6)

	// read returns the next n-byte value, for n of 0, 2, 4 or 8.
	read := func(n uint64) (uint64, bool) {
		if pos+n > uint64(len(data)) {
			return 0, false
		}

		v := data[pos : pos+n]
		pos += n

		switch n {
		case 0:
			return 0, true
		case 2:
			return uint64(be.Uint16(v)), true
		case 4:
			return uint64(be.Uint32(v)), true
		case 8:
			return be.Uint64(v), true
		default:
			return 0, false
		}
	}

	idSize := uint64(2)

	if version >= 2 {
		idSize = 4
	}

	count, ok := read(idSize)

	if !ok || count > heifMaxBoxes {
		return nil, errUnsupportedImageFormat
	}

	locations := make(map[uint32][]heifExtent, count)
	total := uint64(0)

	for i := uint64(0); i < count; i++ {
		id, ok := read(idSize)

		if !ok {
			return nil, errUnsupportedImageFormat
		}

		var method uint64

		if version == 1 || version == 2 {
			if method, ok = read(2); !ok {
				return nil, errUnsupportedImageFormat
			}
		}

		if _, ok = read(2); !ok {
			return nil, errUnsupportedImageFormat
		}

		base, ok := read(baseSize)

		if !ok {
			return nil, errUnsupportedImageFormat
		}

		extents, ok := read(2)

		if !ok {
			return nil, errUnsupportedImageFormat
		}

		// Only the first extent of an item is kept, since only the start of a descriptor is read.
		if total += extents; total > heifMaxBoxes {
			return nil, errUnsupportedImageFormat
		}

		for j := uint64(0); j < extents; j++ {
			if _, ok = read(indexSize); !ok {
				return nil, errUnsupportedImageFormat
			}

			offset, offsetOk := read(offsetSize)
			length, lengthOk := read(lengthSize)

			if !offsetOk || !lengthOk || offset > math.MaxUint64-base {
				return nil, errUnsupportedImageFormat
			} else if j == 0 {
				locations[uint32(id)] = []heifExtent{{Method: uint16(method & 15), Offset: base + offset, Length: length}} //nolint:gosec // item IDs have 32 bits
			}
		}
	}

	return locations, nil
}

// heifAssociations calls fn with each item ID and the property indices of its entry in an item property
// association box (ipma).
func heifAssociations(data []byte, fn func(item uint32, indices []int) error) error {
	be := binary.BigEndian

	if len(data) < 8 {
		return errUnsupportedImageFormat
	}

	version, flags := data[0], be.Uint32(data[0:4])&0xFFFFFF
	count, offset := int64(be.Uint32(data[4:8])), int64(8)

	if count > heifMaxBoxes {
		return errUnsupportedImageFormat
	}

	for i := int64(0); i < count; i++ {
		var item uint32

		if version < 1 {
			if offset+2 > int64(len(data)) {
				return errUnsupportedImageFormat
			}

			item, offset = uint32(be.Uint16(data[offset:])), offset+2
		} else {
			if offset+4 > int64(len(data)) {
				return errUnsupportedImageFormat
			}

			item, offset = be.Uint32(data[offset:]), offset+4
		}

		if offset+1 > int64(len(data)) {
			return errUnsupportedImageFormat
		}

		n := int64(data[offset])
		offset++
		indices := make([]int, 0, n)

		for j := int64(0); j < n; j++ {
			if flags&1 != 0 {
				if offset+2 > int64(len(data)) {
					return errUnsupportedImageFormat
				}

				indices, offset = append(indices, int(be.Uint16(data[offset:])&0x7FFF)), offset+2
			} else {
				if offset+1 > int64(len(data)) {
					return errUnsupportedImageFormat
				}

				indices, offset = append(indices, int(data[offset]&0x7F)), offset+1
			}
		}

		if err := fn(item, indices); err != nil {
			return err
		}
	}

	return nil
}
