package photoprism

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/pkg/fs"
)

func TestPreviewError(t *testing.T) {
	t.Run("Busy", func(t *testing.T) {
		err := previewError("2026/photo.tiff", fmt.Errorf("%w in photo.tiff.jpg", fs.ErrDecodeBusy))
		assert.True(t, errors.Is(err, fs.ErrDecodeBusy))
		assert.Contains(t, err.Error(), "could not create preview image for 2026/photo.tiff (")
	})
	t.Run("Failed", func(t *testing.T) {
		err := previewError("2026/photo.tiff", errors.New("vips: unable to load"))
		assert.Equal(t, "index: could not create preview image for 2026/photo.tiff", err.Error())
	})
}
