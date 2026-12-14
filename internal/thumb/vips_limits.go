package thumb

import (
	"bytes"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"os"
	"strings"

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

// vipsLoadFile loads an image file with libvips after vipsCheckHeader and vipsCheckPixels, and calls admit, if
// set, with its decode estimate (vipsRandomBytes). A large PNG or TIFF file is loaded from the file rather than
// from a copy in memory (vipsFileSource), its header first, so that the checks and admission precede its decode.
func vipsLoadFile(fileName string, params *vips.ImportParams, logName string, admit vipsAdmitFunc) (*vips.ImageRef, func(), error) {
	file, err := os.Open(fileName) //nolint:gosec // callers pass media and thumbnail files they selected
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()

	if vipsFileSource(file) {
		if img, release, srcErr := vipsLoadFileSource(file, params, logName, admit); !errors.Is(srcErr, errVipsFileSource) {
			return img, release, srcErr
		} else if _, err = file.Seek(0, io.SeekStart); err != nil {
			return nil, nil, fmt.Errorf("thumb: failed to read %s (%w)", logName, err)
		}
	}

	data, err := readOpenFile(file)
	if err != nil {
		return nil, nil, err
	} else if err = vipsCheckHeader(bytes.NewReader(data), logName); err != nil {
		return nil, nil, err
	}

	img, err := vipsLoadFromBuffer(data, params)
	if err != nil {
		return nil, nil, err
	}

	release, err := vipsCheckAdmit(img, logName, admit)
	if err != nil {
		img.Close()
		return nil, nil, err
	}

	return img, release, nil
}

// readOpenFile reads an open file from its start, allocating its size at once as os.ReadFile does.
func readOpenFile(file *os.File) ([]byte, error) {
	var size int64

	if info, err := file.Stat(); err == nil && info.Mode().IsRegular() {
		size = info.Size()
	}

	buf := bytes.NewBuffer(make([]byte, 0, size+bytes.MinRead))

	if _, err := buf.ReadFrom(file); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

// errVipsFileSource reports that libvips did not read a file with the PNG or TIFF loader, so it is loaded from memory.
var errVipsFileSource = errors.New("thumb: not loaded from file")

// vipsLoadFileSource loads an image with random access from an open file after its header, loaded first with the
// same parameters and sequential access, passed vipsCheckPixels and admit, if the file is unchanged meanwhile
// (vipsFileUnchanged); the image is decoded while it loads and keeps no reference to the file. It returns
// errVipsFileSource for a file the PNG and TIFF loaders do not read.
func vipsLoadFileSource(file *os.File, params *vips.ImportParams, logName string, admit vipsAdmitFunc) (*vips.ImageRef, func(), error) {
	sequential, random := *params, *params
	sequential.Access.Set(vips.AccessSequential)
	random.Access.Set(vips.AccessRandom)

	before, err := file.Stat()
	if err != nil {
		return nil, nil, errVipsFileSource
	}

	probe, err := vipsLoadReader(file, &sequential)
	if err != nil {
		return nil, nil, errVipsFileSource
	} else if loader := probe.GetString("vips-loader"); !strings.HasPrefix(loader, "pngload") && !strings.HasPrefix(loader, "tiffload") {
		probe.Close()
		return nil, nil, errVipsFileSource
	}

	checked := vipsHeaderOf(probe)
	release, err := vipsCheckAdmit(probe, logName, admit)
	probe.Close()

	if err != nil {
		return nil, nil, err
	} else if !vipsFileUnchanged(file, before) {
		release()
		return nil, nil, fmt.Errorf("thumb: %s changed while it was read", logName)
	} else if _, err = file.Seek(0, io.SeekStart); err != nil {
		release()
		return nil, nil, fmt.Errorf("thumb: failed to read %s (%w)", logName, err)
	}

	img, err := vipsLoadReader(file, &random)

	if err != nil {
		release()
		return nil, nil, err
	} else if vipsHeaderOf(img) != checked {
		img.Close()
		release()
		return nil, nil, fmt.Errorf("thumb: %s changed while it was read", logName)
	}

	return img, release, nil
}

// vipsFileUnchanged reports whether an open file still has the size, modification time and, where the file system
// reports it, change time it had before.
func vipsFileUnchanged(file *os.File, before os.FileInfo) bool {
	after, err := file.Stat()

	if err != nil || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return false
	}

	changedBefore, ok := fs.ChangeTime(before)
	changedAfter, _ := fs.ChangeTime(after)

	return !ok || changedAfter.Equal(changedBefore)
}

// vipsCheckAdmit checks the resolution of a loaded image and calls admit, if set, with its decode estimate,
// returning the function that releases the admission.
func vipsCheckAdmit(img *vips.ImageRef, logName string, admit vipsAdmitFunc) (func(), error) {
	if err := vipsCheckPixels(img, logName); err != nil {
		return nil, err
	} else if admit == nil {
		return func() {}, nil
	}

	return admit(vipsRandomBytes(img), logName)
}

// vipsFileSourceMinBytes is the size from which a PNG or TIFF file is loaded from the file rather than from a copy
// in memory; smaller files cost less to copy than libvips spends decoding them while they load.
var vipsFileSourceMinBytes int64 = 64 << 20

// vipsFileSource reports whether a regular file of at least vipsFileSourceMinBytes is loaded from the file.
func vipsFileSource(file *os.File) bool {
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() < vipsFileSourceMinBytes {
		return false
	}

	return vipsFileSignature(file)
}

// vipsFileSignature reports whether a file starts with the signature of a PNG or TIFF image, which libvips
// loads from the file with the same loader it uses for a copy of the file in memory.
func vipsFileSignature(file *os.File) bool {
	head := make([]byte, 8)

	if n, _ := file.ReadAt(head, 0); n < len(head) {
		return false
	}

	return fs.IsPNGHeader(head) || fs.IsTIFFHeader(head)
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
