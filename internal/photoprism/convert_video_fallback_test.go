package photoprism

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
)

func TestFirstTranscodeFallback(t *testing.T) {
	resetTranscodeFallbacks()
	t.Cleanup(resetTranscodeFallbacks)

	t.Run("Success", func(t *testing.T) {
		assert.True(t, firstTranscodeFallback(encode.NvidiaAvc))
		assert.False(t, firstTranscodeFallback(encode.NvidiaAvc))
		assert.False(t, firstTranscodeFallback(encode.NvidiaAvc))
	})
	t.Run("OtherEncoder", func(t *testing.T) {
		firstTranscodeFallback(encode.NvidiaAvc)
		assert.True(t, firstTranscodeFallback(encode.IntelAvc))
		assert.False(t, firstTranscodeFallback(encode.IntelAvc))
		assert.False(t, firstTranscodeFallback(encode.NvidiaAvc))
	})
}

func TestClearTranscodeFallback(t *testing.T) {
	resetTranscodeFallbacks()
	t.Cleanup(resetTranscodeFallbacks)

	t.Run("Success", func(t *testing.T) {
		firstTranscodeFallback(encode.NvidiaAvc)
		firstTranscodeFallback(encode.IntelAvc)
		clearTranscodeFallback(encode.NvidiaAvc)
		assert.True(t, firstTranscodeFallback(encode.NvidiaAvc))
		assert.False(t, firstTranscodeFallback(encode.IntelAvc))
	})
	t.Run("NotRecorded", func(t *testing.T) {
		clearTranscodeFallback(encode.VulkanAvc)
		assert.True(t, firstTranscodeFallback(encode.VulkanAvc))
	})
}

func TestResetTranscodeFallbacks(t *testing.T) {
	t.Cleanup(resetTranscodeFallbacks)

	t.Run("Success", func(t *testing.T) {
		firstTranscodeFallback(encode.VaapiAvc)
		assert.False(t, firstTranscodeFallback(encode.VaapiAvc))
		resetTranscodeFallbacks()
		assert.True(t, firstTranscodeFallback(encode.VaapiAvc))
	})
}

// qsvRuntimeOutput is the output of FFmpeg 8.1.2 for Quick Sync without its runtime library.
const qsvRuntimeOutput = `Input #0, mov,mp4,m4a,3gp,3g2,mj2, from 'gopher-video.mp4':
  Metadata:
    major_brand     : isom
  Duration: 00:00:02.00, start: 0.000000, bitrate: 214 kb/s
  Stream #0:0[0x1](und): Video: h264 (High) (avc1 / 0x31637661), yuv420p, 320x240, 30 fps
[QSV @ 0x56d52d7a5480] Error creating a MFX session: -9.
Device creation failed: -1313558101.
`

// qsvDriverOutput is the output of FFmpeg 8.1.2 for Quick Sync without a VA driver.
const qsvDriverOutput = `libva info: VA-API version 1.23.0
libva info: Trying to open /nonexistent/iHD_drv_video.so
libva info: va_openDriver() returns -1
[VAAPI @ 0x563e5a3c4f40] Failed to initialise VAAPI connection: -1 (unknown libva error).
Device creation failed: -5.
[vist#0:1/h264 @ 0x563e5a3c5000] [dec:h264_qsv @ 0x563e5a3c6000] No device available for decoder: device type qsv needed for codec h264_qsv.
`

// vaapiDeviceOutput is the output of FFmpeg 8.1.2 for VA-API without an accessible GPU device.
const vaapiDeviceOutput = `Device creation failed: -542398533.
Failed to set value 'vaapi=va' for option 'init_hw_device': Generic error in an external library
Error parsing global options: Generic error in an external library
`

// qsvDeviceOutput is the output of FFmpeg 8.1.2 for Quick Sync without an accessible GPU device.
const qsvDeviceOutput = `Input #0, mov,mp4,m4a,3gp,3g2,mj2, from 'hevc.mp4':
  Metadata:
    major_brand     : isom
  Duration: 00:00:02.00, start: 0.000000, bitrate: 2113 kb/s
  Stream #0:0[0x1](und): Video: hevc (Main) (hvc1 / 0x31637668), yuv420p(tv, progressive), 1280x720, 2110 kb/s, 30 fps
Device creation failed: -542398533.
[vist#0:0/hevc @ 0x5724e7d7c540] [dec:hevc_qsv @ 0x5724e7d7c140] No device available for decoder: device type qsv needed for codec hevc_qsv.
[vist#0:0/hevc @ 0x5724e7d7c540] [dec:hevc_qsv @ 0x5724e7d7c140] Hardware device setup failed for decoder: Generic error in an external library
Error opening output file out.mp4.
Error opening output files: Generic error in an external library
`

func TestTranscodeDriversMissing(t *testing.T) {
	t.Run("Patterns", func(t *testing.T) {
		for _, tc := range []struct {
			encoder encode.Encoder
			output  string
		}{
			{encode.IntelAvc, qsvRuntimeOutput},
			{encode.IntelAvc, qsvDriverOutput},
			{encode.IntelAvc, "[QSV @ 0x56d52d7a5480] Error creating a MFX session: -9.\nDevice creation failed: -1313558101.\n"},
			{encode.IntelAvc, "[h264_qsv @ 0x5d1c] Selected ratecontrol mode is unsupported\n[h264_qsv @ 0x5d1c] Current frame rate is unsupported\n"},
			{encode.VaapiAvc, "[AVHWDeviceContext @ 0x5d5e] Failed to initialise VAAPI connection: -1 (unknown libva error).\n"},
			{encode.VaapiAvc, "[VAAPI @ 0x5d5e6572a440] Failed to initialise VAAPI connection: -1 (unknown libva error).\nDevice creation failed: -5.\n"},
			{encode.VaapiAvc, "[VAAPI @ 0x5c2625689440] No VA display found for device /dev/dri/renderD128.\nDevice creation failed: -22.\n"},
			{encode.NvidiaAvc, "[h264_nvenc @ 0x55] Cannot load libcuda.so.1\n"},
			{encode.NvidiaAvc, "[h264_nvenc @ 0x55] Cannot load libnvidia-encode.so.1\n"},
			{encode.NvidiaAvc, "[h264_nvenc @ 0x55] The minimum required Nvidia driver for nvenc is 570.0 or newer\n"},
			{encode.NvidiaAvc, "[h264_nvenc @ 0x55] Driver does not support the required nvenc API version. Required: 13.0 Found: 12.1\n"},
			{encode.VaapiAvc, "[h264_vaapi @ 0x55] No VA display found for device /dev/dri/renderD129."},
			{encode.IntelAvc, "[QSV @ 0x56d52d7a5480] Error creating a MFX session: -9.\n"},
			{encode.IntelAvc, "[VAAPI @ 0x563e5a3c4f40] Failed to initialise VAAPI connection: -1 (unknown libva error).\n"},
			{encode.VaapiAvc, vaapiDeviceOutput},
			{encode.IntelAvc, qsvDeviceOutput},
			{encode.IntelAvc, "Device creation failed: -542398533.\r\n"},
		} {
			assert.True(t, transcodeDriversMissing(tc.encoder, tc.output), tc.output)
		}
		require.Len(t, transcodeDriverErrors, 8)
	})
	t.Run("SecondOutput", func(t *testing.T) {
		assert.True(t, transcodeDriversMissing(encode.VaapiAvc, "Conversion failed!\n", "[VAAPI @ 0x5d] Failed to initialise VAAPI connection: -1.\n"))
	})
	t.Run("InvalidInput", func(t *testing.T) {
		assert.False(t, transcodeDriversMissing(encode.IntelAvc, "[mov,mp4,m4a,3gp,3g2,mj2 @ 0x55] moov atom not found\nvideo.mp4: Invalid data found when processing input\n"))
	})
	t.Run("Conversion", func(t *testing.T) {
		assert.False(t, transcodeDriversMissing(encode.IntelAvc, "Error while filtering: Function not implemented\nConversion failed!\n"))
	})
	t.Run("NoCapableDevice", func(t *testing.T) {
		assert.False(t, transcodeDriversMissing(encode.NvidiaAvc, "[h264_nvenc @ 0x55] Width 7680 exceeds 4096\n[h264_nvenc @ 0x55] No capable devices found\n"))
	})
	t.Run("NvidiaDecoderProbe", func(t *testing.T) {
		assert.False(t, transcodeDriversMissing(encode.NvidiaAvc, "[VAAPI @ 0x5d] Failed to initialise VAAPI connection: -1 (unknown libva error).\nUsing auto hwaccel type cuda with new default device.\n[h264_nvenc @ 0x55] OpenEncodeSessionEx failed: incompatible client key (21)\n"))
	})
	t.Run("NvidiaDeviceProbe", func(t *testing.T) {
		assert.False(t, transcodeDriversMissing(encode.NvidiaAvc, vaapiDeviceOutput))
		assert.False(t, transcodeDriversMissing(encode.NvidiaAvc, qsvDeviceOutput))
	})
	t.Run("OtherEncoder", func(t *testing.T) {
		assert.False(t, transcodeDriversMissing(encode.VaapiAvc, "[QSV @ 0x56d52d7a5480] Error creating a MFX session: -9.\n"))
		assert.False(t, transcodeDriversMissing(encode.SoftwareAvc, qsvRuntimeOutput))
		assert.False(t, transcodeDriversMissing(encode.SoftwareAvc, vaapiDeviceOutput))
		assert.False(t, transcodeDriversMissing(encode.VulkanAvc, vaapiDeviceOutput))
	})
	t.Run("DeviceMessageInPath", func(t *testing.T) {
		assert.False(t, transcodeDriversMissing(encode.VaapiAvc, "Device creation failed: -5.mp4: Invalid data found when processing input\n"))
		assert.False(t, transcodeDriversMissing(encode.IntelAvc, "Input #0, mov,mp4,m4a,3gp,3g2,mj2, from '/photos/Device creation failed: -5.':\n"))
		assert.False(t, transcodeDriversMissing(encode.IntelAvc, "  Metadata:\n    title           : Device creation failed: -5.\n"))
	})
	t.Run("Metadata", func(t *testing.T) {
		assert.False(t, transcodeDriversMissing(encode.IntelAvc, "Input #0, mov,mp4,m4a,3gp,3g2,mj2, from '/photos/Error creating a MFX session.mp4':\n  Metadata:\n    title           : [QSV @ 0x1] Error creating a MFX session\n"))
	})
	t.Run("OtherContext", func(t *testing.T) {
		assert.False(t, transcodeDriversMissing(encode.VaapiAvc, "[in#0 @ 0x55] Error opening input: No VA display found\n"))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.False(t, transcodeDriversMissing(encode.IntelAvc))
		assert.False(t, transcodeDriversMissing(encode.IntelAvc, ""))
	})
}

func TestTranscodeDriverContext(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		assert.True(t, transcodeDriverContext(encode.IntelAvc, "[QSV @ 0x56d52d7a5480] Error creating a MFX session: -9."))
		assert.True(t, transcodeDriverContext(encode.VaapiAvc, "[AVHWDeviceContext @ 0x5d] Failed to initialise VAAPI connection"))
		assert.True(t, transcodeDriverContext(encode.IntelAvc, "[VAAPI @ 0x5] Failed to initialise VAAPI connection"))
		assert.True(t, transcodeDriverContext(encode.NvidiaAvc, "[h264_nvenc @ 0x55] Cannot load libcuda.so.1"))
	})
	t.Run("Invalid", func(t *testing.T) {
		assert.False(t, transcodeDriverContext(encode.IntelAvc, "    title           : [QSV @ 0x1] Error"))
		assert.False(t, transcodeDriverContext(encode.VaapiAvc, "[in#0 @ 0x55] Error opening input"))
		assert.False(t, transcodeDriverContext(encode.NvidiaAvc, "[VAAPI @ 0x55] Failed to initialise VAAPI connection"))
		assert.False(t, transcodeDriverContext(encode.SoftwareAvc, "[QSV @ 0x55] Error creating a MFX session"))
		assert.False(t, transcodeDriverContext(encode.IntelAvc, "[QSV] Error"))
		assert.False(t, transcodeDriverContext(encode.IntelAvc, ""))
	})
}

func TestTranscodeDeviceFailed(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		assert.True(t, transcodeDeviceFailed("Device creation failed: -542398533.\n"))
		assert.True(t, transcodeDeviceFailed("Device creation failed: -22."))
		assert.True(t, transcodeDeviceFailed("Device creation failed: -5.\r\n"))
	})
	t.Run("Invalid", func(t *testing.T) {
		assert.False(t, transcodeDeviceFailed("Device creation failed: -5.mp4: Invalid data found when processing input\n"))
		assert.False(t, transcodeDeviceFailed("Device creation failed: -5"))
		assert.False(t, transcodeDeviceFailed("Device creation failed: ."))
		assert.False(t, transcodeDeviceFailed("Device creation failed."))
		assert.False(t, transcodeDeviceFailed("/photos/Device creation failed: -5."))
		assert.False(t, transcodeDeviceFailed("    title           : Device creation failed: -5."))
		assert.False(t, transcodeDeviceFailed("[VAAPI @ 0x55] Device creation failed: -5."))
		assert.False(t, transcodeDeviceFailed(""))
	})
}

func TestFirstTranscodeDriverWarning(t *testing.T) {
	resetTranscodeFallbacks()
	t.Cleanup(resetTranscodeFallbacks)

	t.Run("Success", func(t *testing.T) {
		assert.True(t, firstTranscodeDriverWarning(encode.IntelAvc))
		assert.False(t, firstTranscodeDriverWarning(encode.IntelAvc))
		assert.True(t, firstTranscodeDriverWarning(encode.VaapiAvc))
	})
	t.Run("KeptAfterSuccess", func(t *testing.T) {
		clearTranscodeFallback(encode.IntelAvc)
		assert.False(t, firstTranscodeDriverWarning(encode.IntelAvc))
	})
	t.Run("Reset", func(t *testing.T) {
		resetTranscodeFallbacks()
		assert.True(t, firstTranscodeDriverWarning(encode.IntelAvc))
	})
}

// transcodeDriverWarningsLogged returns the logged warnings of the encoder that it could not be started.
func transcodeDriverWarningsLogged(hook *logtest.Hook, encoder encode.Encoder) (messages []string) {
	for _, entry := range hook.AllEntries() {
		if entry.Level == logrus.WarnLevel && strings.HasPrefix(entry.Message, encoder.String()+": could not start ") {
			messages = append(messages, entry.Message)
		}
	}

	return messages
}

// fakeFFmpegRule makes the fake FFmpeg write stderr and exit with code when its arguments match pattern.
type fakeFFmpegRule struct {
	pattern, stderr string
	code            int
}

// fakeFFmpegRules replaces FFmpeg with a script that applies the first matching rule, writing an output
// file on success, and runs FFmpeg otherwise.
func fakeFFmpegRules(t *testing.T, conf *config.Config, rules ...fakeFFmpegRule) {
	t.Helper()

	fakeDir := t.TempDir()
	fakeBin := filepath.Join(fakeDir, "ffmpeg")

	if ffprobeBin := conf.FFprobeBin(); ffprobeBin != "" {
		require.NoError(t, os.Symlink(ffprobeBin, filepath.Join(fakeDir, "ffprobe")))
	}

	script := "#!/bin/sh\ncase \"$*\" in\n"

	for _, rule := range rules {
		result := fmt.Sprintf("printf '%%s\\n' %s >&2", transportShellQuote(rule.stderr))

		if rule.code == 0 {
			result += "; printf ok > \"$last\""
		}

		script += fmt.Sprintf("  *%s*) for last; do :; done; %s; exit %d;;\n", rule.pattern, result, rule.code)
	}

	script += fmt.Sprintf("esac\nexec %s \"$@\"\n", transportShellQuote(conf.FFmpegBin()))

	// #nosec G306 -- the script must be executable.
	require.NoError(t, os.WriteFile(fakeBin, []byte(script), 0o700))

	orig := conf.Options().FFmpegBin
	conf.Options().FFmpegBin = fakeBin
	t.Cleanup(func() { conf.Options().FFmpegBin = orig })
}

func TestConvert_ToAvc_DriverWarning(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	conf := config.TestConfig()

	if !conf.FFmpegEnabled() {
		t.Skip("FFmpeg must be available to transcode videos")
	}
	testconfig.CleanupTestRemoveOriginalsSidecar(t)

	orig := log
	logger, hook := logtest.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	log = logger
	t.Cleanup(func() { log = orig })

	resetTranscodeFallbacks()
	t.Cleanup(resetTranscodeFallbacks)

	outputName := filepath.Join(conf.SidecarPath(), conf.SamplesPath(), "gopher-video.mp4.avc")

	_ = os.Remove(outputName)
	t.Cleanup(func() { _ = os.Remove(outputName) })

	mf, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "gopher-video.mp4"))
	require.NoError(t, err)

	// transcode converts the sample twice with the encoder and reports whether both conversions succeeded.
	transcode := func(t *testing.T, encoder encode.Encoder) bool {
		t.Helper()

		ok := true

		for range 2 {
			avcFile, avcErr := NewConvert(conf).ToAvc(mf, encoder, false, true)
			ok = ok && avcErr == nil && avcFile != nil
		}

		return ok
	}

	qsvRuntime := qsvRuntimeOutput
	vaapiDriver := "[VAAPI @ 0x5d5e6572a440] Failed to initialise VAAPI connection: -1 (unknown libva error)."

	t.Run("QuickSyncRuntime", func(t *testing.T) {
		resetTranscodeFallbacks()
		hook.Reset()
		fakeFFmpegRules(t, conf, fakeFFmpegRule{pattern: "h264_qsv", stderr: qsvRuntime, code: 1})
		require.True(t, transcode(t, encode.IntelAvc))
		warnings := transcodeDriverWarningsLogged(hook, encode.IntelAvc)
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], "see https://docs.photoprism.app/getting-started/troubleshooting/docker/#hardware-transcoding")
	})
	t.Run("QuickSyncDriver", func(t *testing.T) {
		resetTranscodeFallbacks()
		hook.Reset()
		fakeFFmpegRules(t, conf, fakeFFmpegRule{pattern: "h264_qsv", stderr: qsvDriverOutput, code: 1})
		require.True(t, transcode(t, encode.IntelAvc))
		assert.Len(t, transcodeDriverWarningsLogged(hook, encode.IntelAvc), 1)
	})
	t.Run("VaapiDriver", func(t *testing.T) {
		resetTranscodeFallbacks()
		hook.Reset()
		fakeFFmpegRules(t, conf, fakeFFmpegRule{pattern: "h264_vaapi", stderr: vaapiDriver, code: 1})
		require.True(t, transcode(t, encode.VaapiAvc))
		assert.Len(t, transcodeDriverWarningsLogged(hook, encode.VaapiAvc), 1)
	})
	t.Run("VaapiDevice", func(t *testing.T) {
		resetTranscodeFallbacks()
		hook.Reset()
		fakeFFmpegRules(t, conf, fakeFFmpegRule{pattern: "h264_vaapi", stderr: vaapiDeviceOutput, code: 187})
		require.True(t, transcode(t, encode.VaapiAvc))
		assert.Len(t, transcodeDriverWarningsLogged(hook, encode.VaapiAvc), 1)
	})
	t.Run("QuickSyncDevice", func(t *testing.T) {
		resetTranscodeFallbacks()
		hook.Reset()
		fakeFFmpegRules(t, conf, fakeFFmpegRule{pattern: "h264_qsv", stderr: qsvDeviceOutput, code: 187})
		require.True(t, transcode(t, encode.IntelAvc))
		assert.Len(t, transcodeDriverWarningsLogged(hook, encode.IntelAvc), 1)
	})
	t.Run("VaapiGpuFrames", func(t *testing.T) {
		resetTranscodeFallbacks()
		hook.Reset()
		fakeFFmpegRules(t, conf,
			fakeFFmpegRule{pattern: "-hwaccel_output_format", stderr: vaapiDriver, code: 1},
			fakeFFmpegRule{pattern: "h264_vaapi", stderr: "Error while filtering: Function not implemented", code: 1})
		require.True(t, transcode(t, encode.VaapiAvc))
		assert.Len(t, transcodeDriverWarningsLogged(hook, encode.VaapiAvc), 1, "the output of the attempt with GPU frames counts")
	})
	t.Run("VaapiRetrySucceeds", func(t *testing.T) {
		resetTranscodeFallbacks()
		hook.Reset()
		fakeFFmpegRules(t, conf,
			fakeFFmpegRule{pattern: "-hwaccel_output_format", stderr: vaapiDriver, code: 1},
			fakeFFmpegRule{pattern: "h264_vaapi", code: 0})
		require.True(t, transcode(t, encode.VaapiAvc))
		assert.Empty(t, transcodeDriverWarningsLogged(hook, encode.VaapiAvc))
	})
	t.Run("OtherError", func(t *testing.T) {
		resetTranscodeFallbacks()
		hook.Reset()
		fakeFFmpegRules(t, conf, fakeFFmpegRule{pattern: "h264_qsv", stderr: "Error while filtering: Function not implemented", code: 1})
		require.True(t, transcode(t, encode.IntelAvc))
		assert.Equal(t, []logrus.Level{logrus.WarnLevel, logrus.DebugLevel}, transcodeFailures(hook, encode.IntelAvc))
		assert.Empty(t, transcodeDriverWarningsLogged(hook, encode.IntelAvc))
	})
	t.Run("WorkingEncoder", func(t *testing.T) {
		resetTranscodeFallbacks()
		hook.Reset()
		fakeFFmpegRules(t, conf, fakeFFmpegRule{pattern: "h264_qsv", stderr: qsvRuntime, code: 0})
		require.True(t, transcode(t, encode.IntelAvc))
		assert.Empty(t, transcodeFailures(hook, encode.IntelAvc))
		assert.Empty(t, transcodeDriverWarningsLogged(hook, encode.IntelAvc))
	})
	t.Run("Software", func(t *testing.T) {
		resetTranscodeFallbacks()
		hook.Reset()
		fakeFFmpegRules(t, conf, fakeFFmpegRule{pattern: "libx264", stderr: qsvRuntime, code: 1})
		require.False(t, transcode(t, encode.SoftwareAvc))
		assert.Empty(t, transcodeDriverWarningsLogged(hook, encode.SoftwareAvc))
	})
}
