package photoprism

import (
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/env"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/proc"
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
// fs.MaxImagePixels, and an error if the header of a format headerConfig reads cannot be read or checkBmpImage
// fails, so that a file is refused before any decoder or converter reads its pixels.
func (m *MediaFile) CheckPixelBudget() error {
	if err := m.checkBmpImage(); err != nil {
		return err
	} else if !m.IsImage() {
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

// checkBmpImage returns an error if the content of a file is a BMP image fs.CheckBmpImage refuses, whatever its
// extension, since ImageMagick detects the format by content. RAW files and videos have their own converters.
func (m *MediaFile) checkBmpImage() error {
	if m.IsRaw() || m.IsVideo() {
		return nil
	}

	file, err := os.Open(m.FileName())

	if err != nil {
		return nil //nolint:nilerr // reported by the decoder or converter
	}

	defer file.Close()

	if err = fs.CheckBmpImage(file); err != nil {
		return fmt.Errorf("%w in %s", err, clean.Log(m.RootRelName()))
	}

	return nil
}

// heifUnknownDecodeBytes is the estimate admitted for heif-dec when the header of a file cannot be read: half of
// the address space it then runs with.
const heifUnknownDecodeBytes = int64(1 << 30)

// heifOOMGroup reports whether the kernel ends all processes of PhotoPrism's control group together when one of
// them runs out of memory, and whether that is known.
var heifOOMGroup = env.MemoryOOMGroup

// heifDecodeLimits returns the limits of the external converter that decodes a HEIC/HEIF or AVIF file estimated to
// need estimate bytes: twice the estimate as address space, at least 2 GiB, and at most twice the decode memory
// budget, as heif-dec maps about 1.5 times its estimate, or the budget itself if an out of memory kill would also
// end PhotoPrism.
func heifDecodeLimits(estimate int64) proc.Limits {
	ceiling := 2 * fs.DefaultDecodeBytes

	if fs.MaxDecodeBytes > 0 {
		budget := min(fs.MaxDecodeBytes, 1<<40)
		ceiling = 2 * budget

		if group, known := heifOOMGroup(); known && group {
			ceiling = budget
		}

		ceiling = max(ceiling, 2<<30)
	}

	return proc.Limits{AddressSpace: min(max(2*min(estimate, 1<<40), 2<<30), ceiling), OOMScoreAdj: proc.ConverterLimits.OOMScoreAdj}
}

// heifInfo returns what the header of a HEIC/HEIF or AVIF file declares about its images.
func (m *MediaFile) heifInfo() (fs.HeifInfo, error) {
	file, err := os.Open(m.FileName())

	if err != nil {
		return fs.HeifInfo{}, err
	}

	defer file.Close()

	stat, err := file.Stat()

	if err != nil {
		return fs.HeifInfo{}, err
	}

	return fs.HeifHeader(io.NewSectionReader(file, 0, stat.Size()))
}

// HeifExternalDecode reports whether a HEIC/HEIF or AVIF file uses an item coding that an external converter
// decodes rather than libvips, and the memory the converter is estimated to need for it. A file whose header
// cannot be read is left to the external converter as well.
func (m *MediaFile) HeifExternalDecode() (external bool, estimate int64) {
	if !m.IsHeic() && !m.IsAvif() {
		return false, 0
	}

	info, err := m.heifInfo()

	if err != nil {
		return true, heifUnknownDecodeBytes
	}

	return info.ExternalDecode(), info.ExternalDecodeBytes()
}

// heifDecodeCmd returns the conversion command for a heif-dec command that decodes the file to its last argument,
// with its limits, the estimate that is admitted within the decode memory budget, and the position of the primary
// image, whose file is used if heif-dec writes one per top-level image.
func (m *MediaFile) heifDecodeCmd(cmd *exec.Cmd) *ConvertCmd {
	info, err := m.heifInfo()
	limits, estimate := heifDecode(info)

	if err != nil {
		info, limits, estimate = fs.HeifInfo{}, heifDecodeLimits(heifUnknownDecodeBytes), heifUnknownDecodeBytes
	}
	c := NewConvertCmd(proc.Limit(cmd, limits)).WithDecodeEstimate(estimate)

	if len(cmd.Args) > 1 {
		c.HeifOutput, c.HeifIndex, c.HeifOutputs = cmd.Args[len(cmd.Args)-1], info.Index, info.Outputs
	}

	return c
}

// heifDecode returns the limits and the admitted decode estimate of heif-dec for a file, including HEVC and
// AV1 files, which heif-dec decodes when libvips failed.
func heifDecode(info fs.HeifInfo) (proc.Limits, int64) {
	estimate := info.DecodeBytes()
	return heifDecodeLimits(estimate), estimate
}

// heifExternal reports whether a HEIC/HEIF or AVIF file is decoded by an external converter.
func (m *MediaFile) heifExternal() bool {
	external, _ := m.HeifExternalDecode()
	return external
}
