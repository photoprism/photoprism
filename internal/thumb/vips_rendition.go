package thumb

import (
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/davidbyttow/govips/v2/vips"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

// RenditionMaxSide limits the width and height of a rendition enlarged to keep its short side.
const RenditionMaxSide = 4096

// Rendition writes a JPEG rendered from an image file with libvips to dstFile, replacing it, and returns its
// size: at most width x height pixels, or more for a short side below minSide (vipsRenditionBox). The header
// is checked and the decode admitted within the decode memory budget before the rendition is rendered.
func Rendition(srcFile, dstFile string, width, height, minSide int) (_ image.Config, err error) {
	// Reduce libvips errors, which callers may log at info level or above.
	defer func() { err = vipsErr(err) }()

	if InvalidSize(width) || InvalidSize(height) {
		return image.Config{}, fmt.Errorf("thumb: invalid rendition size %dx%d", width, height)
	}

	VipsInit()

	logName := clean.Log(filepath.Base(srcFile))

	file, err := os.Open(srcFile) //nolint:gosec // callers pass media files they selected
	if err != nil {
		return image.Config{}, fmt.Errorf("thumb: failed to open %s (%w)", logName, err)
	}
	defer file.Close()

	if err = fs.CheckJpegScans(file); err != nil {
		return image.Config{}, fmt.Errorf("%w in %s", err, logName)
	} else if _, err = file.Seek(0, io.SeekStart); err != nil {
		return image.Config{}, fmt.Errorf("thumb: failed to read %s (%w)", logName, err)
	}

	// A sequential load reads the header now and the pixels only when the rendition is rendered.
	img, err := vipsLoadReader(file, vipsSequentialImportParams())
	if err != nil {
		return image.Config{}, err
	}
	defer func() {
		if img != nil {
			img.Close()
		}
	}()

	if err = vipsCheckPixels(img, logName); err != nil {
		return image.Config{}, err
	}

	estimate := vipsRenditionBytes(img)

	if err = fs.ExceedsDecodeBudget(estimate, fmt.Sprintf("%dx%d image", img.Width(), img.PageHeight())); err != nil {
		return image.Config{}, fmt.Errorf("%w in %s", err, logName)
	}

	release, err := fs.AcquireDecode(estimate)
	if err != nil {
		return image.Config{}, fmt.Errorf("%w in %s", err, logName)
	}
	defer release()

	width, height = vipsRenditionBox(img.Width(), img.PageHeight(), width, height, minSide)

	if img, err = vipsReloadShrunk(file, img, vipsLoadShrink(img.Width(), img.PageHeight(), width, height), logName); err != nil {
		return image.Config{}, err
	}

	// Embed an ICC profile when a JPEG declares its color space via the EXIF InteroperabilityIndex tag.
	if err = vipsSetIccProfileForInteropIndex(img, logName); err != nil {
		log.Debugf("vips: %s in %s (set icc profile for interop index tag)", vipsErr(err), logName)
	}

	if err = img.ThumbnailWithSize(width, height, vips.InterestingNone, vips.SizeDown); err != nil {
		return image.Config{}, err
	}

	if img.Width() <= 0 || img.Height() <= 0 {
		return image.Config{}, fmt.Errorf("vips: produced empty %dx%d image for %s", img.Width(), img.Height(), logName)
	}

	if err = img.RemoveMetadata(); err != nil {
		return image.Config{}, err
	}

	imageBytes, _, err := img.ExportJpeg(VipsJpegExportParams(width, height))
	if err != nil {
		return image.Config{}, wrapVipsExportErr("jpeg", width, height, err)
	}

	if err = os.WriteFile(dstFile, imageBytes, fs.ModeFile); err != nil {
		return image.Config{}, fmt.Errorf("vips: failed to write rendition (%w)", err)
	}

	cfg, _, err := fs.DecodeImageConfigData(imageBytes)

	if err != nil {
		return image.Config{}, fmt.Errorf("vips: %s in %s (read rendition)", err, logName)
	}

	return cfg, nil
}

// vipsRenditionBytes estimates the memory a loader holds to render a rendition from the image header:
// the coefficients of a JPEG with several scans, the frame of an interlaced PNG, a WebP or a GIF, and the
// whole frame of other loaders. Single-scan JPEGs and non-interlaced PNGs are read row by row and charged
// nothing; an EXIF rotation applies to the shrunk image.
func vipsRenditionBytes(img *vips.ImageRef) int64 {
	pixels := int64(img.Width()) * int64(img.PageHeight())
	frame := pixels * int64(img.Bands()) * vipsSampleBytes(img.BandFormat())
	loader := img.GetString("vips-loader")

	switch {
	case strings.HasPrefix(loader, "jpegload"):
		if vipsIntField(img, "jpeg-multiscan") == 0 && vipsIntField(img, "interlaced") == 0 {
			return 0
		}
		// libjpeg keeps one 16-bit coefficient per sample of every component for more than one scan.
		return pixels * int64(img.Bands()) * 2
	case strings.HasPrefix(loader, "pngload"):
		if vipsIntField(img, "interlaced") == 0 {
			return 0
		}
		return frame
	case strings.HasPrefix(loader, "webpload"), strings.HasPrefix(loader, "gifload"):
		return pixels * 4
	default:
		return frame
	}
}

// vipsRenditionBox returns the box a rendition of a srcWidth x srcHeight image fits in: width x height,
// enlarged up to RenditionMaxSide so that the short side keeps minSide pixels where the source has them.
func vipsRenditionBox(srcWidth, srcHeight, width, height, minSide int) (int, int) {
	if srcWidth <= 0 || srcHeight <= 0 || minSide <= 0 {
		return width, height
	}

	scale := min(float64(width)/float64(srcWidth), float64(height)/float64(srcHeight))
	shortSide := float64(min(srcWidth, srcHeight)) * scale

	if shortSide >= float64(minSide) {
		return width, height
	}

	factor := float64(minSide) / shortSide

	// The tolerance keeps a box that scales to whole pixels from being rounded up by one.
	enlarge := func(size int) int {
		return max(size, min(int(math.Ceil(float64(size)*factor-1e-6)), RenditionMaxSide))
	}

	return enlarge(width), enlarge(height)
}

// vipsSampleBytes returns the size of one sample in the given libvips band format.
func vipsSampleBytes(format vips.BandFormat) int64 {
	switch format {
	case vips.BandFormatUshort, vips.BandFormatShort:
		return 2
	case vips.BandFormatUint, vips.BandFormatInt, vips.BandFormatFloat:
		return 4
	case vips.BandFormatDouble, vips.BandFormatComplex:
		return 8
	case vips.BandFormatDpComplex:
		return 16
	default:
		return 1
	}
}
