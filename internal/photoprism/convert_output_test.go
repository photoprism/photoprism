package photoprism

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/pkg/fs"
)

func TestPreviewOutputLimit(t *testing.T) {
	t.Run("OriginalsLimit", func(t *testing.T) {
		assert.Equal(t, int64(100*fs.MB), previewOutputLimit(100*fs.MB))
	})
	t.Run("Ceiling", func(t *testing.T) {
		assert.Equal(t, MaxPreviewOutputBytes, previewOutputLimit(5000*fs.MB))
	})
	t.Run("Disabled", func(t *testing.T) {
		assert.Equal(t, MaxPreviewOutputBytes, previewOutputLimit(-1))
		assert.Equal(t, MaxPreviewOutputBytes, previewOutputLimit(0))
	})
}
