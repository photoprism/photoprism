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
}
