package thumb

import (
	"slices"

	"github.com/photoprism/photoprism/pkg/fs"
)

// ResampleOption enumerates thumbnail resampling strategies.
const (
	ResampleFillCenter ResampleOption = iota
	ResampleFillTopLeft
	ResampleFillBottomRight
	ResampleFit
	ResampleResize
	ResampleNearestNeighbor
	ResampleDefault
	ResamplePng
	ResampleStripICC
	ResampleWebp
	ResampleFillFocus
)

// ResampleMethods maps resample options to their string identifiers.
var ResampleMethods = map[ResampleOption]string{
	ResampleFillCenter:      "center",
	ResampleFillTopLeft:     "left",
	ResampleFillBottomRight: "right",
	ResampleFillFocus:       "focus",
	ResampleFit:             "fit",
	ResampleResize:          "resize",
}

// ResampleOption represents a thumbnail rendering option.
type ResampleOption int

// Options represents a list of thumbnail rendering options.
type Options []ResampleOption

// Contains checks if the specified option is set.
func (o Options) Contains(option ResampleOption) bool {
	return slices.Contains(o, option)
}

// ResampleOptions extracts filter, format, and method from resample options.
func ResampleOptions(opts ...ResampleOption) (method ResampleOption, filter ResampleFilter, format fs.Type) {
	method = ResampleFit
	filter = Filter
	format = fs.ImageJpeg

	for _, option := range opts {
		switch option {
		case ResamplePng:
			format = fs.ImagePng
		case ResampleWebp:
			format = fs.ImageWebp
		case ResampleNearestNeighbor:
			filter = ResampleNearest
		case ResampleDefault:
			filter = Filter
		case ResampleFillTopLeft:
			method = ResampleFillTopLeft
		case ResampleFillCenter:
			method = ResampleFillCenter
		case ResampleFillBottomRight:
			method = ResampleFillBottomRight
		case ResampleFillFocus:
			method = ResampleFillFocus
		case ResampleFit:
			method = ResampleFit
		case ResampleResize:
			method = ResampleResize
		}
	}

	return method, filter, format
}
