package thumb

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/davidbyttow/govips/v2/vips"
)

// vipsShrinkOnLoad lists the loaders that shrink the main image while loading it.
var vipsShrinkOnLoad = []string{"jpegload", "webpload"}

// vipsLoadReader loads an image from a reader, overridden only in tests.
var vipsLoadReader = vips.LoadImageFromReader

// vipsSequentialImportParams returns VipsImportParams with sequential access, so an image is read with
// its header first and its pixels once, in order.
func vipsSequentialImportParams() *vips.ImportParams {
	params := VipsImportParams()
	params.Access.Set(vips.AccessSequential)
	return params
}

// vipsReloadShrunk loads a JPEG or WebP image again from the start of the file it was read from, shrunk by
// shrink while loading, and returns it in place of img, which it closes, if the headers match; on an error
// it returns no image. Other images, and a shrink of 1, return img as it is.
func vipsReloadShrunk(file *os.File, img *vips.ImageRef, shrink int, logName string) (*vips.ImageRef, error) {
	if !vipsShrinkable(img, shrink) {
		return img, nil
	}

	checked := vipsHeaderOf(img)
	img.Close()

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("thumb: failed to read %s (%w)", logName, err)
	} else if !vipsShrinkSignature(file) {
		return nil, fmt.Errorf("thumb: %s changed while it was read", logName)
	}

	params := vipsSequentialImportParams()
	params.JpegShrinkFactor.Set(shrink)
	params.WebpScaleFactor.Set(1 / float64(shrink))

	shrunk, err := vipsLoadReader(file, params)

	if err != nil {
		return nil, err
	} else if !vipsShrunkHeader(checked, shrunk, shrink) {
		shrunk.Close()
		return nil, fmt.Errorf("thumb: %s changed while it was read", logName)
	}

	return shrunk, nil
}

// vipsLoadShrunk loads a JPEG or WebP file sequentially, shrunk while loading, where a width x height box is
// at least four times smaller (vipsLoadShrink), and returns a function that closes it. It returns no image
// for other files, including those without a JPEG or WebP signature, so that they are loaded as before.
func vipsLoadShrunk(imageName, logName string, width, height int) (*vips.ImageRef, func(), error) {
	file, err := os.Open(imageName) //nolint:gosec // callers pass media and thumbnail files they selected
	if err != nil {
		return nil, nil, err
	} else if !vipsShrinkSignature(file) {
		_ = file.Close()
		return nil, nil, nil
	}

	img, err := vipsLoadReader(file, vipsSequentialImportParams())

	if err != nil {
		// The file is left to the loader that reads it whole, which reports the error.
		_ = file.Close()
		return nil, nil, nil //nolint:nilerr // see above
	} else if err = vipsCheckPixels(img, logName); err != nil {
		img.Close()
		_ = file.Close()
		return nil, nil, err
	}

	shrink := vipsLoadShrink(img.Width(), img.PageHeight(), width, height)

	if !vipsShrinkable(img, shrink) {
		img.Close()
		_ = file.Close()
		return nil, nil, nil
	}

	if img, err = vipsReloadShrunk(file, img, shrink, logName); err != nil {
		_ = file.Close()
		return nil, nil, err
	}

	return img, func() { img.Close(); _ = file.Close() }, nil
}

// vipsShrinkSignature reports whether a file starts with the signature of a JPEG or WebP image, the only
// formats it is loaded from as a stream to be shrunk.
func vipsShrinkSignature(file *os.File) bool {
	head := make([]byte, 12)

	if n, _ := file.ReadAt(head, 0); n < len(head) {
		return false
	}

	return bytes.HasPrefix(head, []byte{0xFF, 0xD8, 0xFF}) ||
		bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:], []byte("WEBP"))
}

// vipsShrinkable reports whether a loaded image is shrunk by a factor of shrink when it is loaded again.
func vipsShrinkable(img *vips.ImageRef, shrink int) bool {
	return shrink > 1 && vipsShrinksOnLoad(img.GetString("vips-loader"))
}

// vipsShrinksOnLoad reports whether the named libvips loader can shrink an image while loading it.
func vipsShrinksOnLoad(loader string) bool {
	return slices.ContainsFunc(vipsShrinkOnLoad, func(prefix string) bool { return strings.HasPrefix(loader, prefix) })
}

// vipsIntField returns an integer field of the image header, or 0 if it is not set, without recording
// a libvips error for a missing field.
func vipsIntField(img *vips.ImageRef, name string) int {
	if !slices.Contains(img.GetFields(), name) {
		return 0
	}

	return img.GetInt(name)
}

// vipsLoadShrink returns the factor of 1, 2, 4 or 8 by which an image is shrunk while loading, leaving at
// least a factor of 2 for the final resize to fit the box, as the libvips thumbnail operation does.
func vipsLoadShrink(srcWidth, srcHeight, width, height int) int {
	if width <= 0 || height <= 0 {
		return 1
	}

	factor := max(float64(srcWidth)/float64(width), float64(srcHeight)/float64(height))

	for _, shrink := range []int{8, 4, 2} {
		if factor >= float64(2*shrink) {
			return shrink
		}
	}

	return 1
}

// vipsHeader holds the header values of an image that a shrunk load of it is checked against.
type vipsHeader struct {
	loader                string
	width, height, bands  int
	format                vips.BandFormat
	multiscan, interlaced int
}

// vipsHeaderOf returns the header values of a loaded image.
func vipsHeaderOf(img *vips.ImageRef) vipsHeader {
	return vipsHeader{
		loader:     img.GetString("vips-loader"),
		width:      img.Width(),
		height:     img.PageHeight(),
		bands:      img.Bands(),
		format:     img.BandFormat(),
		multiscan:  vipsIntField(img, "jpeg-multiscan"),
		interlaced: vipsIntField(img, "interlaced"),
	}
}

// vipsShrunkHeader reports whether an image loaded with a shrink factor has the checked header.
func vipsShrunkHeader(checked vipsHeader, shrunk *vips.ImageRef, shrink int) bool {
	got := vipsHeaderOf(shrunk)

	// Scaled sizes are rounded up by libjpeg and to the nearest pixel by libwebp.
	near := func(size, scaled int) bool {
		return scaled >= size/shrink && scaled <= (size+shrink-1)/shrink
	}

	return got.loader == checked.loader && got.bands == checked.bands && got.format == checked.format &&
		got.multiscan == checked.multiscan && got.interlaced == checked.interlaced &&
		near(checked.width, got.width) && near(checked.height, got.height)
}
