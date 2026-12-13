package fs

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tiffHeader returns a little-endian TIFF header whose first IFD holds the given tags as LONG values,
// or as SHORT values if short is set.
func tiffHeader(tags map[uint16]uint32, short bool) []byte {
	le := binary.LittleEndian
	out := []byte{'I', 'I', 42, 0}
	out = le.AppendUint32(out, 8)
	out = le.AppendUint16(out, uint16(len(tags)))

	for _, tag := range []uint16{256, 257, 258, 259, 262, 273, 277, 278, 279} {
		value, ok := tags[tag]
		if !ok {
			continue
		}
		out = le.AppendUint16(out, tag)
		if short {
			out = le.AppendUint16(out, 3)
			out = le.AppendUint32(out, 1)
			out = le.AppendUint16(out, uint16(value))
			out = le.AppendUint16(out, 0)
		} else {
			out = le.AppendUint16(out, 4)
			out = le.AppendUint32(out, 1)
			out = le.AppendUint32(out, value)
		}
	}

	return le.AppendUint32(out, 0)
}

// tiff12Bit returns the header of a 12-bit gray TIFF of width x height, which the Go decoder does not support.
func tiff12Bit(width, height uint32) []byte {
	return tiffHeader(map[uint16]uint32{256: width, 257: height, 258: 12, 259: 1, 262: 1, 273: 8, 277: 1, 278: height, 279: 1}, false)
}

// tiffEntry is an IFD entry with an inline value.
type tiffEntry struct {
	Tag, Type uint16
	Value     uint64
}

// tiffEntries returns a little-endian classic TIFF, or a BigTIFF if big is set, whose first IFD holds entries.
func tiffEntries(entries []tiffEntry, big bool) []byte {
	le := binary.LittleEndian
	out := []byte{'I', 'I'}

	if big {
		out = le.AppendUint16(out, 43)
		out = le.AppendUint16(out, 8)
		out = le.AppendUint16(out, 0)
		out = le.AppendUint64(out, 16)
		out = le.AppendUint64(out, uint64(len(entries)))
	} else {
		out = le.AppendUint16(out, 42)
		out = le.AppendUint32(out, 8)
		out = le.AppendUint16(out, uint16(len(entries)))
	}

	for _, e := range entries {
		out = le.AppendUint16(out, e.Tag)
		out = le.AppendUint16(out, e.Type)
		value := make([]byte, 8)
		le.PutUint64(value, e.Value)
		if big {
			out = le.AppendUint64(out, 1)
			out = append(out, value...)
		} else {
			out = le.AppendUint32(out, 1)
			out = append(out, value[:4]...)
		}
	}

	return append(out, make([]byte, 8)...)
}

func TestTiffHeaderConfig(t *testing.T) {
	// read returns the config of data.
	read := func(data []byte) (int, int, error) {
		cfg, err := TiffHeaderConfig(io.NewSectionReader(bytes.NewReader(data), 0, int64(len(data))))
		return cfg.Width, cfg.Height, err
	}

	t.Run("Unsupported12Bit", func(t *testing.T) {
		data := tiff12Bit(25000, 20000)
		_, _, goErr := DecodeImageConfigData(data)
		require.Error(t, goErr)
		width, height, err := read(data)
		require.NoError(t, err)
		assert.Equal(t, 25000, width)
		assert.Equal(t, 20000, height)
	})
	t.Run("Short", func(t *testing.T) {
		width, height, err := read(tiffHeader(map[uint16]uint32{256: 640, 257: 480, 258: 12}, true))
		require.NoError(t, err)
		assert.Equal(t, 640, width)
		assert.Equal(t, 480, height)
	})
	t.Run("Clamped", func(t *testing.T) {
		width, height, err := read(tiffHeader(map[uint16]uint32{256: math.MaxUint32, 257: 1}, false))
		require.NoError(t, err)
		assert.Equal(t, math.MaxInt32, width)
		assert.Equal(t, 1, height)
	})
	t.Run("FirstTagCounts", func(t *testing.T) {
		width, height, err := read(tiffEntries([]tiffEntry{{256, 4, 25000}, {257, 4, 25000}, {256, 4, 100}, {257, 4, 100}}, false))
		require.NoError(t, err)
		assert.Equal(t, 25000, width)
		assert.Equal(t, 25000, height)
		width, height, err = read(tiffEntries([]tiffEntry{{256, 4, 100}, {257, 4, 100}, {256, 4, 25000}, {257, 4, 25000}}, false))
		require.NoError(t, err)
		assert.Equal(t, 100, width)
		assert.Equal(t, 100, height)
	})
	t.Run("Signed", func(t *testing.T) {
		width, height, err := read(tiffEntries([]tiffEntry{{256, 8, 25000}, {257, 9, 25000}}, false))
		require.NoError(t, err)
		assert.Equal(t, 25000, width)
		assert.Equal(t, 25000, height)
	})
	t.Run("Negative", func(t *testing.T) {
		_, _, err := read(tiffEntries([]tiffEntry{{256, 9, 0xFFFFFFFF}, {257, 4, 100}}, false))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("UnsupportedType", func(t *testing.T) {
		_, _, err := read(tiffEntries([]tiffEntry{{256, 5, 100}, {257, 4, 100}}, false))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("BigTiff", func(t *testing.T) {
		width, height, err := read(tiffEntries([]tiffEntry{{256, 16, 25000}, {257, 3, 20000}}, true))
		require.NoError(t, err)
		assert.Equal(t, 25000, width)
		assert.Equal(t, 20000, height)
	})
	t.Run("BigTiffInvalidHeader", func(t *testing.T) {
		data := tiffEntries([]tiffEntry{{256, 16, 25000}, {257, 3, 20000}}, true)
		data[4] = 4
		_, _, err := read(data)
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("BigEndian", func(t *testing.T) {
		be := binary.BigEndian
		data := []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 2}
		data = be.AppendUint16(data, 256)
		data = be.AppendUint16(data, 3)
		data = be.AppendUint32(data, 1)
		data = be.AppendUint32(data, 640<<16)
		data = be.AppendUint16(data, 257)
		data = be.AppendUint16(data, 4)
		data = be.AppendUint32(data, 1)
		data = be.AppendUint32(data, 480)
		width, height, err := read(append(data, 0, 0, 0, 0))
		require.NoError(t, err)
		assert.Equal(t, 640, width)
		assert.Equal(t, 480, height)
	})
	t.Run("EntryLimit", func(t *testing.T) {
		entries := make([]tiffEntry, tiffMaxEntries)
		for i := range entries {
			entries[i] = tiffEntry{300, 4, 1}
		}
		entries[len(entries)-2], entries[len(entries)-1] = tiffEntry{256, 4, 640}, tiffEntry{257, 4, 480}
		width, height, err := read(tiffEntries(entries, false))
		require.NoError(t, err)
		assert.Equal(t, 640, width)
		assert.Equal(t, 480, height)
		_, _, err = read(tiffEntries(append(entries, tiffEntry{300, 4, 1}), false))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
		_, _, err = read(tiffEntries(append(entries, tiffEntry{300, 4, 1}), true))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("MissingHeight", func(t *testing.T) {
		_, _, err := read(tiffHeader(map[uint16]uint32{256: 640, 258: 12}, false))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("ZeroWidth", func(t *testing.T) {
		_, _, err := read(tiffHeader(map[uint16]uint32{256: 0, 257: 480}, false))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("Truncated", func(t *testing.T) {
		_, _, err := read(tiff12Bit(640, 480)[:20])
		assert.Error(t, err)
	})
	t.Run("NotTiff", func(t *testing.T) {
		_, _, err := read([]byte("BM0123456789abcdef"))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
}
