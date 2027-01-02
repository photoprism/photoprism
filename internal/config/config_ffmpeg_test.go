package config

import (
	"strings"
	"testing"

	"github.com/photoprism/photoprism/internal/ffmpeg"
	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/internal/thumb"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfig_FFmpegEncoder(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, encode.DefaultAvcEncoder(), c.FFmpegEncoder())
	c.options.FFmpegEncoder = "nvidia"
	assert.Equal(t, encode.NvidiaAvc, c.FFmpegEncoder())
	c.options.FFmpegEncoder = "libx264"
	assert.Equal(t, encode.SoftwareAvc, c.FFmpegEncoder())
	c.options.FFmpegEncoder = "intel"
	assert.Equal(t, encode.IntelAvc, c.FFmpegEncoder())
	c.options.FFmpegEncoder = "vulkan"
	assert.Equal(t, encode.VulkanAvc, c.FFmpegEncoder())
	c.options.FFmpegEncoder = "xxx"
	assert.Equal(t, encode.SoftwareAvc, c.FFmpegEncoder())
	c.options.FFmpegEncoder = ""
	assert.Equal(t, encode.DefaultAvcEncoder(), c.FFmpegEncoder())
}

func TestConfig_FFmpegEnabled(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, true, c.FFmpegEnabled())

	c.options.DisableFFmpeg = true
	assert.Equal(t, false, c.FFmpegEnabled())
}

func TestConfig_FFmpegBitrate(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, encode.DefaultBitrateLimit, c.FFmpegBitrate())

	c.options.FFmpegBitrate = 1000
	assert.Equal(t, encode.MaxBitrateLimit, c.FFmpegBitrate())

	c.options.FFmpegBitrate = -5
	assert.Equal(t, encode.NoBitrateLimit, c.FFmpegBitrate())

	c.options.FFmpegBitrate = 1
	assert.Equal(t, encode.MinBitrateLimit, c.FFmpegBitrate())

	c.options.FFmpegBitrate = 800
	assert.Equal(t, 800, c.FFmpegBitrate())
}

func TestConfig_FFmpegFisheyeFov(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, encode.DefaultFisheyeFov, c.FFmpegFisheyeFov())

	c.options.FFmpegFisheyeFov = 0
	assert.Equal(t, encode.DefaultFisheyeFov, c.FFmpegFisheyeFov())

	c.options.FFmpegFisheyeFov = 10
	assert.Equal(t, encode.MinFisheyeFov, c.FFmpegFisheyeFov())

	c.options.FFmpegFisheyeFov = 500
	assert.Equal(t, encode.MaxFisheyeFov, c.FFmpegFisheyeFov())

	c.options.FFmpegFisheyeFov = 190
	assert.Equal(t, 190, c.FFmpegFisheyeFov())
}

func TestConfig_FFmpegSize(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, 4096, c.FFmpegSize())

	c.options.FFmpegSize = 0
	assert.Equal(t, 4096, c.FFmpegSize())

	c.options.FFmpegSize = -1
	assert.Equal(t, 15360, c.FFmpegSize())

	c.options.FFmpegSize = 10
	assert.Equal(t, 720, c.FFmpegSize())

	c.options.FFmpegSize = 720
	assert.Equal(t, 720, c.FFmpegSize())

	c.options.FFmpegSize = 1920
	assert.Equal(t, 1920, c.FFmpegSize())

	c.options.FFmpegSize = 4000
	assert.Equal(t, 3840, c.FFmpegSize())

	c.options.FFmpegSize = 8640
	assert.Equal(t, thumb.Sizes[thumb.Fit7680].Width, c.FFmpegSize())

	c.options.FFmpegSize = 15360
	assert.Equal(t, thumb.Sizes[thumb.Fit15360].Width, c.FFmpegSize())
}

func TestConfig_FFmpegQuality(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, encode.DefaultQuality, c.FFmpegQuality())

	c.options.FFmpegQuality = 103
	assert.Equal(t, encode.BestQuality, c.FFmpegQuality())

	c.options.FFmpegQuality = 1
	assert.Equal(t, 1, c.FFmpegQuality())

	c.options.FFmpegQuality = 0
	assert.Equal(t, encode.DefaultQuality, c.FFmpegQuality())
}

func TestConfig_FFmpegBitrateExceeded(t *testing.T) {
	c := NewConfig(CliTestContext())
	c.options.FFmpegBitrate = 0
	assert.False(t, c.FFmpegBitrateExceeded(0.95))
	assert.False(t, c.FFmpegBitrateExceeded(1.05))
	assert.False(t, c.FFmpegBitrateExceeded(2.05))
	assert.False(t, c.FFmpegBitrateExceeded(-1.02))
	c.options.FFmpegBitrate = 1
	assert.False(t, c.FFmpegBitrateExceeded(0.95))
	assert.False(t, c.FFmpegBitrateExceeded(1.0))
	assert.True(t, c.FFmpegBitrateExceeded(1.05))
	assert.True(t, c.FFmpegBitrateExceeded(6.05))
	c.options.FFmpegBitrate = 50
	assert.False(t, c.FFmpegBitrateExceeded(0.95))
	assert.False(t, c.FFmpegBitrateExceeded(1.05))
	assert.False(t, c.FFmpegBitrateExceeded(2.05))
	c.options.FFmpegBitrate = -5
	assert.False(t, c.FFmpegBitrateExceeded(0.95))
	assert.False(t, c.FFmpegBitrateExceeded(1.05))
	assert.False(t, c.FFmpegBitrateExceeded(2.05))
}

func TestConfig_FFmpegPreset(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, encode.PresetFast, c.FFmpegPreset())

	c.options.FFmpegPreset = "medium"
	assert.Equal(t, encode.PresetMedium, c.FFmpegPreset())

	c.options.FFmpegPreset = "fast"
	assert.Equal(t, encode.PresetFast, c.FFmpegPreset())
}

func TestConfig_FFmpegPreset_Normalize(t *testing.T) {
	orig := log
	logger, hook := logtest.NewNullLogger()
	log = logger
	t.Cleanup(func() { log = orig })

	t.Run("NvencNames", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		expected := map[string]string{
			"p1": encode.PresetSuperFast,
			"p2": encode.PresetVeryFast,
			"p3": encode.PresetFaster,
			"p4": encode.PresetFast,
			"p5": encode.PresetMedium,
			"p6": encode.PresetSlow,
			"p7": encode.PresetSlower,
		}

		for name, want := range expected {
			c.options.FFmpegPreset = name
			assert.Equal(t, want, c.FFmpegPreset(), name)
		}
	})
	t.Run("CaseAndWhitespace", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		hook.Reset()
		c.options.FFmpegPreset = " Slow "
		assert.Equal(t, encode.PresetSlow, c.FFmpegPreset())
		c.options.FFmpegPreset = "P7"
		assert.Equal(t, encode.PresetSlower, c.FFmpegPreset())
		c.options.FFmpegPreset = "placebo"
		assert.Equal(t, encode.PresetVerySlow, c.FFmpegPreset())
		assert.Empty(t, hook.AllEntries())
	})
	t.Run("Unknown", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		hook.Reset()
		c.options.FFmpegPreset = "turbo"

		for range 3 {
			assert.Equal(t, encode.PresetFast, c.FFmpegPreset())
		}

		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.WarnLevel, hook.LastEntry().Level)
		assert.Contains(t, hook.LastEntry().Message, "unsupported ffmpeg preset")
		assert.Contains(t, hook.LastEntry().Message, "turbo")

		c.options.FFmpegPreset = "warp"
		assert.Equal(t, encode.PresetFast, c.FFmpegPreset())
		assert.Equal(t, encode.PresetFast, c.FFmpegPreset())
		require.Len(t, hook.AllEntries(), 2)
		assert.Contains(t, hook.LastEntry().Message, "warp")
	})
}

func TestConfig_FFmpegDevice(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, "", c.FFmpegDevice())
	c.options.FFmpegDevice = "0"
	assert.Equal(t, "0", c.FFmpegDevice())
	c.options.FFmpegDevice = ""
	assert.Equal(t, "", c.FFmpegDevice())
}

func TestConfig_FFmpegMapVideo(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, encode.DefaultMapVideo, c.FFmpegMapVideo())
}

func TestConfig_FFmpegMapAudio(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, encode.DefaultMapAudio, c.FFmpegMapAudio())
}

func TestConfig_FFmpegExclude(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, "magy", c.FFmpegExclude().String())

	// String() returns formats sorted alphabetically; codec names are canonicalized.
	c.options.FFmpegExclude = "magicyuv, hap"
	assert.Equal(t, "hap, magy", c.FFmpegExclude().String())

	excluded := c.FFmpegExclude()
	assert.True(t, excluded.Contains("magicyuv"))
	assert.True(t, excluded.Contains("hap"))
	assert.False(t, excluded.Contains("avc1"))

	c.options.FFmpegExclude = ""
	assert.Equal(t, "", c.FFmpegExclude().String())
	assert.False(t, c.FFmpegExclude().Contains("magicyuv"))
}

// TestConfig_Propagate_FFmpegExclude verifies that FFmpeg is limited to the decoders of codecs that are not excluded.
func TestConfig_Propagate_FFmpegExclude(t *testing.T) {
	c := NewConfig(CliTestContext())

	if c.FFmpegBin() == "" {
		t.Skip("ffmpeg not found")
	}

	saved := ffmpeg.Exclude()
	t.Cleanup(func() { ffmpeg.SetExclude(saved) })

	c.options.FFmpegExclude = "cook"
	c.Propagate()
	list := strings.Split(encode.InputCodecWhitelist(), ",")
	assert.Contains(t, list, "h264")
	assert.Contains(t, list, "cfhd")
	assert.NotContains(t, list, "cook")
}

func TestConfig_FFmpegOptions(t *testing.T) {
	c := NewConfig(CliTestContext())
	bitrate := "25M"
	opt, err := c.FFmpegOptions(encode.SoftwareAvc, bitrate)
	assert.NoError(t, err)
	assert.Equal(t, c.FFmpegBin(), opt.Bin)
	assert.Equal(t, encode.SoftwareAvc, opt.Encoder)
	assert.Equal(t, encode.DefaultMapVideo, opt.MapVideo)
	assert.Equal(t, encode.DefaultMapAudio, opt.MapAudio)
	assert.Equal(t, c.FFmpegMapVideo(), opt.MapVideo)
	assert.Equal(t, c.FFmpegMapAudio(), opt.MapAudio)
	assert.Equal(t, 25, opt.MaxBitrate)
}

func TestConfig_FFmpegOptions_MaxBitrate(t *testing.T) {
	c := NewConfig(CliTestContext())

	t.Run("Limit", func(t *testing.T) {
		c.options.FFmpegBitrate = 0
		opt, err := c.FFmpegOptions(encode.NvidiaAvc, "60M")
		assert.NoError(t, err)
		assert.Equal(t, 60, opt.MaxBitrate)
	})
	t.Run("NoBitrateLimit", func(t *testing.T) {
		t.Cleanup(func() { c.options.FFmpegBitrate = 0 })
		c.options.FFmpegBitrate = -1
		opt, err := c.FFmpegOptions(encode.NvidiaAvc, "25M")
		assert.NoError(t, err)
		assert.Equal(t, 0, opt.MaxBitrate)
		c.options.FFmpegBitrate = -5
		opt, err = c.FFmpegOptions(encode.NvidiaAvc, "25M")
		assert.NoError(t, err)
		assert.Equal(t, 0, opt.MaxBitrate)
	})
	t.Run("InvalidBitrate", func(t *testing.T) {
		opt, err := c.FFmpegOptions(encode.NvidiaAvc, "-1M")
		assert.NoError(t, err)
		assert.Equal(t, 0, opt.MaxBitrate)
	})
	t.Run("EmptyBitrate", func(t *testing.T) {
		_, err := c.FFmpegOptions(encode.NvidiaAvc, "")
		assert.Error(t, err)
	})
}
