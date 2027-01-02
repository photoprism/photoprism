package encode

import (
	"strings"
	"sync/atomic"

	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media/video"
)

// InputFormats lists the demuxers FFmpeg may select for a source file whose format is not pinned,
// i.e. the containers, raw bitstreams and animated image formats of the supported file types.
var InputFormats = []string{
	"mov", "matroska", "avi", "mpegts", "mpeg", "mpegvideo", "asf", "flv", "ogg", "mxf", "dv",
	"h264", "hevc", "vvc", "evc", "obu", "ivf", "m4v", "mjpeg", "mpjpeg", "gif", "apng", "webp_pipe",
}

// inputWhitelist holds the "-format_whitelist" value set by SetInputExclude.
var inputWhitelist atomic.Pointer[string]

// SetInputExclude removes the demuxers with an excluded name from the "-format_whitelist" value, except
// for "mov", which also reads MP4 files, and the decoders of excluded codecs from "-codec_whitelist".
func SetInputExclude(exclude video.Formats) {
	formats := make([]string, 0, len(InputFormats))

	for _, name := range InputFormats {
		if name == "mov" || exclude.Allow(name) {
			formats = append(formats, name)
		}
	}

	list := strings.Join(formats, ",")
	inputWhitelist.Store(&list)
	setInputCodecExclude(exclude)
}

// InputFormatWhitelist returns the InputFormats that are not excluded as the value of the FFmpeg
// "-format_whitelist" option.
func InputFormatWhitelist() string {
	if list := inputWhitelist.Load(); list != nil {
		return *list
	}

	return strings.Join(InputFormats, ",")
}

// InputArgs returns the FFmpeg arguments that open the specified source file.
func InputArgs(fileName string) []string {
	return append(InputFormatArgs(fileName), "-i", fileName)
}

// InputFormatArgs returns the FFmpeg options that select the demuxer for the specified source file and exclude
// decoders, see InputCodecArgs. JPEG and Insta360 images are read as JPEG and Insta360 videos as MOV/MP4; other
// files are limited to InputFormats, and Motion JPEG files may also be read as a JPEG stream.
func InputFormatArgs(fileName string) []string {
	return append(inputDemuxerArgs(fileName), InputCodecArgs()...)
}

// inputDemuxerArgs returns the FFmpeg options that select the demuxer for the specified source file.
func inputDemuxerArgs(fileName string) []string {
	switch fs.FileType(fileName) {
	case fs.ImageJpeg, fs.ImageInsp:
		return []string{"-f", "jpeg_pipe"}
	case fs.VideoInsv, fs.VideoLrv:
		return []string{"-f", "mov"}
	case fs.VideoMjpeg:
		return []string{"-format_whitelist", InputFormatWhitelist() + ",jpeg_pipe"}
	default:
		return []string{"-format_whitelist", InputFormatWhitelist()}
	}
}
