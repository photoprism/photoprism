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

// headerConfig returns the dimensions declared by the header of a BMP, TIFF or PSD image, whose encoding
// the native decoders may not support.
func (m *MediaFile) headerConfig() (image.Config, error) {
	var read func(*io.SectionReader) (image.Config, error)

	switch m.FileType() {
	case fs.ImageBmp:
		read = func(r *io.SectionReader) (image.Config, error) { return fs.BmpHeaderConfig(r) }
	case fs.ImageTiff:
		read = func(r *io.SectionReader) (image.Config, error) { return fs.TiffHeaderConfig(r) }
	case fs.ImagePsd:
		read = func(r *io.SectionReader) (image.Config, error) { return fs.PsdHeaderConfig(r) }
	default:
		return image.Config{}, errNoHeaderReader
	}

	file, err := os.Open(m.FileName())

	if err != nil {
		return image.Config{}, err
	}

	defer file.Close()

	info, err := file.Stat()

	if err != nil {
		return image.Config{}, err
	}

	return read(io.NewSectionReader(file, 0, info.Size()))
}

// CheckPixelBudget returns fs.ErrImageTooLarge if the image geometry declared by the file header exceeds
// fs.MaxImagePixels, and an error if a BMP, TIFF or PSD header cannot be read, so that a file is refused
// before any decoder or converter reads its pixels.
func (m *MediaFile) CheckPixelBudget() error {
	if !m.IsImage() {
		return nil
	}

	cfg, err := m.DecodeConfig()

	if err != nil {
		var headerCfg image.Config

		if headerCfg, err = m.headerConfig(); errors.Is(err, errNoHeaderReader) {
			return nil
		} else if err != nil {
			return fmt.Errorf("image size of %s could not be read", clean.Log(m.RootRelName()))
		}

		cfg = &headerCfg
	}

	if err = fs.ExceedsPixelBudget(cfg.Width, cfg.Height, 1); err != nil {
		return fmt.Errorf("%w in %s", err, clean.Log(m.RootRelName()))
	}

	return nil
}
