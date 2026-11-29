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

	// Keeping decoded frames on the GPU skips FFmpeg's automatic rotation and container cropping,
	// so it is only used when the orientation is known and nothing needs to be cropped.
	format := encode.FormatNV12
	if opt.Orientation != encode.OrientationUnknown && opt.Crop.IsZero() {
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
