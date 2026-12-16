package thumb

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/pkg/fs"
)

func TestVerify(t *testing.T) {
	t.Run("ValidJPEG", func(t *testing.T) {
		assert.NoError(t, Verify("testdata/example.jpg"))
	})
	t.Run("ValidPNG", func(t *testing.T) {
		assert.NoError(t, Verify("testdata/example.png"))
	})
	t.Run("EmptyFilename", func(t *testing.T) {
		assert.Error(t, Verify(""))
	})
	t.Run("NotAnImage", func(t *testing.T) {
		name := filepath.Join(t.TempDir(), "garbage.jpg")
		assert.NoError(t, os.WriteFile(name, []byte("this is not a valid jpeg payload, only plain text"), 0o600))
		assert.Error(t, Verify(name))
	})
	t.Run("CorruptPreviewLoadsButFailsThumbnail", func(t *testing.T) {
		// A real Leaf .mos embedded preview: a header-valid JPEG that decodes as a full image
		// but fails the thumbnailer's shrink-on-load with a bogus Huffman table.
		assert.Error(t, Verify("testdata/corrupt-preview.jpg"))
	})
	t.Run("MissingFile", func(t *testing.T) {
		assert.Error(t, Verify(filepath.Join(t.TempDir(), "does-not-exist.jpg")))
	})
}

func TestVerify_Admission(t *testing.T) {
	t.Run("Released", func(t *testing.T) {
		VipsInit()
		estimates := admitted(t)
		baseline := vips.OpenImageRefs()
		var open []int64
		admit := vipsLoadAdmit
		vipsLoadAdmit = func(estimate int64, logName string) (func(), error) {
			release, err := admit(estimate, logName)
			// The share is released after the image, which the thumbnail decodes, is closed.
			return func() { open = append(open, vips.OpenImageRefs()-baseline); release() }, err
		}
		t.Cleanup(func() { vipsLoadAdmit = admit })
		assert.NoError(t, Verify("testdata/example.png"))
		assert.Len(t, *estimates, 1)
		assert.Equal(t, []int64{0}, open)
	})
	t.Run("Busy", func(t *testing.T) {
		VipsInit()
		admit := vipsLoadAdmit
		vipsLoadAdmit = func(int64, string) (func(), error) { return nil, fs.ErrDecodeBusy }
		t.Cleanup(func() { vipsLoadAdmit = admit })
		assert.ErrorIs(t, Verify("testdata/example.png"), fs.ErrDecodeBusy)
	})
}
