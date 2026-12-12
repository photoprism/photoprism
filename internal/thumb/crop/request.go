package crop

import (
	"fmt"
	"image"
	"path/filepath"

	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

// FromRequest returns the crop file name for an image hash, and creates it if needed.
func FromRequest(hash, area string, size Size, thumbPath string) (fileName string, err error) {
	if fileName, err = FromCache(hash, area, size, thumbPath); err == nil {
		return fileName, err
	}

	a := AreaFromString(area)

	thumbName, err := ThumbFileName(hash, a, size, thumbPath)

	if err != nil {
		return "", err
	}

	// Compose cached crop image file name.
	cropBase := fmt.Sprintf("%s_%dx%d_crop_%s%s", hash, size.Width, size.Height, area, fs.ExtJpeg)
	cropName := filepath.Join(filepath.Dir(thumbName), cropBase)

	img, _, err := fs.DecodeImageFile(thumbName)

	if err != nil {
		return "", err
	}

	// Get absolute crop coordinates and dimension.
	min, max, dim := a.Bounds(img)

	if dim < size.Width {
		log.Debugf("crop: %s is too small, upscaling %dpx to %dpx", logName(thumbName), dim, size.Width)
	}

	// Crop area from image.
	img = imageCrop(img, image.Rect(min.X, min.Y, max.X, max.Y))

	// Resample crop area.
	img = thumb.Resample(img, size.Width, size.Height, size.Options...)

	// Save crop image.
	if err := thumb.Save(img, cropName); err != nil {
		log.Errorf("crop: failed saving %s - no permission or disk full?", logName(cropName))
		log.Debugf("crop: %s", clean.Error(err))
	} else {
		log.Debugf("crop: saved %s", logName(cropName))
	}

	return cropName, nil
}
