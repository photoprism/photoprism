package thumb

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/davidbyttow/govips/v2/vips"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

// vipsStackSep separates the libvips error buffer from the trace govips appends to it.
const vipsStackSep = "\nStack:\n"

// Vips generates a new thumbnail with the requested size and returns the file name and a buffer with the image bytes,
// or an error if thumbnail generation failed. For more information on libvips, see https://github.com/libvips/libvips.
func Vips(imageName string, imageBuffer []byte, hash, thumbPath string, width, height int, opts ...ResampleOption) (thumbName string, thumbBuffer []byte, err error) {
	// Reduce libvips errors, which callers may log at info level or above.
	defer func() { err = vipsErr(err) }()

	if len(hash) < 4 {
		return "", nil, fmt.Errorf("thumb: invalid file hash %s", clean.Log(hash))
	}

	if len(imageName) < 4 {
		return "", nil, fmt.Errorf("thumb: invalid file name %s", clean.Log(imageName))
	}

	if InvalidSize(width) {
		return "", nil, fmt.Errorf("thumb: width has an invalid value (%d)", width)
	}

	if InvalidSize(height) {
		return "", nil, fmt.Errorf("thumb: height has an invalid value (%d)", height)
	}

	// Get thumb cache filename.
	thumbName, err = FileName(hash, thumbPath, width, height, opts...)

	logName := clean.Log(filepath.Base(imageName))

	if err != nil {
		log.Debugf("thumb: %s in %s (filename)", err, logName)
		return "", nil, err
	}

	// Initialize libvips before using it.
	VipsInit()

	method, _, _ := ResampleOptions(opts...)

	img, closeImg, err := vipsLoad(imageName, imageBuffer, logName, width, height, method == ResampleFit)
	if err != nil {
		return "", nil, err
	}
	defer closeImg()

	var size vips.Size

	// Choose thumbnail crop.
	var crop vips.Interesting
	switch method {
	case ResampleFillTopLeft:
		crop = vips.InterestingLow
		size = vips.SizeBoth
	case ResampleFillBottomRight:
		crop = vips.InterestingHigh
		size = vips.SizeBoth
	case ResampleFit:
		crop = vips.InterestingNone
		size = vips.SizeDown
	case ResampleFillCenter, ResampleResize:
		crop = vips.InterestingCentre
		size = vips.SizeBoth
	case ResampleFillFocus:
		// Cropped by vipsFill.
	default:
		// Use defaults.
	}

	// Embed an ICC profile when a JPEG declares its color space via the EXIF InteroperabilityIndex tag.
	if err = vipsSetIccProfileForInteropIndex(img, logName); err != nil {
		log.Debugf("vips: %s in %s (set icc profile for interop index tag)", vipsErr(err), logName)
	}

	// Create thumbnail image; a crop of a thin image is filled from the part of it the box shows.
	switch {
	case method == ResampleFillFocus:
		err = vipsFill(img, width, height, FocusUpperThird)
	case crop != vips.InterestingNone && size == vips.SizeBoth:
		if err = vipsFillThin(img, width, height, thinOrigin(crop)); err == nil {
			err = img.ThumbnailWithSize(width, height, crop, size)
		}
	default:
		err = img.ThumbnailWithSize(width, height, crop, size)
	}

	if err != nil {
		log.Debugf("vips: %s in %s (create thumbnail)", vipsErr(err), logName)
		return "", nil, err
	}

	// Guard against zero-dimension intermediates so callers see the real cause
	// instead of an opaque libvips "unable to write to target" further downstream.
	if w, h := img.Width(), img.Height(); w <= 0 || h <= 0 {
		err = fmt.Errorf("vips: produced empty %dx%d image for %s", w, h, logName)
		log.Debugf("%s (create thumbnail)", err)
		return "", nil, err
	}

	// Remove metadata from thumbnail.
	if err = img.RemoveMetadata(); err != nil {
		log.Debugf("vips: %s in %s (remove metadata)", vipsErr(err), logName)
		return "", nil, err
	}

	// Export to standard image format.
	var format string
	switch fs.FileType(thumbName) {
	case fs.ImagePng:
		format = "png"
		pngParams := VipsPngExportParams(width, height)
		// If ResampleStripICC is set, remove the ICC profile.
		if Options(opts).Contains(ResampleStripICC) && img.HasICCProfile() {
			if iccErr := img.RemoveICCProfile(); iccErr != nil {
				log.Debugf("vips: %s in %s (remove icc profile)", iccErr, logName)
			}
		}
		// Try to export PNG thumbnail image.
		thumbBuffer, _, err = img.ExportPng(pngParams)
		// If that fails, try again without the ICC profile, since libpng may reject an invalid ICCP chunk (e.g. malformed profile length).
		if err != nil && img.HasICCProfile() {
			log.Tracef("vips: %s in %s (export png with icc)", vipsErr(err), logName)
			if iccErr := img.RemoveICCProfile(); iccErr != nil {
				log.Debugf("vips: %s in %s (remove icc profile)", iccErr, logName)
			} else if thumbBuffer, _, err = img.ExportPng(pngParams); err != nil {
				log.Debugf("vips: %s in %s (export png without icc)", vipsErr(err), logName)
			}
		}
	case fs.ImageWebp:
		format = "webp"
		thumbBuffer, _, err = img.ExportWebp(VipsWebpExportParams())
	default:
		format = "jpeg"
		thumbBuffer, _, err = img.ExportJpeg(VipsJpegExportParams(width, height))
	}

	// Check if export failed.
	if err != nil {
		err = wrapVipsExportErr(format, width, height, err)
		log.Debugf("%s (export thumbnail)", err)
		return "", thumbBuffer, err
	}

	// Write thumbnail to file.
	if err = os.WriteFile(thumbName, thumbBuffer, fs.ModeFile); err != nil {
		err = wrapVipsWriteErr(err)
		log.Debugf("%s (write thumbnail to file)", err)
		return "", thumbBuffer, err
	}

	return thumbName, thumbBuffer, nil
}

// vipsLoad loads a thumbnail source from imageBuffer or, if it is empty, from the file, checks its resolution,
// waits for its share of the decode memory budget (vipsAdmit), and returns a function that closes it and releases
// the share. A JPEG or WebP file fitted into a box is shrunk while loading where it can be (vipsLoadShrunk).
func vipsLoad(imageName string, imageBuffer []byte, logName string, width, height int, fit bool) (img *vips.ImageRef, closeImg func(), err error) {
	var release func()

	switch {
	case len(imageBuffer) > 0:
		if img, err = vips.LoadImageFromBuffer(imageBuffer, VipsImportParams()); err != nil {
			log.Debugf("vips: %s in %s (load image from buffer)", vipsErr(err), logName)
			return nil, nil, err
		} else if release, err = vipsCheckAdmit(img, logName, vipsLoadAdmit); err != nil {
			log.Debugf("vips: %s (check image)", err)
			img.Close()
			return nil, nil, err
		}
	case fit:
		var closeShrunk func()
		var estimate int64
		if img, closeShrunk, estimate, err = vipsLoadShrunk(imageName, logName, width, height); err != nil {
			log.Debugf("vips: %s (load shrunk image from file)", vipsErr(err))
			return nil, nil, err
		} else if img == nil {
			break
		} else if release, err = vipsLoadAdmit(estimate, logName); err != nil {
			log.Debugf("vips: %s (admit decode)", err)
			closeShrunk()
			return nil, nil, err
		}

		return img, func() { closeShrunk(); release() }, nil
	}

	if img == nil {
		if img, release, err = vipsLoadFile(imageName, VipsImportParams(), logName, vipsLoadAdmit); err != nil {
			log.Debugf("vips: %s in %s (load image from file)", vipsErr(err), logName)
			return nil, nil, err
		}
	}

	return img, func() { img.Close(); release() }, nil
}

// vipsFill rotates an image upright, resizes it to cover width x height and crops it around the focal point.
// The PNG and WebP loaders ignore VipsImportParams' AutoRotate, so the rotation is applied here.
func vipsFill(img *vips.ImageRef, width, height int, focus Focus) error {
	if err := img.AutoRotate(); err != nil {
		return err
	} else if err = vipsFillThin(img, width, height, focus.Origin); err != nil {
		return err
	}

	boxWidth, boxHeight, ok := fillBox(img.Width(), img.Height(), width, height)

	if !ok {
		return fmt.Errorf("vips: cannot fill %dx%d from %dx%d", width, height, img.Width(), img.Height())
	} else if err := img.ThumbnailWithSize(boxWidth, boxHeight, vips.InterestingNone, vips.SizeBoth); err != nil {
		return err
	} else if img.Width() < width || img.Height() < height {
		return fmt.Errorf("vips: cannot fill %dx%d from %dx%d", width, height, img.Width(), img.Height())
	}

	left, top := focus.Origin(img.Width(), img.Height(), width, height)

	return img.ExtractArea(left, top, width, height)
}

// wrapVipsExportErr annotates a libvips export error with the target format and dimensions. The target
// is not named, so the text carries no file hash; callers name the original.
func wrapVipsExportErr(format string, width, height int, err error) error {
	return fmt.Errorf("vips: %s export failed at %dx%d (%w)", format, width, height, vipsErr(err))
}

// wrapVipsWriteErr annotates a thumbnail file-write error. The destination stays in the wrapped
// *fs.PathError, which clean.Error masks, so callers that log with it show no file hash.
func wrapVipsWriteErr(err error) error {
	return fmt.Errorf("vips: failed to write thumbnail (%w)", vipsErr(err))
}

// vipsErr reduces a libvips error to the message govips collected for it, joining the
// buffer lines because libvips puts the errno on one of its own and disk.IsNoSpace
// matches it as text. Errors without the separator pass through, keeping errors.Is.
func vipsErr(err error) error {
	if err == nil {
		return nil
	}

	buffer, _, found := strings.Cut(err.Error(), vipsStackSep)

	if !found {
		return err
	}

	lines := make([]string, 0, 4)

	for _, line := range strings.Split(buffer, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}

	if len(lines) == 0 {
		return errors.New("unknown libvips error")
	}

	return errors.New(strings.Join(lines, "; "))
}

// VipsImportParams provides parameters for opening files with libvips.
func VipsImportParams() *vips.ImportParams {
	params := &vips.ImportParams{}
	params.AutoRotate.Set(true)
	params.FailOnError.Set(false)
	return params
}

// VipsPngExportParams returns PNG image encoding parameters for libvips.
func VipsPngExportParams(width, height int) *vips.PngExportParams {
	params := vips.NewPngExportParams()
	params.Filter = vips.PngFilterNone
	params.Interlace = false
	params.Palette = false

	// Set compression depending on image size.
	if width > 20 || height > 20 {
		params.Compression = 6
	} else {
		params.Compression = 0
	}

	return params
}

// VipsJpegExportParams returns JPEG image encoding parameters for libvips.
func VipsJpegExportParams(width, height int) *vips.JpegExportParams {
	params := vips.NewJpegExportParams()
	params.Quality = JpegQuality(width, height).Int()
	params.Interlace = true
	params.SubsampleMode = vips.VipsForeignSubsampleAuto

	// Enable quality enhancements depending on image size.
	if width > 150 || height > 150 {
		params.OptimizeCoding = true
		// The following options can only be set if libvips
		// has been compiled with the "--with-mozjpeg" flag:
		// params.QuantTable = 3
		// params.TrellisQuant = true
		// params.OvershootDeringing = true
		// params.OptimizeScans = true
	}

	return params
}

// VipsWebpExportParams returns WebP image encoding parameters for libvips.
func VipsWebpExportParams() *vips.WebpExportParams {
	params := vips.NewWebpExportParams()
	params.Quality = WebpQuality().Int()
	return params
}
