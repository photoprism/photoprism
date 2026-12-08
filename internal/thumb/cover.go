package thumb

import (
	"errors"
	"image"
)

// Cover thumbnail proportions.
const (
	CoverRatio = 3    // CoverRatio is the width of a cover thumbnail divided by its height.
	CoverWidth = 1500 // CoverWidth is the maximum width of a cover thumbnail.
)

// CoverSize returns the cover size for a picture of w x h pixels: its largest centered region with the cover ratio,
// reduced to at most CoverWidth and MaxSize, so it is never larger than the picture. It is the zero Size if w or h
// is not positive.
func CoverSize(w, h int) Size {
	if w <= 0 || h <= 0 {
		return Size{}
	}

	cw, ch := w, w/CoverRatio

	if w >= h*CoverRatio {
		cw, ch = h*CoverRatio, h
	}

	if limit := min(CoverWidth, MaxSize()); cw > limit {
		cw, ch = limit, limit/CoverRatio
	}

	size := SizeCover
	size.Width, size.Height = max(cw, 1), max(ch, 1)

	return size
}

// CoverSource returns the smallest cached fit thumbnail whose actual dimensions cover the size, with ok true,
// or else the largest cached fit thumbnail with ok false. The name is empty if no fit thumbnail is cached.
func CoverSource(hash, thumbPath string, size Size) (fileName string, bounds image.Rectangle, ok bool) {
	for i := len(FitSizes) - 1; i >= 0; i-- {
		name, err := FitSizes[i].ResolvedName(hash, thumbPath)

		if err != nil {
			continue
		}

		info, err := FileInfo(name)

		if err != nil || info.Width <= 0 || info.Height <= 0 {
			continue
		}

		r := image.Rect(0, 0, info.Width, info.Height)

		if size.Width > 0 && info.Width >= size.Width && info.Height >= size.Height {
			return name, r, true
		} else if r.Dx()*r.Dy() > bounds.Dx()*bounds.Dy() {
			fileName, bounds = name, r
		}
	}

	return fileName, bounds, false
}

// CoverFromFile returns the cover thumbnail of the original with the stored dimensions w x h. A missing one is
// rendered from the smallest cached fit thumbnail that covers it, from the original if fromOriginal is true, or
// else in the size the largest cached fit thumbnail allows. Without render, only the file it would render is looked up.
func CoverFromFile(originalName, hash, thumbPath string, w, h, orientation int, fromOriginal, render bool) (string, error) {
	size := CoverSize(w, h)

	if size.Width > 0 {
		if fileName, err := size.FromCache(originalName, hash, thumbPath); !errors.Is(err, ErrNotCached) {
			return fileName, err
		}
	}

	srcName, srcBounds, ok := CoverSource(hash, thumbPath, size)
	srcOrientation := OrientationNormal

	switch {
	case ok:
	case fromOriginal && size.Width > 0:
		if b, err := orientedBounds(originalName, orientation); err == nil && !b.Empty() && (b.Dx() < size.Width || b.Dy() < size.Height) {
			size = CoverSize(b.Dx(), b.Dy())
		}

		srcName, srcOrientation = originalName, orientation
	case srcName != "":
		size = CoverSize(srcBounds.Dx(), srcBounds.Dy())
	default:
		return "", ErrNotCached
	}

	if !render {
		return size.FromCache(originalName, hash, thumbPath)
	}

	return FromFile(srcName, hash, thumbPath, size.Width, size.Height, srcOrientation, size.Options...)
}

// orientedBounds returns the dimensions of an image file as displayed, from its header and the orientation.
func orientedBounds(fileName string, orientation int) (image.Rectangle, error) {
	info, err := FileInfo(fileName)

	if err != nil {
		return image.Rectangle{}, err
	} else if orientation >= OrientationTranspose && orientation <= OrientationRotate90 {
		return image.Rect(0, 0, info.Height, info.Width), nil
	}

	return image.Rect(0, 0, info.Width, info.Height), nil
}
