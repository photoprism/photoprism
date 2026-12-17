package thumb

import (
	"errors"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/clean"
)

func TestVips(t *testing.T) {
	vipsDir := t.TempDir()

	t.Run("Colors", func(t *testing.T) {
		colorThumb := Sizes[Colors]
		src := "testdata/example.gif"
		dst := filepath.Join(vipsDir, "1/2/3/123456789098765432_3x3_resize.png")

		assert.FileExists(t, src)

		fileName, _, err := Vips(src, nil, "123456789098765432", vipsDir, colorThumb.Width, colorThumb.Height, colorThumb.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, strings.HasSuffix(fileName, dst))
		assert.FileExists(t, dst)
	})
	t.Run("ColorsBadIccProfile", func(t *testing.T) {
		// Regression for #5612 / #5616: Samsung Galaxy JPEGs ship an ICC
		// profile whose 4-byte size header is off by two bytes. SizeColors
		// declares ResampleStripICC, so the broken profile is dropped before
		// export and indexing succeeds.
		colorThumb := Sizes[Colors]
		src := "testdata/icc_profile_bad_length.jpg"
		dst := filepath.Join(vipsDir, "1/4/4/144456789098765432_3x3_resize.png")

		assert.FileExists(t, src)

		fileName, _, err := Vips(src, nil, "144456789098765432", vipsDir, colorThumb.Width, colorThumb.Height, colorThumb.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, strings.HasSuffix(fileName, dst))
		assert.FileExists(t, dst)

		dstimg, err := vips.LoadImageFromFile(dst, vips.NewImportParams())
		assert.NoError(t, err)
		defer dstimg.Close()
		assert.False(t, dstimg.HasICCProfile(), "SizeColors output must not embed an ICC profile")
	})
	t.Run("ColorsStripsValidIccProfile", func(t *testing.T) {
		// Confirms ResampleStripICC strips the profile even when libpng would
		// have accepted it: SizeColors is a temporary 3x3 cache consumed for
		// raw-pixel sampling, so an ICC chunk is wasted bytes on every photo.
		colorThumb := Sizes[Colors]
		src := "testdata/interop_index_srgb_icc.jpg"
		dst := filepath.Join(vipsDir, "1/5/5/155456789098765432_3x3_resize.png")

		assert.FileExists(t, src)

		srcimg, err := vips.LoadImageFromFile(src, vips.NewImportParams())
		assert.NoError(t, err)
		assert.True(t, srcimg.HasICCProfile(), "fixture sanity: input must carry an ICC profile")
		srcimg.Close()

		fileName, _, err := Vips(src, nil, "155456789098765432", vipsDir, colorThumb.Width, colorThumb.Height, colorThumb.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, strings.HasSuffix(fileName, dst))
		assert.FileExists(t, dst)

		dstimg, err := vips.LoadImageFromFile(dst, vips.NewImportParams())
		assert.NoError(t, err)
		defer dstimg.Close()
		assert.False(t, dstimg.HasICCProfile(), "ResampleStripICC must drop the profile")
	})
	t.Run("PngWithoutStripICCKeepsValidProfile", func(t *testing.T) {
		// Gates the new flag: a PNG export configured without ResampleStripICC
		// must preserve a valid ICC profile end-to-end. Guards against a
		// future regression that would generalize the strip to all PNGs.
		src := "testdata/interop_index_srgb_icc.jpg"
		dst := filepath.Join(vipsDir, "1/6/6/166456789098765432_3x3_resize.png")

		fileName, _, err := Vips(src, nil, "166456789098765432", vipsDir, 3, 3, ResampleResize, ResampleNearestNeighbor, ResamplePng)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, strings.HasSuffix(fileName, dst))
		assert.FileExists(t, dst)

		dstimg, err := vips.LoadImageFromFile(dst, vips.NewImportParams())
		assert.NoError(t, err)
		defer dstimg.Close()
		assert.True(t, dstimg.HasICCProfile(), "PNG without ResampleStripICC must preserve the profile")
	})
	t.Run("InteropIndexColors", func(t *testing.T) {
		thumb := Sizes[Tile500]
		src := "testdata/interop_index.jpg"
		dst := filepath.Join(vipsDir, "1/3/3/133456789098765432_500x500_center.jpg")

		assert.FileExists(t, src)

		fileName, _, err := Vips(src, nil, "133456789098765432", vipsDir, thumb.Width, thumb.Height, thumb.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, strings.HasSuffix(fileName, dst))
		assert.Equal(t, fileName, dst)
		assert.FileExists(t, dst)

		dstimg, err := vips.LoadImageFromFile(dst, vips.NewImportParams())
		assert.NoError(t, err)
		defer dstimg.Close()
		assert.True(t, dstimg.HasICCProfile())
		assert.True(t, dstimg.IsColorSpaceSupported())
	})
	t.Run("Left224", func(t *testing.T) {
		thumb := SizeLeft224
		src := "testdata/fixed.jpg"
		dst := filepath.Join(vipsDir, "1/2/3/123456789098765432_224x224_left.jpg")

		assert.FileExists(t, src)

		fileName, _, err := Vips(src, nil, "123456789098765432", vipsDir, thumb.Width, thumb.Height, thumb.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, strings.HasSuffix(fileName, dst))
		assert.FileExists(t, dst)
	})
	t.Run("TwoTiles", func(t *testing.T) {
		large := Sizes[Tile500]
		small := Sizes[Tile224]
		srcName := "testdata/example.jpg"
		dstLarge := filepath.Join(vipsDir, "1/2/3/123456789098765432_500x500_center.jpg")
		dstSmall := filepath.Join(vipsDir, "1/2/3/123456789098765432_224x224_center.jpg")

		assert.FileExists(t, srcName)

		thumbName, thumbBuffer, err := Vips(srcName, nil, "123456789098765432", vipsDir, large.Width, large.Height, large.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, strings.HasSuffix(thumbName, dstLarge))
		assert.FileExists(t, dstLarge)

		thumbName, _, err = Vips(srcName, thumbBuffer, "123456789098765432", vipsDir, small.Width, small.Height, small.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, strings.HasSuffix(thumbName, dstSmall))
		assert.FileExists(t, dstSmall)
	})
	/* t.Run("Rotate", func(t *testing.T) {
		thumb := Sizes[Fit1920]
		src := "testdata/exif-6.jpg"
		dst := "testdata/rotate/1/2/3/123456789098765432_1920x1200_fit.jpg"

		assert.FileExists(t, src)

		fileName, _, err := Vips(src, "123456789098765432", "testdata/rotate", thumb.Width, thumb.Height, 0, thumb.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, strings.HasSuffix(fileName, dst))
		assert.FileExists(t, dst)
	}) */
	t.Run("Fit1920", func(t *testing.T) {
		thumb := Sizes[Fit1920]
		src := "testdata/example.jpg"
		dst := filepath.Join(vipsDir, "1/2/3/123456789098765432_1920x1200_fit.jpg")

		assert.FileExists(t, src)

		fileName, _, err := Vips(src, nil, "123456789098765432", vipsDir, thumb.Width, thumb.Height, thumb.Options...)

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, strings.HasSuffix(fileName, dst))
		assert.FileExists(t, dst)
	})
	t.Run("FileNotFound", func(t *testing.T) {
		colorThumb := Sizes[Colors]
		src := "testdata/example.xxx"

		assert.NoFileExists(t, src)

		fileName, _, err := Vips(src, nil, "193456789098765432", vipsDir, colorThumb.Width, colorThumb.Height, colorThumb.Options...)

		assert.Equal(t, "", fileName)
		assert.Error(t, err)
	})
	t.Run("EmptyFilename", func(t *testing.T) {
		colorThumb := Sizes[Colors]

		fileName, _, err := Vips("", nil, "193456789098765432", vipsDir, colorThumb.Width, colorThumb.Height, colorThumb.Options...)

		if err == nil {
			t.Fatal("error expected")
		}
		assert.Equal(t, "", fileName)
		assert.Equal(t, "thumb: invalid file name ''", err.Error())
	})
}

func TestVipsImportParams(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		result := VipsImportParams()

		if result == nil {
			t.Fatal("result is nil")
		}

		assert.True(t, result.AutoRotate.Get())
		assert.False(t, result.FailOnError.Get())
	})
}

func TestVipsPngExportParams(t *testing.T) {
	t.Run("Standard", func(t *testing.T) {
		result := VipsPngExportParams(500, 500)

		if result == nil {
			t.Fatal("result is nil")
		}

		assert.False(t, result.Interlace)
		assert.Equal(t, vips.PngFilterNone, result.Filter)
		assert.Equal(t, 0, result.Quality)
		assert.Equal(t, 6, result.Compression)
	})
	t.Run("Small", func(t *testing.T) {
		result := VipsPngExportParams(3, 3)

		if result == nil {
			t.Fatal("result is nil")
		}

		assert.False(t, result.Interlace)
		assert.Equal(t, vips.PngFilterNone, result.Filter)
		assert.Equal(t, 0, result.Quality)
		assert.Equal(t, 0, result.Compression)
	})
}

func TestVipsJpegExportParams(t *testing.T) {
	t.Run("Standard", func(t *testing.T) {
		result := VipsJpegExportParams(1920, 1200)

		if result == nil {
			t.Fatal("result is nil")
		}

		assert.True(t, result.Interlace)
		assert.False(t, result.TrellisQuant)
		assert.False(t, result.OptimizeScans)
		assert.True(t, result.OptimizeCoding)
		assert.False(t, result.OvershootDeringing)
		assert.Equal(t, JpegQualityDefault.Int(), result.Quality)
	})
	t.Run("Small", func(t *testing.T) {
		result := VipsJpegExportParams(50, 50)

		if result == nil {
			t.Fatal("result is nil")
		}

		assert.True(t, result.Interlace)
		assert.False(t, result.TrellisQuant)
		assert.False(t, result.OptimizeScans)
		assert.False(t, result.OptimizeCoding)
		assert.False(t, result.OvershootDeringing)
		assert.Equal(t, JpegQualitySmall().Int(), result.Quality)
	})
}

func TestVipsWebpExportParams(t *testing.T) {
	result := VipsWebpExportParams()

	require.NotNil(t, result)
	assert.Equal(t, WebpQuality().Int(), result.Quality)
	assert.False(t, result.Lossless)
}

func TestWrapVipsExportErr(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		inner := errors.New("vips2png: unable to write to target")
		err := wrapVipsExportErr("png", 3, 3, inner)

		assert.Error(t, err)
		assert.Equal(t, "vips: png export failed at 3x3 (vips2png: unable to write to target)", err.Error())
		assert.True(t, errors.Is(err, inner), "wrapped error must remain unwrappable")
	})
	t.Run("KeepsInnerErrorVerbatim", func(t *testing.T) {
		// libvips names its temporary files in the message, and those are kept as reported.
		err := wrapVipsExportErr("jpeg", 720, 720, errors.New("VipsImage: unable to write to \"/tmp/vips-0-267872348.v\""))

		assert.Contains(t, err.Error(), "/tmp/vips-0-267872348.v")
	})
}

func TestWrapVipsWriteErr(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		inner := errors.New("no space left on device")
		err := wrapVipsWriteErr(inner)

		assert.Error(t, err)
		assert.Equal(t, "vips: failed to write thumbnail (no space left on device)", err.Error())
		assert.True(t, errors.Is(err, inner), "wrapped error must remain unwrappable")
	})
	t.Run("MasksDestination", func(t *testing.T) {
		// The inner error from os.WriteFile repeats the destination, which is named after the file
		// hash; it stays in the chain, so clean.Error masks it.
		dest := "/photoprism/storage/cache/thumbnails/2/c/a/2cad9168fa6acc5c5c2965ddf6ec465ca42fd818_720x720_fit.jpg"
		inner := &fs.PathError{Op: "open", Path: dest, Err: syscall.ENOSPC}
		err := wrapVipsWriteErr(inner)

		assert.True(t, errors.Is(err, syscall.ENOSPC), "errno must stay unwrappable")
		assert.Equal(t, "vips: failed to write thumbnail (open ***: no space left on device)", clean.Error(err))
	})
}

func TestVipsErr(t *testing.T) {
	// govips returns "<libvips buffer>\nStack:\n<trace>", one buffer line per failed op.
	const dump = "\nStack:\ngoroutine 1 [running]:\nruntime/debug.Stack()\n\t/usr/local/go/src/runtime/debug/stack.go:26"

	t.Run("Nil", func(t *testing.T) {
		assert.NoError(t, vipsErr(nil))
	})
	t.Run("NoSeparatorPassesThrough", func(t *testing.T) {
		inner := errors.New("unsupported image format")
		err := vipsErr(inner)

		assert.Equal(t, inner, err, "errors without a govips dump must be returned unchanged")
		assert.True(t, errors.Is(err, inner))
	})
	t.Run("MultiLineWithoutSeparatorPassesThrough", func(t *testing.T) {
		// Only govips output is rewritten, so a wrapped error keeps its chain.
		inner := &fs.PathError{Op: "open", Path: "/tmp/a\nb.jpg", Err: syscall.ENOSPC}
		err := vipsErr(inner)

		assert.Equal(t, error(inner), err)
		assert.True(t, errors.Is(err, syscall.ENOSPC), "unwrappable errno must survive")
	})
	t.Run("DropsGoroutineDump", func(t *testing.T) {
		err := vipsErr(errors.New("VipsJpeg: premature end of JPEG image" + dump))

		assert.Equal(t, "VipsJpeg: premature end of JPEG image", err.Error())
		assert.NotContains(t, err.Error(), "goroutine")
		assert.NotContains(t, err.Error(), "/usr/local/go")
	})
	t.Run("KeepsEveryBufferLine", func(t *testing.T) {
		// The second line carries the cause, so keeping only the first hides it.
		err := vipsErr(errors.New("VipsJpeg: premature end of JPEG image\nVipsJpeg: Bogus Huffman table definition" + dump))

		assert.Equal(t, "VipsJpeg: premature end of JPEG image; VipsJpeg: Bogus Huffman table definition", err.Error())
	})
	t.Run("KeepsErrnoForDiskFullDetection", func(t *testing.T) {
		// libvips reports ENOSPC as text on its own line; losing it would stop
		// GenerateThumbnails from aborting an indexing run on a full disk.
		err := vipsErr(errors.New("VipsImage: unable to write to \"/tmp/vips-0-267872348.v\"\nsystem error: No space left on device" + dump))

		assert.Contains(t, err.Error(), "No space left on device")
		assert.True(t, strings.Contains(strings.ToLower(err.Error()), "no space left on device"), "a full disk must stay detectable after reduction")
	})
	t.Run("EmptyBuffer", func(t *testing.T) {
		assert.Equal(t, "unknown libvips error", vipsErr(errors.New("  "+dump)).Error())
	})
}

func TestVipsReturnsReducedErr(t *testing.T) {
	// Guards the defer in Vips: a truncated PNG fails in the loader, which returns
	// the govips error directly rather than through one of the wrappers.
	t.Run("TruncatedImage", func(t *testing.T) {
		dir := t.TempDir()
		srcName := filepath.Join(dir, "truncated.png")
		require.NoError(t, os.WriteFile(srcName, []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x01"), fs.FileMode(0o644)))

		_, _, err := Vips(srcName, nil, "1e4c2a3b5d6f70891e4c2a3b5d6f70891e4c2a3b", dir, 720, 720, ResampleFit)

		require.Error(t, err)
		assert.NotContains(t, err.Error(), "goroutine ")
		assert.NotContains(t, err.Error(), "runtime/debug.Stack")
		assert.NotContains(t, err.Error(), "\n")
	})
}

func TestVipsFill(t *testing.T) {
	VipsInit()

	// loadBand loads a blue 400 x 1200 image with a red band in rows y0 to y1.
	loadBand := func(t *testing.T, y0, y1 int) *vips.ImageRef {
		fileName := filepath.Join(t.TempDir(), "band.jpg")
		writeCoverImage(t, fileName, 400, 1200, coverBlue, image.Rect(0, y0, 400, y1), coverRed)
		img, err := vips.LoadImageFromFile(fileName, VipsImportParams())
		require.NoError(t, err)
		t.Cleanup(img.Close)
		return img
	}

	// assertRed checks that the pixel at x, y is red rather than blue.
	assertRed := func(t *testing.T, img *vips.ImageRef, x, y int) {
		p, err := img.GetPoint(x, y)
		require.NoError(t, err)
		assert.True(t, p[0] > 150 && p[2] < 80, "pixel %d,%d is %v", x, y, p)
	}

	t.Run("Top", func(t *testing.T) {
		img := loadBand(t, 0, 300)
		require.NoError(t, vipsFill(img, 200, 100, Focus{X: 0.5, Y: 0}))
		assert.Equal(t, 200, img.Width())
		assert.Equal(t, 100, img.Height())
		assertRed(t, img, 100, 95)
	})
	t.Run("Bottom", func(t *testing.T) {
		img := loadBand(t, 900, 1200)
		require.NoError(t, vipsFill(img, 200, 100, Focus{X: 0.5, Y: 1}))
		assertRed(t, img, 100, 5)
	})
	t.Run("InvalidSize", func(t *testing.T) {
		img := loadBand(t, 0, 0)
		assert.Error(t, vipsFill(img, 0, 100, FocusUpperThird))
	})
	t.Run("Tiny", func(t *testing.T) {
		for _, c := range [][4]int{{1, 2000, 1, 1}, {2000, 1, 3, 1}, {2, 1, 2, 1}} {
			img, err := vips.Black(c[0], c[1])
			require.NoError(t, err)
			require.NoError(t, vipsFill(img, c[2], c[3], FocusUpperThird), "%v", c)
			assert.Equal(t, c[2], img.Width(), "%v", c)
			assert.Equal(t, c[3], img.Height(), "%v", c)
			img.Close()
		}
	})
	t.Run("ThinSource", func(t *testing.T) {
		// Filling 1500 x 500 from 1 x 70000 crops the source first, so the box stays within what libvips allows.
		img, err := vips.Black(1, 70000)
		require.NoError(t, err)
		defer img.Close()
		require.NoError(t, vipsFill(img, 1500, 500, FocusUpperThird))
		assert.Equal(t, 1500, img.Width())
		assert.Equal(t, 500, img.Height())
	})
}
