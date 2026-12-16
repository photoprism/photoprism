package fs

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// heifBoxBytes returns a box of the given type and content.
func heifBoxBytes(typ string, content ...[]byte) []byte {
	data := bytes.Join(content, nil)
	out := binary.BigEndian.AppendUint32(nil, uint32(8+len(data))) //nolint:gosec // test data
	return append(append(out, typ...), data...)
}

// heifFullBox returns a full box of the given type, version, flags and content.
func heifFullBox(typ string, version byte, flags uint32, content ...[]byte) []byte {
	head := binary.BigEndian.AppendUint32(nil, uint32(version)<<24|flags&0xFFFFFF)
	return heifBoxBytes(typ, append([][]byte{head}, content...)...)
}

// testItem describes an item of a synthetic HEIF file: no ispe if Width is 0, an auxC property if Aux is
// set, and a grid or overlay descriptor in the idat box with the canvas size if Canvas is set.
type testItem struct {
	ID            uint16
	Type          string
	Width, Height uint32
	Hidden        bool
	Aux           string
	Aux2          string // A second auxC property, if not empty.
	Depth         byte   // Bits per channel of a pixi property with three channels, if not zero.
	Config        []byte // Content of an hvcC or av1C property, by the item type, if not nil.
	Canvas        [2]uint16
}

// testRef is an item reference of a synthetic HEIF file.
type testRef struct {
	Type string
	From uint16
	To   []uint16
}

// heifMetaBytes returns the children of a meta box with the given primary item, items and references.
func heifMetaBytes(primary uint16, items []testItem, refs []testRef) []byte {
	be := binary.BigEndian
	pitm := heifFullBox("pitm", 0, 0, be.AppendUint16(nil, primary))

	infes := be.AppendUint16(nil, uint16(len(items))) //nolint:gosec // test data
	for _, item := range items {
		flags := uint32(0)
		if item.Hidden {
			flags = 1
		}
		typ := item.Type
		if typ == "" {
			typ = "hvc1"
		}
		infes = append(infes, heifFullBox("infe", 2, flags, be.AppendUint16(nil, item.ID), []byte{0, 0}, []byte(typ), []byte{0})...)
	}
	iinf := heifFullBox("iinf", 0, 0, infes)

	var refBoxes []byte
	for _, ref := range refs {
		content := be.AppendUint16(nil, ref.From)
		content = be.AppendUint16(content, uint16(len(ref.To))) //nolint:gosec // test data
		for _, id := range ref.To {
			content = be.AppendUint16(content, id)
		}
		refBoxes = append(refBoxes, heifBoxBytes(ref.Type, content)...)
	}
	iref := heifFullBox("iref", 0, 0, refBoxes)

	// An unrelated property first, then the properties of each item, with 16-bit property indices.
	ipco := heifBoxBytes("hvcC", []byte{1, 2, 3})
	ipma := be.AppendUint32(nil, uint32(len(items))) //nolint:gosec // test data
	var idat []byte
	var iloc []byte
	locations := 0
	for _, item := range items {
		var indices []uint16
		count := uint16(1)
		if item.Width > 0 {
			ipco = append(ipco, heifFullBox("ispe", 0, 0, be.AppendUint32(be.AppendUint32(nil, item.Width), item.Height))...)
			count++
			indices = append(indices, count)
		}
		for _, aux := range []string{item.Aux, item.Aux2} {
			if aux != "" {
				ipco = append(ipco, heifFullBox("auxC", 0, 0, []byte(aux), []byte{0})...)
				count++
				indices = append(indices, count)
			}
		}
		if item.Depth > 0 {
			ipco = append(ipco, heifFullBox("pixi", 0, 0, []byte{3, item.Depth, item.Depth, item.Depth})...)
			count++
			indices = append(indices, count)
		}
		if item.Config != nil {
			typ := "hvcC"
			if item.Type == "av01" {
				typ = "av1C"
			}
			ipco = append(ipco, heifBoxBytes(typ, item.Config)...)
			count++
			indices = append(indices, count)
		}
		_ = indices
		if item.Canvas != [2]uint16{} {
			descriptor := []byte{0, 0, 0, 0}
			if item.Type == "iovl" {
				descriptor = []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
			}
			descriptor = be.AppendUint16(be.AppendUint16(descriptor, item.Canvas[0]), item.Canvas[1])
			iloc = be.AppendUint16(iloc, item.ID)
			iloc = be.AppendUint16(iloc, 1) // construction method 1: idat
			iloc = be.AppendUint16(iloc, 0)
			iloc = be.AppendUint16(iloc, 1)
			iloc = be.AppendUint32(iloc, uint32(len(idat))) //nolint:gosec // test data
			iloc = be.AppendUint32(iloc, uint32(len(descriptor)))
			idat = append(idat, descriptor...)
			locations++
		}
	}
	// Property indices are assigned in the order the properties were appended.
	next := uint16(2)
	for _, item := range items {
		ipma = be.AppendUint16(ipma, item.ID)
		var indices []uint16
		if item.Width > 0 {
			indices = append(indices, next)
			next++
		}
		for _, aux := range []string{item.Aux, item.Aux2} {
			if aux != "" {
				indices = append(indices, next)
				next++
			}
		}
		if item.Depth > 0 {
			indices = append(indices, next)
			next++
		}
		if item.Config != nil {
			indices = append(indices, next)
			next++
		}
		ipma = append(ipma, byte(len(indices)+1))
		ipma = be.AppendUint16(ipma, 0x8001)
		for _, index := range indices {
			ipma = be.AppendUint16(ipma, index)
		}
	}
	iprp := heifBoxBytes("iprp", heifBoxBytes("ipco", ipco), heifFullBox("ipma", 0, 1, ipma))

	children := [][]byte{heifFullBox("hdlr", 0, 0, make([]byte, 20)), pitm, iinf, iref, iprp}
	if locations > 0 {
		head := []byte{0x44, 0x00}
		head = be.AppendUint16(head, uint16(locations)) //nolint:gosec // test data
		children = append(children, heifFullBox("iloc", 1, 0, head, iloc), heifBoxBytes("idat", idat))
	}

	return bytes.Join(children, nil)
}

// heifFile returns a HEIF file with the given brand, primary item, items and references.
func heifFile(brand string, primary uint16, items []testItem, refs []testRef) []byte {
	ftyp := heifBoxBytes("ftyp", []byte(brand), []byte{0, 0, 0, 0}, []byte("mif1"))
	meta := heifFullBox("meta", 0, 0, heifMetaBytes(primary, items, refs))
	return append(append(ftyp, meta...), heifBoxBytes("mdat", []byte{0, 0, 0, 0})...)
}

// readHeif returns the header info of data.
func readHeif(data []byte) (HeifInfo, error) {
	return HeifHeader(io.NewSectionReader(bytes.NewReader(data), 0, int64(len(data))))
}

func TestHeifHeader(t *testing.T) {
	t.Run("Primary", func(t *testing.T) {
		info, err := readHeif(heifFile("heic", 1, []testItem{{ID: 1, Width: 20000, Height: 15000}}, nil))
		require.NoError(t, err)
		assert.Equal(t, 20000, info.Primary.Width)
		assert.Equal(t, 15000, info.Primary.Height)
		assert.Equal(t, 1, info.Images)
		assert.Equal(t, int64(20000*15000), info.Pixels)
	})
	t.Run("AnyBrand", func(t *testing.T) {
		info, err := readHeif(heifFile("hevc", 1, []testItem{{ID: 1, Width: 640, Height: 480}}, nil))
		require.NoError(t, err)
		assert.Equal(t, 640, info.Primary.Width)
	})
	t.Run("TopLevelImages", func(t *testing.T) {
		info, err := readHeif(heifFile("heic", 1, []testItem{{ID: 1, Width: 640, Height: 480}, {ID: 2, Width: 20000, Height: 20000}}, nil))
		require.NoError(t, err)
		assert.Equal(t, 640, info.Primary.Width)
		assert.Equal(t, 2, info.Images)
		assert.Equal(t, int64(640*480+20000*20000), info.Pixels)
	})
	t.Run("ThumbnailAndDepth", func(t *testing.T) {
		items := []testItem{{ID: 1, Width: 640, Height: 480}, {ID: 2, Width: 96, Height: 72}, {ID: 3, Width: 320, Height: 240, Aux: "urn:com:apple:photo:2020:aux:hdrgainmap"}}
		info, err := readHeif(heifFile("heic", 1, items, []testRef{{"thmb", 2, []uint16{1}}, {"auxl", 3, []uint16{1}}}))
		require.NoError(t, err)
		assert.Equal(t, 1, info.Images)
		assert.Equal(t, int64(640*480), info.Pixels)
	})
	t.Run("AlphaCounts", func(t *testing.T) {
		items := []testItem{{ID: 1, Width: 64, Height: 64}, {ID: 2, Width: 2048, Height: 2048, Aux: "urn:mpeg:mpegB:cicp:systems:auxiliary:alpha"}}
		info, err := readHeif(heifFile("avif", 1, items, []testRef{{"auxl", 2, []uint16{1}}}))
		require.NoError(t, err)
		assert.Equal(t, 1, info.Images)
		assert.Equal(t, int64(64*64+2048*2048), info.Pixels)
	})
	t.Run("GridTilesCountWithMultiplicity", func(t *testing.T) {
		items := []testItem{{ID: 1, Type: "grid", Width: 64, Height: 64, Canvas: [2]uint16{1024, 1024}}, {ID: 2, Width: 512, Height: 512, Hidden: true}}
		info, err := readHeif(heifFile("heic", 1, items, []testRef{{"dimg", 1, []uint16{2, 2, 2, 2}}}))
		require.NoError(t, err)
		assert.Equal(t, 1024, info.Primary.Width)
		assert.Equal(t, 1, info.Images)
		assert.Equal(t, int64(1024*1024+4*512*512), info.Pixels)
	})
	t.Run("OverlayCanvas", func(t *testing.T) {
		items := []testItem{{ID: 1, Type: "iovl", Width: 64, Height: 64, Canvas: [2]uint16{8192, 8192}}, {ID: 2, Width: 64, Height: 64, Hidden: true}}
		info, err := readHeif(heifFile("heic", 1, items, []testRef{{"dimg", 1, []uint16{2}}}))
		require.NoError(t, err)
		assert.Equal(t, int64(8192*8192+64*64), info.Pixels)
	})
	t.Run("GridWithoutDescriptor", func(t *testing.T) {
		items := []testItem{{ID: 1, Type: "grid", Width: 64, Height: 64}, {ID: 2, Width: 512, Height: 512}}
		_, err := readHeif(heifFile("heic", 1, items, []testRef{{"dimg", 1, []uint16{2}}}))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("DerivedChain", func(t *testing.T) {
		items := []testItem{{ID: 1, Type: "iden", Width: 64, Height: 64}, {ID: 2, Type: "grid", Width: 64, Height: 64, Hidden: true, Canvas: [2]uint16{8192, 8192}}, {ID: 3, Width: 512, Height: 512, Hidden: true}}
		info, err := readHeif(heifFile("heic", 1, items, []testRef{{"dimg", 1, []uint16{2}}, {"dimg", 2, []uint16{3}}}))
		require.NoError(t, err)
		assert.Equal(t, 1, info.Images)
		assert.Equal(t, int64(64*64+8192*8192+512*512), info.Pixels)
	})
	t.Run("HiddenToneMapInputs", func(t *testing.T) {
		items := []testItem{{ID: 1, Width: 64, Height: 64}, {ID: 2, Width: 512, Height: 512}, {ID: 3, Type: "tmap", Width: 64, Height: 64, Hidden: true}}
		info, err := readHeif(heifFile("heic", 1, items, []testRef{{"dimg", 3, []uint16{1, 2}}}))
		require.NoError(t, err)
		assert.Equal(t, 2, info.Images)
		assert.Equal(t, int64(64*64+512*512), info.Pixels)
	})
	t.Run("ReferenceCycle", func(t *testing.T) {
		items := []testItem{{ID: 1, Type: "iden", Width: 64, Height: 64}, {ID: 2, Type: "iden", Width: 64, Height: 64}}
		_, err := readHeif(heifFile("heic", 1, items, []testRef{{"dimg", 1, []uint16{2}}, {"dimg", 2, []uint16{1}}}))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("DimgFromCodedItem", func(t *testing.T) {
		items := []testItem{{ID: 1, Width: 640, Height: 480}, {ID: 2, Width: 512, Height: 512}}
		info, err := readHeif(heifFile("heic", 1, items, []testRef{{"dimg", 1, []uint16{2}}, {"dimg", 9, []uint16{2}}}))
		require.NoError(t, err)
		assert.Equal(t, 2, info.Images)
	})
	t.Run("HiddenItem", func(t *testing.T) {
		info, err := readHeif(heifFile("heic", 1, []testItem{{ID: 1, Width: 640, Height: 480}, {ID: 2, Width: 640, Height: 480, Hidden: true}}, nil))
		require.NoError(t, err)
		assert.Equal(t, 1, info.Images)
	})
	t.Run("ImageWithoutIspe", func(t *testing.T) {
		_, err := readHeif(heifFile("heic", 1, []testItem{{ID: 1, Width: 640, Height: 480}, {ID: 2}}, nil))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("NoPrimarySize", func(t *testing.T) {
		_, err := readHeif(heifFile("heic", 5, []testItem{{ID: 1, Width: 640, Height: 480}}, nil))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("ZeroSize", func(t *testing.T) {
		_, err := readHeif(heifFile("heic", 1, []testItem{{ID: 1, Width: 0, Height: 480}}, nil))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("NoMeta", func(t *testing.T) {
		_, err := readHeif(heifBoxBytes("ftyp", []byte("heic"), []byte{0, 0, 0, 0}))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("BoxSizeAboveFile", func(t *testing.T) {
		data := heifFile("heic", 1, []testItem{{ID: 1, Width: 640, Height: 480}}, nil)
		binary.BigEndian.PutUint32(data[0:4], 1<<30)
		_, err := readHeif(data)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
}

func TestHeifHeader_FileLayout(t *testing.T) {
	file := heifFile("heic", 1, []testItem{{ID: 1, Width: 640, Height: 480}}, nil)
	meta := heifFullBox("meta", 0, 0, heifMetaBytes(1, []testItem{{ID: 1, Width: 20000, Height: 20000}}, nil))

	t.Run("TrailingData", func(t *testing.T) {
		info, err := readHeif(append(append([]byte{}, file...), make([]byte, 22)...))
		require.NoError(t, err)
		assert.Equal(t, 640, info.Primary.Width)
	})
	t.Run("TruncatedMediaData", func(t *testing.T) {
		info, err := readHeif(file[:len(file)-1])
		require.NoError(t, err)
		assert.Equal(t, 640, info.Primary.Width)
	})
	t.Run("TwoMetaBoxes", func(t *testing.T) {
		_, err := readHeif(append(append([]byte{}, file...), meta...))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("MetaAfterMalformedBox", func(t *testing.T) {
		data := append(append([]byte{}, file...), 0, 0, 0, 4, 'b', 'a', 'd', '!')
		info, err := readHeif(append(data, meta...))
		require.NoError(t, err)
		assert.Equal(t, 640, info.Primary.Width)
	})
	t.Run("MetaAfterBoxLimit", func(t *testing.T) {
		data := append([]byte{}, file...)
		for range heifMaxBoxes {
			data = append(data, 0, 0, 0, 8, 'f', 'r', 'e', 'e')
		}
		_, err := readHeif(append(data, meta...))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("CompactBox", func(t *testing.T) {
		_, err := readHeif(append(append([]byte{}, file...), heifBoxBytes("mini", []byte{0, 0, 0, 0})...))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("MetaLargeSize", func(t *testing.T) {
		ftyp := file[:binary.BigEndian.Uint32(file[0:4])]
		rest := file[len(ftyp):]
		metaSize := binary.BigEndian.Uint32(rest[0:4])
		large := binary.BigEndian.AppendUint32(nil, 1)
		large = append(large, "meta"...)
		large = binary.BigEndian.AppendUint64(large, uint64(metaSize)+8)
		large = append(large, rest[8:metaSize]...)
		info, err := readHeif(append(append(ftyp[:len(ftyp):len(ftyp)], large...), rest[metaSize:]...))
		require.NoError(t, err)
		assert.Equal(t, 640, info.Primary.Width)
	})
	t.Run("MetaAboveLimit", func(t *testing.T) {
		data := heifBoxBytes("ftyp", []byte("heic"), []byte{0, 0, 0, 0})
		data = binary.BigEndian.AppendUint32(data, heifMaxMetaBytes+16)
		data = append(data, "meta"...)
		_, err := readHeif(append(data, make([]byte, heifMaxMetaBytes+8)...))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
}

func TestHeifWalk(t *testing.T) {
	data := append(heifBoxBytes("ftyp", []byte("heic")), heifBoxBytes("meta", []byte{1, 2})...)
	data = append(data, heifBoxBytes("mdat", []byte{3})...)

	t.Run("All", func(t *testing.T) {
		boxes, err := heifBoxes(sliceReader(data), 0, int64(len(data)))
		require.NoError(t, err)
		require.Len(t, boxes, 3)
		assert.Equal(t, "meta", boxes[1].Type)
		assert.Equal(t, int64(12), boxes[1].Start)
		assert.Equal(t, int64(10), boxes[1].Size)
	})
	t.Run("Find", func(t *testing.T) {
		box, ok, err := heifFind(sliceReader(data), 0, int64(len(data)), "meta")
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, int64(12), box.Start)
		_, ok, err = heifFind(sliceReader(data), 0, int64(len(data)), "moov")
		require.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("FindStopsBeforeBrokenBox", func(t *testing.T) {
		broken := append(append([]byte{}, data[:22]...), 0, 0, 0, 99, 'm', 'd', 'a', 't')
		_, ok, err := heifFind(sliceReader(broken), 0, int64(len(broken)), "meta")
		require.NoError(t, err)
		assert.True(t, ok)
		_, err = heifBoxes(sliceReader(broken), 0, int64(len(broken)))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("SizeToEnd", func(t *testing.T) {
		boxes, err := heifBoxes(sliceReader([]byte{0, 0, 0, 0, 'm', 'd', 'a', 't', 1, 2, 3}), 0, 11)
		require.NoError(t, err)
		require.Len(t, boxes, 1)
		assert.Equal(t, int64(11), boxes[0].Size)
	})
	t.Run("SizeBelowHeader", func(t *testing.T) {
		_, err := heifBoxes(sliceReader([]byte{0, 0, 0, 4, 'm', 'd', 'a', 't'}), 0, 8)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("SliceReaderBounds", func(t *testing.T) {
		read := sliceReader([]byte{1, 2, 3})
		buf := make([]byte, 2)
		require.NoError(t, read(buf, 1))
		assert.Equal(t, []byte{2, 3}, buf)
		assert.Error(t, read(buf, 2))
		assert.Error(t, read(buf, -1))
	})
}

func TestHeifMeta(t *testing.T) {
	be := binary.BigEndian
	// ispe returns an image spatial extents property.
	ispe := func(width, height uint32) []byte {
		return heifFullBox("ispe", 0, 0, be.AppendUint32(be.AppendUint32(nil, width), height))
	}
	// infe returns a version 2 item info entry.
	infe := func(id uint16) []byte {
		return heifFullBox("infe", 2, 0, be.AppendUint16(nil, id), []byte{0, 0}, []byte("hvc1"), []byte{0})
	}

	t.Run("Version1Boxes", func(t *testing.T) {
		// pitm, infe and iref with 32-bit IDs, ipma version 1 with 7-bit indices.
		pitm := heifFullBox("pitm", 1, 0, be.AppendUint32(nil, 70000))
		var entries []byte
		for _, id := range []uint32{70000, 70001, 70002} {
			entries = append(entries, heifFullBox("infe", 3, 0, be.AppendUint32(nil, id), []byte{0, 0}, []byte("hvc1"), []byte{0})...)
		}
		iinf := heifFullBox("iinf", 1, 0, be.AppendUint32(nil, 3), entries)
		ref := be.AppendUint32(nil, 70001)
		ref = be.AppendUint16(ref, 1)
		ref = be.AppendUint32(ref, 70000)
		iref := heifFullBox("iref", 1, 0, heifBoxBytes("thmb", ref))
		ipma := be.AppendUint32(nil, 3)
		for _, item := range []uint32{70000, 70001, 70002} {
			ipma = be.AppendUint32(ipma, item)
			ipma = append(ipma, 1, 0x81)
		}
		iprp := heifBoxBytes("iprp", heifBoxBytes("ipco", ispe(8000, 6000)), heifFullBox("ipma", 1, 0, ipma))
		info, err := heifMeta(bytes.Join([][]byte{pitm, iinf, iref, iprp}, nil), nil)
		require.NoError(t, err)
		assert.Equal(t, 8000, info.Primary.Width)
		assert.Equal(t, 6000, info.Primary.Height)
		assert.Equal(t, 2, info.Images)
	})
	t.Run("TwoPrimaryItems", func(t *testing.T) {
		meta := heifMetaBytes(1, []testItem{{ID: 1, Width: 64, Height: 64}, {ID: 2, Width: 8000, Height: 8000}}, nil)
		_, err := heifMeta(append(meta, heifFullBox("pitm", 0, 0, be.AppendUint16(nil, 2))...), nil)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("DuplicateBoxes", func(t *testing.T) {
		meta := heifMetaBytes(1, []testItem{{ID: 1, Type: "grid", Width: 64, Height: 64, Canvas: [2]uint16{64, 64}}, {ID: 2, Width: 64, Height: 64}}, []testRef{{"dimg", 1, []uint16{2}}})
		_, err := heifMeta(meta, nil)
		require.NoError(t, err)
		boxes, err := heifBoxes(sliceReader(meta), 0, int64(len(meta)))
		require.NoError(t, err)
		require.Len(t, boxes, 7)
		for _, box := range boxes {
			if box.Type == "hdlr" {
				continue
			}
			dup := append(append([]byte{}, meta...), meta[box.Start:box.Start+box.Size]...)
			_, err = heifMeta(dup, nil)
			assert.ErrorIs(t, err, errUnsupportedImageFormat, box.Type)
		}
	})
	t.Run("TwoPropertyContainers", func(t *testing.T) {
		pitm := heifFullBox("pitm", 0, 0, be.AppendUint16(nil, 1))
		iinf := heifFullBox("iinf", 0, 0, be.AppendUint16(nil, 1), infe(1))
		ipma := be.AppendUint32(nil, 1)
		ipma = append(ipma, 0, 1, 1, 0x81)
		iprp := heifBoxBytes("iprp", heifBoxBytes("ipco", ispe(30000, 30000)), heifBoxBytes("ipco", ispe(64, 64)), heifFullBox("ipma", 0, 0, ipma))
		_, err := heifMeta(bytes.Join([][]byte{pitm, iinf, iprp}, nil), nil)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("TwoAssociationEntries", func(t *testing.T) {
		pitm := heifFullBox("pitm", 0, 0, be.AppendUint16(nil, 1))
		iinf := heifFullBox("iinf", 0, 0, be.AppendUint16(nil, 1), infe(1))
		ipma := be.AppendUint32(nil, 2)
		ipma = append(ipma, 0, 1, 1, 0x81, 0, 1, 1, 0x82)
		iprp := heifBoxBytes("iprp", heifBoxBytes("ipco", ispe(64, 64), ispe(8000, 8000)), heifFullBox("ipma", 0, 0, ipma))
		_, err := heifMeta(bytes.Join([][]byte{pitm, iinf, iprp}, nil), nil)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("FirstIspeCounts", func(t *testing.T) {
		pitm := heifFullBox("pitm", 0, 0, be.AppendUint16(nil, 1))
		iinf := heifFullBox("iinf", 0, 0, be.AppendUint16(nil, 1), infe(1))
		ipma := be.AppendUint32(nil, 1)
		ipma = append(ipma, 0, 1, 2, 0x81, 0x82)
		iprp := heifBoxBytes("iprp", heifBoxBytes("ipco", ispe(8000, 8000), ispe(64, 64)), heifFullBox("ipma", 0, 0, ipma))
		info, err := heifMeta(bytes.Join([][]byte{pitm, iinf, iprp}, nil), nil)
		require.NoError(t, err)
		assert.Equal(t, 8000, info.Primary.Width)
	})
	t.Run("FileDescriptor", func(t *testing.T) {
		// A grid descriptor stored in the file (construction method 0) with 32-bit output size.
		file := make([]byte, 100)
		copy(file[40:], []byte{0, 1, 0, 0, 0, 0, 0x20, 0, 0, 0, 0x20, 0})
		fileRead := func(buf []byte, offset int64) error { copy(buf, file[offset:]); return nil }
		pitm := heifFullBox("pitm", 0, 0, be.AppendUint16(nil, 1))
		grid := heifFullBox("infe", 2, 0, be.AppendUint16(nil, 1), []byte{0, 0}, []byte("grid"), []byte{0})
		iinf := heifFullBox("iinf", 0, 0, be.AppendUint16(nil, 1), grid)
		iloc := heifFullBox("iloc", 0, 0, []byte{0x44, 0x00}, be.AppendUint16(nil, 1), be.AppendUint16(nil, 1), []byte{0, 0, 0, 1}, be.AppendUint32(nil, 40), be.AppendUint32(nil, 12))
		ipma := be.AppendUint32(nil, 1)
		ipma = append(ipma, 0, 1, 1, 0x81)
		iprp := heifBoxBytes("iprp", heifBoxBytes("ipco", ispe(64, 64)), heifFullBox("ipma", 0, 0, ipma))
		info, err := heifMeta(bytes.Join([][]byte{pitm, iinf, iloc, iprp}, nil), fileRead)
		require.NoError(t, err)
		assert.Equal(t, 8192, info.Primary.Width)
		assert.Equal(t, int64(8192*8192), info.Pixels)
	})
	t.Run("ItemLimit", func(t *testing.T) {
		ipma := be.AppendUint32(nil, heifMaxBoxes+1)
		_, err := heifMeta(bytes.Join([][]byte{heifFullBox("pitm", 0, 0, be.AppendUint16(nil, 1)), heifFullBox("iinf", 0, 0, be.AppendUint16(nil, 1), infe(1)), heifBoxBytes("iprp", heifBoxBytes("ipco", ispe(64, 64)), heifFullBox("ipma", 1, 0, ipma))}, nil), nil)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("NoPrimary", func(t *testing.T) {
		_, err := heifMeta(heifBoxBytes("iprp", heifBoxBytes("ipco", ispe(64, 64))), nil)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("ShortIspe", func(t *testing.T) {
		pitm := heifFullBox("pitm", 0, 0, be.AppendUint16(nil, 1))
		iinf := heifFullBox("iinf", 0, 0, be.AppendUint16(nil, 1), infe(1))
		ipma := be.AppendUint32(nil, 1)
		ipma = append(ipma, 0, 1, 1, 0x81)
		iprp := heifBoxBytes("iprp", heifBoxBytes("ipco", heifFullBox("ispe", 0, 0, []byte{0, 0})), heifFullBox("ipma", 0, 0, ipma))
		_, err := heifMeta(bytes.Join([][]byte{pitm, iinf, iprp}, nil), nil)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
}

func TestHeifCount(t *testing.T) {
	noCanvas := func(uint32) (int64, int64, error) { return 0, 0, errUnsupportedImageFormat }

	t.Run("Primary", func(t *testing.T) {
		items := map[uint32]*heifItem{1: {Type: "av01", Width: 100, Height: 50, Ispe: true}}
		info, err := heifCount(items, nil, 1, noCanvas)
		require.NoError(t, err)
		assert.Equal(t, 100, info.Primary.Width)
		assert.Equal(t, int64(5000), info.Pixels)
	})
	t.Run("PrimaryNotAnImage", func(t *testing.T) {
		items := map[uint32]*heifItem{1: {Type: "Exif"}}
		_, err := heifCount(items, nil, 1, noCanvas)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("Saturated", func(t *testing.T) {
		items := map[uint32]*heifItem{1: {Type: "iden", Width: 1 << 31, Height: 1 << 31, Ispe: true}, 2: {Type: "hvc1", Width: 1 << 31, Height: 1 << 31, Ispe: true}}
		info, err := heifCount(items, []heifRef{{"dimg", 1, []uint32{2, 2, 2}}}, 1, noCanvas)
		require.NoError(t, err)
		assert.Equal(t, int64(1<<62-1), info.Pixels)
	})
}

func TestHeifMulAdd(t *testing.T) {
	assert.Equal(t, int64(6), heifMul(2, 3))
	assert.Equal(t, int64(0), heifMul(-1, 3))
	assert.Equal(t, int64(1<<62-1), heifMul(1<<40, 1<<40))
	assert.Equal(t, int64(5), heifAdd(2, 3))
	assert.Equal(t, int64(1<<62-1), heifAdd(1<<62, 1<<62))
}

func TestHeifCanvas(t *testing.T) {
	t.Run("Grid16Bit", func(t *testing.T) {
		width, height, err := heifCanvas([]heifExtent{{1, 0, 8}}, []byte{0, 0, 1, 1, 0x10, 0, 0x08, 0}, nil, "grid")
		require.NoError(t, err)
		assert.Equal(t, int64(4096), width)
		assert.Equal(t, int64(2048), height)
	})
	t.Run("Overlay32Bit", func(t *testing.T) {
		data := []byte{0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x20, 0, 0, 0, 0x10, 0}
		width, height, err := heifCanvas([]heifExtent{{1, 0, uint64(len(data))}}, data, nil, "iovl")
		require.NoError(t, err)
		assert.Equal(t, int64(8192), width)
		assert.Equal(t, int64(4096), height)
	})
	t.Run("Truncated", func(t *testing.T) {
		_, _, err := heifCanvas([]heifExtent{{1, 0, 6}}, []byte{0, 0, 1, 1, 0x10, 0}, nil, "grid")
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("OffsetBeyondData", func(t *testing.T) {
		_, _, err := heifCanvas([]heifExtent{{1, 9, 8}}, []byte{0, 0, 1, 1, 0x10, 0, 0x08, 0}, nil, "grid")
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("NoLocation", func(t *testing.T) {
		_, _, err := heifCanvas(nil, nil, nil, "grid")
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("FileReadFails", func(t *testing.T) {
		fileRead := func([]byte, int64) error { return io.ErrUnexpectedEOF }
		_, _, err := heifCanvas([]heifExtent{{0, 0, 8}}, nil, fileRead, "grid")
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("UnknownMethod", func(t *testing.T) {
		_, _, err := heifCanvas([]heifExtent{{2, 0, 8}}, nil, nil, "grid")
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
}

func TestHeifItemInfos(t *testing.T) {
	be := binary.BigEndian

	t.Run("TypesAndHidden", func(t *testing.T) {
		data := []byte{0, 0, 0, 0}
		data = be.AppendUint16(data, 2)
		data = append(data, heifFullBox("infe", 2, 1, be.AppendUint16(nil, 7), []byte{0, 0}, []byte("hvc1"), []byte{0})...)
		data = append(data, heifFullBox("infe", 2, 0, be.AppendUint16(nil, 8), []byte{0, 0}, []byte("grid"), []byte{0})...)
		items, err := heifItemInfos(data)
		require.NoError(t, err)
		require.Len(t, items, 2)
		assert.True(t, items[7].Hidden)
		assert.Equal(t, "grid", items[8].Type)
		assert.False(t, items[8].Hidden)
	})
	t.Run("Duplicate", func(t *testing.T) {
		data := []byte{0, 0, 0, 0}
		data = be.AppendUint16(data, 2)
		entry := heifFullBox("infe", 2, 0, be.AppendUint16(nil, 7), []byte{0, 0}, []byte("hvc1"), []byte{0})
		_, err := heifItemInfos(append(append(data, entry...), entry...))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("OldVersionIgnored", func(t *testing.T) {
		items, err := heifItemInfos(append([]byte{0, 0, 0, 0, 0, 1}, heifFullBox("infe", 0, 1, be.AppendUint16(nil, 7), []byte{0, 0, 0})...))
		require.NoError(t, err)
		assert.Empty(t, items)
	})
	t.Run("Short", func(t *testing.T) {
		_, err := heifItemInfos([]byte{0, 0})
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
}

func TestHeifReferences(t *testing.T) {
	be := binary.BigEndian
	// ref returns a 16-bit reference box.
	ref := func(typ string, from uint16, to ...uint16) []byte {
		content := be.AppendUint16(be.AppendUint16(nil, from), uint16(len(to))) //nolint:gosec // test data
		for _, id := range to {
			content = be.AppendUint16(content, id)
		}
		return heifBoxBytes(typ, content)
	}

	t.Run("Types", func(t *testing.T) {
		refs, err := heifReferences(bytes.Join([][]byte{{0, 0, 0, 0}, ref("thmb", 2, 1), ref("dimg", 1, 4, 5)}, nil))
		require.NoError(t, err)
		assert.Equal(t, []heifRef{{"thmb", 2, []uint32{1}}, {"dimg", 1, []uint32{4, 5}}}, refs)
	})
	t.Run("CountBeyondBox", func(t *testing.T) {
		broken := heifBoxBytes("dimg", be.AppendUint16(be.AppendUint16(nil, 1), 10))
		_, err := heifReferences(append([]byte{0, 0, 0, 0}, broken...))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
}

func TestHeifLocations(t *testing.T) {
	be := binary.BigEndian

	t.Run("Version1", func(t *testing.T) {
		data := []byte{1, 0, 0, 0, 0x44, 0x40}
		data = be.AppendUint16(data, 1)
		data = be.AppendUint16(data, 7)
		data = be.AppendUint16(data, 1)
		data = be.AppendUint16(data, 0)
		data = be.AppendUint32(data, 100)
		data = be.AppendUint16(data, 1)
		data = be.AppendUint32(data, 20)
		data = be.AppendUint32(data, 12)
		locations, err := heifLocations(data)
		require.NoError(t, err)
		assert.Equal(t, []heifExtent{{1, 120, 12}}, locations[7])
	})
	t.Run("Version2Index", func(t *testing.T) {
		data := []byte{2, 0, 0, 0, 0x88, 0x04}
		data = be.AppendUint32(data, 1)
		data = be.AppendUint32(data, 70000)
		data = be.AppendUint16(data, 0)
		data = be.AppendUint16(data, 0)
		data = be.AppendUint16(data, 1)
		data = be.AppendUint32(data, 3)
		data = be.AppendUint64(data, 500)
		data = be.AppendUint64(data, 16)
		locations, err := heifLocations(data)
		require.NoError(t, err)
		assert.Equal(t, []heifExtent{{0, 500, 16}}, locations[70000])
	})
	t.Run("FirstExtentOnly", func(t *testing.T) {
		data := []byte{1, 0, 0, 0, 0x44, 0x00}
		data = be.AppendUint16(data, 1)
		data = be.AppendUint16(data, 7)
		data = be.AppendUint16(data, 1)
		data = be.AppendUint16(data, 0)
		data = be.AppendUint16(data, 2)
		data = be.AppendUint32(be.AppendUint32(data, 10), 4)
		data = be.AppendUint32(be.AppendUint32(data, 20), 4)
		locations, err := heifLocations(data)
		require.NoError(t, err)
		assert.Equal(t, []heifExtent{{1, 10, 4}}, locations[7])
	})
	t.Run("EmptyExtentLimit", func(t *testing.T) {
		// Extents without offset, length or index fields take no bytes, so their number is limited.
		data := []byte{1, 0, 0, 0, 0x00, 0x00}
		data = be.AppendUint16(data, 2)
		for _, id := range []uint16{7, 8} {
			data = be.AppendUint16(data, id)
			data = be.AppendUint16(data, 1)
			data = be.AppendUint16(data, 0)
			data = be.AppendUint16(data, 65535)
		}
		_, err := heifLocations(data)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("Truncated", func(t *testing.T) {
		_, err := heifLocations([]byte{0, 0, 0, 0, 0x44, 0x00, 0, 1, 0, 7})
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("InvalidFieldSize", func(t *testing.T) {
		data := []byte{0, 0, 0, 0, 0x33, 0x00}
		data = be.AppendUint16(data, 1)
		data = be.AppendUint16(data, 7)
		data = be.AppendUint16(data, 0)
		data = be.AppendUint16(data, 1)
		_, err := heifLocations(append(data, 0, 0, 0, 0, 0, 0))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
}

func TestHeifAssociations(t *testing.T) {
	be := binary.BigEndian
	// collect returns the items and indices of an ipma box body.
	collect := func(data []byte) (map[uint32][]int, error) {
		entries := make(map[uint32][]int)
		err := heifAssociations(data, func(item uint32, indices []int) error {
			entries[item] = indices
			return nil
		})
		return entries, err
	}

	t.Run("Version0Short", func(t *testing.T) {
		data := []byte{0, 0, 0, 0}
		data = be.AppendUint32(data, 1)
		data = be.AppendUint16(data, 9)
		data = append(data, 2, 0x81, 0x03)
		entries, err := collect(data)
		require.NoError(t, err)
		assert.Equal(t, map[uint32][]int{9: {1, 3}}, entries)
	})
	t.Run("Version1Long", func(t *testing.T) {
		data := []byte{1, 0, 0, 1}
		data = be.AppendUint32(data, 1)
		data = be.AppendUint32(data, 70000)
		data = append(data, 1)
		data = be.AppendUint16(data, 0x8123)
		entries, err := collect(data)
		require.NoError(t, err)
		assert.Equal(t, map[uint32][]int{70000: {0x123}}, entries)
	})
	t.Run("Truncated", func(t *testing.T) {
		data := []byte{0, 0, 0, 0}
		data = be.AppendUint32(data, 2)
		data = be.AppendUint16(data, 9)
		data = append(data, 1, 0x81)
		_, err := collect(data)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
}

func TestHeifHeader_Codings(t *testing.T) {
	t.Run("Primary", func(t *testing.T) {
		info, err := readHeif(heifFile("heic", 1, []testItem{{ID: 1, Width: 640, Height: 480}}, nil))
		require.NoError(t, err)
		assert.Equal(t, []string{"hvc1"}, info.Codings)
		assert.False(t, info.ExternalDecode())
		assert.Zero(t, info.ExternalDecodeBytes())
	})
	t.Run("GridInputs", func(t *testing.T) {
		items := []testItem{{ID: 1, Type: "grid", Width: 64, Height: 64, Canvas: [2]uint16{1024, 1024}}, {ID: 2, Type: "unci", Width: 512, Height: 512, Hidden: true}}
		info, err := readHeif(heifFile("mif1", 1, items, []testRef{{"dimg", 1, []uint16{2, 2, 2, 2}}}))
		require.NoError(t, err)
		assert.Equal(t, []string{"unci"}, info.Codings)
		assert.True(t, info.ExternalDecode())
		assert.Equal(t, 10*info.Pixels, info.ExternalDecodeBytes())
	})
	t.Run("AlphaInput", func(t *testing.T) {
		items := []testItem{{ID: 1, Type: "av01", Width: 64, Height: 64}, {ID: 2, Type: "j2k1", Width: 64, Height: 64, Aux: "urn:mpeg:mpegB:cicp:systems:auxiliary:alpha"}}
		info, err := readHeif(heifFile("avif", 1, items, []testRef{{"auxl", 2, []uint16{1}}}))
		require.NoError(t, err)
		assert.Equal(t, []string{"av01", "j2k1"}, info.Codings)
		assert.True(t, info.ExternalDecode())
		assert.Equal(t, int64(17*2*64*64), info.ExternalDecodeBytes())
	})
	t.Run("OtherTopLevelImage", func(t *testing.T) {
		items := []testItem{{ID: 1, Width: 640, Height: 480}, {ID: 2, Type: "avc1", Width: 64, Height: 64}}
		info, err := readHeif(heifFile("heic", 1, items, nil))
		require.NoError(t, err)
		assert.Equal(t, []string{"avc1", "hvc1"}, info.Codings)
		assert.Equal(t, 5*info.Pixels, info.ExternalDecodeBytes())
	})
	t.Run("AnyItem", func(t *testing.T) {
		// The codings of all coded items count, also of thumbnails, which decoders do not read for the image.
		items := []testItem{{ID: 1, Width: 640, Height: 480}, {ID: 2, Type: "vvc1", Width: 96, Height: 72}}
		info, err := readHeif(heifFile("heic", 1, items, []testRef{{"thmb", 2, []uint16{1}}}))
		require.NoError(t, err)
		assert.Equal(t, []string{"hvc1", "vvc1"}, info.Codings)
		assert.True(t, info.ExternalDecode())
		assert.Equal(t, int64(5*640*480), info.ExternalDecodeBytes())
	})
	t.Run("TwoAuxC", func(t *testing.T) {
		// An item with two auxiliary types is refused, since decoders may read it as either.
		items := []testItem{{ID: 1, Width: 64, Height: 64}, {ID: 2, Type: "unci", Width: 64, Height: 64, Hidden: true, Aux: "urn:mpeg:mpegB:cicp:systems:auxiliary:alpha", Aux2: "urn:mpeg:hevc:2015:auxid:2"}}
		_, err := readHeif(heifFile("heic", 1, items, []testRef{{"auxl", 2, []uint16{1}}}))
		assert.Error(t, err)
	})
	t.Run("PrimaryIsThumbnail", func(t *testing.T) {
		// A primary image that is a thumbnail or auxiliary image of another item is refused.
		for _, refType := range []string{"thmb", "auxl"} {
			items := []testItem{{ID: 1, Width: 64, Height: 64, Aux: "urn:mpeg:hevc:2015:auxid:2"}, {ID: 2, Type: "iden", Width: 16000, Height: 12000, Hidden: true}, {ID: 3, Type: "unci", Width: 16000, Height: 12000}}
			_, err := readHeif(heifFile("heic", 1, items, []testRef{{refType, 1, []uint16{2}}, {"dimg", 2, []uint16{3}}}))
			assert.Error(t, err, refType)
		}
	})
	t.Run("VisibleInput", func(t *testing.T) {
		// A visible input of a derived image is also an image of its own.
		items := []testItem{{ID: 1, Type: "iden", Width: 64, Height: 64}, {ID: 2, Type: "unci", Width: 4000, Height: 3000}}
		info, err := readHeif(heifFile("heic", 1, items, []testRef{{"dimg", 1, []uint16{2}}}))
		require.NoError(t, err)
		assert.Equal(t, 2, info.Images)
		assert.Equal(t, int64(64*64+2*4000*3000), info.Pixels)
		assert.True(t, info.ExternalDecode())
	})
	t.Run("EachExternalCoding", func(t *testing.T) {
		for coding, bytes := range map[string]int64{"j2k1": 17, "avc1": 5, "vvc1": 5, "unci": 10} {
			info, err := readHeif(heifFile("mif1", 1, []testItem{{ID: 1, Type: coding, Width: 100, Height: 100}}, nil))
			require.NoError(t, err, coding)
			assert.True(t, info.ExternalDecode(), coding)
			assert.Equal(t, bytes*100*100, info.ExternalDecodeBytes(), coding)
		}
		for _, coding := range []string{"hvc1", "hev1", "av01", "jpeg"} {
			info, err := readHeif(heifFile("mif1", 1, []testItem{{ID: 1, Type: coding, Width: 100, Height: 100}}, nil))
			require.NoError(t, err, coding)
			assert.False(t, info.ExternalDecode(), coding)
		}
	})
}

func TestHeifInfo_ExternalDecode(t *testing.T) {
	t.Run("InProcess", func(t *testing.T) {
		info := HeifInfo{Pixels: 100, Codings: []string{"av01", "hvc1"}}
		assert.False(t, info.ExternalDecode())
		assert.Zero(t, info.ExternalDecodeBytes())
	})
	t.Run("CostliestCoding", func(t *testing.T) {
		info := HeifInfo{Pixels: 100, Codings: []string{"avc1", "j2k1", "unci"}}
		assert.True(t, info.ExternalDecode())
		assert.Equal(t, int64(1700), info.ExternalDecodeBytes())
	})
	t.Run("HighBitDepth", func(t *testing.T) {
		assert.Equal(t, int64(1000), HeifInfo{Pixels: 100, Codings: []string{"unci"}, Depth: 8}.ExternalDecodeBytes())
		assert.Equal(t, int64(2500), HeifInfo{Pixels: 100, Codings: []string{"unci"}, Depth: 10}.ExternalDecodeBytes())
	})
	t.Run("Saturates", func(t *testing.T) {
		info := HeifInfo{Pixels: math.MaxInt64 / 2, Codings: []string{"j2k1"}, Depth: 16}
		assert.Positive(t, info.ExternalDecodeBytes())
	})
}

func TestHeifInfo_DecodeBytes(t *testing.T) {
	t.Run("Hevc", func(t *testing.T) {
		assert.Equal(t, int64(500), HeifInfo{Pixels: 100, Codings: []string{"hvc1"}}.DecodeBytes())
	})
	t.Run("Av1", func(t *testing.T) {
		assert.Equal(t, int64(1000), HeifInfo{Pixels: 100, Codings: []string{"av01", "hvc1"}}.DecodeBytes())
	})
	t.Run("Av1WithExternalCoding", func(t *testing.T) {
		// An AVC thumbnail does not lower the charge of an AV1 primary image.
		assert.Equal(t, int64(1000), HeifInfo{Pixels: 100, Codings: []string{"av01", "avc1"}}.DecodeBytes())
	})
	t.Run("ExternalCoding", func(t *testing.T) {
		assert.Equal(t, int64(1700), HeifInfo{Pixels: 100, Codings: []string{"av01", "j2k1"}}.DecodeBytes())
	})
	t.Run("HighBitDepth", func(t *testing.T) {
		assert.Equal(t, int64(1250), HeifInfo{Pixels: 100, Codings: []string{"hvc1"}, Depth: 10}.DecodeBytes())
		assert.Equal(t, int64(2500), HeifInfo{Pixels: 100, Codings: []string{"av01"}, Depth: 10}.DecodeBytes())
	})
	t.Run("NoCodings", func(t *testing.T) {
		assert.Equal(t, int64(500), HeifInfo{Pixels: 100}.DecodeBytes())
		assert.Zero(t, HeifInfo{}.DecodeBytes())
	})
	t.Run("Saturates", func(t *testing.T) {
		assert.Positive(t, HeifInfo{Pixels: math.MaxInt64 / 2, Codings: []string{"av01"}, Depth: 16}.DecodeBytes())
	})
}

func TestHeifHeader_Depth(t *testing.T) {
	t.Run("Declared", func(t *testing.T) {
		items := []testItem{{ID: 1, Type: "unci", Width: 100, Height: 100, Depth: 10}}
		info, err := readHeif(heifFile("mif1", 1, items, nil))
		require.NoError(t, err)
		assert.Equal(t, 10, info.Depth)
		assert.Equal(t, int64(25*100*100), info.ExternalDecodeBytes())
	})
	t.Run("LargestItem", func(t *testing.T) {
		items := []testItem{{ID: 1, Width: 64, Height: 64, Depth: 8}, {ID: 2, Type: "unci", Width: 64, Height: 64, Depth: 12}}
		info, err := readHeif(heifFile("heic", 1, items, nil))
		require.NoError(t, err)
		assert.Equal(t, 12, info.Depth)
	})
	t.Run("Undeclared", func(t *testing.T) {
		info, err := readHeif(heifFile("mif1", 1, []testItem{{ID: 1, Type: "unci", Width: 100, Height: 100}}, nil))
		require.NoError(t, err)
		assert.Zero(t, info.Depth)
		assert.Equal(t, int64(10*100*100), info.ExternalDecodeBytes())
	})
	t.Run("HevcConfig", func(t *testing.T) {
		// Without pixi, the depth comes from bitDepthLumaMinus8 and bitDepthChromaMinus8 of hvcC.
		for luma, chroma := range map[byte]byte{0xF8: 0xFA, 0xFA: 0xF8} {
			config := make([]byte, 23)
			config[16], config[17], config[18] = 0xFD, luma, chroma
			info, err := readHeif(heifFile("heic", 1, []testItem{{ID: 1, Type: "hvc1", Width: 64, Height: 64, Config: config}}, nil))
			require.NoError(t, err)
			assert.Equal(t, 10, info.Depth)
			assert.Equal(t, int64(25*64*64/2), info.DecodeBytes())
		}
	})
	t.Run("Av1Config", func(t *testing.T) {
		for flags, depth := range map[byte]int{0x00: 8, 0x40: 10, 0x60: 12, 0x20: 8} {
			config := []byte{0x81, 0, flags, 0}
			info, err := readHeif(heifFile("avif", 1, []testItem{{ID: 1, Type: "av01", Width: 64, Height: 64, Config: config}}, nil))
			require.NoError(t, err)
			assert.Equal(t, depth, info.Depth, flags)
		}
	})
	t.Run("ShortConfig", func(t *testing.T) {
		info, err := readHeif(heifFile("heic", 1, []testItem{{ID: 1, Type: "hvc1", Width: 64, Height: 64, Config: make([]byte, 18)}}, nil))
		require.NoError(t, err)
		assert.Zero(t, info.Depth)
		info, err = readHeif(heifFile("avif", 1, []testItem{{ID: 1, Type: "av01", Width: 64, Height: 64, Config: []byte{0x81, 0}}}, nil))
		require.NoError(t, err)
		assert.Zero(t, info.Depth)
	})
	t.Run("Samples", func(t *testing.T) {
		// Encoders write pixi, so this checks that real files read as 8-bit, not the configuration parsing.
		for name, depth := range map[string]int{"iphone_7.heic": 8, "fox.profile0.8bpc.yuv420.avif": 8} {
			data, err := os.ReadFile(filepath.Join("..", "..", "assets", "samples", name)) //nolint:gosec // test samples
			require.NoError(t, err)
			info, err := readHeif(data)
			require.NoError(t, err)
			assert.Equal(t, depth, info.Depth, name)
		}
	})
}

func TestHeifHeader_Index(t *testing.T) {
	t.Run("First", func(t *testing.T) {
		info, err := readHeif(heifFile("heic", 1, []testItem{{ID: 1, Width: 64, Height: 48}, {ID: 2, Width: 64, Height: 48}}, nil))
		require.NoError(t, err)
		assert.Equal(t, 1, info.Index)
	})
	t.Run("Second", func(t *testing.T) {
		info, err := readHeif(heifFile("heic", 2, []testItem{{ID: 1, Width: 64, Height: 48}, {ID: 2, Width: 64, Height: 48}}, nil))
		require.NoError(t, err)
		assert.Equal(t, 2, info.Index)
	})
	t.Run("ItemIDOrder", func(t *testing.T) {
		// The position follows the item IDs, not the order in which the file lists the items.
		info, err := readHeif(heifFile("heic", 1, []testItem{{ID: 2, Width: 64, Height: 48}, {ID: 1, Width: 64, Height: 48}}, nil))
		require.NoError(t, err)
		assert.Equal(t, 1, info.Index)
		assert.Equal(t, 2, info.Outputs)
	})
	t.Run("UnlistedTypes", func(t *testing.T) {
		// hev1 and tmap items are not listed as top-level images and do not count.
		items := []testItem{{ID: 1, Type: "hev1", Width: 64, Height: 48}, {ID: 2, Type: "tmap", Width: 64, Height: 48}, {ID: 3, Width: 64, Height: 48}}
		info, err := readHeif(heifFile("heic", 3, items, nil))
		require.NoError(t, err)
		assert.Equal(t, 1, info.Index)
		assert.Equal(t, 1, info.Outputs)
		assert.Equal(t, 3, info.Images)
	})
	t.Run("HiddenAndThumbnailsNotCounted", func(t *testing.T) {
		items := []testItem{{ID: 1, Width: 64, Height: 48, Hidden: true}, {ID: 2, Width: 32, Height: 24}, {ID: 3, Width: 64, Height: 48}}
		info, err := readHeif(heifFile("heic", 3, items, []testRef{{"thmb", 2, []uint16{3}}}))
		require.NoError(t, err)
		assert.Equal(t, 1, info.Index)
	})
}
