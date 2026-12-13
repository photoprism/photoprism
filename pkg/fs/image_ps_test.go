package fs

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPostScriptBoundingBox(t *testing.T) {
	// read returns the bounding box side of data.
	read := func(data string) (float64, bool) {
		return PostScriptBoundingBox(bytes.NewReader([]byte(data)), int64(len(data)))
	}

	t.Run("Success", func(t *testing.T) {
		side, ok := read("%!PS-Adobe-3.0 EPSF-3.0\n%%Creator: test\n%%BoundingBox: 0 0 612 792\n")
		require.True(t, ok)
		assert.Equal(t, 792.0, side)
	})
	t.Run("LargestOfAll", func(t *testing.T) {
		side, ok := read("%!PS-Adobe-3.0\r%%BoundingBox: 0 0 612 792\r%%HiResBoundingBox: 0 0 2e4 100.5\r%%BoundingBox: (atend)\r")
		require.True(t, ok)
		assert.Equal(t, 20000.0, side)
	})
	t.Run("Trailer", func(t *testing.T) {
		side, ok := read("%!PS-Adobe-3.0\n%%BoundingBox: (atend)\n" + strings.Repeat("x", 5*MB) + "\n%%BoundingBox: -100 0 30000 10\n")
		require.True(t, ok)
		assert.Equal(t, 30100.0, side)
	})
	t.Run("NotAtLineStart", func(t *testing.T) {
		_, ok := read("%!PS-Adobe-3.0\n(%%BoundingBox: 0 0 612 792)\n")
		assert.False(t, ok)
	})
	t.Run("AtEndOnly", func(t *testing.T) {
		_, ok := read("%!PS-Adobe-3.0\n%%BoundingBox: (atend)\n")
		assert.False(t, ok)
	})
	t.Run("Missing", func(t *testing.T) {
		_, ok := read("%!PS-Adobe-3.0\n")
		assert.False(t, ok)
	})
}
