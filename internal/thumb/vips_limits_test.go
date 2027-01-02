package thumb

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/davidbyttow/govips/v2/vips"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/fs"
)

func TestVipsCheckPixels(t *testing.T) {
	VipsInit()

	max := fs.MaxImagePixels
	defer func() { fs.MaxImagePixels = max }()

	t.Run("WithinBudget", func(t *testing.T) {
		fs.MaxImagePixels = max
		img, err := vips.LoadImageFromFile("testdata/example.jpg", VipsImportParams())
		assert.NoError(t, err)
		defer img.Close()
		assert.NoError(t, vipsCheckPixels(img, "example.jpg"))
	})
	t.Run("AboveBudget", func(t *testing.T) {
		fs.MaxImagePixels = 4
		img, err := vips.LoadImageFromFile("testdata/example.jpg", VipsImportParams())
		assert.NoError(t, err)
		defer img.Close()
		assert.True(t, errors.Is(vipsCheckPixels(img, "example.jpg"), fs.ErrImageTooLarge))
	})
	t.Run("Disabled", func(t *testing.T) {
		fs.MaxImagePixels = 0
		img, err := vips.LoadImageFromFile("testdata/example.jpg", VipsImportParams())
		assert.NoError(t, err)
		defer img.Close()
		assert.NoError(t, vipsCheckPixels(img, "example.jpg"))
	})
	t.Run("NotLoaded", func(t *testing.T) {
		fs.MaxImagePixels = max
		assert.Error(t, vipsCheckPixels(nil, "example.jpg"))
	})
}

func TestVips_PixelBudget(t *testing.T) {
	max := fs.MaxImagePixels
	defer func() { fs.MaxImagePixels = max }()

	t.Run("AboveBudget", func(t *testing.T) {
		fs.MaxImagePixels = 4
		name, buf, err := Vips("testdata/example.jpg", nil, "193456789012345678901234567890abcdef1234", t.TempDir(), 150, 150, ResampleFit)
		assert.True(t, errors.Is(err, fs.ErrImageTooLarge))
		assert.Empty(t, name)
		assert.Empty(t, buf)
	})
	t.Run("WithinBudget", func(t *testing.T) {
		fs.MaxImagePixels = max
		_, buf, err := Vips("testdata/example.jpg", nil, "193456789012345678901234567890abcdef1234", t.TempDir(), 150, 150, ResampleFit)
		assert.NoError(t, err)
		assert.NotEmpty(t, buf)
	})
}

func TestVerify_PixelBudget(t *testing.T) {
	max := fs.MaxImagePixels
	lib := Library
	defer func() {
		fs.MaxImagePixels = max
		Library = lib
	}()

	Library = LibVips

	t.Run("AboveBudget", func(t *testing.T) {
		fs.MaxImagePixels = 4
		assert.True(t, errors.Is(Verify("testdata/example.jpg"), fs.ErrImageTooLarge))
	})
	t.Run("WithinBudget", func(t *testing.T) {
		fs.MaxImagePixels = max
		assert.NoError(t, Verify("testdata/example.jpg"))
	})
}

func TestVipsLoadedPages(t *testing.T) {
	VipsInit()

	t.Run("SinglePage", func(t *testing.T) {
		img, err := vips.LoadImageFromFile("testdata/example.jpg", VipsImportParams())
		assert.NoError(t, err)
		defer img.Close()
		assert.Equal(t, 1, vipsLoadedPages(img))
	})
	t.Run("AnimatedCountsWhatWasLoaded", func(t *testing.T) {
		// The file declares many pages, but the import parameters ask for one, so counting the
		// declared pages would reject a file whose frames are never decoded.
		name := writeAnimatedGif(t, 60)
		img, err := vips.LoadImageFromFile(name, VipsImportParams())
		assert.NoError(t, err)
		defer img.Close()
		assert.Greater(t, img.Pages(), 1, "the fixture must declare more than one page")
		assert.Equal(t, 1, vipsLoadedPages(img))
	})
}

func TestVipsCheckPixels_Animated(t *testing.T) {
	VipsInit()

	max := fs.MaxImagePixels
	defer func() { fs.MaxImagePixels = max }()

	name := writeAnimatedGif(t, 60)

	t.Run("DeclaredFramesDoNotCount", func(t *testing.T) {
		// A budget that admits one frame but not sixty must admit this file, since only the
		// first frame is loaded.
		fs.MaxImagePixels = animatedGifWidth * animatedGifHeight * 2
		img, err := vips.LoadImageFromFile(name, VipsImportParams())
		assert.NoError(t, err)
		defer img.Close()
		assert.NoError(t, vipsCheckPixels(img, "animated.gif"))
	})
	t.Run("LoadedFrameStillCounts", func(t *testing.T) {
		fs.MaxImagePixels = 4
		img, err := vips.LoadImageFromFile(name, VipsImportParams())
		assert.NoError(t, err)
		defer img.Close()
		assert.ErrorIs(t, vipsCheckPixels(img, "animated.gif"), fs.ErrImageTooLarge)
	})
	t.Run("ThumbnailSucceeds", func(t *testing.T) {
		fs.MaxImagePixels = animatedGifWidth * animatedGifHeight * 2
		_, buf, err := Vips(name, nil, "293456789012345678901234567890abcdef1234", t.TempDir(), 64, 64, ResampleFit)
		assert.NoError(t, err)
		assert.NotEmpty(t, buf)
	})
}

const animatedGifWidth = 200
const animatedGifHeight = 100

// writeAnimatedGif writes an animated GIF with the given number of frames and returns its path.
func writeAnimatedGif(t *testing.T, frames int) string {
	t.Helper()

	g := &gif.GIF{}

	for i := 0; i < frames; i++ {
		p := image.NewPaletted(image.Rect(0, 0, animatedGifWidth, animatedGifHeight), color.Palette{color.Black, color.White})
		p.Set(i%animatedGifWidth, 0, color.White)
		g.Image = append(g.Image, p)
		g.Delay = append(g.Delay, 5)
	}

	name := filepath.Join(t.TempDir(), "animated.gif")

	// #nosec G304 -- the path is a test-owned temporary directory.
	f, err := os.Create(name)
	require.NoError(t, err)
	require.NoError(t, gif.EncodeAll(f, g))
	require.NoError(t, f.Close())

	return name
}

// oversizedJpegHeader returns a JPEG whose SOF0 declares the given geometry while carrying almost
// no scan data, which is the shape a geometry check exists to reject before a decoder sizes its
// buffer from the declaration.
func oversizedJpegHeader(t *testing.T, width, height uint16) []byte {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8)), nil))
	data := buf.Bytes()

	// Patch the SOF0 height and width, which follow the marker, the segment length and the
	// sample precision.
	sof := bytes.Index(data, []byte{0xff, 0xc0})
	require.Greater(t, sof, 0, "the encoder must emit a baseline SOF0 marker")

	binary.BigEndian.PutUint16(data[sof+5:], height)
	binary.BigEndian.PutUint16(data[sof+7:], width)

	return data
}

func TestCheckJpegPixels(t *testing.T) {
	max := fs.MaxImagePixels
	defer func() { fs.MaxImagePixels = max }()

	t.Run("WithinBudget", func(t *testing.T) {
		fs.MaxImagePixels = max
		f, err := os.Open("testdata/example.jpg")
		require.NoError(t, err)
		defer f.Close()
		assert.NoError(t, checkJpegPixelsErr(f, "example.jpg"))
	})
	t.Run("AboveBudget", func(t *testing.T) {
		fs.MaxImagePixels = 4
		f, err := os.Open("testdata/example.jpg")
		require.NoError(t, err)
		defer f.Close()
		assert.ErrorIs(t, checkJpegPixelsErr(f, "example.jpg"), fs.ErrImageTooLarge)
	})
	t.Run("DeclaredGeometryDecidesIt", func(t *testing.T) {
		// The declaration is what a decoder allocates from, so a small file declaring a large
		// frame has to be refused on the declaration rather than on its length.
		fs.MaxImagePixels = 150000000
		data := oversizedJpegHeader(t, 20000, 20000)
		assert.Less(t, len(data), 2048, "the fixture must stay far smaller than what it declares")
		assert.ErrorIs(t, checkJpegPixelsErr(bytes.NewReader(data), "crafted.jpg"), fs.ErrImageTooLarge)
	})
	t.Run("Scans", func(t *testing.T) {
		fs.MaxImagePixels = max
		previous := fs.MaxJpegScans
		t.Cleanup(func() { fs.MaxJpegScans = previous })
		f, err := os.Open("testdata/progressive.jpg")
		require.NoError(t, err)
		defer f.Close()
		assert.NoError(t, checkJpegPixelsErr(f, "progressive.jpg"))
		fs.MaxJpegScans = 9
		assert.ErrorIs(t, checkJpegPixelsErr(f, "progressive.jpg"), fs.ErrImageTooComplex)
		pos, err := f.Seek(0, io.SeekCurrent)
		require.NoError(t, err)
		assert.Zero(t, pos)
	})
	t.Run("DecodeMemory", func(t *testing.T) {
		fs.MaxImagePixels = max
		maxBytes := fs.MaxDecodeBytes
		t.Cleanup(func() { fs.MaxDecodeBytes = maxBytes })
		f, err := os.Open("testdata/progressive.jpg")
		require.NoError(t, err)
		defer f.Close()
		assert.NoError(t, checkJpegPixelsErr(f, "progressive.jpg"))
		fs.MaxDecodeBytes = 1 << 20
		err = checkJpegPixelsErr(f, "progressive.jpg")
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.ErrorContains(t, err, "progressive JPEG needs an estimated")
		assert.ErrorContains(t, err, "in progressive.jpg")
		pos, err := f.Seek(0, io.SeekCurrent)
		require.NoError(t, err)
		assert.Zero(t, pos)
	})
	t.Run("CollectsBeforeLargeDecode", func(t *testing.T) {
		fs.MaxImagePixels = max
		previous, maxBytes := fs.MinDecodeCollectBytes, fs.MaxDecodeBytes
		fs.MinDecodeCollectBytes, fs.MaxDecodeBytes = 1, 8<<20
		// Automatic collections are paused, so that only the decode path can start one.
		gcPercent := debug.SetGCPercent(-1)
		t.Cleanup(func() {
			fs.MinDecodeCollectBytes, fs.MaxDecodeBytes = previous, maxBytes
			debug.SetGCPercent(gcPercent)
		})
		f, err := os.Open("testdata/progressive.jpg")
		require.NoError(t, err)
		defer f.Close()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		estimate, err := checkJpegPixels(f, "progressive.jpg")
		require.NoError(t, err)
		assert.Positive(t, estimate)
		runtime.ReadMemStats(&after)
		assert.Equal(t, before.NumGC, after.NumGC)
		_, img, err := decodeImage(f, "progressive.jpg")
		require.NoError(t, err)
		require.NotNil(t, img)
		runtime.ReadMemStats(&after)
		assert.Greater(t, after.NumGC, before.NumGC)
	})
	t.Run("LeavesTheReaderAtTheStart", func(t *testing.T) {
		// decodeImage reads the same reader afterwards, so the guard must not consume it.
		fs.MaxImagePixels = max
		f, err := os.Open("testdata/example.jpg")
		require.NoError(t, err)
		defer f.Close()
		require.NoError(t, checkJpegPixelsErr(f, "example.jpg"))
		pos, err := f.Seek(0, io.SeekCurrent)
		require.NoError(t, err)
		assert.Equal(t, int64(0), pos)
	})
	t.Run("UnreadableHeaderIsLeftToTheDecoder", func(t *testing.T) {
		fs.MaxImagePixels = 4
		assert.NoError(t, checkJpegPixelsErr(bytes.NewReader([]byte("not a jpeg at all")), "junk.jpg"))
	})
	t.Run("Disabled", func(t *testing.T) {
		fs.MaxImagePixels = 0
		data := oversizedJpegHeader(t, 20000, 20000)
		assert.NoError(t, checkJpegPixelsErr(bytes.NewReader(data), "crafted.jpg"))
	})
}

func TestOpenJpeg_PixelBudget(t *testing.T) {
	max := fs.MaxImagePixels
	defer func() { fs.MaxImagePixels = max }()

	t.Run("WithinBudget", func(t *testing.T) {
		fs.MaxImagePixels = max
		img, err := OpenJpeg("testdata/example.jpg", 1)
		assert.NoError(t, err)
		assert.NotNil(t, img)
	})
	t.Run("AboveBudget", func(t *testing.T) {
		// OpenJpeg is reached only when the color path is active, which the current
		// configuration never selects, so this is what keeps the guard from rotting.
		fs.MaxImagePixels = 4
		img, err := OpenJpeg("testdata/example.jpg", 1)
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.Nil(t, img)
	})
}

// checkJpegPixelsErr returns the error of checkJpegPixels.
func checkJpegPixelsErr(reader io.ReadSeeker, logName string) error {
	_, err := checkJpegPixels(reader, logName)
	return err
}

// writeRle8Bmp writes an 8-bit run-length encoded BMP of width x height with a gray palette to a temporary
// file, with only the end-of-bitmap marker as pixel data if headerOnly is set.
func writeRle8Bmp(t *testing.T, width, height int32, headerOnly bool) string {
	t.Helper()

	le := binary.LittleEndian
	var pixels []byte
	for y := int32(0); y < height && !headerOnly; y++ {
		for left := width; left > 0; left -= 255 {
			pixels = append(pixels, byte(min(left, 255)), byte(y%256))
		}
		pixels = append(pixels, 0, 0)
	}
	pixels = append(pixels, 0, 1)

	palette := make([]byte, 0, 1024)
	for i := 0; i < 256; i++ {
		palette = append(palette, byte(i), byte(i), byte(i), 0)
	}

	offset := uint32(54 + len(palette))
	data := []byte{'B', 'M'}
	data = le.AppendUint32(data, offset+uint32(len(pixels)))
	data = le.AppendUint32(data, 0)
	data = le.AppendUint32(data, offset)
	data = le.AppendUint32(data, 40)
	data = le.AppendUint32(data, uint32(width))
	data = le.AppendUint32(data, uint32(height))
	data = le.AppendUint16(data, 1)
	data = le.AppendUint16(data, 8)
	data = le.AppendUint32(data, 1)
	data = le.AppendUint32(data, uint32(len(pixels)))
	data = le.AppendUint32(data, 2835)
	data = le.AppendUint32(data, 2835)
	data = le.AppendUint32(data, 256)
	data = le.AppendUint32(data, 0)
	data = append(data, palette...)
	data = append(data, pixels...)

	fileName := filepath.Join(t.TempDir(), "rle8.bmp")
	require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))

	return fileName
}

func TestVipsCheckHeader(t *testing.T) {
	maxPixels := fs.MaxImagePixels
	t.Cleanup(func() { fs.MaxImagePixels = maxPixels })

	bmpName := writeRle8Bmp(t, 6000, 6000, false)

	bmpData, err := os.ReadFile(bmpName)
	require.NoError(t, err)
	jpegData, err := os.ReadFile("testdata/example.jpg")
	require.NoError(t, err)

	t.Run("AboveBudget", func(t *testing.T) {
		fs.MaxImagePixels = 10000000
		assert.ErrorIs(t, vipsCheckHeader(bytes.NewReader(bmpData), int64(len(bmpData)), "rle8.bmp"), fs.ErrImageTooLarge)
	})
	t.Run("WithinBudget", func(t *testing.T) {
		fs.MaxImagePixels = 36000000
		assert.NoError(t, vipsCheckHeader(bytes.NewReader(bmpData), int64(len(bmpData)), "rle8.bmp"))
	})
	t.Run("OtherFormat", func(t *testing.T) {
		fs.MaxImagePixels = 4
		assert.NoError(t, vipsCheckHeader(bytes.NewReader(jpegData), int64(len(jpegData)), "example.jpg"))
	})
	t.Run("Truncated", func(t *testing.T) {
		fs.MaxImagePixels = 4
		assert.NoError(t, vipsCheckHeader(bytes.NewReader(bmpData[:20]), 20, "rle8.bmp"))
	})
}

// TestVipsLoadFile_BmpPixelBudget verifies that every libvips entry point refuses a BMP above the pixel
// budget without loading it, and loads one within the budget.
func TestVipsLoadFile_BmpPixelBudget(t *testing.T) {
	maxPixels, lib := fs.MaxImagePixels, Library
	loadBuffer, loadReader := vipsLoadFromBuffer, vipsLoadReader
	t.Cleanup(func() {
		fs.MaxImagePixels, Library = maxPixels, lib
		vipsLoadFromBuffer, vipsLoadReader = loadBuffer, loadReader
	})

	Library = LibVips
	VipsInit()

	// libvips refuses the header-only file itself, so only the header check can refuse it as too large.
	bmpName := writeRle8Bmp(t, 6000, 6000, true)
	loads := 0

	vipsLoadFromBuffer = func(data []byte, params *vips.ImportParams) (*vips.ImageRef, error) {
		loads++
		return loadBuffer(data, params)
	}
	vipsLoadReader = func(r io.Reader, params *vips.ImportParams) (*vips.ImageRef, error) {
		loads++
		return loadReader(r, params)
	}

	entryPoints := map[string]func() error{
		"Jpeg": func() error {
			_, err := Jpeg(bmpName, filepath.Join(t.TempDir(), "out.jpg"), OrientationNormal)
			return err
		},
		"Vips": func() error {
			_, _, err := Vips(bmpName, nil, "193456789012345678901234567890abcdef1234", t.TempDir(), 150, 150, ResampleFillCenter)
			return err
		},
		"Verify": func() error {
			return Verify(bmpName)
		},
		"OpenInputSource": func() error {
			_, err := OpenInputSource(bmpName, OrientationNormal)
			return err
		},
		"Rendition": func() error {
			_, err := Rendition(bmpName, filepath.Join(t.TempDir(), "out.jpg"), 720, 720, 0)
			return err
		},
	}

	fs.MaxImagePixels = 10000000

	for name, run := range entryPoints {
		t.Run(name, func(t *testing.T) {
			loads = 0
			assert.ErrorIs(t, run(), fs.ErrImageTooLarge)
			assert.Zero(t, loads)
		})
	}

	t.Run("WithinBudget", func(t *testing.T) {
		fs.MaxImagePixels = maxPixels
		small := writeRle8Bmp(t, 600, 400, false)
		loads = 0
		cfg, err := Jpeg(small, filepath.Join(t.TempDir(), "small.jpg"), OrientationNormal)
		require.NoError(t, err)
		assert.Equal(t, 1, loads)
		assert.Equal(t, 600, cfg.Width)
		assert.Equal(t, 400, cfg.Height)
	})
}

// TestVipsFileSource verifies that only regular PNG and TIFF files of at least vipsFileSourceMinBytes qualify.
func TestVipsFileSource(t *testing.T) {
	minBytes := vipsFileSourceMinBytes
	t.Cleanup(func() { vipsFileSourceMinBytes = minBytes })
	open := func(t *testing.T, fileName string) *os.File {
		t.Helper()
		file, err := os.Open(fileName) //nolint:gosec // test file
		require.NoError(t, err)
		t.Cleanup(func() { _ = file.Close() })
		return file
	}
	t.Run("Large", func(t *testing.T) {
		vipsFileSourceMinBytes = 1000
		assert.True(t, vipsFileSource(open(t, filepath.Join("testdata", "example.png"))))
		assert.True(t, vipsFileSource(open(t, filepath.Join("testdata", "example.tif"))))
	})
	t.Run("Small", func(t *testing.T) {
		vipsFileSourceMinBytes = 64 << 20
		assert.False(t, vipsFileSource(open(t, filepath.Join("testdata", "example.png"))))
	})
	t.Run("Jpeg", func(t *testing.T) {
		vipsFileSourceMinBytes = 0
		assert.False(t, vipsFileSource(open(t, writeLargeJpeg(t))))
	})
	t.Run("Directory", func(t *testing.T) {
		vipsFileSourceMinBytes = 0
		assert.False(t, vipsFileSource(open(t, t.TempDir())))
	})
}

// TestVipsFileSignature verifies that only PNG and TIFF files are loaded from the file.
func TestVipsFileSignature(t *testing.T) {
	check := func(t *testing.T, data []byte) bool {
		t.Helper()
		fileName := filepath.Join(t.TempDir(), "image")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile)) //nolint:gosec // test file in a temporary directory
		file, err := os.Open(fileName)                                //nolint:gosec // test file in a temporary directory
		require.NoError(t, err)
		defer file.Close()
		return vipsFileSignature(file)
	}
	t.Run("Png", func(t *testing.T) {
		assert.True(t, check(t, []byte("\x89PNG\r\n\x1a\n\x00\x00")))
	})
	t.Run("TiffLittleEndian", func(t *testing.T) {
		assert.True(t, check(t, []byte("II*\x00\x08\x00\x00\x00")))
	})
	t.Run("TiffBigEndian", func(t *testing.T) {
		assert.True(t, check(t, []byte("MM\x00*\x00\x00\x00\x08")))
	})
	t.Run("Jpeg", func(t *testing.T) {
		assert.False(t, check(t, []byte("\xff\xd8\xff\xe0\x00\x10JFIF")))
	})
	t.Run("Short", func(t *testing.T) {
		assert.False(t, check(t, []byte("\x89PNG")))
	})
}

// loadFromFileSource lets PNG and TIFF files of any size be loaded from the file until the test ends.
func loadFromFileSource(t *testing.T) {
	t.Helper()
	minBytes := vipsFileSourceMinBytes
	vipsFileSourceMinBytes = 0
	t.Cleanup(func() { vipsFileSourceMinBytes = minBytes })
}

// TestVipsLoadFile verifies that PNG and TIFF files are loaded from the file, checked and admitted before
// they are decoded, and that other files are loaded from memory as before.
func TestVipsLoadFile(t *testing.T) {
	VipsInit()
	loadFromFileSource(t)

	// recordFileLoads counts buffer and reader loads, and records the reader loads made before admission.
	type fileLoads struct{ buffer, reader, beforeAdmit int }
	recordFileLoads := func(t *testing.T) *fileLoads {
		t.Helper()
		loads := &fileLoads{}
		loadBuffer, loadReader := vipsLoadFromBuffer, vipsLoadReader
		vipsLoadFromBuffer = func(data []byte, params *vips.ImportParams) (*vips.ImageRef, error) {
			loads.buffer++
			return loadBuffer(data, params)
		}
		vipsLoadReader = func(r io.Reader, params *vips.ImportParams) (*vips.ImageRef, error) {
			loads.reader++
			return loadReader(r, params)
		}
		t.Cleanup(func() { vipsLoadFromBuffer, vipsLoadReader = loadBuffer, loadReader })
		return loads
	}
	admitted := func(loads *fileLoads, estimates *[]int64) vipsAdmitFunc {
		return func(estimate int64, logName string) (func(), error) {
			loads.beforeAdmit = loads.reader
			*estimates = append(*estimates, estimate)
			return func() {}, nil
		}
	}
	for name, fileName := range map[string]string{
		"Png":  filepath.Join("testdata", "example.png"),
		"Tiff": filepath.Join("testdata", "example.tif"),
	} {
		t.Run(name, func(t *testing.T) {
			loads, estimates := recordFileLoads(t), &[]int64{}
			img, release, err := vipsLoadFile(fileName, VipsImportParams(), name, admitted(loads, estimates))
			require.NoError(t, err)
			defer img.Close()
			release()
			assert.Equal(t, 0, loads.buffer)
			assert.Equal(t, 2, loads.reader)
			assert.Equal(t, 1, loads.beforeAdmit)
			assert.Equal(t, []int64{vipsRandomBytes(img)}, *estimates)
			// The image is decoded with random access and no longer reads from the closed file.
			require.NoError(t, img.Rotate(vips.Angle90))
			_, _, err = img.ExportPng(vips.NewPngExportParams())
			require.NoError(t, err)
		})
	}
	t.Run("Jpeg", func(t *testing.T) {
		loads, estimates := recordFileLoads(t), &[]int64{}
		img, release, err := vipsLoadFile(writeLargeJpeg(t), VipsImportParams(), "large.jpg", admitted(loads, estimates))
		require.NoError(t, err)
		defer img.Close()
		release()
		assert.Equal(t, 1, loads.buffer)
		assert.Equal(t, 0, loads.reader)
		assert.Equal(t, []int64{2880 * 2160 * 3}, *estimates)
	})
	t.Run("NoAdmission", func(t *testing.T) {
		img, release, err := vipsLoadFile(filepath.Join("testdata", "example.png"), vipsConvertImportParams(), "example.png", nil)
		require.NoError(t, err)
		defer img.Close()
		release()
		assert.Equal(t, 100, img.Width())
	})
	t.Run("AbovePixelBudget", func(t *testing.T) {
		pixels := fs.MaxImagePixels
		t.Cleanup(func() { fs.MaxImagePixels = pixels })
		fs.MaxImagePixels = 1000
		loads, estimates := recordFileLoads(t), &[]int64{}
		img, _, err := vipsLoadFile(filepath.Join("testdata", "example.png"), VipsImportParams(), "example.png", admitted(loads, estimates))
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.Nil(t, img)
		assert.Equal(t, 1, loads.reader)
		assert.Empty(t, *estimates)
	})
	t.Run("AdmissionRefused", func(t *testing.T) {
		loads := recordFileLoads(t)
		img, _, err := vipsLoadFile(filepath.Join("testdata", "example.tif"), VipsImportParams(), "example.tif", func(int64, string) (func(), error) {
			return nil, fs.ErrDecodeBusy
		})
		assert.ErrorIs(t, err, fs.ErrDecodeBusy)
		assert.Nil(t, img)
		assert.Equal(t, 1, loads.reader)
	})
	t.Run("Changed", func(t *testing.T) {
		// The second load reads another image, as if the file was replaced after its header was checked.
		loadReader := vipsLoadReader
		other, err := os.Open(writeLargeJpeg(t))
		require.NoError(t, err)
		defer other.Close()
		calls := 0
		vipsLoadReader = func(r io.Reader, params *vips.ImportParams) (*vips.ImageRef, error) {
			if calls++; calls == 2 {
				return loadReader(other, params)
			}
			return loadReader(r, params)
		}
		t.Cleanup(func() { vipsLoadReader = loadReader })
		released := false
		img, _, err := vipsLoadFile(filepath.Join("testdata", "example.png"), VipsImportParams(), "example.png", func(int64, string) (func(), error) {
			return func() { released = true }, nil
		})
		assert.ErrorContains(t, err, "example.png changed while it was read")
		assert.Nil(t, img)
		assert.True(t, released)
	})
	t.Run("OrientedTiff", func(t *testing.T) {
		// The header is read with the caller's parameters, so a load without auto-rotation keeps the stored size.
		fileName := filepath.Join("..", "photoprism", "testdata", "rotate", "6.tiff")
		img, _, err := vipsLoadFile(fileName, vipsConvertImportParams(), "6.tiff", nil)
		require.NoError(t, err)
		defer img.Close()
		assert.Equal(t, 65, img.Width())
		assert.Equal(t, 43, img.Height())
		rotated, _, err := vipsLoadFile(fileName, VipsImportParams(), "6.tiff", nil)
		require.NoError(t, err)
		defer rotated.Close()
		assert.Equal(t, 43, rotated.Width())
		assert.Equal(t, 65, rotated.Height())
	})
	t.Run("OtherLoader", func(t *testing.T) {
		// A file with a PNG signature that the PNG loader does not read is loaded from memory, as before.
		loads := recordFileLoads(t)
		loadReader := vipsLoadReader
		vipsLoadReader = func(r io.Reader, params *vips.ImportParams) (*vips.ImageRef, error) {
			loads.reader++
			return vips.LoadImageFromFile(writeLargeJpeg(t), params)
		}
		img, release, err := vipsLoadFile(filepath.Join("testdata", "example.png"), VipsImportParams(), "example.png", nil)
		vipsLoadReader = loadReader
		require.NoError(t, err)
		defer img.Close()
		release()
		assert.Equal(t, 1, loads.reader)
		assert.Equal(t, 1, loads.buffer)
		assert.Equal(t, 100, img.Width())
	})
	t.Run("RewrittenBeforeDecode", func(t *testing.T) {
		// A file rewritten while its decode waits for admission is refused before it is decoded.
		data, err := os.ReadFile(filepath.Join("testdata", "example.png"))
		require.NoError(t, err)
		fileName := filepath.Join(t.TempDir(), "example.png")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		loads, released := recordFileLoads(t), false
		img, _, err := vipsLoadFile(fileName, VipsImportParams(), "example.png", func(int64, string) (func(), error) {
			require.NoError(t, os.WriteFile(fileName, append(data, 0), fs.ModeFile))
			return func() { released = true }, nil
		})
		assert.ErrorContains(t, err, "example.png changed while it was read")
		assert.Nil(t, img)
		assert.True(t, released)
		assert.Equal(t, 1, loads.reader)
	})
	t.Run("LoadFailed", func(t *testing.T) {
		loadReader := vipsLoadReader
		calls := 0
		vipsLoadReader = func(r io.Reader, params *vips.ImportParams) (*vips.ImageRef, error) {
			if calls++; calls == 2 {
				return nil, errors.New("load failed")
			}
			return loadReader(r, params)
		}
		t.Cleanup(func() { vipsLoadReader = loadReader })
		released := false
		img, _, err := vipsLoadFile(filepath.Join("testdata", "example.tif"), VipsImportParams(), "example.tif", func(int64, string) (func(), error) {
			return func() { released = true }, nil
		})
		assert.EqualError(t, err, "load failed")
		assert.Nil(t, img)
		assert.True(t, released)
	})
	t.Run("Missing", func(t *testing.T) {
		img, _, err := vipsLoadFile(filepath.Join(t.TempDir(), "missing.png"), VipsImportParams(), "missing.png", nil)
		assert.ErrorIs(t, err, os.ErrNotExist)
		assert.Nil(t, img)
	})
}

// TestVipsLoadFileSource verifies that a file the PNG and TIFF loaders do not read is left to the memory load.
func TestVipsLoadFileSource(t *testing.T) {
	VipsInit()
	open := func(t *testing.T, fileName string) *os.File {
		t.Helper()
		file, err := os.Open(fileName) //nolint:gosec // test file
		require.NoError(t, err)
		t.Cleanup(func() { _ = file.Close() })
		return file
	}
	t.Run("Png", func(t *testing.T) {
		img, release, err := vipsLoadFileSource(open(t, filepath.Join("testdata", "example.png")), VipsImportParams(), "example.png", nil)
		require.NoError(t, err)
		defer img.Close()
		release()
		assert.True(t, strings.HasPrefix(img.GetString("vips-loader"), "pngload"))
	})
	t.Run("Jpeg", func(t *testing.T) {
		img, _, err := vipsLoadFileSource(open(t, writeLargeJpeg(t)), VipsImportParams(), "large.jpg", nil)
		assert.ErrorIs(t, err, errVipsFileSource)
		assert.Nil(t, img)
	})
	t.Run("Unreadable", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "broken.png")
		require.NoError(t, os.WriteFile(fileName, []byte("\x89PNG\r\n\x1a\nbroken"), fs.ModeFile))
		img, _, err := vipsLoadFileSource(open(t, fileName), VipsImportParams(), "broken.png", nil)
		assert.ErrorIs(t, err, errVipsFileSource)
		assert.Nil(t, img)
	})
}

// TestVipsFileUnchanged verifies that a change of size or modification time is noticed.
func TestVipsFileUnchanged(t *testing.T) {
	setup := func(t *testing.T) (string, *os.File, os.FileInfo) {
		t.Helper()
		fileName := filepath.Join(t.TempDir(), "image.png")
		require.NoError(t, os.WriteFile(fileName, []byte("image"), fs.ModeFile))
		file, err := os.Open(fileName) //nolint:gosec // test file in a temporary directory
		require.NoError(t, err)
		t.Cleanup(func() { _ = file.Close() })
		info, err := file.Stat()
		require.NoError(t, err)
		return fileName, file, info
	}
	t.Run("Unchanged", func(t *testing.T) {
		_, file, info := setup(t)
		assert.True(t, vipsFileUnchanged(file, info))
	})
	t.Run("Size", func(t *testing.T) {
		fileName, file, info := setup(t)
		require.NoError(t, os.WriteFile(fileName, []byte("other image"), fs.ModeFile))
		assert.False(t, vipsFileUnchanged(file, info))
	})
	t.Run("ModTime", func(t *testing.T) {
		fileName, file, info := setup(t)
		require.NoError(t, os.Chtimes(fileName, time.Now(), info.ModTime().Add(time.Second)))
		assert.False(t, vipsFileUnchanged(file, info))
	})
	t.Run("SameSizeAndModTime", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("skipping test on other platforms: change times are checked on Linux")
		}
		fileName, file, info := setup(t)
		time.Sleep(10 * time.Millisecond)
		require.NoError(t, os.WriteFile(fileName, []byte("IMAGE"), fs.ModeFile))
		require.NoError(t, os.Chtimes(fileName, info.ModTime(), info.ModTime()))
		assert.False(t, vipsFileUnchanged(file, info))
	})
	t.Run("Closed", func(t *testing.T) {
		_, file, info := setup(t)
		require.NoError(t, file.Close())
		assert.False(t, vipsFileUnchanged(file, info))
	})
}

// TestVipsCheckAdmit verifies that a loaded image is checked before admit is called with its estimate.
func TestVipsCheckAdmit(t *testing.T) {
	VipsInit()
	load := func(t *testing.T) *vips.ImageRef {
		t.Helper()
		img, err := vips.LoadImageFromFile(filepath.Join("testdata", "example.png"), VipsImportParams())
		require.NoError(t, err)
		t.Cleanup(img.Close)
		return img
	}
	t.Run("Admitted", func(t *testing.T) {
		img := load(t)
		var estimate int64
		release, err := vipsCheckAdmit(img, "example.png", func(e int64, logName string) (func(), error) {
			estimate = e
			return func() {}, nil
		})
		require.NoError(t, err)
		release()
		assert.Equal(t, vipsRandomBytes(img), estimate)
	})
	t.Run("NoAdmission", func(t *testing.T) {
		release, err := vipsCheckAdmit(load(t), "example.png", nil)
		require.NoError(t, err)
		release()
	})
	t.Run("AbovePixelBudget", func(t *testing.T) {
		pixels := fs.MaxImagePixels
		t.Cleanup(func() { fs.MaxImagePixels = pixels })
		fs.MaxImagePixels = 1000
		called := false
		_, err := vipsCheckAdmit(load(t), "example.png", func(int64, string) (func(), error) {
			called = true
			return func() {}, nil
		})
		assert.ErrorIs(t, err, fs.ErrImageTooLarge)
		assert.False(t, called)
	})
}

// TestReadOpenFile verifies that an open file is read whole into a buffer of its size.
func TestReadOpenFile(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		data := bytes.Repeat([]byte("0123456789"), 100000)
		fileName := filepath.Join(t.TempDir(), "data.bin")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		file, err := os.Open(fileName) //nolint:gosec // test file in a temporary directory
		require.NoError(t, err)
		defer file.Close()
		result, err := readOpenFile(file)
		require.NoError(t, err)
		assert.Equal(t, data, result)
		assert.Equal(t, len(data)+bytes.MinRead, cap(result))
	})
	t.Run("Closed", func(t *testing.T) {
		file, err := os.Open(filepath.Join("testdata", "example.png"))
		require.NoError(t, err)
		require.NoError(t, file.Close())
		_, err = readOpenFile(file)
		assert.ErrorIs(t, err, os.ErrClosed)
	})
}

// testPngBmp returns a BMP image whose pixel data is stored as PNG.
func testPngBmp(t *testing.T, width, height int) []byte {
	t.Helper()

	var data bytes.Buffer
	require.NoError(t, png.Encode(&data, image.NewGray(image.Rect(0, 0, width, height))))

	le := binary.LittleEndian
	header := le.AppendUint32([]byte("BM"), uint32(54+data.Len()))                                               //nolint:gosec // small test image
	for _, v := range []uint32{0, 54, 40, uint32(width), uint32(height), 1, 5, uint32(data.Len()), 0, 0, 0, 0} { //nolint:gosec // see above
		header = le.AppendUint32(header, v)
	}

	return append(header, data.Bytes()...)
}

// testBmp24 returns a BMP image with 24 bits per pixel and the given number of bytes before the pixel data.
func testBmp24(width, height, gap int) []byte {
	le := binary.LittleEndian
	offset, size := 54+gap, (width*3+3)/4*4*height
	data := le.AppendUint32([]byte("BM"), uint32(offset+size)) //nolint:gosec // small test image

	for _, v := range []int{0, offset, 40, width, height, 1 | 24<<16, 0, size, 0, 0, 0, 0} {
		data = le.AppendUint32(data, uint32(v)) //nolint:gosec // see above
	}

	return append(data, make([]byte, gap+size)...)
}

// writeBmpImages writes the images to a BMP file and returns its name.
func writeBmpImages(t *testing.T, images ...[]byte) string {
	t.Helper()

	fileName := filepath.Join(t.TempDir(), "images.bmp")
	require.NoError(t, os.WriteFile(fileName, bytes.Join(images, nil), fs.ModeFile))

	return fileName
}

// TestVipsLoadFile_BmpImages verifies that the libvips entry points check all images of a BMP file, which
// libvips reads together.
func TestVipsLoadFile_BmpImages(t *testing.T) {
	VipsInit()

	maxPixels := fs.MaxImagePixels
	t.Cleanup(func() { fs.MaxImagePixels = maxPixels })

	// A 24-bit image, and the same image with 16 more bytes before the pixel data, as ImageMagick does not read
	// two images in a row with the same offset.
	plain := testBmp24(300, 200, 0)
	other := testBmp24(300, 200, 16)

	dir := t.TempDir()

	entryPoints := map[string]func(fileName string) error{
		"Jpeg": func(fileName string) error {
			_, loadErr := Jpeg(fileName, filepath.Join(dir, "out.jpg"), OrientationNormal)
			return loadErr
		},
		"Png": func(fileName string) error {
			_, loadErr := Png(fileName, filepath.Join(dir, "out.png"), OrientationNormal)
			return loadErr
		},
		"Vips": func(fileName string) error {
			_, _, loadErr := Vips(fileName, nil, "193456789098765432", dir, 100, 100, ResampleFit)
			return loadErr
		},
		"Rendition": func(fileName string) error {
			_, loadErr := Rendition(fileName, filepath.Join(dir, "rendition.jpg"), 720, 720, 256)
			return loadErr
		},
		"Verify": Verify,
		"OpenInputSource": func(fileName string) error {
			source, loadErr := OpenInputSource(fileName, OrientationNormal)
			if loadErr == nil {
				source.Close()
			}
			return loadErr
		},
	}

	compressed := testPngBmp(t, 300, 200)

	t.Run("AllPages", func(t *testing.T) {
		img, loadErr := vipsLoadFromBuffer(bytes.Join([][]byte{plain, other, plain}, nil), VipsImportParams())
		require.NoError(t, loadErr)
		defer img.Close()
		assert.Equal(t, 3, img.Pages())
		assert.Equal(t, 200, img.Height())
	})

	for name, load := range entryPoints {
		t.Run(name, func(t *testing.T) {
			fs.MaxImagePixels = 150000
			assert.NoError(t, load(writeBmpImages(t, plain)))
			assert.NoError(t, load(writeBmpImages(t, plain, other)))
			assert.ErrorIs(t, load(writeBmpImages(t, plain, other, plain)), fs.ErrImageTooLarge)
			assert.ErrorIs(t, load(writeBmpImages(t, compressed)), fs.ErrBmpCompression)
			assert.ErrorIs(t, load(writeBmpImages(t, plain, compressed)), fs.ErrBmpCompression)
			assert.ErrorIs(t, load(writeBmpImages(t, plain, other, compressed)), fs.ErrBmpCompression)
		})
	}
}
