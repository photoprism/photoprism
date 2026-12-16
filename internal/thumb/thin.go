package thumb

import (
	"image"
	"math"

	"github.com/davidbyttow/govips/v2/vips"
)

// ThinFactor is how many times the area of a box an image scaled to cover it may have before only the part
// the box shows is scaled, so that a thin image is not enlarged far beyond what the box shows.
const ThinFactor = 64

// thinFill reports whether covering a width x height box enlarges a w x h image to more than ThinFactor times
// the area of the box, and returns the size of the part of the image the box shows. It compares exact products.
func thinFill(w, h, width, height int) (partWidth, partHeight int, thin bool) {
	if w <= 0 || h <= 0 || width <= 0 || height <= 0 {
		return w, h, false
	}

	srcW, srcH, boxW, boxH := int64(w), int64(h), int64(width), int64(height)

	// The box width sets the scale (width / w) where the image is relatively narrower than the box.
	if boxW*srcH >= boxH*srcW {
		if boxW <= srcW || boxW*srcH <= ThinFactor*boxH*srcW {
			return w, h, false
		}

		return w, int(min(srcH, max(1, (2*boxH*srcW+boxW)/(2*boxW)))), true
	}

	if boxH <= srcH || boxH*srcW <= ThinFactor*boxW*srcH {
		return w, h, false
	}

	return int(min(srcW, max(1, (2*boxW*srcH+boxH)/(2*boxH)))), h, true
}

// vipsFillThin crops a thin image to the part a width x height box shows before it is scaled to fill the box,
// with the origin of the part chosen by origin; other images are left unchanged. The orientation is applied
// first, so that the part is taken from the image as it is shown.
func vipsFillThin(img *vips.ImageRef, width, height int, origin func(w, h, partWidth, partHeight int) (left, top int)) error {
	w, h := img.Width(), img.Height()

	if o := img.Orientation(); o >= 5 && o <= 8 {
		w, h = h, w
	}

	if _, _, thin := thinFill(w, h, width, height); !thin {
		return nil
	} else if err := img.AutoRotate(); err != nil {
		return err
	}

	partWidth, partHeight, _ := thinFill(img.Width(), img.Height(), width, height)
	left, top := origin(img.Width(), img.Height(), partWidth, partHeight)

	return img.ExtractArea(left, top, partWidth, partHeight)
}

// fillThin returns the part of a thin image a width x height box shows, with its origin chosen by origin,
// or the image itself if covering the box does not enlarge it beyond ThinFactor.
func fillThin(img image.Image, width, height int, origin func(w, h, partWidth, partHeight int) (left, top int)) image.Image {
	bounds := img.Bounds()
	partWidth, partHeight, thin := thinFill(bounds.Dx(), bounds.Dy(), width, height)

	if !thin {
		return img
	}

	left, top := origin(bounds.Dx(), bounds.Dy(), partWidth, partHeight)
	at := bounds.Min.Add(image.Pt(left, top))

	return cropImage(img, image.Rectangle{Min: at, Max: at.Add(image.Pt(partWidth, partHeight))})
}

// thinOrigin returns the origin function for the part of a thin image that a crop option keeps.
func thinOrigin(crop vips.Interesting) func(w, h, partWidth, partHeight int) (int, int) {
	return func(w, h, partWidth, partHeight int) (int, int) {
		switch crop {
		case vips.InterestingLow:
			return 0, 0
		case vips.InterestingHigh:
			return w - partWidth, h - partHeight
		default:
			return (w - partWidth) / 2, (h - partHeight) / 2
		}
	}
}

// ThinCenterPart returns the centered part of img that a width x height crop of it, resized so that its short
// side is shortEdge, shows, if that resize enlarges img to more than ThinFactor times the area of the crop.
func ThinCenterPart(img image.Image, width, height, shortEdge int) (image.Image, bool) {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()

	if w <= 0 || h <= 0 || width <= 0 || height <= 0 || min(w, h) >= shortEdge {
		return img, false
	}

	scale := float64(shortEdge) / float64(min(w, h))

	if float64(w)*scale*float64(h)*scale <= float64(ThinFactor)*float64(width)*float64(height) {
		return img, false
	}

	partWidth := min(w, max(1, int(math.Round(float64(width)/scale))))
	partHeight := min(h, max(1, int(math.Round(float64(height)/scale))))
	at := bounds.Min.Add(image.Pt((w-partWidth)/2, (h-partHeight)/2))

	return cropImage(img, image.Rectangle{Min: at, Max: at.Add(image.Pt(partWidth, partHeight))}), true
}
