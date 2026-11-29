package intel

import (
	"os/exec"

	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
)

// TranscodeToAvcCmd returns the FFmpeg command for hardware-accelerated transcoding to MPEG-4 AVC.
func TranscodeToAvcCmd(srcName, destName string, opt encode.Options) *exec.Cmd {
	// ffmpeg -hide_banner -h encoder=h264_qsv
	args := []string{
		"-hide_banner",
		"-y",
		"-strict", "-2",
		"-hwaccel", "qsv",
	}

	if opt.Device != "" {
		args = append(args, "-hwaccel_device", opt.Device)
	}

	args = append(args, "-hwaccel_output_format", "qsv")

	// FFmpeg does not rotate frames that stay on the GPU, so the video filter applies the known
	// orientation instead, and automatic rotation stays disabled so it cannot be applied twice.
	if opt.Orientation != encode.OrientationUnknown {
		args = append(args, "-noautorotate")
	}

	args = append(args, encode.InputArgs(srcName)...)

	args = append(args,
		"-c:a", "aac",
		"-vf", opt.VideoFilter(encode.FormatQSV),
		"-c:v", opt.Encoder.String(),
		"-map", opt.MapVideo,
		"-map", opt.MapAudio,
		"-ignore_unknown",
		"-preset", Preset(opt.Preset),
		"-global_quality", opt.GlobalQuality(),
		"-f", "mp4",
		"-movflags", opt.MovFlags,
		"-map_metadata", opt.MapMetadata,
		destName,
	)

	// #nosec G204 -- command arguments are built from validated options and paths.
	return exec.Command(opt.Bin, args...)
}
