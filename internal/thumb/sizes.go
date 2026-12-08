package thumb

import (
	"slices"
)

// MaxSize returns the max supported size in pixels.
func MaxSize() int {
	if SizeCached > SizeOnDemand {
		return SizeCached
	}

	return SizeOnDemand
}

// MaxRenderSize returns the largest size in pixels that may be rendered at all, which the face
// crop source can exceed the delivered sizes by: it is generated once per indexed file, while
// SizeOnDemand prices a page rendering hundreds of thumbnails at once. What clients are offered
// and what a request may render for delivery follow MaxSize instead.
func MaxRenderSize() int {
	if SizeFace > MaxSize() {
		return SizeFace
	}

	return MaxSize()
}

// InvalidSize tests if the size in pixels is invalid.
func InvalidSize(size int) bool {
	return size < 0 || size > MaxRenderSize()
}

// SizeList represents a list of sizes.
type SizeList []Size

// SizeMap maps size names to sizes.
type SizeMap map[Name]Size

// All returns a slice containing all sizes.
func (m SizeMap) All() SizeList {
	result := make(SizeList, 0, len(m))

	for _, s := range m {
		result = append(result, s)
	}

	slices.SortStableFunc(result, func(a, b Size) int {
		switch {
		case a.Width < b.Width:
			return -1
		case a.Width > b.Width:
			return 1
		default:
			return 0
		}
	})

	return result
}

// Size presets used throughout the application.
var (
	SizeColors   = Size{Colors, Fit720, "Color Detection", 3, 3, false, false, false, true, Options{ResampleResize, ResampleNearestNeighbor, ResamplePng, ResampleStripICC}}
	SizeTile50   = Size{Tile50, Fit720, "List View", 50, 50, false, false, false, true, Options{ResampleFillCenter, ResampleDefault}}
	SizeTile100  = Size{Tile100, Fit720, "Places View", 100, 100, false, false, false, true, Options{ResampleFillCenter, ResampleDefault}}
	SizeTile224  = Size{Tile224, Fit720, "AI, Mosaic View", 224, 224, false, false, false, true, Options{ResampleFillCenter, ResampleDefault}}
	SizeLeft224  = Size{Left224, Fit720, "AI", 224, 224, false, false, false, false, Options{ResampleFillTopLeft, ResampleDefault}}
	SizeRight224 = Size{Right224, Fit720, "AI", 224, 224, false, false, false, false, Options{ResampleFillBottomRight, ResampleDefault}}
	SizeTile384  = Size{Tile384, Fit720, "AI", 384, 384, false, false, true, false, Options{ResampleFillCenter, ResampleDefault}}
	SizeLeft384  = Size{Left384, Fit720, "AI", 384, 384, false, false, true, false, Options{ResampleFillTopLeft, ResampleDefault}}
	SizeRight384 = Size{Right384, Fit720, "AI", 384, 384, false, false, true, false, Options{ResampleFillBottomRight, ResampleDefault}}
	SizeFit720   = Size{Fit720, "", "SD TV, Mobile", 720, 720, true, true, false, true, Options{ResampleFit, ResampleDefault}}
	SizeTile480  = Size{Tile480, Fit1920, "AI", 480, 480, false, false, true, false, Options{ResampleFillCenter, ResampleDefault}}
	SizeLeft480  = Size{Left480, Fit1920, "AI", 480, 480, false, false, true, false, Options{ResampleFillTopLeft, ResampleDefault}}
	SizeRight480 = Size{Right480, Fit1920, "AI", 480, 480, false, false, true, false, Options{ResampleFillBottomRight, ResampleDefault}}
	SizeTile500  = Size{Tile500, Fit1920, "Cards View", 500, 500, false, false, false, true, Options{ResampleFillCenter, ResampleDefault}}
	SizeTile1080 = Size{Tile1080, Fit1920, "Instagram", 1080, 1080, false, false, true, false, Options{ResampleFillCenter, ResampleDefault}}
	SizeFit1280  = Size{Fit1280, Fit1920, "HD TV, SXGA", 1280, 1024, true, true, false, false, Options{ResampleFit, ResampleDefault}}
	SizeFit1600  = Size{Fit1600, Fit1920, "Social Media", 1600, 900, false, true, true, false, Options{ResampleFit, ResampleDefault}}
	SizeFit1920  = Size{Fit1920, "", "Full HD", 1920, 1200, true, true, false, false, Options{ResampleFit, ResampleDefault}}
	SizeFit2048  = Size{Fit2048, Fit4096, "DCI 2K, Tablets", 2048, 2048, false, true, true, false, Options{ResampleFit, ResampleDefault}}
	SizeFit2560  = Size{Fit2560, Fit4096, "Quad HD", 2560, 1600, true, true, false, false, Options{ResampleFit, ResampleDefault}}
	SizeFit3840  = Size{Fit3840, Fit4096, "4K Ultra HD", 3840, 2400, false, true, true, false, Options{ResampleFit, ResampleDefault}}
	SizeFit4096  = Size{Fit4096, "", "DCI 4K, Retina 4K", 4096, 4096, true, true, false, false, Options{ResampleFit, ResampleDefault}}
	SizeFit5120  = Size{Fit5120, "", "Retina 5K", 5120, 5120, true, true, false, false, Options{ResampleFit, ResampleDefault}}
	SizeFit7680  = Size{Fit7680, Fit15360, "8K Ultra HD 2", 7680, 4320, true, true, false, false, Options{ResampleFit, ResampleDefault}}
	SizeFit15360 = Size{Fit15360, "", "16K UHD", 15360, 8640, true, true, false, false, Options{ResampleFit, ResampleDefault}}
	SizeCover    = Size{Cover, "", "Album Header", CoverWidth, CoverWidth / CoverRatio, false, false, true, false, Options{ResampleFillCenter, ResampleDefault, ResampleWebp}}
)

// Sizes contains the properties of all thumbnail sizes.
var Sizes = SizeMap{
	Colors:   SizeColors,
	Tile50:   SizeTile50,
	Tile100:  SizeTile100,
	Tile224:  SizeTile224,
	Left224:  SizeLeft224,
	Right224: SizeRight224,
	Tile384:  SizeTile384,
	Left384:  SizeLeft384,
	Right384: SizeRight384,
	Tile480:  SizeTile480,
	Left480:  SizeLeft480,
	Right480: SizeRight480,
	Fit720:   SizeFit720,
	Tile500:  SizeTile500,
	Tile1080: SizeTile1080, // Optional
	Fit1280:  SizeFit1280,
	Fit1600:  SizeFit1600, // Optional
	Fit1920:  SizeFit1920,
	Fit2048:  SizeFit2048, // Deprecated in favor of Fit1920
	Fit2560:  SizeFit2560,
	Fit3840:  SizeFit3840, // Deprecated in favor of Fit4096
	Fit4096:  SizeFit4096,
	Fit5120:  SizeFit5120,
	Fit7680:  SizeFit7680,
	Fit15360: SizeFit15360, // On-demand only by default; for 8K+ 360° media.
	Cover:    SizeCover,    // On request only, see CoverFromFile.
}

// All contains all thumbnail sizes sorted by width.
var All = Sizes.All()

// ParseSize returns a Size by name or the zero value if unknown.
func ParseSize(s string) Size {
	return Sizes[Name(s)]
}
