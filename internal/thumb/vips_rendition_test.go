package thumb

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

// TestRendition verifies that renditions keep the orientation and aspect ratio of the source, fit
// the requested size, and are refused before decoding when the header exceeds the pixel budget.
func TestRendition(t *testing.T) {
	t.Run("ShrinkOnLoad", func(t *testing.T) {
		srcFile := writeLargeJpeg(t)
		dstFile := filepath.Join(t.TempDir(), "rendition.jpg")
		cfg, err := Rendition(srcFile, dstFile, 720, 720, 0)
		require.NoError(t, err)
		assert.Equal(t, 720, cfg.Width)
		assert.Equal(t, 540, cfg.Height)
		fileCfg, format, err := fs.DecodeImageConfigFile(dstFile)
		require.NoError(t, err)
		assert.Equal(t, "jpeg", format)
		assert.Equal(t, 720, fileCfg.Width)
	})
	t.Run("Progressive", func(t *testing.T) {
		cfg, err := Rendition(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"), filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 0)
		require.NoError(t, err)
		assert.Equal(t, 720, cfg.Width)
		assert.Equal(t, 542, cfg.Height)
	})
	t.Run("Orientation", func(t *testing.T) {
		cfg, err := Rendition(filepath.Join("..", "photoprism", "testdata", "xmp-faces", "rotated-o6.jpg"), filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 0)
		require.NoError(t, err)
		assert.Equal(t, 400, cfg.Width)
		assert.Equal(t, 600, cfg.Height)
	})
	t.Run("SequentialOrientation", func(t *testing.T) {
		cfg, err := Rendition(filepath.Join("..", "photoprism", "testdata", "rotate", "6.tiff"), filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 0)
		require.NoError(t, err)
		assert.Equal(t, 43, cfg.Width)
		assert.Equal(t, 65, cfg.Height)
	})
	t.Run("Formats", func(t *testing.T) {
		for _, name := range []string{"example.png", "example.gif", "example.bmp", "example.tif"} {
			cfg, err := Rendition(filepath.Join("testdata", name), filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 0)
			require.NoError(t, err, name)
			assert.Equal(t, 100, cfg.Width, name)
			assert.Equal(t, 67, cfg.Height, name)
		}
	})
	t.Run("Heic", func(t *testing.T) {
		if !vips.IsTypeSupported(vips.ImageTypeHEIF) {
			t.Skip("libvips has no HEIF support")
		}

		cfg, err := Rendition(filepath.Join("..", "..", "assets", "samples", "iphone_7.heic"), filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 0)
		require.NoError(t, err)
		assert.Equal(t, 720, cfg.Width)
		assert.Equal(t, 540, cfg.Height)
	})
	t.Run("AbovePixelBudget", func(t *testing.T) {
		maxPixels := fs.MaxImagePixels
		fs.MaxImagePixels = 4
		t.Cleanup(func() { fs.MaxImagePixels = maxPixels })

		dstFile := filepath.Join(t.TempDir(), "rendition.jpg")
		_, err := Rendition(filepath.Join("testdata", "example.jpg"), dstFile, 720, 720, 0)
		require.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.Contains(t, err.Error(), "in example.jpg")
		assert.NoFileExists(t, dstFile)
	})
	t.Run("OversizedHeader", func(t *testing.T) {
		srcFile := filepath.Join(t.TempDir(), "oversized.jpg")
		require.NoError(t, os.WriteFile(srcFile, oversizedJpegHeader(t, 60000, 60000), fs.ModeFile))
		dstFile := filepath.Join(t.TempDir(), "rendition.jpg")
		_, err := Rendition(srcFile, dstFile, 720, 720, 0)
		require.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.NoFileExists(t, dstFile)
	})
	t.Run("Corrupt", func(t *testing.T) {
		dstFile := filepath.Join(t.TempDir(), "rendition.jpg")
		_, err := Rendition(filepath.Join("testdata", "corrupt-preview.jpg"), dstFile, 720, 720, 0)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "/")
		assert.NoFileExists(t, dstFile)
	})
	t.Run("Unsupported", func(t *testing.T) {
		srcFile := filepath.Join(t.TempDir(), "unknown.jpg")
		require.NoError(t, os.WriteFile(srcFile, bytes.Repeat([]byte("unknown"), 64), fs.ModeFile))
		_, err := Rendition(srcFile, filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 0)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "/")
	})
	t.Run("NotFound", func(t *testing.T) {
		_, err := Rendition(filepath.Join(t.TempDir(), "missing.jpg"), filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 0)
		require.ErrorIs(t, err, os.ErrNotExist)
		assert.Equal(t, "thumb: failed to open missing.jpg (open ***: no such file or directory)", clean.Error(err))
	})
	t.Run("WideImage", func(t *testing.T) {
		srcFile := filepath.Join(t.TempDir(), "wide.jpg")
		var buf bytes.Buffer
		require.NoError(t, jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 4000, 500)), nil))
		require.NoError(t, os.WriteFile(srcFile, buf.Bytes(), fs.ModeFile))
		cfg, err := Rendition(srcFile, filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 256)
		require.NoError(t, err)
		assert.Equal(t, 2048, cfg.Width)
		assert.Equal(t, 256, cfg.Height)
		cfg, err = Rendition(srcFile, filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 0)
		require.NoError(t, err)
		assert.Equal(t, 720, cfg.Width)
		assert.Equal(t, 90, cfg.Height)
	})
	t.Run("TooManyScans", func(t *testing.T) {
		maxScans := fs.MaxJpegScans
		fs.MaxJpegScans = 1
		t.Cleanup(func() { fs.MaxJpegScans = maxScans })
		dstFile := filepath.Join(t.TempDir(), "rendition.jpg")
		_, err := Rendition(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"), dstFile, 720, 720, 0)
		require.ErrorIs(t, err, fs.ErrImageTooComplex)
		assert.NoFileExists(t, dstFile)
	})
	t.Run("AboveDecodeBudget", func(t *testing.T) {
		maxBytes := fs.MaxDecodeBytes
		fs.MaxDecodeBytes = 1 << 20
		t.Cleanup(func() { fs.MaxDecodeBytes = maxBytes })
		dstFile := filepath.Join(t.TempDir(), "rendition.jpg")
		_, err := Rendition(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"), dstFile, 720, 720, 0)
		require.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.ErrorContains(t, err, "1001x753 image needs an estimated 5 MiB to decode, 1 MiB available) in progressive-444.jpg")
		assert.NoFileExists(t, dstFile)
		// A single-scan JPEG is charged nothing.
		_, err = Rendition(filepath.Join("..", "photoprism", "testdata", "xmp-faces", "rotated-o6.jpg"), dstFile, 720, 720, 0)
		assert.NoError(t, err)
	})
	t.Run("InvalidSize", func(t *testing.T) {
		_, err := Rendition(filepath.Join("testdata", "example.jpg"), filepath.Join(t.TempDir(), "rendition.jpg"), 0, 720, 0)
		require.Error(t, err)
	})
}

// writeLargeJpeg writes a 2880x2160 baseline JPEG, which libvips shrinks by a factor of 4 while loading.
func writeLargeJpeg(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2880, 2160))
	for y := 0; y < 2160; y++ {
		for x := 0; x < 2880; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x & 0xff), G: uint8(y & 0xff), B: uint8((x ^ y) & 0xff), A: 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, nil))
	fileName := filepath.Join(t.TempDir(), "large.jpg")
	require.NoError(t, os.WriteFile(fileName, buf.Bytes(), fs.ModeFile))
	return fileName
}

// writeLargeWebp writes a 2880x2160 WebP, which libvips shrinks by a factor of 2 while loading.
func writeLargeWebp(t *testing.T) string {
	t.Helper()
	img, err := vips.LoadImageFromFile(writeLargeJpeg(t), vips.NewImportParams())
	require.NoError(t, err)
	defer img.Close()
	data, _, err := img.ExportWebp(VipsWebpExportParams())
	require.NoError(t, err)
	fileName := filepath.Join(t.TempDir(), "large.webp")
	require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
	return fileName
}

// TestRendition_ShrinkOnLoad verifies that large JPEG and WebP images are loaded again from the same
// file with a shrink factor, and other images only once.
func TestRendition_ShrinkOnLoad(t *testing.T) {
	var shrinks []int
	loadReader := vipsLoadReader
	vipsLoadReader = func(r io.Reader, params *vips.ImportParams) (*vips.ImageRef, error) {
		if params.JpegShrinkFactor.IsSet() {
			shrinks = append(shrinks, params.JpegShrinkFactor.Get())
		}
		return loadReader(r, params)
	}
	t.Cleanup(func() { vipsLoadReader = loadReader })

	for name, expected := range map[string][]int{
		writeLargeJpeg(t): {2},
		writeLargeWebp(t): {2},
		filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"): nil,
		filepath.Join("testdata", "example.png"):                                  nil,
		filepath.Join("testdata", "example.tif"):                                  nil,
	} {
		shrinks = nil
		cfg, err := Rendition(name, filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 0)
		require.NoError(t, err, name)
		assert.Equal(t, expected, shrinks, name)
		assert.LessOrEqual(t, cfg.Width, 720, name)
	}
}

// TestRendition_RotatedShrink verifies that a large JPEG with an EXIF orientation is shrunk while loading and rotated.
func TestRendition_RotatedShrink(t *testing.T) {
	exiftool, err := exec.LookPath("exiftool")
	if err != nil {
		t.Skip("exiftool is required to write the orientation")
	}
	srcFile := writeLargeJpeg(t)
	require.NoError(t, exec.Command(exiftool, "-q", "-n", "-Orientation=6", "-overwrite_original", srcFile).Run()) //nolint:gosec // test file
	var shrinks []int
	loadReader := vipsLoadReader
	vipsLoadReader = func(r io.Reader, params *vips.ImportParams) (*vips.ImageRef, error) {
		if params.JpegShrinkFactor.IsSet() {
			shrinks = append(shrinks, params.JpegShrinkFactor.Get())
		}
		return loadReader(r, params)
	}
	t.Cleanup(func() { vipsLoadReader = loadReader })

	cfg, err := Rendition(srcFile, filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 0)
	require.NoError(t, err)
	assert.Equal(t, []int{2}, shrinks)
	assert.Equal(t, 540, cfg.Width)
	assert.Equal(t, 720, cfg.Height)
}

// TestRendition_ReplacedByName verifies that a file replaced by name after it was opened is not read.
func TestRendition_ReplacedByName(t *testing.T) {
	srcFile := writeLargeJpeg(t)
	other := filepath.Join(filepath.Dir(srcFile), "other.jpg")
	require.NoError(t, fs.Copy(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"), other, false))
	loadReader := vipsLoadReader
	vipsLoadReader = func(r io.Reader, params *vips.ImportParams) (*vips.ImageRef, error) {
		if params.JpegShrinkFactor.IsSet() {
			require.NoError(t, os.Rename(other, srcFile))
		}
		return loadReader(r, params)
	}
	t.Cleanup(func() { vipsLoadReader = loadReader })

	cfg, err := Rendition(srcFile, filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 0)
	require.NoError(t, err)
	assert.Equal(t, 720, cfg.Width)
	assert.Equal(t, 540, cfg.Height)
}

// TestRendition_ChangedWhileRead verifies that a file whose header changes after it was checked is not rendered.
func TestRendition_ChangedWhileRead(t *testing.T) {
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

	dstFile := filepath.Join(t.TempDir(), "rendition.jpg")
	_, err = Rendition(srcFile, dstFile, 720, 720, 0)
	require.Error(t, err)
	assert.Equal(t, "thumb: large.jpg changed while it was read", err.Error())
	assert.NoFileExists(t, dstFile)
}

// TestRendition_ErrorBuffer verifies that renditions leave no libvips error behind for later calls.
func TestRendition_ErrorBuffer(t *testing.T) {
	for _, name := range []string{
		filepath.Join("..", "photoprism", "testdata", "xmp-faces", "rotated-o6.jpg"),
		filepath.Join("testdata", "example.png"),
	} {
		_, err := Rendition(name, filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 0)
		require.NoError(t, err, name)
	}
	// A libvips failure reports the whole libvips error buffer.
	data, err := os.ReadFile(filepath.Join("testdata", "corrupt-preview.jpg"))
	require.NoError(t, err)
	img, err := vips.LoadImageFromBuffer(data, nil)
	if err == nil {
		defer img.Close()
		_, _, err = img.ExportJpeg(nil)
	}
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Huffman")
	assert.NotContains(t, err.Error(), "not found")
}

// TestRendition_Admission verifies that a rendition whose loader holds the frame waits for the decode
// memory budget, while a shrink-on-load rendition of a baseline JPEG does not.
func TestRendition_Admission(t *testing.T) {
	minBytes, maxBytes, wait := fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes, fs.DecodeWaitTimeout
	t.Cleanup(func() { fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes, fs.DecodeWaitTimeout = minBytes, maxBytes, wait })
	fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes, fs.DecodeWaitTimeout = 1<<20, 8<<20, 20*time.Millisecond
	held, err := fs.AcquireDecode(8 << 20)
	require.NoError(t, err)
	t.Cleanup(held)

	t.Run("Progressive", func(t *testing.T) {
		// The 4.5 MB coefficient estimate of the fixture exceeds the 1 MiB floor.
		_, renderErr := Rendition(filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"), filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 0)
		assert.ErrorIs(t, renderErr, fs.ErrDecodeBusy)
		assert.ErrorContains(t, renderErr, "in progressive-444.jpg")
	})
	t.Run("Baseline", func(t *testing.T) {
		_, renderErr := Rendition(filepath.Join("..", "photoprism", "testdata", "xmp-faces", "rotated-o6.jpg"), filepath.Join(t.TempDir(), "rendition.jpg"), 720, 720, 0)
		assert.NoError(t, renderErr)
	})
}

// TestRendition_Parity verifies that renditions match the fit_720 thumbnails rendered by Vips.
func TestRendition_Parity(t *testing.T) {
	names := []string{
		writeLargeJpeg(t),
		filepath.Join("..", "..", "pkg", "fs", "testdata", "progressive-444.jpg"),
		filepath.Join("..", "photoprism", "testdata", "xmp-faces", "rotated-o6.jpg"),
		filepath.Join("..", "photoprism", "testdata", "rotate", "6.tiff"),
		filepath.Join("testdata", "interop_index.jpg"),
		filepath.Join("testdata", "example.png"),
	}
	if vips.IsTypeSupported(vips.ImageTypeHEIF) {
		names = append(names, filepath.Join("..", "..", "assets", "samples", "iphone_7.heic"))
	}

	for _, name := range names {
		t.Run(filepath.Base(name), func(t *testing.T) {
			renditionName := filepath.Join(t.TempDir(), "rendition.jpg")
			_, err := Rendition(name, renditionName, SizeFit720.Width, SizeFit720.Height, 0)
			require.NoError(t, err)
			thumbName, _, err := Vips(name, nil, "123456789098765432", t.TempDir(), SizeFit720.Width, SizeFit720.Height, SizeFit720.Options...)
			require.NoError(t, err)
			rendition, _, err := fs.DecodeImageFile(renditionName)
			require.NoError(t, err)
			thumb, _, err := fs.DecodeImageFile(thumbName)
			require.NoError(t, err)
			require.Equal(t, thumb.Bounds(), rendition.Bounds())
			assert.Less(t, meanPixelDiff(rendition, thumb), 2.0)
		})
	}
	t.Run("InteropIndexProfile", func(t *testing.T) {
		renditionName := filepath.Join(t.TempDir(), "rendition.jpg")
		_, err := Rendition(filepath.Join("testdata", "interop_index.jpg"), renditionName, 720, 720, 0)
		require.NoError(t, err)
		img, err := vips.LoadImageFromFile(renditionName, vips.NewImportParams())
		require.NoError(t, err)
		defer img.Close()
		assert.True(t, img.HasICCProfile())
	})
}

// meanPixelDiff returns the mean absolute difference of the 8-bit RGB channels of two images of the same size.
func meanPixelDiff(a, b image.Image) float64 {
	var sum float64
	bounds := a.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			ar, ag, ab, _ := a.At(x, y).RGBA()
			br, bg, bb, _ := b.At(x, y).RGBA()
			for _, d := range []int{int(ar>>8) - int(br>>8), int(ag>>8) - int(bg>>8), int(ab>>8) - int(bb>>8)} {
				if d < 0 {
					d = -d
				}
				sum += float64(d)
			}
		}
	}
	return sum / float64(3*bounds.Dx()*bounds.Dy())
}

// TestVipsRenditionBytes verifies the decode memory charged for each kind of loader.
func TestVipsRenditionBytes(t *testing.T) {
	VipsInit()

	estimate := func(t *testing.T, name string) int64 {
		t.Helper()
		file, err := os.Open(name) //nolint:gosec // test fixtures
		require.NoError(t, err)
		defer file.Close()
		img, err := vips.LoadImageFromReader(file, vipsRenditionImportParams())
		require.NoError(t, err)
		defer img.Close()
		return vipsRenditionBytes(img)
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
	t.Run("Gif", func(t *testing.T) {
		assert.Equal(t, int64(100*67*4), estimate(t, filepath.Join("testdata", "example.gif")))
	})
	t.Run("Tiff", func(t *testing.T) {
		assert.Equal(t, int64(100*67*3), estimate(t, filepath.Join("testdata", "example.tif")))
	})
	t.Run("Tiff16", func(t *testing.T) {
		name := filepath.Join("..", "..", "assets", "samples", "layered-16bit-small.tif")
		img, err := vips.LoadImageFromFile(name, vipsRenditionImportParams())
		require.NoError(t, err)
		defer img.Close()
		require.Equal(t, vips.BandFormatUshort, img.BandFormat())
		assert.Equal(t, int64(img.Width()*img.PageHeight()*img.Bands()*2), estimate(t, name))
	})
}

// TestVipsRenditionBox verifies that boxes are enlarged only for a short side below the minimum.
func TestVipsRenditionBox(t *testing.T) {
	t.Run("Square", func(t *testing.T) {
		w, h := vipsRenditionBox(4000, 4000, 720, 720, 256)
		assert.Equal(t, []int{720, 720}, []int{w, h})
	})
	t.Run("Landscape", func(t *testing.T) {
		w, h := vipsRenditionBox(2000, 1000, 720, 720, 256)
		assert.Equal(t, []int{720, 720}, []int{w, h})
	})
	t.Run("Wide", func(t *testing.T) {
		w, h := vipsRenditionBox(4000, 1000, 720, 720, 256)
		assert.Equal(t, []int{1024, 1024}, []int{w, h})
	})
	t.Run("Tall", func(t *testing.T) {
		w, h := vipsRenditionBox(1000, 8000, 720, 720, 256)
		assert.Equal(t, []int{2048, 2048}, []int{w, h})
	})
	t.Run("WholePixels", func(t *testing.T) {
		w, h := vipsRenditionBox(2127, 256, 720, 720, 256)
		assert.Equal(t, []int{2127, 2127}, []int{w, h})
	})
	t.Run("MaxSide", func(t *testing.T) {
		w, h := vipsRenditionBox(64000, 1000, 720, 720, 256)
		assert.Equal(t, []int{RenditionMaxSide, RenditionMaxSide}, []int{w, h})
	})
	t.Run("LargeBox", func(t *testing.T) {
		w, h := vipsRenditionBox(64000, 1000, 7680, 7680, 256)
		assert.Equal(t, []int{7680, 7680}, []int{w, h})
	})
	t.Run("NoMinimum", func(t *testing.T) {
		w, h := vipsRenditionBox(16000, 1000, 720, 720, 0)
		assert.Equal(t, []int{720, 720}, []int{w, h})
	})
	t.Run("UnknownSize", func(t *testing.T) {
		w, h := vipsRenditionBox(0, 0, 720, 720, 256)
		assert.Equal(t, []int{720, 720}, []int{w, h})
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

// TestVipsRenditionImportParams verifies that renditions share VipsImportParams and read sequentially.
func TestVipsRenditionImportParams(t *testing.T) {
	t.Run("Sequential", func(t *testing.T) {
		params := vipsRenditionImportParams()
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
	img, err := vips.LoadImageFromReader(file, vipsRenditionImportParams())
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
	params := vipsRenditionImportParams()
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
