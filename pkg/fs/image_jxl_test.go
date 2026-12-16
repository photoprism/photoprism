package fs

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// jxlBits writes values to a bit stream from the least significant bit of each byte.
type jxlBits struct {
	data []byte
	pos  uint
}

// write appends the n lowest bits of v.
func (b *jxlBits) write(v uint64, n uint) {
	for i := uint(0); i < n; i, b.pos = i+1, b.pos+1 {
		if int(b.pos/8) >= len(b.data) {
			b.data = append(b.data, 0)
		}
		b.data[b.pos/8] |= byte(v>>i&1) << (b.pos % 8)
	}
}

// jxlCodestream returns the signature and size header of a codestream with explicit dimensions and the
// given aspect ratio code, using 30-bit dimensions.
func jxlCodestream(width, height uint64, ratio uint64) []byte {
	b := &jxlBits{}
	b.write(0, 1)
	b.write(3, 2)
	b.write(height-1, 30)
	b.write(ratio, 3)
	if ratio == 0 {
		b.write(3, 2)
		b.write(width-1, 30)
	}
	for len(b.data) < 12 {
		b.data = append(b.data, 0)
	}
	return append([]byte{0xFF, 0x0A}, b.data...)
}

func TestJxlHeaderConfig(t *testing.T) {
	// read returns the config of data.
	read := func(data []byte) (int, int, error) {
		cfg, err := JxlHeaderConfig(io.NewSectionReader(bytes.NewReader(data), 0, int64(len(data))))
		return cfg.Width, cfg.Height, err
	}

	t.Run("Codestream", func(t *testing.T) {
		width, height, err := read(jxlCodestream(30000, 20000, 0))
		require.NoError(t, err)
		assert.Equal(t, 30000, width)
		assert.Equal(t, 20000, height)
	})
	t.Run("Ratio", func(t *testing.T) {
		width, height, err := read(jxlCodestream(0, 2304, 5))
		require.NoError(t, err)
		assert.Equal(t, 4096, width)
		assert.Equal(t, 2304, height)
	})
	t.Run("Div8", func(t *testing.T) {
		b := &jxlBits{}
		b.write(1, 1)
		b.write(31, 5)
		b.write(0, 3)
		b.write(15, 5)
		width, height, err := read(append([]byte{0xFF, 0x0A}, append(b.data, make([]byte, 10)...)...))
		require.NoError(t, err)
		assert.Equal(t, 128, width)
		assert.Equal(t, 256, height)
	})
	t.Run("Container", func(t *testing.T) {
		stream := jxlCodestream(30000, 20000, 0)
		data := append(append([]byte{}, jxlContainer...), heifBoxBytes("ftyp", []byte("jxl "), []byte{0, 0, 0, 0}, []byte("jxl "))...)
		width, height, err := read(append(data, heifBoxBytes("jxlc", stream)...))
		require.NoError(t, err)
		assert.Equal(t, 30000, width)
		assert.Equal(t, 20000, height)
	})
	t.Run("PartialCodestream", func(t *testing.T) {
		stream := jxlCodestream(640, 480, 0)
		width, height, err := read(append(append([]byte{}, jxlContainer...), heifBoxBytes("jxlp", []byte{0, 0, 0, 0}, stream)...))
		require.NoError(t, err)
		assert.Equal(t, 640, width)
		assert.Equal(t, 480, height)
	})
	t.Run("ContainerWithoutCodestream", func(t *testing.T) {
		_, _, err := read(append(append([]byte{}, jxlContainer...), heifBoxBytes("free", []byte{0, 0, 0, 0})...))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("TrailingBoxes", func(t *testing.T) {
		data := append(append([]byte{}, jxlContainer...), heifBoxBytes("jxlc", jxlCodestream(640, 480, 0))...)
		width, _, err := read(append(data, 0, 0, 0, 99, 'b', 'a', 'd', '!'))
		require.NoError(t, err)
		assert.Equal(t, 640, width)
	})
	t.Run("Truncated", func(t *testing.T) {
		_, _, err := read([]byte{0xFF, 0x0A, 0, 0})
		assert.Error(t, err)
	})
	t.Run("NotJxl", func(t *testing.T) {
		_, _, err := read([]byte("not a jpeg xl file"))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
}

func TestJxlSize(t *testing.T) {
	// header returns a size header with the given selector and dimension bits for both sides.
	header := func(selector uint64, bits uint, height, ratio, width uint64) []byte {
		b := &jxlBits{}
		b.write(0, 1)
		b.write(selector, 2)
		b.write(height-1, bits)
		b.write(ratio, 3)
		if ratio == 0 {
			b.write(selector, 2)
			b.write(width-1, bits)
		}
		return append(b.data, make([]byte, 10)...)
	}

	for selector, bits := range []uint{9, 13, 18, 30} {
		width, height, ok := jxlSize(header(uint64(selector), bits, 300, 0, 500))
		require.True(t, ok)
		assert.Equal(t, uint64(500), width, bits)
		assert.Equal(t, uint64(300), height, bits)
	}

	for ratio, want := range []uint64{0, 1000, 1200, 1333, 1500, 1777, 1250, 2000} {
		if ratio == 0 {
			continue
		}
		width, height, ok := jxlSize(header(1, 13, 1000, uint64(ratio), 0))
		require.True(t, ok)
		assert.Equal(t, uint64(1000), height)
		assert.Equal(t, want, width, ratio)
	}

	_, _, ok := jxlSize(make([]byte, 8))
	assert.False(t, ok)
}
