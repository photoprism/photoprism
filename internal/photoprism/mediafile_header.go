package photoprism

import (
	"errors"
	"fmt"
	"image"
	"io"
	"os"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

// errNoHeaderReader is returned by headerConfig for file types whose header it does not read.
var errNoHeaderReader = errors.New("no header reader")

// headerConfig returns the dimensions declared by the header of a BMP, TIFF, PSD, HEIC/HEIF, AVIF or JPEG XL
// image, whose encoding the native decoders may not support.
func (m *MediaFile) headerConfig() (image.Config, error) {
	cfg, _, err := m.headerInfo()
	return cfg, err
}

// headerInfo returns the dimensions declared by the header of an image as headerConfig does, and the pixels
// a decoder may write, which for HEIC/HEIF and AVIF include all top-level images.
func (m *MediaFile) headerInfo() (cfg image.Config, pixels int64, err error) {
	var read func(*io.SectionReader) (image.Config, int64, error)

	// size returns the pixels of a single image.
	size := func(cfg image.Config, err error) (image.Config, int64, error) {
		return cfg, int64(cfg.Width) * int64(cfg.Height), err
	}

	switch m.FileType() {
	case fs.ImageBmp:
		read = func(r *io.SectionReader) (image.Config, int64, error) { return size(fs.BmpHeaderConfig(r)) }
	case fs.ImageTiff:
		read = func(r *io.SectionReader) (image.Config, int64, error) { return size(fs.TiffHeaderConfig(r)) }
	case fs.ImagePsd:
		read = func(r *io.SectionReader) (image.Config, int64, error) { return size(fs.PsdHeaderConfig(r)) }
	case fs.ImageJpegXL:
		read = func(r *io.SectionReader) (image.Config, int64, error) { return size(fs.JxlHeaderConfig(r)) }
	case fs.ImageHeic, fs.ImageHeif, fs.ImageAvif:
		read = func(r *io.SectionReader) (image.Config, int64, error) {
			info, heifErr := fs.HeifHeader(r)
			return info.Primary, info.Pixels, heifErr
		}
	default:
		return image.Config{}, 0, errNoHeaderReader
	}

	file, err := os.Open(m.FileName())

	if err != nil {
		return image.Config{}, 0, err
	}

	defer file.Close()

	info, err := file.Stat()

	if err != nil {
		return image.Config{}, 0, err
	}

	return read(io.NewSectionReader(file, 0, info.Size()))
}

// CheckPixelBudget returns fs.ErrImageTooLarge if the image geometry declared by the file header exceeds
// fs.MaxImagePixels, and an error if the header of a format headerConfig reads cannot be read, so that a
// file is refused before any decoder or converter reads its pixels.
func (m *MediaFile) CheckPixelBudget() error {
	if !m.IsImage() {
		return nil
	}

	var width, height int
	var pixels int64

	if cfg, err := m.DecodeConfig(); err == nil {
		width, height = cfg.Width, cfg.Height
	} else if headerCfg, headerPixels, headerErr := m.headerInfo(); errors.Is(headerErr, errNoHeaderReader) {
		return nil
	} else if headerErr != nil {
		return fmt.Errorf("file type %s not supported (%s)", m.FileType(), clean.Log(m.RootRelName()))
	} else {
		width, height, pixels = headerCfg.Width, headerCfg.Height, headerPixels
	}

	if err := fs.ExceedsPixelBudget(width, height, 1); err != nil {
		return fmt.Errorf("%w in %s", err, clean.Log(m.RootRelName()))
	} else if fs.MaxImagePixels > 0 && pixels > int64(fs.MaxImagePixels) {
		return fmt.Errorf("%w (%d pixels in all images) in %s", fs.ErrImageTooLarge, pixels, clean.Log(m.RootRelName()))
	}

	return nil
}
