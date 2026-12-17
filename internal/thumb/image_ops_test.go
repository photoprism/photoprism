package thumb

import (
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	xdraw "golang.org/x/image/draw"

	"github.com/photoprism/photoprism/pkg/fs"
)

// gradientImage returns a width x height image whose color changes with every pixel.
func gradientImage(width, height int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for x := 0; x < width; x++ {
		for y := 0; y < height; y++ {
			img.Set(x, y, color.NRGBA{R: uint8(x * 37), G: uint8(y), B: uint8(y >> 8), A: 255}) //nolint:gosec // test data
		}
	}
	return img
}

// TestKernelBufferBytes checks the buffer size of kernel scalers.
func TestKernelBufferBytes(t *testing.T) {
	t.Run("Small", func(t *testing.T) {
		assert.Equal(t, int64(224*480*32), kernelBufferBytes(224, 480))
	})
	t.Run("Large", func(t *testing.T) {
		assert.Greater(t, kernelBufferBytes(448, 2000000), int64(kernelBufferMaxBytes))
	})
}

// TestKernelPlan checks how kernel scalers stay within their buffer limit.
func TestKernelPlan(t *testing.T) {
	limit := int(kernelBufferMaxBytes / 32)
	for name, tc := range map[string]struct {
		width, height, srcHeight, reduceHeight int
		bilinear                               bool
	}{
		"Ordinary":     {1200, 675, 900, 0, false},
		"AtLimit":      {1, 1, limit, 0, false},
		"TallSource":   {224, 224, 50000, 448, false},
		"TallTarget":   {256, 85333, 100000, 0, true},
		"TwiceTarget":  {1000, 4200, 8400, 0, true},
		"LargeReduced": {100000, 100, 1000, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			reduceHeight, bilinear := kernelPlan(tc.width, tc.height, tc.srcHeight)
			assert.Equal(t, tc.reduceHeight, reduceHeight)
			assert.Equal(t, tc.bilinear, bilinear)
		})
	}
	t.Run("AboveLimit", func(t *testing.T) {
		reduceHeight, bilinear := kernelPlan(1, 1, limit+1)
		assert.Equal(t, 2, reduceHeight)
		assert.False(t, bilinear)
	})
}

// TestSave checks image encoding and publication.
func TestSave(t *testing.T) {
	t.Run("JPEG", func(t *testing.T) {
		dst := filepath.Join(t.TempDir(), "test.jpg")
		img := image.NewNRGBA(image.Rect(0, 0, 10, 10))

		err := Save(img, dst)
		require.NoError(t, err)
		assert.FileExists(t, dst)

		// Verify it's a valid JPEG.
		mime := fs.MimeType(dst)
		assert.Equal(t, "image/jpeg", mime)
	})
	t.Run("PNG", func(t *testing.T) {
		dst := filepath.Join(t.TempDir(), "test.png")
		img := image.NewNRGBA(image.Rect(0, 0, 10, 10))

		err := Save(img, dst)
		require.NoError(t, err)
		assert.FileExists(t, dst)

		mime := fs.MimeType(dst)
		assert.Equal(t, "image/png", mime)
	})
	t.Run("WebpUnsupported", func(t *testing.T) {
		dir := t.TempDir()
		dst := filepath.Join(dir, "test.webp")

		err := Save(image.NewNRGBA(image.Rect(0, 0, 10, 10)), dst)
		assert.Error(t, err)
		assert.NoFileExists(t, dst)

		entries, _ := os.ReadDir(dir)
		assert.Empty(t, entries, "the staged file must be removed")
	})
	t.Run("NilImage", func(t *testing.T) {
		dst := filepath.Join(t.TempDir(), "test.jpg")
		err := Save(nil, dst)
		assert.Error(t, err)
		assert.NoFileExists(t, dst)
	})
	t.Run("InvalidDir", func(t *testing.T) {
		err := Save(image.NewNRGBA(image.Rect(0, 0, 1, 1)), "/nonexistent/dir/test.jpg")
		assert.Error(t, err)
	})
	t.Run("NoPartialFileOnEncodeSuccess", func(t *testing.T) {
		dir := t.TempDir()
		dst := filepath.Join(dir, "output.jpg")
		img := image.NewNRGBA(image.Rect(0, 0, 2, 2))

		require.NoError(t, Save(img, dst))
		assert.FileExists(t, dst)

		// No temp files should remain.
		entries, _ := os.ReadDir(dir)
		assert.Equal(t, 1, len(entries), "only the final file should remain")
	})
}

// TestSaveCreationMode checks that image publication keeps ordinary creation permissions.
func TestSaveCreationMode(t *testing.T) {
	for _, format := range []struct{ name, ext string }{{"JPEG", "jpg"}, {"PNG", "png"}} {
		t.Run(format.name, func(t *testing.T) {
			dir := t.TempDir()
			control := filepath.Join(dir, "mode-control")
			require.NoError(t, os.WriteFile(control, nil, fs.ModeFile))
			want, err := os.Stat(control)
			require.NoError(t, err)
			dest := filepath.Join(dir, "image."+format.ext)
			require.NoError(t, Save(image.NewNRGBA(image.Rect(0, 0, 8, 8)), dest))
			got, err := os.Stat(dest)
			require.NoError(t, err)
			assert.Equal(t, want.Mode().Perm(), got.Mode().Perm())
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			assert.Len(t, entries, 2, "only the image and control file remain")
			t.Logf("image mode: %04o", got.Mode().Perm())
		})
	}
}

func TestCloneImage(t *testing.T) {
	t.Run("NonOriginBounds", func(t *testing.T) {
		// SubImage returns an image with non-zero Min.
		src := image.NewNRGBA(image.Rect(0, 0, 10, 10))
		src.SetNRGBA(5, 5, color.NRGBA{R: 200, A: 255})
		sub := src.SubImage(image.Rect(5, 5, 10, 10))

		clone := cloneImage(sub)
		assert.Equal(t, 0, clone.Bounds().Min.X)
		assert.Equal(t, 0, clone.Bounds().Min.Y)
		assert.Equal(t, 5, clone.Bounds().Dx())
		assert.Equal(t, 5, clone.Bounds().Dy())

		// Verify pixel was preserved.
		r, _, _, _ := clone.At(0, 0).RGBA()
		assert.Equal(t, uint32(200<<8|200), r)
	})
}

func TestResizeImage(t *testing.T) {
	t.Run("TallSource", func(t *testing.T) {
		// A source too tall for the kernel buffer is reduced bilinearly to twice the target first.
		src := gradientImage(3, 50000)
		reduced := image.NewNRGBA(image.Rect(0, 0, 3, 448))
		xdraw.ApproxBiLinear.Scale(reduced, reduced.Bounds(), src, src.Bounds(), draw.Src, nil)
		want := image.NewNRGBA(image.Rect(0, 0, 224, 224))
		xdraw.CatmullRom.Scale(want, want.Bounds(), reduced, reduced.Bounds(), draw.Src, nil)
		assert.Equal(t, want, resizeImage(src, 224, 224, ResampleCubic))
	})
	t.Run("TallTarget", func(t *testing.T) {
		// A target too tall for the kernel buffer is scaled bilinearly.
		src := gradientImage(1, 8400)
		want := image.NewNRGBA(image.Rect(0, 0, 1000, 4200))
		xdraw.ApproxBiLinear.Scale(want, want.Bounds(), src, src.Bounds(), draw.Src, nil)
		assert.Equal(t, want, resizeImage(src, 1000, 4200, ResampleCubic))
	})
	t.Run("OrdinarySource", func(t *testing.T) {
		// Other sources are scaled by the kernel scaler alone.
		for _, size := range [][4]int{{720, 480, 224, 224}, {1600, 900, 1200, 675}} {
			src := thinBandImage(size[0], size[1])
			want := image.NewNRGBA(image.Rect(0, 0, size[2], size[3]))
			xdraw.CatmullRom.Scale(want, want.Bounds(), src, src.Bounds(), draw.Src, nil)
			assert.Equal(t, want, resizeImage(src, size[2], size[3], ResampleCubic), size)
		}
	})
	t.Run("ZeroSource", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 0, 0))
		result := resizeImage(src, 100, 100, ResampleLanczos)
		assert.Equal(t, 0, result.Bounds().Dx())
		assert.Equal(t, 0, result.Bounds().Dy())
	})
	t.Run("IdentitySize", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 50, 50))
		result := resizeImage(src, 50, 50, ResampleLanczos)
		assert.Equal(t, 50, result.Bounds().Dx())
		assert.Equal(t, 50, result.Bounds().Dy())
	})
	t.Run("Downscale", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 100, 200))
		result := resizeImage(src, 50, 100, ResampleLanczos)
		assert.Equal(t, 50, result.Bounds().Dx())
		assert.Equal(t, 100, result.Bounds().Dy())
	})
	t.Run("WidthZeroPreservesRatio", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 100, 200))
		result := resizeImage(src, 0, 100, ResampleLanczos)
		assert.Equal(t, 50, result.Bounds().Dx())
		assert.Equal(t, 100, result.Bounds().Dy())
	})
	t.Run("HeightZeroPreservesRatio", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 100, 200))
		result := resizeImage(src, 50, 0, ResampleLanczos)
		assert.Equal(t, 50, result.Bounds().Dx())
		assert.Equal(t, 100, result.Bounds().Dy())
	})
	t.Run("BothZeroReturnsClone", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 100, 200))
		result := resizeImage(src, 0, 0, ResampleLanczos)
		assert.Equal(t, 100, result.Bounds().Dx())
		assert.Equal(t, 200, result.Bounds().Dy())
	})
}

func TestFitImage(t *testing.T) {
	t.Run("FitLarger", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 100, 200))
		result := fitImage(src, 50, 200, ResampleLanczos)
		// Scale limited by width: 50/100 = 0.5, so 100*0.5 = 50, 200*0.5 = 100.
		assert.Equal(t, 50, result.Bounds().Dx())
		assert.Equal(t, 100, result.Bounds().Dy())
	})
	t.Run("NoUpscale", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 50, 50))
		result := fitImage(src, 200, 200, ResampleLanczos)
		// fitImage caps scale at 1.0, so image stays at 50x50.
		assert.Equal(t, 50, result.Bounds().Dx())
		assert.Equal(t, 50, result.Bounds().Dy())
	})
	t.Run("ZeroDimension", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 50, 50))
		result := fitImage(src, 0, 100, ResampleLanczos)
		// Returns clone when width is 0.
		assert.Equal(t, 50, result.Bounds().Dx())
		assert.Equal(t, 50, result.Bounds().Dy())
	})
}

func TestFillImage(t *testing.T) {
	t.Run("Center", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 100, 200))
		result := fillImage(src, 50, 50, ResampleLanczos, cropAnchorCenter)
		assert.Equal(t, 50, result.Bounds().Dx())
		assert.Equal(t, 50, result.Bounds().Dy())
	})
	t.Run("TopLeft", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 100, 200))
		result := fillImage(src, 50, 50, ResampleLanczos, cropAnchorTopLeft)
		assert.Equal(t, 50, result.Bounds().Dx())
		assert.Equal(t, 50, result.Bounds().Dy())
	})
	t.Run("BottomRight", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 100, 200))
		result := fillImage(src, 50, 50, ResampleLanczos, cropAnchorBottomRight)
		assert.Equal(t, 50, result.Bounds().Dx())
		assert.Equal(t, 50, result.Bounds().Dy())
	})
	t.Run("ZeroDimension", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 50, 50))
		result := fillImage(src, 0, 50, ResampleLanczos, cropAnchorCenter)
		assert.Equal(t, 50, result.Bounds().Dx())
		assert.Equal(t, 50, result.Bounds().Dy())
	})
}

func TestFillResize(t *testing.T) {
	t.Run("Covers", func(t *testing.T) {
		result, ok := fillResize(image.NewNRGBA(image.Rect(0, 0, 90, 120)), 45, 10, ResampleNearest)
		assert.True(t, ok)
		assert.Equal(t, image.Rect(0, 0, 45, 60), result.Bounds())
	})
	t.Run("ZeroDimension", func(t *testing.T) {
		result, ok := fillResize(image.NewNRGBA(image.Rect(0, 0, 50, 50)), 0, 10, ResampleNearest)
		assert.False(t, ok)
		assert.Equal(t, image.Rect(0, 0, 50, 50), result.Bounds())
	})
}

func TestFillImageAt(t *testing.T) {
	red := color.NRGBA{R: 255, A: 255}

	// bandImage returns a 90 x 120 image with a red band in rows 25 to 55.
	bandImage := func() *image.NRGBA {
		src := image.NewNRGBA(image.Rect(0, 0, 90, 120))
		draw.Draw(src, image.Rect(0, 25, 90, 55), &image.Uniform{C: red}, image.Point{}, draw.Src)
		return src
	}

	t.Run("UpperThird", func(t *testing.T) {
		// The 90 x 30 crop centers row 40 and covers rows 25 to 55.
		src := bandImage()
		result := fillImageAt(src, 90, 30, ResampleNearest, FocusUpperThird)
		assert.Equal(t, image.Rect(0, 0, 90, 30), result.Bounds())
		assert.Equal(t, red, color.NRGBAModel.Convert(result.At(45, 0)))
		assert.Equal(t, red, color.NRGBAModel.Convert(result.At(45, 29)))
		assert.Equal(t, result, Resample(src, 90, 30, ResampleFillFocus, ResampleNearestNeighbor))
	})
	t.Run("Downscaled", func(t *testing.T) {
		// Halved to 45 x 60, the 45 x 10 crop centers row 21 and covers rows 16 to 26 (32 to 52 before).
		result := fillImageAt(bandImage(), 45, 10, ResampleNearest, Focus{X: 0.5, Y: 0.35})
		assert.Equal(t, image.Rect(0, 0, 45, 10), result.Bounds())
		assert.Equal(t, red, color.NRGBAModel.Convert(result.At(22, 0)))
		assert.Equal(t, red, color.NRGBAModel.Convert(result.At(22, 9)))
	})
	t.Run("ZeroDimension", func(t *testing.T) {
		result := fillImageAt(image.NewNRGBA(image.Rect(0, 0, 50, 50)), 0, 50, ResampleNearest, FocusUpperThird)
		assert.Equal(t, image.Rect(0, 0, 50, 50), result.Bounds())
	})
}

func TestCropImage(t *testing.T) {
	t.Run("ValidRegion", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 100, 100))
		result := cropImage(src, image.Rect(10, 10, 50, 50))
		assert.Equal(t, 40, result.Bounds().Dx())
		assert.Equal(t, 40, result.Bounds().Dy())
	})
	t.Run("OutOfBounds", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 10, 10))
		result := cropImage(src, image.Rect(20, 20, 30, 30))
		// No overlap — returns empty image.
		assert.Equal(t, 0, result.Bounds().Dx())
		assert.Equal(t, 0, result.Bounds().Dy())
	})
	t.Run("PartialOverlap", func(t *testing.T) {
		src := image.NewNRGBA(image.Rect(0, 0, 10, 10))
		result := cropImage(src, image.Rect(5, 5, 20, 20))
		assert.Equal(t, 5, result.Bounds().Dx())
		assert.Equal(t, 5, result.Bounds().Dy())
	})
}

func TestResampleScaler(t *testing.T) {
	t.Run("Linear", func(t *testing.T) {
		assert.NotNil(t, resampleScaler(ResampleLinear))
	})
	t.Run("Nearest", func(t *testing.T) {
		assert.NotNil(t, resampleScaler(ResampleNearest))
	})
	t.Run("DefaultCatmullRom", func(t *testing.T) {
		assert.NotNil(t, resampleScaler(ResampleLanczos))
	})
}
