package thumb

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// thinBands are the colors of the five equal bands along the long side of a test image: the start, the upper
// third, the center, the fourth band and the end each fall into a different band.
var thinBands = []color.NRGBA{{R: 255, A: 255}, {G: 255, A: 255}, {B: 255, A: 255}, {R: 255, G: 255, A: 255}, {G: 255, B: 255, A: 255}}

// thinBandImage returns a width x height image with the five thinBands along its longer side.
func thinBandImage(width, height int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	long := max(width, height)
	for x := 0; x < width; x++ {
		for y := 0; y < height; y++ {
			pos := x
			if height > width {
				pos = y
			}
			img.Set(x, y, thinBands[pos*len(thinBands)/long])
		}
	}
	return img
}

// writeThinPng writes a width x height PNG with the five thinBands along its longer side.
func writeThinPng(t *testing.T, width, height int) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "thin.png")
	file, err := os.Create(name) //nolint:gosec // test writes its own file
	require.NoError(t, err)
	require.NoError(t, png.Encode(file, thinBandImage(width, height)))
	require.NoError(t, file.Close())
	return name
}

// bandAt returns the index of the thinBand nearest to the color of img at x, y.
func bandAt(img image.Image, x, y int) int {
	r, g, b, _ := img.At(x, y).RGBA()
	got := [3]bool{r > 0x8000, g > 0x8000, b > 0x8000}
	for i, c := range thinBands {
		if got == [3]bool{c.R > 0, c.G > 0, c.B > 0} {
			return i
		}
	}
	return -1
}

// allocated returns the bytes fn allocates.
func allocated(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestThinFill(t *testing.T) {
	t.Run("Thin", func(t *testing.T) {
		for _, tc := range []struct{ w, h, width, height, partWidth, partHeight int }{
			{4000, 1, 500, 500, 1, 1},
			{1, 4000, 224, 224, 1, 1},
			{8000, 100, 500, 500, 100, 100},
			{30849, 482, 500, 500, 482, 482},
			{90, 1921, 1500, 500, 90, 30},
			{3, 4000, 1080, 1080, 3, 3},
			{1, 65, 1080, 1080, 1, 1},
		} {
			partWidth, partHeight, thin := thinFill(tc.w, tc.h, tc.width, tc.height)
			assert.True(t, thin, tc)
			assert.Equal(t, tc.partWidth, partWidth, tc)
			assert.Equal(t, tc.partHeight, partHeight, tc)
		}
	})
	t.Run("Ordinary", func(t *testing.T) {
		// Up to exactly 64:1 in a square box, and panoramas or screenshots that need no enlargement.
		for _, size := range [][2]int{{12000, 3000}, {30000, 2000}, {16000, 1000}, {30848, 482}, {7713, 482}, {4000, 100}, {104, 1920},
			{40000, 2000}, {100000, 600}, {2000, 40000}, {600, 100000}, {300, 200}, {100, 67}, {1, 1}, {640, 100}, {1080, 7000}} {
			_, _, thin := thinFill(size[0], size[1], 500, 500)
			assert.False(t, thin, size)
		}
	})
	t.Run("Cover", func(t *testing.T) {
		// The fit_1920 renditions of long screenshots keep their 1500x500 covers.
		for _, size := range [][2]int{{296, 1920}, {104, 1920}, {90, 1920}} {
			_, _, thin := thinFill(size[0], size[1], 1500, 500)
			assert.False(t, thin, size)
		}
	})
	t.Run("Invalid", func(t *testing.T) {
		_, _, thin := thinFill(0, 1, 500, 500)
		assert.False(t, thin)
		_, _, thin = thinFill(4000, 1, 0, 500)
		assert.False(t, thin)
	})
}

func TestThinOrigin(t *testing.T) {
	t.Run("Low", func(t *testing.T) {
		left, top := thinOrigin(vips.InterestingLow)(100, 4000, 100, 100)
		assert.Equal(t, [2]int{0, 0}, [2]int{left, top})
	})
	t.Run("High", func(t *testing.T) {
		left, top := thinOrigin(vips.InterestingHigh)(100, 4000, 100, 100)
		assert.Equal(t, [2]int{0, 3900}, [2]int{left, top})
	})
	t.Run("Centre", func(t *testing.T) {
		left, top := thinOrigin(vips.InterestingCentre)(4000, 100, 100, 100)
		assert.Equal(t, [2]int{1950, 0}, [2]int{left, top})
	})
}

func TestVipsFillThin(t *testing.T) {
	VipsInit()
	t.Run("Thin", func(t *testing.T) {
		img, err := vips.Black(4000, 1)
		require.NoError(t, err)
		defer img.Close()
		require.NoError(t, vipsFillThin(img, 500, 500, thinOrigin(vips.InterestingCentre)))
		assert.Equal(t, [2]int{1, 1}, [2]int{img.Width(), img.Height()})
	})
	t.Run("Ordinary", func(t *testing.T) {
		img, err := vips.Black(4000, 3000)
		require.NoError(t, err)
		defer img.Close()
		require.NoError(t, vipsFillThin(img, 500, 500, thinOrigin(vips.InterestingCentre)))
		assert.Equal(t, [2]int{4000, 3000}, [2]int{img.Width(), img.Height()})
	})
	t.Run("Orientation", func(t *testing.T) {
		// Stored 50x2000 and shown 2000x50, which a 1500x500 box does not enlarge beyond ThinFactor.
		img, err := vips.Black(50, 2000)
		require.NoError(t, err)
		defer img.Close()
		require.NoError(t, img.SetOrientation(6))
		require.NoError(t, vipsFillThin(img, 1500, 500, thinOrigin(vips.InterestingCentre)))
		assert.Equal(t, [2]int{50, 2000}, [2]int{img.Width(), img.Height()})
	})
}

func TestFillThin(t *testing.T) {
	t.Run("Anchors", func(t *testing.T) {
		src := thinBandImage(1, 400)
		for opt, band := range map[ResampleOption]int{ResampleFillTopLeft: 0, ResampleFillCenter: 2, ResampleFillBottomRight: 4} {
			var dst image.Image
			assert.Less(t, allocated(func() { dst = Resample(src, 500, 500, opt) }), uint64(64<<20), opt)
			assert.Equal(t, image.Rect(0, 0, 500, 500), dst.Bounds(), opt)
			assert.Equal(t, band, bandAt(dst, 250, 250), opt)
		}
	})
	t.Run("Focus", func(t *testing.T) {
		src := thinBandImage(1, 400)
		var dst image.Image
		assert.Less(t, allocated(func() { dst = fillImageAt(src, 500, 500, ResampleLanczos, FocusUpperThird) }), uint64(64<<20))
		assert.Equal(t, image.Rect(0, 0, 500, 500), dst.Bounds())
		assert.Equal(t, 1, bandAt(dst, 250, 250))
	})
	t.Run("Offset", func(t *testing.T) {
		src := thinBandImage(4000, 1).SubImage(image.Rect(2000, 0, 4000, 1))
		part := fillThin(src, 500, 500, thinOrigin(vips.InterestingLow))
		assert.Equal(t, image.Rect(0, 0, 1, 1), part.Bounds())
		assert.Equal(t, 2, bandAt(part, 0, 0))
	})
	t.Run("Ordinary", func(t *testing.T) {
		src := thinBandImage(640, 480)
		assert.Same(t, image.Image(src), fillThin(src, 500, 500, thinOrigin(vips.InterestingCentre)))
	})
}

func TestThinCenterPart(t *testing.T) {
	t.Run("Thin", func(t *testing.T) {
		part, ok := ThinCenterPart(image.NewNRGBA(image.Rect(0, 0, 4000, 1)), 224, 224, 256)
		assert.True(t, ok)
		assert.Equal(t, image.Rect(0, 0, 1, 1), part.Bounds())
		part, ok = ThinCenterPart(image.NewNRGBA(image.Rect(10, 10, 110, 5010)), 224, 224, 256)
		assert.True(t, ok)
		assert.Equal(t, image.Rect(0, 0, 88, 88), part.Bounds())
	})
	t.Run("Offset", func(t *testing.T) {
		// The part is taken around the center of an image whose bounds do not start at zero.
		src := thinBandImage(4000, 1).SubImage(image.Rect(2000, 0, 4000, 1))
		part, ok := ThinCenterPart(src, 224, 224, 256)
		assert.True(t, ok)
		assert.Equal(t, 3, bandAt(part, 0, 0))
	})
	t.Run("Ordinary", func(t *testing.T) {
		for _, size := range [][2]int{{4000, 3000}, {640, 480}, {200, 100}, {12000, 3000}, {1000, 100}, {4000, 300}, {13000, 1000}} {
			img := image.NewNRGBA(image.Rect(0, 0, size[0], size[1]))
			part, ok := ThinCenterPart(img, 224, 224, 256)
			assert.False(t, ok, size)
			assert.Same(t, img, part)
		}
	})
}

// TestVips_Thin renders crops of 200000-pixel strips, which libvips cannot enlarge to cover the box at all.
func TestVips_Thin(t *testing.T) {
	VipsInit()
	for name, tc := range map[string]struct {
		width, height int
		opt           ResampleOption
		band          int
	}{
		"Center":              {200000, 1, ResampleFillCenter, 2},
		"TopLeft":             {200000, 1, ResampleFillTopLeft, 0},
		"BottomRight":         {200000, 1, ResampleFillBottomRight, 4},
		"Focus":               {200000, 1, ResampleFillFocus, 2},
		"VerticalCenter":      {1, 200000, ResampleFillCenter, 2},
		"VerticalTopLeft":     {1, 200000, ResampleFillTopLeft, 0},
		"VerticalBottomRight": {1, 200000, ResampleFillBottomRight, 4},
		"VerticalFocus":       {1, 200000, ResampleFillFocus, 1},
	} {
		t.Run(name, func(t *testing.T) {
			src := writeThinPng(t, tc.width, tc.height)
			start := time.Now()
			thumbName, _, err := Vips(src, nil, "0123456789abcdef0123456789abcdef01234567", t.TempDir(), 500, 500, tc.opt)
			require.NoError(t, err)
			assert.Less(t, time.Since(start), 5*time.Second)
			file, err := os.Open(thumbName) //nolint:gosec // test reads its own output
			require.NoError(t, err)
			img, _, err := image.Decode(file)
			require.NoError(t, file.Close())
			require.NoError(t, err)
			assert.Equal(t, image.Rect(0, 0, 500, 500), img.Bounds())
			assert.Equal(t, tc.band, bandAt(img, 250, 250), name)
		})
	}
	t.Run("Verify", func(t *testing.T) {
		start := time.Now()
		assert.NoError(t, Verify(writeThinPng(t, 200000, 1)))
		assert.Less(t, time.Since(start), 5*time.Second)
	})
}
