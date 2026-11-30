package encode

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewOptions(t *testing.T) {
	t.Run("Defaults", func(t *testing.T) {
		opt := NewVideoOptions("", "", 0, 50, "", "", "", "")
		assert.Equal(t, "ffmpeg", opt.Bin)
		assert.Equal(t, FFmpegBin, opt.Bin)
		assert.Equal(t, DefaultAvcEncoder(), opt.Encoder)
		assert.Equal(t, 1920, opt.SizeLimit)
		assert.Equal(t, DefaultQuality, opt.Quality)
		assert.Equal(t, "50", opt.QvQuality())
		assert.Equal(t, "28", opt.GlobalQuality())
		assert.Equal(t, "25", opt.CrfQuality())
		assert.Equal(t, "25", opt.QpQuality())
		assert.Equal(t, "29", opt.VaapiQuality())
		assert.Equal(t, "31", opt.CqQuality())
		assert.Equal(t, PresetFast, opt.Preset)
		assert.Equal(t, "", opt.Device)
		assert.Equal(t, "0:v:0", opt.MapVideo)
		assert.Equal(t, "0:a:0?", opt.MapAudio)
		assert.Equal(t, DefaultMapVideo, opt.MapVideo)
		assert.Equal(t, DefaultMapAudio, opt.MapAudio)
	})
}

func TestOptions_VideoFilter(t *testing.T) {
	opt := &Options{
		Bin:       "",
		Encoder:   "intel",
		SizeLimit: 1500,
		MapVideo:  "",
		MapAudio:  "",
		MovFlags:  "",
	}

	t.Run("Empty", func(t *testing.T) {
		r := opt.VideoFilter("")
		assert.NotContains(t, r, "format")
		assert.Contains(t, r, "min(1500, iw)")
	})
	t.Run("Rgb32", func(t *testing.T) {
		r := opt.VideoFilter("rgb32")
		assert.Contains(t, r, "format=rgb32")
		assert.Contains(t, r, "min(1500, iw)")
	})
	t.Run("V360", func(t *testing.T) {
		v360Opt := &Options{SizeLimit: 1500, V360: "v360=input=dfisheye:output=e"}
		r := v360Opt.VideoFilter("")
		assert.True(t, strings.HasPrefix(r, "v360=input=dfisheye:output=e,"))
		assert.Contains(t, r, "min(1500, iw)")
	})
	t.Run("NoV360", func(t *testing.T) {
		r := opt.VideoFilter("")
		assert.NotContains(t, r, "v360")
	})
	t.Run("Vaapi", func(t *testing.T) {
		r := (&Options{SizeLimit: 1500, Orientation: OrientationNormal}).VideoFilter(FormatVAAPI)
		assert.Equal(t, "format=nv12|vaapi,hwupload,scale_vaapi=w='if(gte(iw,ih), min(1500, iw), -2)':h='if(gte(iw,ih), -2, min(1500, ih))':format=nv12", r)
	})
	t.Run("VaapiRotate90", func(t *testing.T) {
		r := (&Options{SizeLimit: 1500, Orientation: OrientationRotate90}).VideoFilter(FormatVAAPI)
		assert.True(t, strings.HasSuffix(r, ":format=nv12,transpose_vaapi=dir=1"), r)
	})
	t.Run("Qsv", func(t *testing.T) {
		r := (&Options{SizeLimit: 1500}).VideoFilter(FormatQSV)
		assert.Equal(t, "scale_qsv=w='if(gte(iw,ih), min(1500, iw), -1)':h='if(gte(iw,ih), -1, min(1500, ih))':format=nv12", r)
	})
	t.Run("QsvCropRotate270", func(t *testing.T) {
		r := (&Options{SizeLimit: 1500, Orientation: OrientationRotate270, Crop: Crop{Top: 66, Bottom: 66, Left: 88, Right: 80}}).VideoFilter(FormatQSV)
		assert.True(t, strings.HasPrefix(r, "vpp_qsv=cw=iw-168:ch=ih-132:cx=88:cy=66,scale_qsv="), r)
		assert.True(t, strings.HasSuffix(r, ":format=nv12,vpp_qsv=transpose=2"), r)
	})
	t.Run("QsvTranspose", func(t *testing.T) {
		r := (&Options{SizeLimit: 1500, Orientation: OrientationTranspose}).VideoFilter(FormatQSV)
		assert.True(t, strings.HasSuffix(r, ",vpp_qsv=transpose=3"), r)
	})
	t.Run("VaapiTranspose", func(t *testing.T) {
		r := (&Options{SizeLimit: 1500, Orientation: OrientationTranspose}).VideoFilter(FormatVAAPI)
		assert.True(t, strings.HasSuffix(r, ",transpose_vaapi=dir=0"), r)
	})
	t.Run("Nv12IgnoresOrientation", func(t *testing.T) {
		r := (&Options{SizeLimit: 1500, Orientation: OrientationRotate90, Crop: Crop{Top: 8}}).VideoFilter(FormatNV12)
		assert.NotContains(t, r, "transpose")
		assert.NotContains(t, r, "vpp_qsv")
		assert.True(t, strings.HasSuffix(r, ",format=nv12,hwupload"), r)
	})
}

func TestTransposeFilter(t *testing.T) {
	t.Run("Rotate180", func(t *testing.T) {
		assert.Equal(t, ",vpp_qsv=transpose=4", transposeFilter("vpp_qsv=transpose=%d", 4))
	})
	t.Run("Transpose", func(t *testing.T) {
		assert.Equal(t, ",transpose_vaapi=dir=0", transposeFilter("transpose_vaapi=dir=%d", 0))
	})
	t.Run("Upright", func(t *testing.T) {
		assert.Equal(t, "", transposeFilter("transpose_vaapi=dir=%d", -1))
	})
}

func TestOptions_QsvCropFilter(t *testing.T) {
	t.Run("Crop", func(t *testing.T) {
		assert.Equal(t, "vpp_qsv=cw=iw-0:ch=ih-10:cx=0:cy=4,", (&Options{Crop: Crop{Top: 4, Bottom: 6}}).qsvCropFilter())
	})
	t.Run("NoCrop", func(t *testing.T) {
		assert.Equal(t, "", (&Options{}).qsvCropFilter())
	})
}

func TestOptions_MaxRate(t *testing.T) {
	t.Run("Limit", func(t *testing.T) {
		opt := &Options{MaxBitrate: 25}
		assert.Equal(t, "25M", opt.MaxRate())
	})
	t.Run("NoLimit", func(t *testing.T) {
		opt := &Options{}
		assert.Equal(t, "", opt.MaxRate())
		opt.MaxBitrate = -1
		assert.Equal(t, "", opt.MaxRate())
	})
}
