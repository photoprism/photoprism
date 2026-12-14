package thumb

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"io"
	"os"

	"github.com/davidbyttow/govips/v2/vips"

	"github.com/photoprism/photoprism/pkg/fs"
)

// vipsLoadedPages returns how many pages of an image libvips actually loaded.
//
// Pages() reports what the file declares, which is not what was read: the import parameters
// ask for a single page, so a multi-page scan or an animated image is loaded one frame at a
// time. Counting the declared pages would measure work that is never done.
func vipsLoadedPages(img *vips.ImageRef) int {
	height, pageHeight := img.Height(), img.PageHeight()

	if pageHeight <= 0 || height <= pageHeight {
		return 1
	}

	return height / pageHeight
}

// vipsCheckPixels reports an error when a loaded image exceeds the supported pixel budget.
// libvips reads the header first and defers the pixel work, so calling this directly after
// loading rejects an oversized geometry before anything is materialized from it, except for
// BMP, which vipsCheckHeader checks before loading.
func vipsCheckPixels(img *vips.ImageRef, logName string) error {
	if img == nil {
		return fmt.Errorf("vips: image not loaded")
	}

	if err := fs.ExceedsPixelBudget(img.Width(), img.PageHeight(), vipsLoadedPages(img)); err != nil {
		return fmt.Errorf("%w in %s", err, logName)
	}

	return nil
}

// vipsLoadFile reads an image file and loads it with libvips after vipsCheckHeader.
func vipsLoadFile(fileName string, params *vips.ImportParams, logName string) (*vips.ImageRef, error) {
	data, err := os.ReadFile(fileName) //nolint:gosec // callers pass media and thumbnail files they selected
	if err != nil {
		return nil, err
	} else if err = vipsCheckHeader(bytes.NewReader(data), logName); err != nil {
		return nil, err
	}

	return vipsLoadFromBuffer(data, params)
}

// vipsCheckHeader reports an error when a BMP image declares a geometry above the pixel budget. libvips
// loads BMP through ImageMagick, which decodes the pixels with the header, so they are checked first.
func vipsCheckHeader(reader io.ReaderAt, logName string) error {
	// Other formats, and a header that cannot be read, are left to the loader.
	if cfg, err := fs.BmpHeaderConfig(reader); err != nil {
		return nil //nolint:nilerr // see above
	} else if err = fs.ExceedsPixelBudget(cfg.Width, cfg.Height, 1); err != nil {
		return fmt.Errorf("%w in %s", err, logName)
	}

	return nil
}

// checkJpegPixels reads the geometry, structure and estimated decode memory of a JPEG stream, returns
// the estimate, and reports an error when one exceeds a supported limit, leaving the reader at the start.
func checkJpegPixels(reader io.ReadSeeker, logName string) (int64, error) {
	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}

	cfg, cfgErr := jpeg.DecodeConfig(reader)

	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}

	// A header that cannot be read is left to the decoder, which reports the real reason.
	if cfgErr != nil {
		return 0, nil
	}

	if err := fs.ExceedsPixelBudget(cfg.Width, cfg.Height, 1); err != nil {
		return 0, fmt.Errorf("%w in %s", err, logName)
	}

	estimate, checkErr := fs.CheckJpegDecode(reader)

	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return 0, err
	} else if checkErr != nil {
		return 0, fmt.Errorf("%w in %s", checkErr, logName)
	}

	return estimate, nil
}
