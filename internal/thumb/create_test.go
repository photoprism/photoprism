package thumb

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/fs"
)

func TestResampleOptions(t *testing.T) {
	t.Run("ResamplePngFillCenter", func(t *testing.T) {
		method, filter, format := ResampleOptions(ResamplePng, ResampleFillCenter, ResampleDefault)

		assert.Equal(t, ResampleFillCenter, method)
		assert.Equal(t, ResampleLanczos, filter)
		assert.Equal(t, fs.ImagePng, format)
	})
	t.Run("ResampleNearestNeighborFillTopLeft", func(t *testing.T) {
		method, filter, format := ResampleOptions(ResampleNearestNeighbor, ResampleFillTopLeft)

		assert.Equal(t, ResampleFillTopLeft, method)
		assert.Equal(t, ResampleNearest, filter)
		assert.Equal(t, fs.ImageJpeg, format)
	})
	t.Run("ResampleNearestNeighborFillBottomRight", func(t *testing.T) {
		method, filter, format := ResampleOptions(ResampleNearestNeighbor, ResampleFillBottomRight)

		assert.Equal(t, ResampleFillBottomRight, method)
		assert.Equal(t, ResampleNearest, filter)
		assert.Equal(t, fs.ImageJpeg, format)
	})
	t.Run("ResampleWebpFillFocus", func(t *testing.T) {
		method, filter, format := ResampleOptions(ResampleFillFocus, ResampleDefault, ResampleWebp)

		assert.Equal(t, ResampleFillFocus, method)
		assert.Equal(t, ResampleLanczos, filter)
		assert.Equal(t, fs.ImageWebp, format)
		assert.Equal(t, "1500x500_focus.webp", Suffix(1500, 500, ResampleFillFocus, ResampleWebp))
	})
	t.Run("ResampleWebpFillCenter", func(t *testing.T) {
		method, filter, format := ResampleOptions(ResampleFillCenter, ResampleDefault, ResampleWebp)

		assert.Equal(t, ResampleFillCenter, method)
		assert.Equal(t, ResampleLanczos, filter)
		assert.Equal(t, fs.ImageWebp, format)
	})
}

func TestResample(t *testing.T) {
	t.Run("Tile50Options", func(t *testing.T) {
		tile50 := Sizes[Tile50]

		src := "testdata/example.jpg"

		assert.FileExists(t, src)

		img, _, err := fs.DecodeImageFile(src)

		if err != nil {
			t.Fatal(err)
		}

		bounds := img.Bounds()

		assert.Equal(t, 750, bounds.Max.X)
		assert.Equal(t, 500, bounds.Max.Y)

		result := Resample(img, tile50.Width, tile50.Height, tile50.Options...)

		boundsNew := result.Bounds()

		assert.Equal(t, 50, boundsNew.Max.X)
		assert.Equal(t, 50, boundsNew.Max.Y)
	})
	t.Run("LeftNum224Options", func(t *testing.T) {
		left224 := Sizes[Left224]

		src := "testdata/example.jpg"

		assert.FileExists(t, src)

		img, _, err := fs.DecodeImageFile(src)

		if err != nil {
			t.Fatal(err)
		}

		bounds := img.Bounds()

		assert.Equal(t, 750, bounds.Max.X)
		assert.Equal(t, 500, bounds.Max.Y)

		result := Resample(img, left224.Width, left224.Height, left224.Options...)

		boundsNew := result.Bounds()

		assert.Equal(t, 224, boundsNew.Max.X)
		assert.Equal(t, 224, boundsNew.Max.Y)
	})
	t.Run("RightNum224Options", func(t *testing.T) {
		right224 := Sizes[Right224]

		src := "testdata/example.jpg"

		assert.FileExists(t, src)

		img, _, err := fs.DecodeImageFile(src)

		if err != nil {
			t.Fatal(err)
		}

		bounds := img.Bounds()

		assert.Equal(t, 750, bounds.Max.X)
		assert.Equal(t, 500, bounds.Max.Y)

		result := Resample(img, right224.Width, right224.Height, right224.Options...)

		boundsNew := result.Bounds()

		assert.Equal(t, 224, boundsNew.Max.X)
		assert.Equal(t, 224, boundsNew.Max.Y)
	})
	t.Run("FitNum1280Options", func(t *testing.T) {
		fit1280 := Sizes[Fit1280]

		src := "testdata/example.jpg"

		assert.FileExists(t, src)

		img, _, err := fs.DecodeImageFile(src)

		if err != nil {
			t.Fatal(err)
		}

		bounds := img.Bounds()

		assert.Equal(t, 750, bounds.Max.X)
		assert.Equal(t, 500, bounds.Max.Y)

		result := Resample(img, fit1280.Width, fit1280.Height, fit1280.Options...)

		boundsNew := result.Bounds()

		assert.Equal(t, 750, boundsNew.Max.X)
		assert.Equal(t, 500, boundsNew.Max.Y)
	})
}

func TestSuffix(t *testing.T) {
	tile50 := Sizes[Tile50]

	result := Suffix(tile50.Width, tile50.Height, tile50.Options...)

	assert.Equal(t, "50x50_center.jpg", result)
}

func TestCacheName(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		dir := t.TempDir()
		fit720 := Sizes[Fit720]

		result, err := CacheName("123456789098765432", dir, fit720.Width, fit720.Height, fit720.Options...)

		require.NoError(t, err)
		assert.Equal(t, dir+"/1/2/3/123456789098765432_720x720_fit.jpg", result)
		assert.NoDirExists(t, filepath.Join(dir, "1"))
	})
	t.Run("InvalidWidth", func(t *testing.T) {
		result, err := CacheName("123456789098765432", t.TempDir(), -2, 720)

		require.Error(t, err)
		assert.Equal(t, "thumb: width exceeds limit (-2)", err.Error())
		assert.Empty(t, result)
	})
	t.Run("InvalidHash", func(t *testing.T) {
		result, err := CacheName("12", t.TempDir(), 720, 720)

		require.Error(t, err)
		assert.Equal(t, "thumb: file hash is empty or too short (12)", err.Error())
		assert.Empty(t, result)
	})
	t.Run("InvalidThumbPath", func(t *testing.T) {
		result, err := CacheName("123456789098765432", "", 720, 720)

		require.Error(t, err)
		assert.Equal(t, "thumb: folder is empty", err.Error())
		assert.Empty(t, result)
	})
}

// TestCacheFolders checks that lookups leave the cache folder unchanged while FileName creates the folder.
func TestCacheFolders(t *testing.T) {
	tile50 := Sizes[Tile50]

	t.Run("ResolvedName", func(t *testing.T) {
		dir := t.TempDir()

		_, err := ResolvedName("no-such-file_x", dir, tile50.Width, tile50.Height, tile50.Options...)

		assert.Error(t, err)
		assert.NoDirExists(t, filepath.Join(dir, "n"))
	})
	t.Run("FromCache", func(t *testing.T) {
		dir := t.TempDir()

		_, err := FromCache("testdata/example.jpg", "no-such-file_x", dir, tile50.Width, tile50.Height, tile50.Options...)

		assert.ErrorIs(t, err, ErrNotCached)
		assert.NoDirExists(t, filepath.Join(dir, "n"))
	})
	t.Run("FileName", func(t *testing.T) {
		dir := t.TempDir()

		result, err := FileName("123456789098765432", dir, tile50.Width, tile50.Height, tile50.Options...)

		require.NoError(t, err)
		assert.DirExists(t, filepath.Dir(result))
	})
	t.Run("FromFile", func(t *testing.T) {
		dir := t.TempDir()

		result, err := FromFile("testdata/example.jpg", "193456789098765432", dir, tile50.Width, tile50.Height, 1, tile50.Options...)

		require.NoError(t, err)
		assert.FileExists(t, result)
	})
}

func TestFileName(t *testing.T) {
	t.Run("Colors", func(t *testing.T) {
		colorThumb := Sizes[Colors]

		dir := t.TempDir()
		result, err := FileName("123456789098765432", dir, colorThumb.Width, colorThumb.Height, colorThumb.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, filepath.Join(dir, "1/2/3/123456789098765432_3x3_resize.png"), result)
	})
	t.Run("FitNum720", func(t *testing.T) {
		fit720 := Sizes[Fit720]

		dir := t.TempDir()
		result, err := FileName("123456789098765432", dir, fit720.Width, fit720.Height, fit720.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, filepath.Join(dir, "1/2/3/123456789098765432_720x720_fit.jpg"), result)
	})
	t.Run("InvalidWidth", func(t *testing.T) {
		colorThumb := Sizes[Colors]

		result, err := FileName("123456789098765432", "testdata", -2, colorThumb.Height, colorThumb.Options...)

		if err == nil {
			t.Fatal("error expected")
		}
		assert.Equal(t, "thumb: width exceeds limit (-2)", err.Error())
		assert.Empty(t, result)
	})
	t.Run("InvalidHeight", func(t *testing.T) {
		colorThumb := Sizes[Colors]

		result, err := FileName("123456789098765432", "testdata", colorThumb.Width, -3, colorThumb.Options...)

		if err == nil {
			t.Fatal("error expected")
		}

		assert.Equal(t, "thumb: height exceeds limit (-3)", err.Error())
		assert.Empty(t, result)
	})
	t.Run("InvalidHash", func(t *testing.T) {
		colorThumb := Sizes[Colors]

		result, err := FileName("12", "testdata", colorThumb.Width, colorThumb.Height, colorThumb.Options...)

		if err == nil {
			t.Fatal("error expected")
		}

		assert.Equal(t, "thumb: file hash is empty or too short (12)", err.Error())
		assert.Empty(t, result)
	})
	t.Run("InvalidThumbPath", func(t *testing.T) {
		colorThumb := Sizes[Colors]

		result, err := FileName("123456789098765432", "", colorThumb.Width, colorThumb.Height, colorThumb.Options...)

		if err == nil {
			t.Fatal("error expected")
		}

		assert.Equal(t, "thumb: folder is empty", err.Error())
		assert.Empty(t, result)
	})
}

func TestResolvedName(t *testing.T) {
	t.Run("Found", func(t *testing.T) {
		colorThumb := Sizes[Colors]
		thumbPath := t.TempDir()

		created, err := FromFile("testdata/example.gif", "123456789098765432", thumbPath, colorThumb.Width, colorThumb.Height, OrientationNormal, colorThumb.Options...)
		require.NoError(t, err)

		result, err := ResolvedName("123456789098765432", thumbPath, colorThumb.Width, colorThumb.Height, colorThumb.Options...)
		require.NoError(t, err)

		expected, err := filepath.EvalSymlinks(created)
		require.NoError(t, err)
		assert.Equal(t, expected, result)
	})
	t.Run("Colors", func(t *testing.T) {
		colorThumb := Sizes[Colors]

		result, err := ResolvedName("123456789098765432", t.TempDir(), colorThumb.Width, colorThumb.Height, colorThumb.Options...)

		assert.Error(t, err)
		assert.Equal(t, "", result)
	})
	t.Run("FitNum720", func(t *testing.T) {
		fit720 := Sizes[Fit720]

		result, err := ResolvedName("123456789098765432", t.TempDir(), fit720.Width, fit720.Height, fit720.Options...)

		assert.Error(t, err)
		assert.Equal(t, "", result)
	})
	t.Run("InvalidWidth", func(t *testing.T) {
		colorThumb := Sizes[Colors]

		result, err := ResolvedName("123456789098765432", "testdata", -2, colorThumb.Height, colorThumb.Options...)

		if err == nil {
			t.Fatal("error expected")
		}
		assert.Equal(t, "thumb: width exceeds limit (-2)", err.Error())
		assert.Empty(t, result)
	})
	t.Run("InvalidHeight", func(t *testing.T) {
		colorThumb := Sizes[Colors]

		result, err := ResolvedName("123456789098765432", "testdata", colorThumb.Width, -3, colorThumb.Options...)

		if err == nil {
			t.Fatal("error expected")
		}

		assert.Equal(t, "thumb: height exceeds limit (-3)", err.Error())
		assert.Empty(t, result)
	})
	t.Run("InvalidHash", func(t *testing.T) {
		colorThumb := Sizes[Colors]

		result, err := ResolvedName("12", "testdata", colorThumb.Width, colorThumb.Height, colorThumb.Options...)

		if err == nil {
			t.Fatal("error expected")
		}

		assert.Equal(t, "thumb: file hash is empty or too short (12)", err.Error())
		assert.Empty(t, result)
	})
	t.Run("InvalidThumbPath", func(t *testing.T) {
		colorThumb := Sizes[Colors]

		result, err := ResolvedName("123456789098765432", "", colorThumb.Width, colorThumb.Height, colorThumb.Options...)

		if err == nil {
			t.Fatal("error expected")
		}

		assert.Equal(t, "thumb: folder is empty", err.Error())
		assert.Empty(t, result)
	})
}

func TestFromFile(t *testing.T) {
	t.Run("Colors", func(t *testing.T) {
		colorThumb := Sizes[Colors]
		src := "testdata/example.gif"
		thumbPath := t.TempDir()
		dst := filepath.Join(thumbPath, "1/2/3/123456789098765432_3x3_resize.png")

		assert.FileExists(t, src)

		fileName, err := FromFile(src, "123456789098765432", thumbPath, colorThumb.Width, colorThumb.Height, OrientationNormal, colorThumb.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, strings.HasSuffix(fileName, dst))
		assert.FileExists(t, dst)
	})
	t.Run("OrientationGreaterThanOne", func(t *testing.T) {
		colorThumb := Sizes[Colors]
		src := "testdata/example.gif"
		thumbPath := t.TempDir()
		dst := filepath.Join(thumbPath, "1/2/3/123456789098765432_3x3_resize.png")

		assert.FileExists(t, src)

		fileName, err := FromFile(src, "123456789098765432", thumbPath, colorThumb.Width, colorThumb.Height, 3, colorThumb.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, strings.HasSuffix(fileName, dst))
		assert.FileExists(t, dst)
	})
	t.Run("MissingFile", func(t *testing.T) {
		colorThumb := Sizes[Colors]
		src := "testdata/example.xxx"

		assert.NoFileExists(t, src)

		fileName, err := FromFile(src, "193456789098765432", t.TempDir(), colorThumb.Width, colorThumb.Height, OrientationNormal, colorThumb.Options...)

		assert.Equal(t, "", fileName)
		assert.Error(t, err)
	})
	t.Run("EmptyFilename", func(t *testing.T) {
		colorThumb := Sizes[Colors]

		fileName, err := FromFile("", "193456789098765432", "testdata", colorThumb.Width, colorThumb.Height, OrientationNormal, colorThumb.Options...)

		if err == nil {
			t.Fatal("error expected")
		}
		assert.Equal(t, "", fileName)
		assert.Equal(t, "thumb: invalid file name ''", err.Error())
	})
}

func TestFromCache(t *testing.T) {
	t.Run("MissingThumb", func(t *testing.T) {
		tile50 := Sizes[Tile50]
		src := "testdata/example.jpg"

		assert.FileExists(t, src)

		fileName, err := FromCache(src, "193456789098765432", "testdata", tile50.Width, tile50.Height, tile50.Options...)

		assert.Equal(t, "", fileName)

		if !errors.Is(err, ErrNotCached) {
			t.Fatal("ErrNotCached expected")
		}
	})
	t.Run("MissingFile", func(t *testing.T) {
		tile50 := Sizes[Tile50]
		src := "testdata/example.xxx"

		assert.NoFileExists(t, src)

		fileName, err := FromCache(src, "193456789098765432", "testdata", tile50.Width, tile50.Height, tile50.Options...)

		assert.Equal(t, "", fileName)
		assert.Error(t, err)
	})
	t.Run("InvalidHash", func(t *testing.T) {
		tile50 := Sizes[Tile50]
		src := "testdata/example.jpg"

		assert.FileExists(t, src)

		fileName, err := FromCache(src, "12", "testdata", tile50.Width, tile50.Height, tile50.Options...)

		if err == nil {
			t.Fatal("error expected")
		}

		assert.Equal(t, "thumb: invalid file hash 12", err.Error())
		assert.Empty(t, fileName)
	})
	t.Run("EmptyFilename", func(t *testing.T) {
		tile50 := Sizes[Tile50]

		fileName, err := FromCache("", "193456789098765432", "testdata", tile50.Width, tile50.Height, tile50.Options...)

		if err == nil {
			t.Fatal("error expected")
		}

		assert.Equal(t, "thumb: invalid file name ''", err.Error())
		assert.Empty(t, fileName)
	})
}

func TestCreate(t *testing.T) {
	t.Run("TileNum500", func(t *testing.T) {
		tile500 := Sizes[Tile500]
		src := "testdata/example.jpg"
		dst := filepath.Join(t.TempDir(), "example.tile_500.jpg")

		assert.FileExists(t, src)
		assert.NoFileExists(t, dst)

		img, _, err := fs.DecodeImageFile(src)

		if err != nil {
			t.Fatal(err)
		}

		bounds := img.Bounds()

		assert.Equal(t, 750, bounds.Max.X)
		assert.Equal(t, 500, bounds.Max.Y)

		resized, err := Create(img, dst, tile500.Width, tile500.Height, tile500.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.FileExists(t, dst)

		if err := os.Remove(dst); err != nil {
			t.Fatal(err)
		}

		imgNew := resized
		boundsNew := imgNew.Bounds()

		assert.Equal(t, 500, boundsNew.Max.X)
		assert.Equal(t, 500, boundsNew.Max.Y)
	})
	t.Run("WidthHeightLessOrEqualNum150", func(t *testing.T) {
		tile500 := Sizes[Tile500]
		src := "testdata/example.jpg"
		dst := filepath.Join(t.TempDir(), "example.tile_500.jpg")

		assert.FileExists(t, src)
		assert.NoFileExists(t, dst)

		img, _, err := fs.DecodeImageFile(src)

		if err != nil {
			t.Fatal(err)
		}

		bounds := img.Bounds()

		assert.Equal(t, 750, bounds.Max.X)
		assert.Equal(t, 500, bounds.Max.Y)

		resized, err := Create(img, dst, 150, 150, tile500.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.FileExists(t, dst)

		if err := os.Remove(dst); err != nil {
			t.Fatal(err)
		}

		imgNew := resized
		boundsNew := imgNew.Bounds()

		assert.Equal(t, 150, boundsNew.Max.X)
		assert.Equal(t, 150, boundsNew.Max.Y)
	})
	t.Run("InvalidWidth", func(t *testing.T) {
		tile500 := Sizes[Tile500]
		src := "testdata/example.jpg"
		dst := filepath.Join(t.TempDir(), "example.tile_500.jpg")

		assert.FileExists(t, src)
		assert.NoFileExists(t, dst)

		img, _, err := fs.DecodeImageFile(src)

		if err != nil {
			t.Fatal(err)
		}

		bounds := img.Bounds()

		assert.Equal(t, 750, bounds.Max.X)
		assert.Equal(t, 500, bounds.Max.Y)

		_, err = Create(img, dst, -5, tile500.Height, tile500.Options...)

		if err == nil {
			t.Fatal("error expected")
		}

		assert.Equal(t, "thumb: width has an invalid value (-5)", err.Error())
	})
	t.Run("InvalidHeight", func(t *testing.T) {
		tile500 := Sizes[Tile500]
		src := "testdata/example.jpg"
		dst := filepath.Join(t.TempDir(), "example.tile_500.jpg")

		assert.FileExists(t, src)
		assert.NoFileExists(t, dst)

		img, _, err := fs.DecodeImageFile(src)

		if err != nil {
			t.Fatal(err)
		}

		bounds := img.Bounds()

		assert.Equal(t, 750, bounds.Max.X)
		assert.Equal(t, 500, bounds.Max.Y)

		resized, err := Create(img, dst, tile500.Width, -3, tile500.Options...)

		if err == nil {
			t.Fatal("error expected")
		}

		assert.Equal(t, "thumb: height has an invalid value (-3)", err.Error())
		assert.NotNil(t, resized)
	})
}
