package meta

import (
	"strconv"
	"strings"

	"github.com/photoprism/photoprism/pkg/media/video"
)

// Common codec labels encountered in metadata.
const (
	CodecUnknown = ""
	CodecJpeg    = "jpeg"
	CodecHeic    = "heic"
	CodecXMP     = "xmp"
)

// maxFrameRate is the highest video frame rate accepted from metadata.
const maxFrameRate = 1000

// FrameRate parses a video frame rate from a single number or a two-part
// fraction separated by whitespace or a slash, returning 0 if invalid or implausible.
func FrameRate(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}

	var numStr, denStr string
	var hasDen bool

	if n, d, ok := strings.Cut(s, "/"); ok {
		numStr, denStr, hasDen = strings.TrimSpace(n), strings.TrimSpace(d), true
	} else if parts := strings.Fields(s); len(parts) == 2 {
		numStr, denStr, hasDen = parts[0], parts[1], true
	} else if len(parts) == 1 {
		numStr = parts[0]
	} else {
		return 0
	}

	fps, err := strconv.ParseFloat(numStr, 64)
	if err != nil || !isFinite(fps) || fps <= 0 {
		return 0
	}

	if hasDen {
		den, err := strconv.ParseFloat(denStr, 64)
		if err != nil || !isFinite(den) || den <= 0 {
			return 0
		}
		fps /= den
	}

	if !isFinite(fps) || fps <= 0 || fps > maxFrameRate {
		return 0
	}

	return fps
}

// CodecAvc returns true if the video codec is AVC.
func (data Data) CodecAvc() bool {
	switch data.Codec {
	case video.CodecAvc1, video.CodecAvc2, video.CodecAvc3, video.CodecAvc4:
		return true
	default:
		return false
	}
}
