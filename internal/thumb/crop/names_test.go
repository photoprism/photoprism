package crop

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestName_Jpeg(t *testing.T) {
	t.Run("Tile320", func(t *testing.T) {
		assert.Equal(t, "tile_320.jpg", Tile320.Jpeg())
	})
	t.Run("Tile50", func(t *testing.T) {
		assert.Equal(t, "tile_50.jpg", Tile50.Jpeg())
	})
}

// TestLogName verifies that file names in log messages keep their size suffix but not their full hash.
func TestLogName(t *testing.T) {
	t.Run("Thumbnail", func(t *testing.T) {
		assert.Equal(t, "bcc***_1280x1024_fit.jpg", logName("/cache/b/c/c/bcc4e3a29b6f6bf2d1ab4d22b43e75b64d3afb1a_1280x1024_fit.jpg"))
	})
	t.Run("Crop", func(t *testing.T) {
		assert.Equal(t, "bcc***_160x160_crop_7c2a5a2f1f7e.jpg", logName("bcc4e3a29b6f6bf2d1ab4d22b43e75b64d3afb1a_160x160_crop_7c2a5a2f1f7e.jpg"))
	})
	t.Run("NoHash", func(t *testing.T) {
		assert.Equal(t, "photo.jpg", logName("/tmp/photo.jpg"))
	})
}
