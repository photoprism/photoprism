package thumb

import (
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/fs"
)

const coverTestHash = "c0be7a9e1f2d3c4b5a6978877665544332211000"

var (
	coverRed   = color.RGBA{R: 220, A: 255}
	coverGreen = color.RGBA{G: 200, A: 255}
	coverBlue  = color.RGBA{B: 220, A: 255}
)

// writeCoverImage writes a w x h JPEG filled with bg, and with fg inside the center rectangle if it is not empty.
func writeCoverImage(t *testing.T, fileName string, w, h int, bg color.Color, center image.Rectangle, fg color.Color) {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)

	if !center.Empty() {
		draw.Draw(img, center, &image.Uniform{C: fg}, image.Point{}, draw.Src)
	}

	require.NoError(t, os.MkdirAll(filepath.Dir(fileName), fs.ModeDir))

	f, err := os.Create(fileName) //nolint:gosec // test file in t.TempDir()
	require.NoError(t, err)
	require.NoError(t, jpeg.Encode(f, img, &jpeg.Options{Quality: 90}))
	require.NoError(t, f.Close())
}

// writeCachedFit writes a uniform JPEG of w x h pixels under the cache name of a fit size.
func writeCachedFit(t *testing.T, thumbPath string, name Name, w, h int, c color.Color) string {
	t.Helper()

	fileName, err := Sizes[name].FileName(coverTestHash, thumbPath)
	require.NoError(t, err)
	writeCoverImage(t, fileName, w, h, c, image.Rectangle{}, nil)

	return fileName
}

// decodeCover decodes a rendered cover and checks that it is WebP.
func decodeCover(t *testing.T, fileName string) image.Image {
	t.Helper()

	require.Equal(t, fs.ImageWebp, fs.FileType(fileName))
	img, format, err := fs.DecodeImageFile(fileName)
	require.NoError(t, err)
	require.Equal(t, "webp", format)

	return img
}

// assertCoverColor checks that the pixel at x, y is close to the expected color.
func assertCoverColor(t *testing.T, img image.Image, x, y int, expected color.RGBA) {
	t.Helper()

	r, g, b, _ := img.At(x, y).RGBA()
	near := func(a uint32, e uint8) bool { d := int(a>>8) - int(e); return d > -40 && d < 40 }

	assert.True(t, near(r, expected.R) && near(g, expected.G) && near(b, expected.B),
		"pixel %d,%d is %d,%d,%d, expected %v", x, y, r>>8, g>>8, b>>8, expected)
}

func TestCoverSize(t *testing.T) {
	restoreSizeLimits(t)

	SizeCached, SizeOnDemand = 1920, 7680

	cases := []struct {
		name string
		w, h int
		cw   int
		ch   int
	}{
		{"Landscape", 4000, 3000, CoverWidth, CoverWidth / CoverRatio},
		{"Portrait", 3000, 4000, CoverWidth, CoverWidth / CoverRatio},
		{"Panorama", 12000, 2000, CoverWidth, CoverWidth / CoverRatio},
		{"SmallLandscape", 1000, 750, 1000, 333},
		{"SmallPortrait", 600, 800, 600, 200},
		{"SmallSquare", 900, 900, 900, 300},
		{"SmallPanorama", 1000, 200, 600, 200},
		{"ExactRatio", 1200, 400, 1200, 400},
		{"Tiny", 2, 1, 2, 1},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			size := CoverSize(c.w, c.h)

			assert.Equal(t, Cover, size.Name)
			assert.Equal(t, c.cw, size.Width)
			assert.Equal(t, c.ch, size.Height)
			assert.LessOrEqual(t, size.Width, c.w)
			assert.LessOrEqual(t, size.Height, c.h)
			assert.Equal(t, SizeCover.Options, size.Options)
		})
	}

	t.Run("InvalidDimensions", func(t *testing.T) {
		assert.Equal(t, Size{}, CoverSize(0, 1000))
		assert.Equal(t, Size{}, CoverSize(1000, -1))
	})
	t.Run("MaxSize", func(t *testing.T) {
		SizeCached, SizeOnDemand = 720, 720

		size := CoverSize(4000, 3000)

		assert.Equal(t, 720, size.Width)
		assert.Equal(t, 240, size.Height)
	})
}

func TestSizeCover(t *testing.T) {
	assert.Equal(t, SizeCover, Sizes[Cover])
	assert.Equal(t, SizeCover, ParseSize("cover"))
	assert.Equal(t, CoverWidth, SizeCover.Width)
	assert.Equal(t, CoverWidth/CoverRatio, SizeCover.Height)
	assert.True(t, SizeCover.Optional)
	assert.False(t, SizeCover.Fit)
	assert.False(t, SizeCover.Public)
	assert.True(t, Skip(SizeCover, image.Rect(0, 0, 8000, 6000)))
	assert.NotContains(t, Names, Cover)
	assert.Equal(t, "1500x500_focus.webp", Suffix(SizeCover.Width, SizeCover.Height, SizeCover.Options...))

	for name, size := range Sizes {
		if name != Cover {
			assert.False(t, size.Options.Contains(ResampleWebp), "%s must not be webp", name)
		}
	}
}

func TestCoverSource(t *testing.T) {
	target := Size{Name: Cover, Width: 1920, Height: 640}

	t.Run("NoneCached", func(t *testing.T) {
		name, bounds, ok := CoverSource(coverTestHash, t.TempDir(), target)

		assert.Empty(t, name)
		assert.True(t, bounds.Empty())
		assert.False(t, ok)
	})
	t.Run("SmallestCovering", func(t *testing.T) {
		thumbPath := t.TempDir()
		writeCachedFit(t, thumbPath, Fit720, 720, 540, coverGreen)
		expected := writeCachedFit(t, thumbPath, Fit1920, 1920, 1080, coverGreen)
		writeCachedFit(t, thumbPath, Fit2560, 2560, 1440, coverGreen)
		writeCachedFit(t, thumbPath, Fit4096, 4096, 2304, coverGreen)

		name, bounds, ok := CoverSource(coverTestHash, thumbPath, target)
		assert.True(t, ok)
		assert.Equal(t, expected, name)
		assert.Equal(t, image.Rect(0, 0, 1920, 1080), bounds)
	})
	t.Run("ActualDimensions", func(t *testing.T) {
		thumbPath := t.TempDir()
		writeCachedFit(t, thumbPath, Fit1920, 1600, 1200, coverGreen)
		expected := writeCachedFit(t, thumbPath, Fit2560, 2133, 1600, coverGreen)

		// fit_1920 holds only 1600 pixels across, which does not cover 1920.
		name, bounds, ok := CoverSource(coverTestHash, thumbPath, target)
		assert.True(t, ok)
		assert.Equal(t, expected, name)
		assert.Equal(t, image.Rect(0, 0, 2133, 1600), bounds)
	})
	t.Run("LargestIfNoneCovers", func(t *testing.T) {
		thumbPath := t.TempDir()
		writeCachedFit(t, thumbPath, Fit720, 720, 540, coverGreen)
		expected := writeCachedFit(t, thumbPath, Fit1280, 1280, 960, coverGreen)

		name, bounds, ok := CoverSource(coverTestHash, thumbPath, target)
		assert.False(t, ok)
		assert.Equal(t, expected, name)
		assert.Equal(t, image.Rect(0, 0, 1280, 960), bounds)
	})
	t.Run("ZeroSize", func(t *testing.T) {
		thumbPath := t.TempDir()
		expected := writeCachedFit(t, thumbPath, Fit720, 720, 540, coverGreen)

		name, _, ok := CoverSource(coverTestHash, thumbPath, Size{})
		assert.False(t, ok)
		assert.Equal(t, expected, name)
	})
	t.Run("UndecodableSkipped", func(t *testing.T) {
		thumbPath := t.TempDir()
		expected := writeCachedFit(t, thumbPath, Fit720, 720, 540, coverGreen)
		broken, err := Sizes[Fit1920].FileName(coverTestHash, thumbPath)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(broken, []byte("not an image"), fs.ModeFile))

		name, _, ok := CoverSource(coverTestHash, thumbPath, target)
		assert.False(t, ok)
		assert.Equal(t, expected, name)
	})
}

func TestCoverFromFile(t *testing.T) {
	restoreSizeLimits(t)

	SizeCached, SizeOnDemand = 1920, 7680

	// newOriginal writes a red original of w x h pixels to a new folder and returns it with an empty cache folder.
	newOriginal := func(t *testing.T, w, h int) (string, string) {
		dir := t.TempDir()
		originalName := filepath.Join(dir, "original.jpg")
		writeCoverImage(t, originalName, w, h, coverRed, image.Rectangle{}, nil)
		return originalName, filepath.Join(dir, "cache")
	}

	t.Run("FromCoveringThumb", func(t *testing.T) {
		originalName, thumbPath := newOriginal(t, 4000, 2250)
		writeCachedFit(t, thumbPath, Fit720, 720, 405, coverGreen)
		writeCachedFit(t, thumbPath, Fit1920, 1920, 1080, coverGreen)

		fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 4000, 2250, OrientationNormal, true, true)
		require.NoError(t, err)
		assert.True(t, strings.HasSuffix(fileName, coverTestHash+"_1500x500_focus.webp"))

		img := decodeCover(t, fileName)
		assert.Equal(t, image.Rect(0, 0, 1500, 500), img.Bounds())
		assertCoverColor(t, img, 750, 250, coverGreen)
	})
	t.Run("CachedOnSecondRequest", func(t *testing.T) {
		originalName, thumbPath := newOriginal(t, 4000, 2250)
		source := writeCachedFit(t, thumbPath, Fit1920, 1920, 1080, coverGreen)

		first, err := CoverFromFile(originalName, coverTestHash, thumbPath, 4000, 2250, OrientationNormal, false, true)
		require.NoError(t, err)
		require.NoError(t, os.Remove(source))
		require.NoError(t, os.Remove(originalName))

		second, err := CoverFromFile(originalName, coverTestHash, thumbPath, 4000, 2250, OrientationNormal, false, true)
		require.NoError(t, err)
		assert.Equal(t, first, second)
	})
	t.Run("ThumbSize720", func(t *testing.T) {
		originalName, thumbPath := newOriginal(t, 4000, 3000)
		writeCachedFit(t, thumbPath, Fit720, 720, 540, coverGreen)

		t.Run("FromOriginal", func(t *testing.T) {
			fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 4000, 3000, OrientationNormal, true, true)
			require.NoError(t, err)
			img := decodeCover(t, fileName)
			assert.Equal(t, image.Rect(0, 0, 1500, 500), img.Bounds())
			assertCoverColor(t, img, 750, 250, coverRed)
		})
		t.Run("FromLargestCached", func(t *testing.T) {
			_, thumbPath := newOriginal(t, 1, 1)
			writeCachedFit(t, thumbPath, Fit720, 720, 540, coverGreen)

			fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 4000, 3000, OrientationNormal, false, true)
			require.NoError(t, err)
			assert.True(t, strings.HasSuffix(fileName, "_720x240_focus.webp"))
			img := decodeCover(t, fileName)
			assert.Equal(t, image.Rect(0, 0, 720, 240), img.Bounds())
			assertCoverColor(t, img, 360, 120, coverGreen)
		})
	})
	t.Run("ThumbSize1280", func(t *testing.T) {
		originalName, thumbPath := newOriginal(t, 4000, 3000)
		writeCachedFit(t, thumbPath, Fit720, 720, 540, coverGreen)
		writeCachedFit(t, thumbPath, Fit1280, 1280, 960, coverGreen)

		fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 4000, 3000, OrientationNormal, true, true)
		require.NoError(t, err)
		img := decodeCover(t, fileName)
		assert.Equal(t, image.Rect(0, 0, 1500, 500), img.Bounds())
		assertCoverColor(t, img, 750, 250, coverRed)
	})
	t.Run("ThumbSize1920SmallerThanNominal", func(t *testing.T) {
		t.Run("Covers", func(t *testing.T) {
			// The fit_1920 of a 4:3 picture is 1600 x 1200, which covers 1500 x 500.
			originalName, thumbPath := newOriginal(t, 4000, 3000)
			writeCachedFit(t, thumbPath, Fit1920, 1600, 1200, coverGreen)

			fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 4000, 3000, OrientationNormal, true, true)
			require.NoError(t, err)
			img := decodeCover(t, fileName)
			assert.Equal(t, image.Rect(0, 0, 1500, 500), img.Bounds())
			assertCoverColor(t, img, 750, 250, coverGreen)
		})

		// The fit_1920 of a 3:4 picture is 900 x 1200, which does not cover 1500 x 500.
		originalName, thumbPath := newOriginal(t, 3000, 4000)
		writeCachedFit(t, thumbPath, Fit1920, 900, 1200, coverGreen)

		t.Run("FromOriginal", func(t *testing.T) {
			fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 3000, 4000, OrientationNormal, true, true)
			require.NoError(t, err)
			img := decodeCover(t, fileName)
			assert.Equal(t, image.Rect(0, 0, 1500, 500), img.Bounds())
			assertCoverColor(t, img, 750, 250, coverRed)
		})
		t.Run("FromLargestCached", func(t *testing.T) {
			_, thumbPath := newOriginal(t, 1, 1)
			writeCachedFit(t, thumbPath, Fit1920, 900, 1200, coverGreen)

			fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 3000, 4000, OrientationNormal, false, true)
			require.NoError(t, err)
			img := decodeCover(t, fileName)
			assert.Equal(t, image.Rect(0, 0, 900, 300), img.Bounds())
			assertCoverColor(t, img, 450, 150, coverGreen)
		})
	})
	t.Run("SmallOriginal", func(t *testing.T) {
		originalName, thumbPath := newOriginal(t, 1000, 750)
		writeCachedFit(t, thumbPath, Fit720, 720, 540, coverGreen)
		writeCachedFit(t, thumbPath, Fit1280, 1000, 750, coverGreen)

		fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 1000, 750, OrientationNormal, true, true)
		require.NoError(t, err)
		img := decodeCover(t, fileName)
		assert.Equal(t, image.Rect(0, 0, 1000, 333), img.Bounds())
		assertCoverColor(t, img, 500, 166, coverGreen)
	})
	t.Run("NotEnlarged", func(t *testing.T) {
		originalName, thumbPath := newOriginal(t, 600, 450)

		fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 600, 450, OrientationNormal, true, true)
		require.NoError(t, err)
		img := decodeCover(t, fileName)
		assert.Equal(t, image.Rect(0, 0, 600, 200), img.Bounds())
	})
	t.Run("StaleDimensions", func(t *testing.T) {
		originalName, thumbPath := newOriginal(t, 1200, 900)

		fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 4000, 3000, OrientationNormal, true, true)
		require.NoError(t, err)
		img := decodeCover(t, fileName)
		assert.Equal(t, image.Rect(0, 0, 1200, 400), img.Bounds())
	})
	t.Run("StaleDimensionsRotated", func(t *testing.T) {
		// Stored as a 1800 x 3200 portrait (orientation 6), while the header of the original is 1600 x 900.
		originalName, thumbPath := newOriginal(t, 1600, 900)

		fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 1800, 3200, OrientationRotate270, true, true)
		require.NoError(t, err)
		assert.True(t, strings.HasSuffix(fileName, "_900x300_focus.webp"))
	})
	t.Run("NoRender", func(t *testing.T) {
		originalName, thumbPath := newOriginal(t, 3000, 4000)
		writeCachedFit(t, thumbPath, Fit1920, 900, 1200, coverGreen)

		fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 3000, 4000, OrientationNormal, false, false)
		assert.ErrorIs(t, err, ErrNotCached)
		assert.Empty(t, fileName)
		covers, err := filepath.Glob(filepath.Join(thumbPath, "*", "*", "*", "*.webp"))
		require.NoError(t, err)
		assert.Empty(t, covers)

		// A cover rendered from a smaller source is found without rendering.
		rendered, err := CoverFromFile(originalName, coverTestHash, thumbPath, 3000, 4000, OrientationNormal, false, true)
		require.NoError(t, err)
		fileName, err = CoverFromFile(originalName, coverTestHash, thumbPath, 3000, 4000, OrientationNormal, false, false)
		require.NoError(t, err)
		assert.Equal(t, rendered, fileName)
		assert.True(t, strings.HasSuffix(fileName, "_900x300_focus.webp"))

		// So is one rendered from the original with stale dimensions.
		originalName, thumbPath = newOriginal(t, 1200, 900)
		rendered, err = CoverFromFile(originalName, coverTestHash, thumbPath, 4000, 3000, OrientationNormal, true, true)
		require.NoError(t, err)
		fileName, err = CoverFromFile(originalName, coverTestHash, thumbPath, 4000, 3000, OrientationNormal, true, false)
		require.NoError(t, err)
		assert.Equal(t, rendered, fileName)
	})
	// renderBand renders the cover of a blue w x h original with a red band in rows y0 to y1.
	renderBand := func(t *testing.T, w, h, y0, y1 int) image.Image {
		dir := t.TempDir()
		originalName, thumbPath := filepath.Join(dir, "original.jpg"), filepath.Join(dir, "cache")
		writeCoverImage(t, originalName, w, h, coverBlue, image.Rect(0, y0, w, y1), coverRed)

		fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, w, h, OrientationNormal, true, true)
		require.NoError(t, err)

		return decodeCover(t, fileName)
	}

	t.Run("PortraitUpperThird", func(t *testing.T) {
		// The 900 x 300 crop centers row 400 (a third of 1200) and covers rows 250 to 550.
		img := renderBand(t, 900, 1200, 250, 550)
		assert.Equal(t, image.Rect(0, 0, 900, 300), img.Bounds())
		assertCoverColor(t, img, 450, 4, coverRed)
		assertCoverColor(t, img, 450, 295, coverRed)
	})
	t.Run("LandscapeUpperThird", func(t *testing.T) {
		// The 1200 x 400 crop centers row 300 (a third of 900) and covers rows 100 to 500.
		img := renderBand(t, 1200, 900, 100, 500)
		assert.Equal(t, image.Rect(0, 0, 1200, 400), img.Bounds())
		assertCoverColor(t, img, 600, 4, coverRed)
		assertCoverColor(t, img, 600, 395, coverRed)
	})
	t.Run("ClampedToTop", func(t *testing.T) {
		// A third of 400 is less than half the 333 rows of the crop, so it starts at the top.
		img := renderBand(t, 1000, 400, 0, 333)
		assert.Equal(t, image.Rect(0, 0, 1000, 333), img.Bounds())
		assertCoverColor(t, img, 500, 2, coverRed)
		assertCoverColor(t, img, 500, 329, coverRed)
	})
	t.Run("UpperThirdOfUprightImage", func(t *testing.T) {
		// The original is stored as 1200 x 900 with orientation 6 and shows a 900 x 1200 portrait.
		for _, format := range []string{"jpg", "png", "webp"} {
			t.Run(format, func(t *testing.T) {
				dir := t.TempDir()
				uprightName, thumbPath := filepath.Join(dir, "upright.jpg"), filepath.Join(dir, "cache")
				originalName := filepath.Join(dir, "original."+format)
				writeCoverImage(t, uprightName, 900, 1200, coverBlue, image.Rect(0, 250, 900, 550), coverRed)

				VipsInit()
				img, err := vips.LoadImageFromFile(uprightName, nil)
				require.NoError(t, err)
				defer img.Close()
				require.NoError(t, img.Rotate(vips.Angle270))
				require.NoError(t, img.SetOrientation(OrientationRotate270))

				var buf []byte

				switch format {
				case "png":
					params := vips.NewPngExportParams()
					params.StripMetadata = false
					buf, _, err = img.ExportPng(params)
				case "webp":
					params := vips.NewWebpExportParams()
					params.StripMetadata = false
					params.Lossless = true
					buf, _, err = img.ExportWebp(params)
				default:
					params := vips.NewJpegExportParams()
					params.StripMetadata = false
					buf, _, err = img.ExportJpeg(params)
				}

				require.NoError(t, err)
				require.NoError(t, os.WriteFile(originalName, buf, fs.ModeFile))

				fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 900, 1200, OrientationRotate270, true, true)
				require.NoError(t, err)
				cover := decodeCover(t, fileName)
				assert.Equal(t, image.Rect(0, 0, 900, 300), cover.Bounds())
				assertCoverColor(t, cover, 450, 4, coverRed)
				assertCoverColor(t, cover, 450, 295, coverRed)
			})
		}
	})
	t.Run("UpperThirdOfDownscaledThumb", func(t *testing.T) {
		// The fit_1920 is filled to 1500 x 1125; the crop centers row 375 there and covers rows 160 to 800 of the thumb.
		originalName, thumbPath := newOriginal(t, 4000, 3000)
		fitName, err := Sizes[Fit1920].FileName(coverTestHash, thumbPath)
		require.NoError(t, err)
		writeCoverImage(t, fitName, 1920, 1440, coverBlue, image.Rect(0, 160, 1920, 800), coverRed)

		fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 4000, 3000, OrientationNormal, false, true)
		require.NoError(t, err)
		img := decodeCover(t, fileName)
		assert.Equal(t, image.Rect(0, 0, 1500, 500), img.Bounds())
		assertCoverColor(t, img, 750, 4, coverRed)
		assertCoverColor(t, img, 750, 495, coverRed)
	})
	t.Run("PanoramaCentered", func(t *testing.T) {
		dir := t.TempDir()
		originalName, thumbPath := filepath.Join(dir, "panorama.jpg"), filepath.Join(dir, "cache")
		writeCoverImage(t, originalName, 3000, 500, coverBlue, image.Rect(750, 0, 2250, 500), coverRed)

		fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 3000, 500, OrientationNormal, true, true)
		require.NoError(t, err)
		img := decodeCover(t, fileName)
		assert.Equal(t, image.Rect(0, 0, 1500, 500), img.Bounds())
		assertCoverColor(t, img, 4, 250, coverRed)
		assertCoverColor(t, img, 1495, 250, coverRed)
	})
	t.Run("NoneCached", func(t *testing.T) {
		originalName, thumbPath := newOriginal(t, 4000, 3000)

		fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 4000, 3000, OrientationNormal, false, true)
		assert.ErrorIs(t, err, ErrNotCached)
		assert.Empty(t, fileName)
	})
	t.Run("UnknownDimensions", func(t *testing.T) {
		originalName, thumbPath := newOriginal(t, 1000, 750)
		writeCachedFit(t, thumbPath, Fit720, 720, 540, coverGreen)

		fileName, err := CoverFromFile(originalName, coverTestHash, thumbPath, 0, 0, OrientationNormal, true, true)
		require.NoError(t, err)
		img := decodeCover(t, fileName)
		assert.Equal(t, image.Rect(0, 0, 720, 240), img.Bounds())
		assertCoverColor(t, img, 360, 120, coverGreen)
	})
}

func TestOrientedBounds(t *testing.T) {
	fileName := filepath.Join(t.TempDir(), "landscape.jpg")
	writeCoverImage(t, fileName, 40, 30, coverRed, image.Rectangle{}, nil)

	t.Run("Normal", func(t *testing.T) {
		b, err := orientedBounds(fileName, OrientationNormal)
		require.NoError(t, err)
		assert.Equal(t, image.Rect(0, 0, 40, 30), b)
	})
	t.Run("Rotated", func(t *testing.T) {
		for _, o := range []int{OrientationTranspose, OrientationRotate270, OrientationTransverse, OrientationRotate90} {
			b, err := orientedBounds(fileName, o)
			require.NoError(t, err)
			assert.Equal(t, image.Rect(0, 0, 30, 40), b, "orientation %d", o)
		}
	})
	t.Run("Missing", func(t *testing.T) {
		_, err := orientedBounds(filepath.Join(t.TempDir(), "missing.jpg"), OrientationNormal)
		assert.Error(t, err)
	})
}

// TestCoverNeverSource checks that no other size, crop or AI input can be generated from cover thumbnails.
func TestCoverNeverSource(t *testing.T) {
	assert.False(t, SizeCover.Fit, "cover must not be a fit size")
	assert.False(t, Sizes[Cover].Fit, "cover must not be a fit size")
	assert.NotContains(t, Names, Cover, "cover must not be generated during indexing")

	for name, size := range Sizes {
		assert.NotEqual(t, Cover, size.Source, "%s must not name cover as source", name)
	}

	for _, size := range FitSizes {
		assert.NotEqual(t, Cover, size.Name, "cover must not be in FitSizes")
	}

	for _, pixels := range []int{0, 224, 500, 720, 1500, 1920, 7680, 15360} {
		name, _ := Find(pixels)
		assert.NotEqual(t, Cover, name, "Find(%d)", pixels)
		assert.NotEqual(t, Cover, Vision(pixels).Name, "Vision(%d)", pixels)
	}
}

func TestCachedCover(t *testing.T) {
	restoreSizeLimits(t)

	SizeCached, SizeOnDemand = 1920, 7680

	// writeCover writes a file named like a cover of the test hash.
	writeCover := func(t *testing.T, thumbPath string, w, h int, data []byte) string {
		fileName, err := FileName(coverTestHash, thumbPath, w, h, SizeCover.Options...)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		return fileName
	}

	t.Run("Largest", func(t *testing.T) {
		thumbPath := t.TempDir()
		writeCover(t, thumbPath, 720, 240, []byte("small"))
		expected := writeCover(t, thumbPath, 1024, 341, []byte("large"))
		writeCachedFit(t, thumbPath, Fit1920, 1920, 1080, coverGreen)

		fileName, err := CachedCover(coverTestHash, thumbPath)
		require.NoError(t, err)
		assert.Equal(t, expected, fileName)
	})
	t.Run("WithinLimits", func(t *testing.T) {
		thumbPath := t.TempDir()
		expected := writeCover(t, thumbPath, 720, 240, []byte("small"))
		writeCover(t, thumbPath, CoverWidth+420, (CoverWidth+420)/CoverRatio, []byte("too large"))

		fileName, err := CachedCover(coverTestHash, thumbPath)
		require.NoError(t, err)
		assert.Equal(t, expected, fileName)

		SizeCached, SizeOnDemand = 720, 720
		t.Cleanup(func() { SizeCached, SizeOnDemand = 1920, 7680 })
		writeCover(t, thumbPath, 900, 300, []byte("above max size"))
		fileName, err = CachedCover(coverTestHash, thumbPath)
		require.NoError(t, err)
		assert.Equal(t, expected, fileName)
	})
	t.Run("IgnoresOtherFiles", func(t *testing.T) {
		thumbPath := t.TempDir()
		writeCover(t, thumbPath, 900, 300, nil)
		writeCachedFit(t, thumbPath, Fit720, 720, 540, coverGreen)
		dir := filepath.Dir(writeCover(t, thumbPath, 600, 200, []byte("cover")))
		require.NoError(t, os.WriteFile(filepath.Join(dir, coverTestHash+"_1200x400_focus.webp.tmp"), []byte("x"), fs.ModeFile))
		require.NoError(t, os.WriteFile(filepath.Join(dir, coverTestHash+"_1200x400_center.jpg"), []byte("x"), fs.ModeFile))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "c0be7a9e1f2d3c4b5a6978877665544332211999_1200x400_focus.webp"), []byte("x"), fs.ModeFile))

		fileName, err := CachedCover(coverTestHash, thumbPath)
		require.NoError(t, err)
		assert.True(t, strings.HasSuffix(fileName, coverTestHash+"_600x200_focus.webp"), fileName)
	})
	t.Run("NoneCached", func(t *testing.T) {
		thumbPath := t.TempDir()
		writeCachedFit(t, thumbPath, Fit720, 720, 540, coverGreen)

		fileName, err := CachedCover(coverTestHash, thumbPath)
		assert.ErrorIs(t, err, ErrNotCached)
		assert.Empty(t, fileName)

		_, err = CachedCover(coverTestHash, filepath.Join(thumbPath, "missing"))
		assert.ErrorIs(t, err, ErrNotCached)
	})
	t.Run("InvalidHash", func(t *testing.T) {
		_, err := CachedCover("ab", t.TempDir())
		assert.Error(t, err)
	})
}
