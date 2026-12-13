package thumb

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/fs"
)

// vipsLoads records the shrink factors of sequential loads and the files they read.
type vipsLoads struct {
	shrinks []int
	files   []*os.File
}

// recordLoads records the sequential loads until the test ends.
func recordLoads(t *testing.T) *vipsLoads {
	t.Helper()
	loads := &vipsLoads{shrinks: []int{}}
	loadReader := vipsLoadReader
	vipsLoadReader = func(r io.Reader, params *vips.ImportParams) (*vips.ImageRef, error) {
		if params.JpegShrinkFactor.IsSet() {
			loads.shrinks = append(loads.shrinks, params.JpegShrinkFactor.Get())
		} else {
			loads.shrinks = append(loads.shrinks, 1)
		}
		if file, ok := r.(*os.File); ok {
			loads.files = append(loads.files, file)
		}
		return loadReader(r, params)
	}
	t.Cleanup(func() { vipsLoadReader = loadReader })
	return loads
}

// assertClosed verifies that every file a sequential load read has been closed.
func assertClosed(t *testing.T, loads *vipsLoads) {
	t.Helper()
	require.NotEmpty(t, loads.files)
	for _, file := range loads.files {
		_, err := file.Read(make([]byte, 1))
		assert.ErrorIs(t, err, os.ErrClosed)
	}
}

// TestVipsLoadShrunk verifies that only JPEG and WebP files at least four times larger than the box are
// loaded, shrunk, that other files are left to the loader that reads them whole, and that no file or
// image stays open.
func TestVipsLoadShrunk(t *testing.T) {
	VipsInit()
	refs := vips.OpenImageRefs()
	t.Run("Jpeg", func(t *testing.T) {
		loads := recordLoads(t)
		img, closeImg, err := vipsLoadShrunk(writeLargeJpeg(t), "large.jpg", 720, 720)
		require.NoError(t, err)
		require.NotNil(t, img)
		assert.Equal(t, 1440, img.Width())
		assert.Equal(t, 1080, img.Height())
		assert.Equal(t, refs+1, vips.OpenImageRefs())
		closeImg()
		assertClosed(t, loads)
		assert.Equal(t, refs, vips.OpenImageRefs())
	})
	t.Run("WebP", func(t *testing.T) {
		img, closeImg, err := vipsLoadShrunk(writeLargeWebp(t), "large.webp", 720, 720)
		require.NoError(t, err)
		require.NotNil(t, img)
		defer closeImg()
		assert.Equal(t, 1440, img.Width())
	})
	t.Run("SmallerFactor", func(t *testing.T) {
		loads := recordLoads(t)
		img, closeImg, err := vipsLoadShrunk(writeLargeJpeg(t), "large.jpg", 1920, 1200)
		require.NoError(t, err)
		assert.Nil(t, img)
		assert.Nil(t, closeImg)
		assertClosed(t, loads)
		assert.Equal(t, refs, vips.OpenImageRefs())
	})
	t.Run("Png", func(t *testing.T) {
		loads := recordLoads(t)
		img, _, err := vipsLoadShrunk(filepath.Join("testdata", "example.png"), "example.png", 10, 10)
		require.NoError(t, err)
		assert.Nil(t, img)
		assert.Empty(t, loads.shrinks)
		assert.Equal(t, refs, vips.OpenImageRefs())
	})
	t.Run("Unreadable", func(t *testing.T) {
		loads := recordLoads(t)
		fileName := filepath.Join(t.TempDir(), "unreadable.jpg")
		require.NoError(t, os.WriteFile(fileName, []byte("not an image"), fs.ModeFile))
		img, _, err := vipsLoadShrunk(fileName, "unreadable.jpg", 10, 10)
		require.NoError(t, err)
		assert.Nil(t, img)
		assert.Empty(t, loads.shrinks)
	})
	t.Run("OtherFormat", func(t *testing.T) {
		loads := recordLoads(t)
		img, _, err := vipsLoadShrunk(writePpm(t), "image.jpg", 10, 10)
		require.NoError(t, err)
		assert.Nil(t, img)
		assert.Empty(t, loads.shrinks)
	})
	t.Run("ProbeFailed", func(t *testing.T) {
		loads := recordLoads(t)
		data := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
		fileName := filepath.Join(t.TempDir(), "truncated.jpg")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		img, _, err := vipsLoadShrunk(fileName, "truncated.jpg", 10, 10)
		require.NoError(t, err)
		assert.Nil(t, img)
		assertClosed(t, loads)
	})
	t.Run("NotFound", func(t *testing.T) {
		img, _, err := vipsLoadShrunk(filepath.Join("testdata", "missing.jpg"), "missing.jpg", 720, 720)
		assert.ErrorIs(t, err, os.ErrNotExist)
		assert.Nil(t, img)
	})
	t.Run("AbovePixelBudget", func(t *testing.T) {
		pixels := fs.MaxImagePixels
		t.Cleanup(func() { fs.MaxImagePixels = pixels })
		fs.MaxImagePixels = 1000000
		loads := recordLoads(t)
		img, _, err := vipsLoadShrunk(writeLargeJpeg(t), "large.jpg", 720, 720)
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.Nil(t, img)
		assertClosed(t, loads)
		assert.Equal(t, refs, vips.OpenImageRefs())
	})
	t.Run("ReloadFailed", func(t *testing.T) {
		loads := recordLoads(t)
		loadReader := vipsLoadReader
		vipsLoadReader = func(r io.Reader, params *vips.ImportParams) (*vips.ImageRef, error) {
			if params.JpegShrinkFactor.IsSet() {
				return nil, errors.New("reload failed")
			}
			return loadReader(r, params)
		}
		t.Cleanup(func() { vipsLoadReader = loadReader })
		img, closeImg, err := vipsLoadShrunk(writeLargeJpeg(t), "large.jpg", 720, 720)
		assert.EqualError(t, err, "reload failed")
		assert.Nil(t, img)
		assert.Nil(t, closeImg)
		assertClosed(t, loads)
		assert.Equal(t, refs, vips.OpenImageRefs())
	})
}

// TestVipsReloadShrunk verifies that a JPEG is replaced by a shrunk load of the same file, while a shrink of
// 1 and other loaders keep the image, and that a file whose header changed is refused.
func TestVipsReloadShrunk(t *testing.T) {
	VipsInit()
	load := func(t *testing.T, name string) (*os.File, *vips.ImageRef) {
		t.Helper()
		file, err := os.Open(name) //nolint:gosec // test file
		require.NoError(t, err)
		t.Cleanup(func() { _ = file.Close() })
		img, err := vipsLoadReader(file, vipsSequentialImportParams())
		require.NoError(t, err)
		return file, img
	}
	refs := vips.OpenImageRefs()
	t.Run("Shrink", func(t *testing.T) {
		file, img := load(t, writeLargeJpeg(t))
		shrunk, err := vipsReloadShrunk(file, img, 4, "large.jpg")
		require.NoError(t, err)
		defer shrunk.Close()
		assert.NotSame(t, img, shrunk)
		assert.Equal(t, refs+1, vips.OpenImageRefs())
		assert.Equal(t, 720, shrunk.Width())
		assert.Equal(t, 540, shrunk.Height())
	})
	t.Run("NoShrink", func(t *testing.T) {
		file, img := load(t, writeLargeJpeg(t))
		same, err := vipsReloadShrunk(file, img, 1, "large.jpg")
		require.NoError(t, err)
		defer same.Close()
		assert.Same(t, img, same)
	})
	t.Run("Png", func(t *testing.T) {
		file, img := load(t, filepath.Join("testdata", "example.png"))
		same, err := vipsReloadShrunk(file, img, 4, "example.png")
		require.NoError(t, err)
		defer same.Close()
		assert.Same(t, img, same)
	})
	t.Run("Changed", func(t *testing.T) {
		srcFile := writeLargeJpeg(t)
		file, img := load(t, srcFile)
		changed, err := os.ReadFile(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(srcFile, changed, fs.ModeFile)) //nolint:gosec // test file in a temporary directory
		shrunk, err := vipsReloadShrunk(file, img, 2, "large.jpg")
		assert.EqualError(t, err, "thumb: large.jpg changed while it was read")
		assert.Nil(t, shrunk)
		assert.Equal(t, refs, vips.OpenImageRefs())
	})
	t.Run("ChangedFormat", func(t *testing.T) {
		srcFile := writeLargeJpeg(t)
		file, img := load(t, srcFile)
		loads := recordLoads(t)
		require.NoError(t, os.WriteFile(srcFile, readPpm(t), fs.ModeFile)) //nolint:gosec // test file in a temporary directory
		shrunk, err := vipsReloadShrunk(file, img, 2, "large.jpg")
		assert.EqualError(t, err, "thumb: large.jpg changed while it was read")
		assert.Nil(t, shrunk)
		assert.Empty(t, loads.shrinks)
		assert.Equal(t, refs, vips.OpenImageRefs())
	})
}

// TestVipsShrinksOnLoad verifies that only the JPEG and WebP loaders shrink while loading.
func TestVipsShrinksOnLoad(t *testing.T) {
	t.Run("MainImage", func(t *testing.T) {
		for _, loader := range []string{"jpegload_source", "webpload_source", "jpegload"} {
			assert.True(t, vipsShrinksOnLoad(loader), loader)
		}
	})
	t.Run("Others", func(t *testing.T) {
		for _, loader := range []string{"pngload_source", "gifload_source", "heifload_source", "tiffload_source", "magickload_source", "jxlload_source", "svgload_source", ""} {
			assert.False(t, vipsShrinksOnLoad(loader), loader)
		}
	})
}

// TestVipsSequentialImportParams verifies that sequential loads share VipsImportParams.
func TestVipsSequentialImportParams(t *testing.T) {
	t.Run("Sequential", func(t *testing.T) {
		params := vipsSequentialImportParams()
		assert.Equal(t, vips.AccessSequential, params.Access.Get())
		assert.True(t, params.AutoRotate.Get())
		assert.False(t, params.FailOnError.Get())
	})
}

// TestVipsLoadShrink verifies the shrink-on-load factors, which leave at least a factor of 2 to resize.
func TestVipsLoadShrink(t *testing.T) {
	t.Run("None", func(t *testing.T) {
		assert.Equal(t, 1, vipsLoadShrink(1001, 753, 720, 720))
		assert.Equal(t, 1, vipsLoadShrink(2879, 2000, 720, 720))
	})
	t.Run("Factors", func(t *testing.T) {
		assert.Equal(t, 2, vipsLoadShrink(2880, 2160, 720, 720))
		assert.Equal(t, 4, vipsLoadShrink(5760, 4320, 720, 720))
		assert.Equal(t, 8, vipsLoadShrink(12240, 12240, 720, 720))
	})
	t.Run("WideBox", func(t *testing.T) {
		assert.Equal(t, 1, vipsLoadShrink(16000, 1000, 4096, 4096))
	})
	t.Run("InvalidBox", func(t *testing.T) {
		assert.Equal(t, 1, vipsLoadShrink(4000, 3000, 0, 720))
	})
}

// TestVipsIntField verifies that missing header fields read as 0.
func TestVipsIntField(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"))
	require.NoError(t, err)
	defer file.Close()
	img, err := vips.LoadImageFromReader(file, vipsSequentialImportParams())
	require.NoError(t, err)
	defer img.Close()
	t.Run("Set", func(t *testing.T) {
		assert.Equal(t, 1, vipsIntField(img, "interlaced"))
	})
	t.Run("Missing", func(t *testing.T) {
		assert.Equal(t, 0, vipsIntField(img, "missing-field"))
	})
}

// TestVipsShrunkHeader verifies that a shrunk load must keep the loader, the bands and the scans of the
// checked header, at the size the shrink factor gives.
func TestVipsShrunkHeader(t *testing.T) {
	VipsInit()
	file, err := os.Open(writeLargeJpeg(t))
	require.NoError(t, err)
	defer file.Close()
	params := vipsSequentialImportParams()
	params.JpegShrinkFactor.Set(2)
	img, err := vips.LoadImageFromReader(file, params)
	require.NoError(t, err)
	defer img.Close()
	checked := vipsHeader{loader: img.GetString("vips-loader"), width: 2880, height: 2160, bands: img.Bands(), format: img.BandFormat()}
	t.Run("Match", func(t *testing.T) {
		assert.True(t, vipsShrunkHeader(checked, img, 2))
	})
	t.Run("RoundedUp", func(t *testing.T) {
		odd := checked
		odd.width, odd.height = 2879, 2159
		assert.True(t, vipsShrunkHeader(odd, img, 2))
	})
	t.Run("Larger", func(t *testing.T) {
		larger := checked
		larger.width = 1440
		assert.False(t, vipsShrunkHeader(larger, img, 2))
	})
	t.Run("Multiscan", func(t *testing.T) {
		multiscan := checked
		multiscan.multiscan = 1
		assert.False(t, vipsShrunkHeader(multiscan, img, 2))
	})
	t.Run("Loader", func(t *testing.T) {
		loader := checked
		loader.loader = "webpload_source"
		assert.False(t, vipsShrunkHeader(loader, img, 2))
	})
}

// readPpm returns a 64x64 PPM image, a format other than JPEG and WebP.
func readPpm(t *testing.T) []byte {
	t.Helper()
	return append([]byte("P6\n64 64\n255\n"), make([]byte, 64*64*3)...)
}

// writePpm writes a PPM image with a .jpg extension.
func writePpm(t *testing.T) string {
	t.Helper()
	fileName := filepath.Join(t.TempDir(), "image.jpg")
	require.NoError(t, os.WriteFile(fileName, readPpm(t), fs.ModeFile))
	return fileName
}

// TestVipsShrinkSignature verifies that only files starting with a JPEG or WebP signature are loaded as a stream.
func TestVipsShrinkSignature(t *testing.T) {
	check := func(t *testing.T, data []byte) bool {
		t.Helper()
		fileName := filepath.Join(t.TempDir(), "image")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile)) //nolint:gosec // test file in a temporary directory
		file, err := os.Open(fileName)                                //nolint:gosec // test file
		require.NoError(t, err)
		defer file.Close()
		return vipsShrinkSignature(file)
	}
	t.Run("Jpeg", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join("testdata", "example.jpg"))
		require.NoError(t, err)
		assert.True(t, check(t, data))
	})
	t.Run("WebP", func(t *testing.T) {
		data, err := os.ReadFile(writeLargeWebp(t))
		require.NoError(t, err)
		assert.True(t, check(t, data))
	})
	t.Run("Png", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join("testdata", "example.png"))
		require.NoError(t, err)
		assert.False(t, check(t, data))
	})
	t.Run("Ppm", func(t *testing.T) {
		assert.False(t, check(t, readPpm(t)))
	})
	t.Run("WebpWithoutRiff", func(t *testing.T) {
		assert.False(t, check(t, []byte("XXXX\x00\x00\x00\x00WEBPVP8 ")))
	})
	t.Run("RiffWithoutWebp", func(t *testing.T) {
		assert.False(t, check(t, []byte("RIFF\x00\x00\x00\x00AVI LIST")))
	})
	t.Run("Short", func(t *testing.T) {
		assert.False(t, check(t, []byte{0xFF, 0xD8, 0xFF}))
	})
}

// TestVipsLoad verifies that only file loads fitted into a box are shrunk while loading, and that buffers
// and other resample methods load the whole image as before.
func TestVipsLoad(t *testing.T) {
	VipsInit()
	t.Run("Fit", func(t *testing.T) {
		loads := recordLoads(t)
		img, closeImg, err := vipsLoad(writeLargeJpeg(t), nil, "large.jpg", 720, 720, true)
		require.NoError(t, err)
		assert.Equal(t, []int{1, 2}, loads.shrinks)
		assert.Equal(t, 1440, img.Width())
		closeImg()
		assertClosed(t, loads)
	})
	t.Run("FitWithoutShrink", func(t *testing.T) {
		loads := recordLoads(t)
		img, closeImg, err := vipsLoad(writeLargeJpeg(t), nil, "large.jpg", 1920, 1200, true)
		require.NoError(t, err)
		defer closeImg()
		assert.Equal(t, []int{1}, loads.shrinks)
		assert.Equal(t, 2880, img.Width())
	})
	t.Run("Fill", func(t *testing.T) {
		loads := recordLoads(t)
		img, closeImg, err := vipsLoad(writeLargeJpeg(t), nil, "large.jpg", 224, 224, false)
		require.NoError(t, err)
		defer closeImg()
		assert.Empty(t, loads.shrinks)
		assert.Equal(t, 2880, img.Width())
	})
	t.Run("Buffer", func(t *testing.T) {
		loads := recordLoads(t)
		data, err := os.ReadFile(writeLargeJpeg(t))
		require.NoError(t, err)
		img, closeImg, err := vipsLoad("large.jpg", data, "large.jpg", 720, 720, true)
		require.NoError(t, err)
		defer closeImg()
		assert.Empty(t, loads.shrinks)
		assert.Equal(t, 2880, img.Width())
	})
	t.Run("Unreadable", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "unreadable.jpg")
		require.NoError(t, os.WriteFile(fileName, []byte("not an image"), fs.ModeFile))
		img, _, err := vipsLoad(fileName, nil, "unreadable.jpg", 720, 720, true)
		assert.ErrorIs(t, err, vips.ErrUnsupportedImageFormat)
		assert.Nil(t, img)
	})
	t.Run("OtherFormat", func(t *testing.T) {
		loads := recordLoads(t)
		img, _, err := vipsLoad(writePpm(t), nil, "image.jpg", 10, 10, true)
		assert.ErrorIs(t, err, vips.ErrUnsupportedImageFormat)
		assert.Nil(t, img)
		assert.Empty(t, loads.shrinks)
	})
	t.Run("ProbeFailed", func(t *testing.T) {
		loadReader := vipsLoadReader
		vipsLoadReader = func(io.Reader, *vips.ImportParams) (*vips.ImageRef, error) {
			return nil, errors.New("probe failed")
		}
		t.Cleanup(func() { vipsLoadReader = loadReader })
		img, closeImg, err := vipsLoad(writeLargeJpeg(t), nil, "large.jpg", 720, 720, true)
		require.NoError(t, err)
		defer closeImg()
		assert.Equal(t, 2880, img.Width())
	})
	t.Run("AbovePixelBudget", func(t *testing.T) {
		pixels := fs.MaxImagePixels
		t.Cleanup(func() { fs.MaxImagePixels = pixels })
		fs.MaxImagePixels = 1000000
		for _, fit := range []bool{true, false} {
			img, _, err := vipsLoad(writeLargeJpeg(t), nil, "large.jpg", 720, 720, fit)
			assert.ErrorIs(t, err, fs.ErrImageTooLarge)
			assert.Nil(t, img)
		}
	})
}

// TestVips_ShrinkOnLoad verifies that fit thumbnails of large JPEGs are shrunk while loading, keep their
// orientation, and match the libvips thumbnail operation, which shrinks by the same rule.
func TestVips_ShrinkOnLoad(t *testing.T) {
	thumbPath := t.TempDir()
	fit720, fit1920, tile224 := Sizes[Fit720], Sizes[Fit1920], Sizes[Tile224]
	t.Run("Fit720", func(t *testing.T) {
		loads := recordLoads(t)
		_, data, err := Vips(writeLargeJpeg(t), nil, "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", thumbPath, fit720.Width, fit720.Height, fit720.Options...)
		require.NoError(t, err)
		assert.Equal(t, []int{1, 2}, loads.shrinks)
		cfg, _, err := fs.DecodeImageConfigData(data)
		require.NoError(t, err)
		assert.Equal(t, 720, cfg.Width)
		assert.Equal(t, 540, cfg.Height)
	})
	t.Run("Fit1920", func(t *testing.T) {
		loads := recordLoads(t)
		_, data, err := Vips(writeLargeJpeg(t), nil, "b1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", thumbPath, fit1920.Width, fit1920.Height, fit1920.Options...)
		require.NoError(t, err)
		assert.Equal(t, []int{1}, loads.shrinks)
		cfg, _, err := fs.DecodeImageConfigData(data)
		require.NoError(t, err)
		assert.Equal(t, 1600, cfg.Width)
	})
	t.Run("Tile224", func(t *testing.T) {
		loads := recordLoads(t)
		_, _, err := Vips(writeLargeJpeg(t), nil, "c1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", thumbPath, tile224.Width, tile224.Height, tile224.Options...)
		require.NoError(t, err)
		assert.Empty(t, loads.shrinks)
	})
	t.Run("Rotated", func(t *testing.T) {
		exiftool, err := exec.LookPath("exiftool")
		if err != nil {
			t.Skip("exiftool is required to write the orientation")
		}
		srcFile := writeLargeJpeg(t)
		require.NoError(t, exec.Command(exiftool, "-q", "-n", "-Orientation=6", "-overwrite_original", srcFile).Run()) //nolint:gosec // test file
		loads := recordLoads(t)
		_, data, err := Vips(srcFile, nil, "d1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", thumbPath, fit720.Width, fit720.Height, fit720.Options...)
		require.NoError(t, err)
		assert.Equal(t, []int{1, 2}, loads.shrinks)
		cfg, _, err := fs.DecodeImageConfigData(data)
		require.NoError(t, err)
		assert.Equal(t, 540, cfg.Width)
		assert.Equal(t, 720, cfg.Height)
	})
	t.Run("MatchesThumbnailOperation", func(t *testing.T) {
		srcFile := writeLargeJpeg(t)
		_, data, err := Vips(srcFile, nil, "e1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", thumbPath, fit720.Width, fit720.Height, fit720.Options...)
		require.NoError(t, err)
		params := vips.NewImportParams()
		params.FailOnError.Set(false)
		ref, err := vips.LoadThumbnailFromFile(srcFile, fit720.Width, fit720.Height, vips.InterestingNone, vips.SizeDown, params)
		require.NoError(t, err)
		defer ref.Close()
		require.NoError(t, ref.RemoveMetadata())
		refData, _, err := ref.ExportJpeg(VipsJpegExportParams(fit720.Width, fit720.Height))
		require.NoError(t, err)
		assert.Equal(t, refData, data)
	})
	t.Run("ChangedWhileRead", func(t *testing.T) {
		srcFile := writeLargeJpeg(t)
		changed, err := os.ReadFile(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"))
		require.NoError(t, err)
		loadReader := vipsLoadReader
		vipsLoadReader = func(r io.Reader, params *vips.ImportParams) (*vips.ImageRef, error) {
			if params.JpegShrinkFactor.IsSet() {
				require.NoError(t, os.WriteFile(srcFile, changed, fs.ModeFile)) //nolint:gosec // test file in a temporary directory
			}
			return loadReader(r, params)
		}
		t.Cleanup(func() { vipsLoadReader = loadReader })
		fileName, _, err := Vips(srcFile, nil, "f1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", thumbPath, fit720.Width, fit720.Height, fit720.Options...)
		assert.EqualError(t, err, "thumb: large.jpg changed while it was read")
		assert.Empty(t, fileName)
	})
}
