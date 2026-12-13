package fs

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// psdHeader returns the file header of a Photoshop document with the given version and dimensions.
func psdHeader(version uint16, width, height uint32) []byte {
	be := binary.BigEndian
	out := []byte("8BPS")
	out = be.AppendUint16(out, version)
	out = append(out, make([]byte, 6)...)
	out = be.AppendUint16(out, 3)
	out = be.AppendUint32(out, height)
	out = be.AppendUint32(out, width)
	out = be.AppendUint16(out, 8)
	return be.AppendUint16(out, 3)
}

func TestPsdHeaderConfig(t *testing.T) {
	t.Run("Psd", func(t *testing.T) {
		cfg, err := PsdHeaderConfig(bytes.NewReader(psdHeader(1, 25000, 20000)))
		require.NoError(t, err)
		assert.Equal(t, 25000, cfg.Width)
		assert.Equal(t, 20000, cfg.Height)
	})
	t.Run("Psb", func(t *testing.T) {
		cfg, err := PsdHeaderConfig(bytes.NewReader(psdHeader(2, 300000, 2)))
		require.NoError(t, err)
		assert.Equal(t, 300000, cfg.Width)
		assert.Equal(t, 2, cfg.Height)
	})
	t.Run("InvalidVersion", func(t *testing.T) {
		_, err := PsdHeaderConfig(bytes.NewReader(psdHeader(3, 640, 480)))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("ZeroWidth", func(t *testing.T) {
		_, err := PsdHeaderConfig(bytes.NewReader(psdHeader(1, 0, 480)))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("AboveMaxInt32", func(t *testing.T) {
		_, err := PsdHeaderConfig(bytes.NewReader(psdHeader(2, 1<<31, 1)))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
	t.Run("Truncated", func(t *testing.T) {
		_, err := PsdHeaderConfig(bytes.NewReader(psdHeader(1, 640, 480)[:20]))
		assert.Error(t, err)
	})
	t.Run("NotPsd", func(t *testing.T) {
		data := psdHeader(1, 640, 480)
		data[0] = 'X'
		_, err := PsdHeaderConfig(bytes.NewReader(data))
		assert.ErrorIs(t, err, errUnsupportedImageFormat)
	})
}
