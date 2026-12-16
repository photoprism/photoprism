package thumb

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/fs"
)

func TestJpeg(t *testing.T) {
	t.Run("OrientedTiff", func(t *testing.T) {
		// A 65x43 TIFF with an EXIF orientation of 6 is converted with the orientation it is given.
		loadFromFileSource(t)
		dst := filepath.Join(t.TempDir(), "6.jpg")
		cfg, err := Jpeg(filepath.Join("..", "photoprism", "testdata", "rotate", "6.tiff"), dst, OrientationRotate90)
		require.NoError(t, err)
		assert.Equal(t, 43, cfg.Width)
		assert.Equal(t, 65, cfg.Height)
	})

	formats := []string{"bmp", "gif", "png", "tif"}

	for _, ext := range formats {
		t.Run(ext, func(t *testing.T) {
			src := "testdata/example." + ext
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtJpeg)

			assert.NoFileExists(t, dst)

			cfg, err := Jpeg(src, dst, OrientationRotate270)

			if err != nil {
				t.Fatal(err)
			}

			assert.FileExists(t, dst)

			bounds := image.Rect(0, 0, cfg.Width, cfg.Height)
			assert.Equal(t, 67, bounds.Max.X)
			assert.Equal(t, 100, bounds.Max.Y)

			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}
		})
		t.Run("OrientationFlipH", func(t *testing.T) {
			src := "testdata/example." + ext
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtJpeg)

			assert.NoFileExists(t, dst)

			cfg, err := Jpeg(src, dst, OrientationFlipH)

			if err != nil {
				t.Fatal(err)
			}

			assert.FileExists(t, dst)

			bounds := image.Rect(0, 0, cfg.Width, cfg.Height)
			assert.Equal(t, 100, bounds.Max.X)
			assert.Equal(t, 67, bounds.Max.Y)

			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}
		})
		t.Run("OrientationFlipV", func(t *testing.T) {
			src := "testdata/example." + ext
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtJpeg)

			assert.NoFileExists(t, dst)

			cfg, err := Jpeg(src, dst, OrientationFlipV)

			if err != nil {
				t.Fatal(err)
			}

			assert.FileExists(t, dst)

			bounds := image.Rect(0, 0, cfg.Width, cfg.Height)
			assert.Equal(t, 100, bounds.Max.X)
			assert.Equal(t, 67, bounds.Max.Y)

			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}
		})
		t.Run("OrientationRotate90", func(t *testing.T) {
			src := "testdata/example." + ext
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtJpeg)

			assert.NoFileExists(t, dst)

			cfg, err := Jpeg(src, dst, OrientationRotate90)

			if err != nil {
				t.Fatal(err)
			}

			assert.FileExists(t, dst)

			bounds := image.Rect(0, 0, cfg.Width, cfg.Height)
			assert.Equal(t, 67, bounds.Max.X)
			assert.Equal(t, 100, bounds.Max.Y)

			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}
		})
		t.Run("OrientationRotate180", func(t *testing.T) {
			src := "testdata/example." + ext
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtJpeg)

			assert.NoFileExists(t, dst)

			cfg, err := Jpeg(src, dst, OrientationRotate180)

			if err != nil {
				t.Fatal(err)
			}

			assert.FileExists(t, dst)

			bounds := image.Rect(0, 0, cfg.Width, cfg.Height)
			assert.Equal(t, 100, bounds.Max.X)
			assert.Equal(t, 67, bounds.Max.Y)

			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}
		})
		t.Run("OrientationTranspose", func(t *testing.T) {
			src := "testdata/example." + ext
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtJpeg)

			assert.NoFileExists(t, dst)

			cfg, err := Jpeg(src, dst, OrientationTranspose)

			if err != nil {
				t.Fatal(err)
			}

			assert.FileExists(t, dst)

			bounds := image.Rect(0, 0, cfg.Width, cfg.Height)
			assert.Equal(t, 67, bounds.Max.X)
			assert.Equal(t, 100, bounds.Max.Y)

			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}
		})
		t.Run("OrientationTransverse", func(t *testing.T) {
			src := "testdata/example." + ext
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtJpeg)

			assert.NoFileExists(t, dst)

			cfg, err := Jpeg(src, dst, OrientationTransverse)

			if err != nil {
				t.Fatal(err)
			}

			assert.FileExists(t, dst)

			bounds := image.Rect(0, 0, cfg.Width, cfg.Height)
			assert.Equal(t, 67, bounds.Max.X)
			assert.Equal(t, 100, bounds.Max.Y)

			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}
		})
		t.Run("OrientationUnspecified", func(t *testing.T) {
			src := "testdata/example." + ext
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtJpeg)

			assert.NoFileExists(t, dst)

			cfg, err := Jpeg(src, dst, OrientationUnspecified)

			if err != nil {
				t.Fatal(err)
			}

			assert.FileExists(t, dst)

			bounds := image.Rect(0, 0, cfg.Width, cfg.Height)
			assert.Equal(t, 100, bounds.Max.X)
			assert.Equal(t, 67, bounds.Max.Y)

			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}
		})
		t.Run("OrientationNormal", func(t *testing.T) {
			src := "testdata/example." + ext
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtJpeg)

			assert.NoFileExists(t, dst)

			cfg, err := Jpeg(src, dst, OrientationNormal)

			if err != nil {
				t.Fatal(err)
			}

			assert.FileExists(t, dst)

			bounds := image.Rect(0, 0, cfg.Width, cfg.Height)
			assert.Equal(t, 100, bounds.Max.X)
			assert.Equal(t, 67, bounds.Max.Y)

			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}
		})
		t.Run("InvalidOrientation", func(t *testing.T) {
			src := "testdata/example." + ext
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtJpeg)

			assert.NoFileExists(t, dst)

			cfg, err := Jpeg(src, dst, 500)

			if err != nil {
				t.Fatal(err)
			}

			assert.FileExists(t, dst)

			bounds := image.Rect(0, 0, cfg.Width, cfg.Height)
			assert.Equal(t, 100, bounds.Max.X)
			assert.Equal(t, 67, bounds.Max.Y)

			if err := os.Remove(dst); err != nil {
				t.Fatal(err)
			}
		})
	}

	t.Run("DecodeMemoryBudget", func(t *testing.T) {
		// The export is checked by its header, so the decode memory budget does not apply to it.
		maxBytes := fs.MaxDecodeBytes
		fs.MaxDecodeBytes = 1
		t.Cleanup(func() { fs.MaxDecodeBytes = maxBytes })
		dst := filepath.Join(t.TempDir(), "example.png.jpg")
		cfg, err := Jpeg("testdata/example.png", dst, OrientationNormal)
		require.NoError(t, err)
		assert.FileExists(t, dst)
		assert.Equal(t, 100, cfg.Width)
	})
	t.Run("Foo", func(t *testing.T) {
		src := "testdata/example.foo"
		dst := filepath.Join(t.TempDir(), "example.foo.jpg")

		assert.NoFileExists(t, dst)

		cfg, err := Jpeg(src, dst, OrientationFlipV)

		assert.NoFileExists(t, dst)

		if cfg != (image.Config{}) {
			t.Fatal("cfg should be empty")
		}

		assert.Error(t, err)
	})
	t.Run("MalformedTiffIfdOffset", func(t *testing.T) {
		src := filepath.Join(t.TempDir(), "evil.tiff")
		dst := filepath.Join(t.TempDir(), "evil.jpg")
		payload := []byte{0x49, 0x49, 0x2a, 0x00, 0xff, 0xff, 0xff, 0xff}
		require.NoError(t, os.WriteFile(src, payload, fs.ModeFile))

		cfg, err := Jpeg(src, dst, OrientationNormal)

		assert.NoFileExists(t, dst)
		assert.Zero(t, cfg)
		assert.Error(t, err)
	})
	t.Run("MalformedBigEndianTiffIfdOffset", func(t *testing.T) {
		src := filepath.Join(t.TempDir(), "evil-mm.tiff")
		dst := filepath.Join(t.TempDir(), "evil-mm.jpg")
		payload := []byte{0x4d, 0x4d, 0x00, 0x2a, 0xff, 0xff, 0xff, 0xff}
		require.NoError(t, os.WriteFile(src, payload, fs.ModeFile))

		cfg, err := Jpeg(src, dst, OrientationNormal)

		assert.NoFileExists(t, dst)
		assert.Zero(t, cfg)
		assert.Error(t, err)
	})
	t.Run("TruncatedTiffBody", func(t *testing.T) {
		src := filepath.Join(t.TempDir(), "truncated.tiff")
		dst := filepath.Join(t.TempDir(), "truncated.jpg")
		payload := []byte{0x49, 0x49, 0x2a, 0x00, 0x08, 0x00, 0x00, 0x00, 0x00}
		require.NoError(t, os.WriteFile(src, payload, fs.ModeFile))

		cfg, err := Jpeg(src, dst, OrientationNormal)

		assert.NoFileExists(t, dst)
		assert.Zero(t, cfg)
		require.Error(t, err)
	})
}
