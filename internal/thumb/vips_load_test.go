package thumb

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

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
		img, closeImg, _, err := vipsLoadShrunk(writeLargeJpeg(t), "large.jpg", 720, 720)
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
		img, closeImg, estimate, err := vipsLoadShrunk(writeLargeWebp(t), "large.webp", 720, 720)
		require.NoError(t, err)
		require.NotNil(t, img)
		defer closeImg()
		assert.Equal(t, 1440, img.Width())
		assert.Equal(t, int64(2880*2160*4), estimate)
	})
	t.Run("SmallerFactor", func(t *testing.T) {
		loads := recordLoads(t)
		img, closeImg, _, err := vipsLoadShrunk(writeLargeJpeg(t), "large.jpg", 1920, 1200)
		require.NoError(t, err)
		assert.Nil(t, img)
		assert.Nil(t, closeImg)
		assertClosed(t, loads)
		assert.Equal(t, refs, vips.OpenImageRefs())
	})
	t.Run("Png", func(t *testing.T) {
		loads := recordLoads(t)
		img, _, _, err := vipsLoadShrunk(filepath.Join("testdata", "example.png"), "example.png", 10, 10)
		require.NoError(t, err)
		assert.Nil(t, img)
		assert.Empty(t, loads.shrinks)
		assert.Equal(t, refs, vips.OpenImageRefs())
	})
	t.Run("Unreadable", func(t *testing.T) {
		loads := recordLoads(t)
		fileName := filepath.Join(t.TempDir(), "unreadable.jpg")
		require.NoError(t, os.WriteFile(fileName, []byte("not an image"), fs.ModeFile))
		img, _, _, err := vipsLoadShrunk(fileName, "unreadable.jpg", 10, 10)
		require.NoError(t, err)
		assert.Nil(t, img)
		assert.Empty(t, loads.shrinks)
	})
	t.Run("OtherFormat", func(t *testing.T) {
		loads := recordLoads(t)
		img, _, _, err := vipsLoadShrunk(writePpm(t), "image.jpg", 10, 10)
		require.NoError(t, err)
		assert.Nil(t, img)
		assert.Empty(t, loads.shrinks)
	})
	t.Run("ProbeFailed", func(t *testing.T) {
		loads := recordLoads(t)
		data := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
		fileName := filepath.Join(t.TempDir(), "truncated.jpg")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		img, _, _, err := vipsLoadShrunk(fileName, "truncated.jpg", 10, 10)
		require.NoError(t, err)
		assert.Nil(t, img)
		assertClosed(t, loads)
	})
	t.Run("NotFound", func(t *testing.T) {
		img, _, _, err := vipsLoadShrunk(filepath.Join("testdata", "missing.jpg"), "missing.jpg", 720, 720)
		assert.ErrorIs(t, err, os.ErrNotExist)
		assert.Nil(t, img)
	})
	t.Run("AbovePixelBudget", func(t *testing.T) {
		pixels := fs.MaxImagePixels
		t.Cleanup(func() { fs.MaxImagePixels = pixels })
		fs.MaxImagePixels = 1000000
		loads := recordLoads(t)
		img, _, _, err := vipsLoadShrunk(writeLargeJpeg(t), "large.jpg", 720, 720)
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
		img, closeImg, _, err := vipsLoadShrunk(writeLargeJpeg(t), "large.jpg", 720, 720)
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

func TestVipsStringField(t *testing.T) {
	img, err := vips.LoadImageFromFile(filepath.Join("..", "..", "assets", "samples", "fox.profile0.8bpc.yuv420.avif"), VipsImportParams())
	require.NoError(t, err)
	defer img.Close()
	t.Run("Set", func(t *testing.T) {
		assert.Equal(t, "av1", vipsStringField(img, "heif-compression"))
	})
	t.Run("Missing", func(t *testing.T) {
		assert.Equal(t, "", vipsStringField(img, "missing-field"))
		// The next libvips error must not carry a message about the missing field.
		data, err := os.ReadFile(filepath.Join("testdata", "corrupt-preview.jpg"))
		require.NoError(t, err)
		corrupt, err := vips.LoadImageFromBuffer(data, nil)
		if err == nil {
			defer corrupt.Close()
			_, _, err = corrupt.ExportJpeg(nil)
		}
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "missing-field")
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
		assert.Equal(t, int64(2880*2160*3), vipsRandomBytes(img))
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

// TestVipsSequentialBytes verifies the decode memory charged for each kind of loader.
func TestVipsSequentialBytes(t *testing.T) {
	VipsInit()

	estimate := func(t *testing.T, name string) int64 {
		t.Helper()
		file, err := os.Open(name) //nolint:gosec // test fixtures
		require.NoError(t, err)
		defer file.Close()
		img, err := vips.LoadImageFromReader(file, vipsSequentialImportParams())
		require.NoError(t, err)
		defer img.Close()
		return vipsSequentialBytes(img)
	}

	t.Run("ProgressiveJpeg", func(t *testing.T) {
		assert.Equal(t, int64(1001*753*3*2), estimate(t, filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg")))
	})
	t.Run("BaselineJpeg", func(t *testing.T) {
		assert.Equal(t, int64(0), estimate(t, filepath.Join("..", "photoprism", "testdata", "xmp-faces", "rotated-o6.jpg")))
	})
	t.Run("InterlacedPng", func(t *testing.T) {
		assert.Equal(t, int64(1001*753*4*2), estimate(t, filepath.Join("..", "..", "pkg", "fs", "testdata", "decode-interlaced.png")))
	})
	t.Run("Png", func(t *testing.T) {
		assert.Equal(t, int64(0), estimate(t, filepath.Join("testdata", "example.png")))
	})
	t.Run("WebP", func(t *testing.T) {
		assert.Equal(t, int64(1001*753*4), estimate(t, filepath.Join("..", "..", "pkg", "fs", "testdata", "decode-lossy.webp")))
	})
	t.Run("Heic", func(t *testing.T) {
		assert.Equal(t, int64(4032*3024*3*7/2), estimate(t, filepath.Join("..", "..", "assets", "samples", "iphone_7.heic")))
	})
	t.Run("Heic10Bit", func(t *testing.T) {
		// A 10-bit image is decoded to 16-bit samples, which doubles the frame.
		name := writeTestHeic(t, 10, 65535)
		img, err := vips.LoadImageFromFile(name, vipsSequentialImportParams())
		require.NoError(t, err)
		defer img.Close()
		require.Equal(t, vips.BandFormatUshort, img.BandFormat())
		assert.Equal(t, int64(64*48*3*2*7/2), estimate(t, name))
	})
	t.Run("HeicAlpha", func(t *testing.T) {
		name := writeTestHeic(t, 8, 30000)
		img, err := vips.LoadImageFromFile(name, vipsSequentialImportParams())
		require.NoError(t, err)
		defer img.Close()
		require.Equal(t, 4, img.Bands())
		assert.Equal(t, int64(64*48*4*7/2), estimate(t, name))
	})
	t.Run("Avif", func(t *testing.T) {
		name := filepath.Join("..", "..", "assets", "samples", "fox.profile0.8bpc.yuv420.avif")
		img, err := vips.LoadImageFromFile(name, vipsSequentialImportParams())
		require.NoError(t, err)
		defer img.Close()
		assert.Equal(t, vipsFrameBytes(img)*19/4, estimate(t, name))
	})
	t.Run("Gif", func(t *testing.T) {
		assert.Equal(t, int64(100*67*4), estimate(t, filepath.Join("testdata", "example.gif")))
	})
	t.Run("Tiff", func(t *testing.T) {
		assert.Equal(t, int64(100*67*3), estimate(t, filepath.Join("testdata", "example.tif")))
	})
	t.Run("Tiff16", func(t *testing.T) {
		name := filepath.Join("..", "..", "assets", "samples", "layered-16bit-small.tif")
		img, err := vips.LoadImageFromFile(name, vipsSequentialImportParams())
		require.NoError(t, err)
		defer img.Close()
		require.Equal(t, vips.BandFormatUshort, img.BandFormat())
		assert.Equal(t, int64(img.Width()*img.PageHeight()*img.Bands()*2), estimate(t, name))
	})
}

// TestVipsSampleBytes verifies the sample sizes of the libvips band formats.
func TestVipsSampleBytes(t *testing.T) {
	t.Run("Uchar", func(t *testing.T) {
		assert.Equal(t, int64(1), vipsSampleBytes(vips.BandFormatUchar))
	})
	t.Run("Char", func(t *testing.T) {
		assert.Equal(t, int64(1), vipsSampleBytes(vips.BandFormatChar))
	})
	t.Run("Ushort", func(t *testing.T) {
		assert.Equal(t, int64(2), vipsSampleBytes(vips.BandFormatUshort))
	})
	t.Run("Short", func(t *testing.T) {
		assert.Equal(t, int64(2), vipsSampleBytes(vips.BandFormatShort))
	})
	t.Run("Uint", func(t *testing.T) {
		assert.Equal(t, int64(4), vipsSampleBytes(vips.BandFormatUint))
	})
	t.Run("Int", func(t *testing.T) {
		assert.Equal(t, int64(4), vipsSampleBytes(vips.BandFormatInt))
	})
	t.Run("Float", func(t *testing.T) {
		assert.Equal(t, int64(4), vipsSampleBytes(vips.BandFormatFloat))
	})
	t.Run("Complex", func(t *testing.T) {
		assert.Equal(t, int64(8), vipsSampleBytes(vips.BandFormatComplex))
		assert.Equal(t, int64(16), vipsSampleBytes(vips.BandFormatDpComplex))
	})
	t.Run("Double", func(t *testing.T) {
		assert.Equal(t, int64(8), vipsSampleBytes(vips.BandFormatDouble))
	})
}

// writeLargePng writes a 2880x2160 PNG.
func writeLargePng(t *testing.T) string {
	t.Helper()
	img, err := vips.LoadImageFromFile(writeLargeJpeg(t), vips.NewImportParams())
	require.NoError(t, err)
	defer img.Close()
	data, _, err := img.ExportPng(vips.NewPngExportParams())
	require.NoError(t, err)
	fileName := filepath.Join(t.TempDir(), "large.png")
	require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile)) //nolint:gosec // test file in a temporary directory
	return fileName
}

// writeLargeProgressiveJpeg writes a 2880x2160 progressive JPEG.
func writeLargeProgressiveJpeg(t *testing.T) string {
	t.Helper()
	img, err := vips.LoadImageFromFile(writeLargeJpeg(t), vips.NewImportParams())
	require.NoError(t, err)
	defer img.Close()
	params := vips.NewJpegExportParams()
	params.Interlace = true
	data, _, err := img.ExportJpeg(params)
	require.NoError(t, err)
	fileName := filepath.Join(t.TempDir(), "large.jpg")
	require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile)) //nolint:gosec // test file in a temporary directory
	return fileName
}

// admitted records the estimates vipsLoad admits until the test ends.
func admitted(t *testing.T) *[]int64 {
	t.Helper()
	estimates := &[]int64{}
	admit := vipsLoadAdmit
	vipsLoadAdmit = func(estimate int64, logName string) (func(), error) {
		*estimates = append(*estimates, estimate)
		return admit(estimate, logName)
	}
	t.Cleanup(func() { vipsLoadAdmit = admit })
	return estimates
}

// TestVipsLoad_Estimate verifies that a shrunk load is charged for the full-size header and a random-access
// load for its decoded frame as well.
func TestVipsLoad_Estimate(t *testing.T) {
	VipsInit()
	const pixels = 2880 * 2160
	estimate := func(t *testing.T, fileName string, fit bool) int64 {
		t.Helper()
		bytes := admitted(t)
		img, closeImg, err := vipsLoad(fileName, nil, "large.jpg", 720, 720, fit)
		require.NoError(t, err)
		require.NotNil(t, img)
		closeImg()
		require.Len(t, *bytes, 1)
		return (*bytes)[0]
	}
	t.Run("ShrunkProgressive", func(t *testing.T) {
		assert.Equal(t, int64(pixels*3*2), estimate(t, writeLargeProgressiveJpeg(t), true))
	})
	t.Run("ShrunkBaseline", func(t *testing.T) {
		assert.Equal(t, int64(0), estimate(t, writeLargeJpeg(t), true))
	})
	t.Run("RandomBaseline", func(t *testing.T) {
		assert.Equal(t, int64(pixels*3), estimate(t, writeLargeJpeg(t), false))
	})
	t.Run("RandomProgressive", func(t *testing.T) {
		assert.Equal(t, int64(pixels*3*3), estimate(t, writeLargeProgressiveJpeg(t), false))
	})
}

// TestVipsRandomBytes verifies the decode memory charged for random-access loads.
func TestVipsRandomBytes(t *testing.T) {
	VipsInit()
	estimate := func(t *testing.T, name string) int64 {
		t.Helper()
		img, err := vips.LoadImageFromFile(name, VipsImportParams())
		require.NoError(t, err)
		defer img.Close()
		return vipsRandomBytes(img)
	}
	t.Run("BaselineJpeg", func(t *testing.T) {
		assert.Equal(t, int64(2880*2160*3), estimate(t, writeLargeJpeg(t)))
	})
	t.Run("ProgressiveJpeg", func(t *testing.T) {
		assert.Equal(t, int64(2880*2160*3*3), estimate(t, writeLargeProgressiveJpeg(t)))
	})
	t.Run("Png", func(t *testing.T) {
		img, err := vips.LoadImageFromFile(filepath.Join("testdata", "example.png"), VipsImportParams())
		require.NoError(t, err)
		defer img.Close()
		assert.Equal(t, int64(100*67*img.Bands()), vipsRandomBytes(img))
	})
	t.Run("WebP", func(t *testing.T) {
		img, err := vips.LoadImageFromFile(writeLargeWebp(t), VipsImportParams())
		require.NoError(t, err)
		defer img.Close()
		assert.Equal(t, int64(2880*2160*img.Bands()+2880*2160*4), vipsRandomBytes(img))
	})
	t.Run("Heic", func(t *testing.T) {
		assert.Equal(t, int64(4032*3024*3*9/2), estimate(t, filepath.Join("..", "..", "assets", "samples", "iphone_7.heic")))
	})
	t.Run("Avif", func(t *testing.T) {
		img, err := vips.LoadImageFromFile(filepath.Join("..", "..", "assets", "samples", "fox.profile0.8bpc.yuv420.avif"), VipsImportParams())
		require.NoError(t, err)
		defer img.Close()
		assert.Equal(t, vipsFrameBytes(img)*23/4, vipsRandomBytes(img))
	})
}

// writeTestHeic writes a 64x48 HEIC file with the given bit depth and alpha value, and returns its name.
// heif-enc keeps 8 bits for an 8-bit PNG and refuses -b 8, so higher depths need a 16-bit PNG.
func writeTestHeic(t *testing.T, depth int, alpha uint16) string {
	t.Helper()
	bin, err := exec.LookPath("heif-enc")
	if err != nil {
		t.Skip("heif-enc is required to create a HEIC file")
	}
	dir := t.TempDir()
	pngName, heicName := filepath.Join(dir, "src.png"), filepath.Join(dir, "test.heic")
	var src draw.Image = image.NewNRGBA(image.Rect(0, 0, 64, 48))
	args := []string{"-o", heicName, pngName}
	if depth > 8 {
		src = image.NewNRGBA64(src.Bounds())
		args = append([]string{"-b", strconv.Itoa(depth)}, args...)
	}
	for x := 0; x < 64; x++ {
		for y := 0; y < 48; y++ {
			src.Set(x, y, color.NRGBA64{R: uint16(x * 1000), G: uint16(y * 1000), B: 30000, A: alpha})
		}
	}
	file, err := os.Create(pngName) //nolint:gosec // test writes its own file
	require.NoError(t, err)
	require.NoError(t, png.Encode(file, src))
	require.NoError(t, file.Close())
	// #nosec G204 -- test runs heif-enc with constant flags on its own files.
	out, err := exec.Command(bin, args...).CombinedOutput()
	require.NoError(t, err, string(out))
	return heicName
}

// TestVipsFrameBytes verifies the size of decoded frames.
func TestVipsFrameBytes(t *testing.T) {
	VipsInit()
	t.Run("Jpeg", func(t *testing.T) {
		img, err := vips.LoadImageFromFile(writeLargeJpeg(t), VipsImportParams())
		require.NoError(t, err)
		defer img.Close()
		assert.Equal(t, int64(2880*2160*3), vipsFrameBytes(img))
	})
	t.Run("Ushort", func(t *testing.T) {
		img, err := vips.LoadImageFromFile(writeLargeJpeg(t), VipsImportParams())
		require.NoError(t, err)
		defer img.Close()
		require.NoError(t, img.Cast(vips.BandFormatUshort))
		assert.Equal(t, int64(2880*2160*3*2), vipsFrameBytes(img))
	})
}

// TestVipsAdmit verifies that decodes above the admission floor wait for the budget and report the file.
func TestVipsAdmit(t *testing.T) {
	minBytes, maxBytes, wait := fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes, fs.DecodeWaitTimeout
	t.Cleanup(func() { fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes, fs.DecodeWaitTimeout = minBytes, maxBytes, wait })
	fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes, fs.DecodeWaitTimeout = 1<<20, 8<<20, 20*time.Millisecond
	t.Run("Admitted", func(t *testing.T) {
		release, err := vipsAdmit(4<<20, "image.jpg")
		require.NoError(t, err)
		release()
	})
	t.Run("Busy", func(t *testing.T) {
		held, err := fs.AcquireDecode(8 << 20)
		require.NoError(t, err)
		defer held()
		_, err = vipsAdmit(4<<20, "image.jpg")
		assert.ErrorIs(t, err, fs.ErrDecodeBusy)
		assert.ErrorContains(t, err, "in image.jpg")
		release, err := vipsAdmit(1<<20, "small.jpg")
		require.NoError(t, err)
		release()
	})
}

// TestVips_Admission verifies that thumbnails wait for the decode memory budget by their estimate, that
// small decodes and shrunk baseline JPEGs do not, and that each render releases its share.
func TestVips_Admission(t *testing.T) {
	minBytes, maxBytes, wait := fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes, fs.DecodeWaitTimeout
	t.Cleanup(func() { fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes, fs.DecodeWaitTimeout = minBytes, maxBytes, wait })
	fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes, fs.DecodeWaitTimeout = 1<<20, 8<<20, 20*time.Millisecond
	thumbPath := t.TempDir()
	fit720, fit1920, tile224 := Sizes[Fit720], Sizes[Fit1920], Sizes[Tile224]
	progressive, baseline := writeLargeProgressiveJpeg(t), writeLargeJpeg(t)

	t.Run("Held", func(t *testing.T) {
		held, err := fs.AcquireDecode(8 << 20)
		require.NoError(t, err)
		defer held()
		_, _, err = Vips(progressive, nil, "a2b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", thumbPath, fit720.Width, fit720.Height, fit720.Options...)
		assert.ErrorIs(t, err, fs.ErrDecodeBusy)
		assert.ErrorContains(t, err, "in large.jpg")
		_, _, err = Vips(baseline, nil, "b2b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", thumbPath, fit1920.Width, fit1920.Height, fit1920.Options...)
		assert.ErrorIs(t, err, fs.ErrDecodeBusy)
		_, _, err = Vips(baseline, nil, "c2b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", thumbPath, fit720.Width, fit720.Height, fit720.Options...)
		assert.NoError(t, err)
		_, _, err = Vips(filepath.Join("testdata", "example.png"), nil, "d2b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", thumbPath, tile224.Width, tile224.Height, tile224.Options...)
		assert.NoError(t, err)
	})
	t.Run("Released", func(t *testing.T) {
		for i := 0; i < 3; i++ {
			_, _, err := Vips(progressive, nil, "e2b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", thumbPath, fit720.Width, fit720.Height, fit720.Options...)
			require.NoError(t, err, i)
		}
		// A render that fails after it was admitted releases its share as well.
		blocked, err := FileName("e3b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", thumbPath, fit720.Width, fit720.Height, fit720.Options...)
		require.NoError(t, err)
		require.NoError(t, os.Mkdir(blocked, fs.ModeDir))
		_, _, err = Vips(progressive, nil, "e3b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", thumbPath, fit720.Width, fit720.Height, fit720.Options...)
		require.ErrorContains(t, err, "failed to write thumbnail")
		_, _, err = Vips(progressive, nil, "e2b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", thumbPath, fit720.Width, fit720.Height, fit720.Options...)
		require.NoError(t, err)
	})
	t.Run("ReleasedRandomAccess", func(t *testing.T) {
		// Fill sizes are loaded with random access, from memory for a JPEG and from the file for a PNG.
		loadFromFileSource(t)
		png := writeLargePng(t)
		for i := 0; i < 3; i++ {
			_, _, err := Vips(baseline, nil, fmt.Sprintf("a%db2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", i), thumbPath, tile224.Width, tile224.Height, tile224.Options...)
			require.NoError(t, err, i)
			_, _, err = Vips(png, nil, fmt.Sprintf("b%db2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", i), thumbPath, tile224.Width, tile224.Height, tile224.Options...)
			require.NoError(t, err, i)
		}
	})
	t.Run("Parallel", func(t *testing.T) {
		fs.DecodeWaitTimeout = 10 * time.Second
		errs := make(chan error, 4)
		for i := 0; i < 4; i++ {
			go func(i int) {
				_, _, err := Vips(progressive, nil, fmt.Sprintf("f%db2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2", i), thumbPath, fit720.Width, fit720.Height, fit720.Options...)
				errs <- err
			}(i)
		}
		for i := 0; i < 4; i++ {
			assert.NoError(t, <-errs)
		}
	})
}
