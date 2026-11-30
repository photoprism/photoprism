package vaapi

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
)

func TestVaapi_TranscodeToAvcCmd_WithDevice(t *testing.T) {
	opt := encode.NewVideoOptions("/usr/bin/ffmpeg", encode.VaapiAvc, 1500, encode.DefaultQuality, encode.PresetFast, "/dev/dri/renderD128", "0:v:0", "0:a:0?")
	cmd := TranscodeToAvcCmd("SRC.mov", "DEST.mp4", opt)
	s := cmd.String()
	assert.True(t, strings.Contains(s, "-init_hw_device vaapi=va:/dev/dri/renderD128"))
	assert.True(t, strings.Contains(s, "-hwaccel vaapi -hwaccel_device va -filter_hw_device va"))
	assert.True(t, strings.Contains(s, "-c:v h264_vaapi"))
	assert.True(t, strings.Contains(s, "-qp 29"))
}

func TestVaapi_TranscodeToAvcCmd_NoDevice(t *testing.T) {
	opt := encode.NewVideoOptions("/usr/bin/ffmpeg", encode.VaapiAvc, 1500, encode.DefaultQuality, encode.PresetFast, "", "0:v:0", "0:a:0?")
	cmd := TranscodeToAvcCmd("SRC.mov", "DEST.mp4", opt)
	s := cmd.String()
	assert.True(t, strings.Contains(s, "-init_hw_device vaapi=va "))
	assert.False(t, strings.Contains(s, "vaapi=va:"))
	assert.True(t, strings.Contains(s, "-hwaccel vaapi -hwaccel_device va -filter_hw_device va"))
	assert.True(t, strings.Contains(s, "-c:v h264_vaapi"))
}

func TestVaapi_TranscodeToAvcCmd_Orientation(t *testing.T) {
	t.Run("Unknown", func(t *testing.T) {
		opt := encode.NewVideoOptions("/usr/bin/ffmpeg", encode.VaapiAvc, 1500, encode.DefaultQuality, encode.PresetFast, "", "0:v:0", "0:a:0?")
		s := TranscodeToAvcCmd("SRC.mov", "DEST.mp4", opt).String()
		assert.NotContains(t, s, "-hwaccel_output_format")
		assert.NotContains(t, s, "-noautorotate")
		assert.Contains(t, s, ",format=nv12,hwupload ")
	})
	t.Run("Normal", func(t *testing.T) {
		opt := encode.NewVideoOptions("/usr/bin/ffmpeg", encode.VaapiAvc, 1500, encode.DefaultQuality, encode.PresetFast, "", "0:v:0", "0:a:0?")
		opt.Orientation = encode.OrientationNormal
		s := TranscodeToAvcCmd("SRC.mov", "DEST.mp4", opt).String()
		assert.Contains(t, s, "-hwaccel vaapi -hwaccel_device va -hwaccel_output_format vaapi -filter_hw_device va -noautorotate ")
		assert.Contains(t, s, " -vf format=nv12|vaapi,hwupload,scale_vaapi=")
		assert.NotContains(t, s, "transpose_vaapi")
	})
	t.Run("Rotate90", func(t *testing.T) {
		opt := encode.NewVideoOptions("/usr/bin/ffmpeg", encode.VaapiAvc, 1500, encode.DefaultQuality, encode.PresetFast, "", "0:v:0", "0:a:0?")
		opt.Orientation = encode.OrientationRotate90
		opt.CodecCrop = &encode.Crop{}
		s := TranscodeToAvcCmd("SRC.mov", "DEST.mp4", opt).String()
		assert.Contains(t, s, "-hwaccel_output_format vaapi")
		assert.Contains(t, s, ":format=nv12,transpose_vaapi=dir=1 ")
	})
	t.Run("Crop", func(t *testing.T) {
		// VA-API filters do not crop, so the frames are rotated and cropped in system memory instead.
		opt := encode.NewVideoOptions("/usr/bin/ffmpeg", encode.VaapiAvc, 1500, encode.DefaultQuality, encode.PresetFast, "", "0:v:0", "0:a:0?")
		opt.Orientation = encode.OrientationRotate90
		opt.Crop = encode.Crop{Left: 88, Right: 88, Top: 66, Bottom: 66}
		s := TranscodeToAvcCmd("SRC.mov", "DEST.mp4", opt).String()
		assert.NotContains(t, s, "-hwaccel_output_format")
		assert.NotContains(t, s, "-noautorotate")
		assert.NotContains(t, s, "transpose_vaapi")
		assert.Contains(t, s, ",format=nv12,hwupload ")
	})
	t.Run("PaddedRotated", func(t *testing.T) {
		// FFmpeg rotates frames with bitstream cropping in system memory, as some drivers do not crop them.
		opt := encode.NewVideoOptions("/usr/bin/ffmpeg", encode.VaapiAvc, 1920, encode.DefaultQuality, encode.PresetFast, "", "0:v:0", "0:a:0?")
		opt.Orientation = encode.OrientationRotate90
		opt.CodecCrop = &encode.Crop{Bottom: 8}
		s := TranscodeToAvcCmd("SRC.mov", "DEST.mp4", opt).String()
		assert.NotContains(t, s, "-hwaccel_output_format")
		assert.NotContains(t, s, "-noautorotate")
		assert.NotContains(t, s, "transpose_vaapi")
		assert.Contains(t, s, ",format=nv12,hwupload ")
	})
	t.Run("PaddedUpright", func(t *testing.T) {
		opt := encode.NewVideoOptions("/usr/bin/ffmpeg", encode.VaapiAvc, 1920, encode.DefaultQuality, encode.PresetFast, "", "0:v:0", "0:a:0?")
		opt.Orientation = encode.OrientationNormal
		opt.CodecCrop = &encode.Crop{Bottom: 8}
		s := TranscodeToAvcCmd("SRC.mov", "DEST.mp4", opt).String()
		assert.Contains(t, s, "-hwaccel_output_format vaapi -filter_hw_device va -noautorotate ")
		assert.NotContains(t, s, "transpose_vaapi")
	})
}

func TestGpuFrames(t *testing.T) {
	cases := []struct {
		name        string
		orientation int
		crop        encode.Crop
		codecCrop   *encode.Crop
		expected    bool
	}{
		{"Unknown", encode.OrientationUnknown, encode.Crop{}, &encode.Crop{}, false},
		{"Normal", encode.OrientationNormal, encode.Crop{}, &encode.Crop{}, true},
		{"Rotate90", encode.OrientationRotate90, encode.Crop{}, &encode.Crop{}, true},
		{"FlipH", encode.OrientationFlipH, encode.Crop{}, &encode.Crop{}, true},
		{"ContainerCrop", encode.OrientationNormal, encode.Crop{Top: 66, Bottom: 66}, &encode.Crop{}, false},
		{"PaddedNormal", encode.OrientationNormal, encode.Crop{}, &encode.Crop{Bottom: 8}, true},
		{"PaddedRightNormal", encode.OrientationNormal, encode.Crop{}, &encode.Crop{Right: 16}, true},
		{"PaddedRotate180", encode.OrientationRotate180, encode.Crop{}, &encode.Crop{Bottom: 8}, false},
		{"PaddedFlipH", encode.OrientationFlipH, encode.Crop{}, &encode.Crop{Right: 16}, false},
		{"CropTop", encode.OrientationNormal, encode.Crop{}, &encode.Crop{Top: 8}, false},
		{"CropLeft", encode.OrientationNormal, encode.Crop{}, &encode.Crop{Left: 16}, false},
		{"NotReportedNormal", encode.OrientationNormal, encode.Crop{}, nil, true},
		{"NotReportedRotate90", encode.OrientationRotate90, encode.Crop{}, nil, false},
		{"NotReportedUnknown", encode.OrientationUnknown, encode.Crop{}, nil, false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			opt := encode.Options{Orientation: c.orientation, Crop: c.crop, CodecCrop: c.codecCrop}
			assert.Equal(t, c.expected, gpuFrames(opt))
		})
	}
}
