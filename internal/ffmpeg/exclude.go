package ffmpeg

import (
	"sync/atomic"

	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media/video"
)

// excludePtr atomically holds the active FFmpeg exclude list so updates
// from Config.Propagate do not tear concurrent reads on workers and CLI
// commands.
var excludePtr atomic.Pointer[video.Formats]

// defaultExclude lists the container and codec formats that FFmpeg should not process by default.
var defaultExclude = []string{
	video.CodecMagicYUV, video.CodecVFW, fs.VideoASF.String(), fs.VideoWMV.String(),
	video.CodecCineForm, video.CodecRASC, video.CodecAPAC, video.CodecCook,
}

// DefaultExclude is the comma-separated list of container and codec formats
// that should not be processed by FFmpeg by default.
var DefaultExclude string

func init() {
	f := video.NewFormats(defaultExclude...)
	SetExclude(f)
	DefaultExclude = f.String()
}

// Exclude returns the current FFmpeg exclude list. The returned map must not
// be mutated; publish a new list via SetExclude instead.
func Exclude() video.Formats {
	return *excludePtr.Load()
}

// SetExclude replaces the active FFmpeg exclude list and updates the input
// formats and decoders FFmpeg may select. The caller must not mutate f after the call.
func SetExclude(f video.Formats) {
	excludePtr.Store(&f)
	encode.SetInputExclude(f)
}
