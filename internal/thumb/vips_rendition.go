package thumb

import (
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"

	"github.com/davidbyttow/govips/v2/vips"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

// RenditionMaxSide limits the width and height of a rendition enlarged to keep its short side.
const RenditionMaxSide = 4096

// CheckRendition reports an error if Rendition would refuse an image file for the pixel budget, the JPEG scan
// limit or the decode memory budget (fs.ErrImageTooLarge, fs.ErrImageTooComplex), without rendering it.
// Other errors mean that the file or its header could not be read.
func CheckRendition(srcFile string) (err error) {
	// Reduce libvips errors, which callers may log at info level or above.
	defer func() { err = vipsErr(err) }()

	VipsInit()

	logName := clean.Log(filepath.Base(srcFile))

	file, err := os.Open(srcFile) //nolint:gosec // callers pass media files they selected
	if err != nil {
		return fmt.Errorf("thumb: failed to open %s (%w)", logName, err)
	}
	defer file.Close()

	img, _, err := vipsRenditionSource(file, logName)

	if img != nil {
		img.Close()
	}

	return err
}

// vipsRenditionSource checks an open image file for Rendition and returns it loaded with sequential access,
// which reads the header now and the pixels only when they are rendered, and the decode memory estimate.
func vipsRenditionSource(file *os.File, logName string) (*vips.ImageRef, int64, error) {
	if info, err := file.Stat(); err != nil {
		return nil, 0, fmt.Errorf("thumb: failed to read %s (%w)", logName, err)
	} else if err = vipsCheckHeader(file, info.Size(), logName); err != nil {
		return nil, 0, err
	} else if err = fs.CheckJpegScans(file); err != nil {
		return nil, 0, fmt.Errorf("%w in %s", err, logName)
	} else if _, err = file.Seek(0, io.SeekStart); err != nil {
		return nil, 0, fmt.Errorf("thumb: failed to read %s (%w)", logName, err)
	}

	img, err := vipsLoadReader(file, vipsSequentialImportParams())

	if err != nil {
		return nil, 0, err
	} else if err = vipsCheckPixels(img, logName); err != nil {
		img.Close()
		return nil, 0, err
	}

	estimate := vipsSequentialBytes(img)

	if err = fs.ExceedsDecodeBudget(estimate, fmt.Sprintf("%dx%d image", img.Width(), img.PageHeight())); err != nil {
		img.Close()
		return nil, 0, fmt.Errorf("%w in %s", err, logName)
	}

	return img, estimate, nil
}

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

	img, estimate, err := vipsRenditionSource(file, logName)
	if err != nil {
		return image.Config{}, err
	}
	defer func() {
		if img != nil {
			img.Close()
		}
	}()

	release, err := vipsAdmit(estimate, logName)
	if err != nil {
		return image.Config{}, err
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
