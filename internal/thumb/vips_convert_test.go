package thumb

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/fs"
)

func TestVipsConvert(t *testing.T) {
	t.Run("Admitted", func(t *testing.T) {
		// A conversion is admitted with the estimate of its random-access load and releases it afterwards.
		VipsInit()
		estimates := admitted(t)
		dst := filepath.Join(t.TempDir(), "example.jpg")
		baseline := vips.OpenImageRefs()
		var released []bool
		admit := vipsLoadAdmit
		vipsLoadAdmit = func(estimate int64, logName string) (func(), error) {
			release, err := admit(estimate, logName)
			// The share is held until the export, which decodes the image, has been written and the image closed.
			return func() { released = append(released, fs.FileExists(dst) && vips.OpenImageRefs() == baseline); release() }, err
		}
		t.Cleanup(func() { vipsLoadAdmit = admit })
		cfg, err := vipsConvert(filepath.Join("testdata", "example.png"), dst, OrientationNormal)
		require.NoError(t, err)
		assert.Equal(t, 100, cfg.Width)
		require.Len(t, *estimates, 1)
		assert.Positive(t, (*estimates)[0])
		assert.Equal(t, []bool{true}, released)
	})
	t.Run("Busy", func(t *testing.T) {
		VipsInit()
		admit := vipsLoadAdmit
		vipsLoadAdmit = func(int64, string) (func(), error) { return nil, fs.ErrDecodeBusy }
		t.Cleanup(func() { vipsLoadAdmit = admit })
		dst := filepath.Join(t.TempDir(), "example.jpg")
		_, err := vipsConvert(filepath.Join("testdata", "example.png"), dst, OrientationNormal)
		assert.True(t, errors.Is(err, fs.ErrDecodeBusy), err)
		assert.NoFileExists(t, dst)
	})
}
