package encode

import (
	"math"
)

// Exif orientation values that hardware filter paths can reproduce, see https://exiftool.org/TagNames/EXIF.html.
const (
	OrientationUnknown    = 0
	OrientationNormal     = 1
	OrientationFlipH      = 2
	OrientationRotate180  = 3
	OrientationFlipV      = 4
	OrientationTranspose  = 5
	OrientationRotate90   = 6
	OrientationTransverse = 7
	OrientationRotate270  = 8
)

// Crop specifies the number of pixels to remove from each edge of the decoded frames, e.g. for the clean
// aperture of a QuickTime file, which FFmpeg only applies automatically to frames in system memory.
type Crop struct {
	Top    int
	Bottom int
	Left   int
	Right  int
}

// IsZero reports whether no pixels are cropped.
func (c Crop) IsZero() bool {
	return c.Top <= 0 && c.Bottom <= 0 && c.Left <= 0 && c.Right <= 0
}

// TransposeDir returns the direction value (0-6) of the FFmpeg "transpose" and "transpose_vaapi" filters
// that displays frames with the given Exif orientation upright, or -1 if no transposition applies.
func TransposeDir(orientation int) int {
	switch orientation {
	case OrientationTranspose:
		return 0 // Rotate 90 degrees counterclockwise and flip vertically.
	case OrientationRotate90:
		return 1 // Rotate 90 degrees clockwise.
	case OrientationRotate270:
		return 2 // Rotate 90 degrees counterclockwise.
	case OrientationTransverse:
		return 3 // Rotate 90 degrees clockwise and flip vertically.
	case OrientationRotate180:
		return 4 // Rotate by half a turn.
	case OrientationFlipH:
		return 5 // Flip horizontally.
	case OrientationFlipV:
		return 6 // Flip vertically.
	default:
		return -1
	}
}

// QsvTransposeDir returns the "vpp_qsv" transpose value for the given Exif orientation, or -1 if no
// transposition applies. Its values 0 and 3 flip horizontally instead of vertically, so they are swapped.
func QsvTransposeDir(orientation int) int {
	switch orientation {
	case OrientationTranspose:
		return 3
	case OrientationTransverse:
		return 0
	default:
		return TransposeDir(orientation)
	}
}

// DisplayMatrixOrientation returns the Exif orientation that matches the transformation FFmpeg applies
// to automatically rotate frames with the given 3x3 display matrix, or OrientationUnknown if it cannot
// be expressed as one, e.g. for angles that are not a multiple of 90 degrees.
func DisplayMatrixOrientation(m [9]int32) int {
	// Mirrors get_rotation() in fftools/cmdutils.c and the filter selection in fftools/ffmpeg_filter.c, so a hardware
	// filter path produces the same frames as the automatic rotation of the software path.
	sx := math.Hypot(float64(m[0]), float64(m[3]))
	sy := math.Hypot(float64(m[1]), float64(m[4]))

	if sx == 0 || sy == 0 {
		return OrientationUnknown
	}

	theta := math.Round(math.Atan2(float64(m[1])/sy, float64(m[0])/sx) * 180 / math.Pi)
	theta -= 360 * math.Floor(theta/360+0.9/360)

	switch {
	case math.Abs(theta-90) < 1:
		if m[3] > 0 {
			return OrientationTranspose
		}
		return OrientationRotate90
	case math.Abs(theta-180) < 1:
		switch {
		case m[0] < 0 && m[4] < 0:
			return OrientationRotate180
		case m[0] < 0:
			return OrientationFlipH
		case m[4] < 0:
			return OrientationFlipV
		default:
			return OrientationNormal
		}
	case math.Abs(theta-270) < 1:
		if m[3] < 0 {
			return OrientationTransverse
		}
		return OrientationRotate270
	case math.Abs(theta) < 1:
		if m[4] < 0 {
			return OrientationFlipV
		}
		return OrientationNormal
	default:
		return OrientationUnknown
	}
}
