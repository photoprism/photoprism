package vaapi

import (
	"os/exec"

	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
)

// TranscodeToAvcCmd returns the FFmpeg command for hardware-accelerated transcoding to MPEG-4 AVC.
func TranscodeToAvcCmd(srcName, destName string, opt encode.Options) *exec.Cmd {
	// FFmpeg 8 no longer derives a filter device from "-hwaccel vaapi" alone, so the
	// "hwupload" filter needs a named VAAPI device that both decoding ("-hwaccel_device")
	// and filtering ("-filter_hw_device") reference. Without a configured device path,
	// FFmpeg auto-detects the default render node.
	initDevice := "vaapi=va"
	if opt.Device != "" {
		initDevice = "vaapi=va:" + opt.Device
	}

	args := []string{
		"-hide_banner",
		"-y",
		"-strict", "-2",
		"-init_hw_device", initDevice,
		"-hwaccel", "vaapi",
		"-hwaccel_device", "va",
	}

	format := encode.FormatNV12
	if gpuFrames(opt) {
		format = encode.FormatVAAPI
		args = append(args, "-hwaccel_output_format", "vaapi", "-filter_hw_device", "va", "-noautorotate")
	} else {
		args = append(args, "-filter_hw_device", "va")
	}

	args = append(args, encode.InputArgs(srcName)...)

	args = append(args,
		"-c:a", "aac",
		"-vf", opt.VideoFilter(format),
		"-c:v", opt.Encoder.String(),
		"-map", opt.MapVideo,
		"-map", opt.MapAudio,
		"-ignore_unknown",
		"-qp", opt.VaapiQuality(),
		"-f", "mp4",
		"-movflags", opt.MovFlags,
		"-map_metadata", opt.MapMetadata,
		destName,
	)

	// #nosec G204 -- command arguments are built from validated options and paths.
	return exec.Command(opt.Bin, args...)
}

// gpuFrames reports whether decoded frames can stay on the GPU, which skips FFmpeg's automatic rotation and
// container cropping, so the orientation must be known and there must be no container cropping. Hardware frames
// only drop bitstream cropping at the bottom and right, and some drivers ignore it when they rotate a frame, so
// rotated frames also need a bitstream cropping that is known to be empty.
func gpuFrames(opt encode.Options) bool {
	switch {
	case opt.Orientation == encode.OrientationUnknown || !opt.Crop.IsZero():
		return false
	case opt.CodecCrop == nil:
		return opt.Orientation == encode.OrientationNormal
	case opt.CodecCrop.Top > 0 || opt.CodecCrop.Left > 0:
		return false
	case opt.Orientation != encode.OrientationNormal && !opt.CodecCrop.IsZero():
		return false
	default:
		return true
	}
}
