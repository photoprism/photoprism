package thumb

import (
	"image"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/pkg/fs"
)

func TestSkip(t *testing.T) {
	t.Run("Tile224", func(t *testing.T) {
		bounds := image.Rectangle{Min: image.Point{}, Max: image.Point{X: 1024, Y: 1024}}
		assert.False(t, Skip(SizeTile224, bounds))
		assert.True(t, Skip(SizeLeft224, bounds))
		assert.True(t, Skip(SizeRight224, bounds))
	})
	t.Run("Tile500", func(t *testing.T) {
		bounds := image.Rectangle{Min: image.Point{}, Max: image.Point{X: 1024, Y: 1024}}
		assert.False(t, Skip(SizeTile500, bounds))
	})
	t.Run("Fit1600", func(t *testing.T) {
		bounds := image.Rectangle{Min: image.Point{}, Max: image.Point{X: 2048, Y: 2048}}
		assert.True(t, Skip(SizeFit1600, bounds))
	})
	t.Run("Fit1920", func(t *testing.T) {
		large := image.Rectangle{Min: image.Point{}, Max: image.Point{X: 2048, Y: 2048}}
		small := image.Rectangle{Min: image.Point{}, Max: image.Point{X: 1024, Y: 1024}}
		assert.False(t, Skip(SizeFit1920, large))
		assert.True(t, Skip(SizeFit1920, small))
	})
}

func TestSize_Skip(t *testing.T) {
	// Image Size: 750x500px
	src := "testdata/example.jpg"

	t.Run("Tile500", func(t *testing.T) {
		size := Sizes[Tile500]

		assert.FileExists(t, src)

		img, _, err := fs.DecodeImageFile(src)

		if err != nil {
			t.Fatal(err)
		}

		assert.False(t, size.Skip(img))
	})
	t.Run("Fit720", func(t *testing.T) {
		size := Sizes[Fit720]

		assert.FileExists(t, src)

		img, _, err := fs.DecodeImageFile(src)

		if err != nil {
			t.Fatal(err)
		}

		assert.False(t, size.Skip(img))
	})
	t.Run("Fit1280", func(t *testing.T) {
		size := Sizes[Fit1280]

		assert.FileExists(t, src)

		img, _, err := fs.DecodeImageFile(src)

		if err != nil {
			t.Fatal(err)
		}

		assert.False(t, size.Skip(img))
	})
	t.Run("Fit2048", func(t *testing.T) {
		size := Sizes[Fit2048]

		assert.FileExists(t, src)

		img, _, err := fs.DecodeImageFile(src)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, size.Skip(img))
	})
	t.Run("Fit4096", func(t *testing.T) {
		size := Sizes[Fit4096]

		assert.FileExists(t, src)

		img, _, err := fs.DecodeImageFile(src)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, size.Skip(img))
	})
	t.Run("Fit5120", func(t *testing.T) {
		size := Sizes[Fit5120]

		assert.FileExists(t, src)

		img, _, err := fs.DecodeImageFile(src)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, size.Skip(img))
	})
}

func TestSize_FileName(t *testing.T) {
	size := Sizes[Fit2048]

	dir := t.TempDir()
	r, err := size.FileName("193456789098765432", dir)

	if err != nil {
		t.Fatal(err)
	}

	assert.Equal(t, r, filepath.Join(dir, "1/9/3/193456789098765432_2048x2048_fit.jpg"))
}

func TestSize_Fitted(t *testing.T) {
	t.Run("WidthLimits", func(t *testing.T) {
		// Fit1920 is a 1920x1200 box, so a 4:3 original is limited by its height.
		w, h := Sizes[Fit1920].Fitted(4000, 3000)
		assert.Equal(t, 1600, w)
		assert.Equal(t, 1200, h)
	})
	t.Run("HeightLimits", func(t *testing.T) {
		w, h := Sizes[Fit1920].Fitted(3840, 2160)
		assert.Equal(t, 1920, w)
		assert.Equal(t, 1080, h)
	})
	t.Run("Portrait", func(t *testing.T) {
		w, h := Sizes[Fit1920].Fitted(3000, 4000)
		assert.Equal(t, 900, w)
		assert.Equal(t, 1200, h)
	})
	t.Run("NeverUpscales", func(t *testing.T) {
		w, h := Sizes[Fit720].Fitted(640, 480)
		assert.Equal(t, 640, w)
		assert.Equal(t, 480, h)
	})
	t.Run("FillSizeIsExact", func(t *testing.T) {
		w, h := Sizes[Tile224].Fitted(4000, 3000)
		assert.Equal(t, 224, w)
		assert.Equal(t, 224, h)
	})
	t.Run("UnknownDimensions", func(t *testing.T) {
		w, h := Sizes[Fit720].Fitted(0, 0)
		assert.Equal(t, 0, w)
		assert.Equal(t, 0, h)
	})
}
