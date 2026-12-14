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

func TestPng(t *testing.T) {
	formats := []string{"bmp", "gif", "tif"}

	for _, ext := range formats {
		t.Run(ext, func(t *testing.T) {
			src := "testdata/example." + ext
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtPng)

			assert.NoFileExists(t, dst)

			cfg, err := Png(src, dst, OrientationRotate270)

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
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtPng)

			assert.NoFileExists(t, dst)

			cfg, err := Png(src, dst, OrientationFlipH)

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
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtPng)

			assert.NoFileExists(t, dst)

			cfg, err := Png(src, dst, OrientationFlipV)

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
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtPng)

			assert.NoFileExists(t, dst)

			cfg, err := Png(src, dst, OrientationRotate90)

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
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtPng)

			assert.NoFileExists(t, dst)

			cfg, err := Png(src, dst, OrientationRotate180)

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
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtPng)

			assert.NoFileExists(t, dst)

			cfg, err := Png(src, dst, OrientationTranspose)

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
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtPng)

			assert.NoFileExists(t, dst)

			cfg, err := Png(src, dst, OrientationTransverse)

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
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtPng)

			assert.NoFileExists(t, dst)

			cfg, err := Png(src, dst, OrientationUnspecified)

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
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtPng)

			assert.NoFileExists(t, dst)

			cfg, err := Png(src, dst, OrientationNormal)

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
			dst := filepath.Join(t.TempDir(), "example."+ext+fs.ExtPng)

			assert.NoFileExists(t, dst)

			cfg, err := Png(src, dst, 500)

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

	t.Run("Foo", func(t *testing.T) {
		src := "testdata/example.foo"
		dst := filepath.Join(t.TempDir(), "example.foo.png")

		assert.NoFileExists(t, dst)

		cfg, err := Png(src, dst, OrientationFlipV)

		assert.NoFileExists(t, dst)

		if cfg != (image.Config{}) {
			t.Fatal("cfg should be empty")
		}

		assert.Error(t, err)
	})
	t.Run("MalformedTiffIfdOffset", func(t *testing.T) {
		src := filepath.Join(t.TempDir(), "evil.tiff")
		dst := filepath.Join(t.TempDir(), "evil.png")
		payload := []byte{0x49, 0x49, 0x2a, 0x00, 0xff, 0xff, 0xff, 0xff}
		require.NoError(t, os.WriteFile(src, payload, fs.ModeFile))

		cfg, err := Png(src, dst, OrientationNormal)

		assert.NoFileExists(t, dst)
		assert.Zero(t, cfg)
		assert.Error(t, err)
	})
	t.Run("MalformedBigEndianTiffIfdOffset", func(t *testing.T) {
		src := filepath.Join(t.TempDir(), "evil-mm.tiff")
		dst := filepath.Join(t.TempDir(), "evil-mm.png")
		payload := []byte{0x4d, 0x4d, 0x00, 0x2a, 0xff, 0xff, 0xff, 0xff}
		require.NoError(t, os.WriteFile(src, payload, fs.ModeFile))

		cfg, err := Png(src, dst, OrientationNormal)

		assert.NoFileExists(t, dst)
		assert.Zero(t, cfg)
		assert.Error(t, err)
	})
	t.Run("TruncatedTiffBody", func(t *testing.T) {
		src := filepath.Join(t.TempDir(), "truncated.tiff")
		dst := filepath.Join(t.TempDir(), "truncated.png")
		payload := []byte{0x49, 0x49, 0x2a, 0x00, 0x08, 0x00, 0x00, 0x00, 0x00}
		require.NoError(t, os.WriteFile(src, payload, fs.ModeFile))

		cfg, err := Png(src, dst, OrientationNormal)

		assert.NoFileExists(t, dst)
		assert.Zero(t, cfg)
		require.Error(t, err)
	})
	t.Run("BadIccProfileSurvivesPngConversion", func(t *testing.T) {
		// The vipsConvert PNG path (used for vector → PNG and other
		// format conversions) must recover when libpng rejects a malformed
		// iCCP chunk by retrying without the broken profile.
		src := "testdata/icc_profile_bad_length.jpg"
		dst := filepath.Join(t.TempDir(), "icc_profile_bad_length.jpg.png")

		cfg, err := Png(src, dst, OrientationNormal)

		if err != nil {
			t.Fatal(err)
		}
		assert.FileExists(t, dst)
		assert.Positive(t, cfg.Width)
	})
}
