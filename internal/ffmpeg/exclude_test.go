package ffmpeg

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/pkg/media/video"
)

func TestDefaultExclude(t *testing.T) {
	t.Run("ContainsMagicYUV", func(t *testing.T) {
		assert.NotEmpty(t, DefaultExclude)
		def := video.NewFormats(DefaultExclude)
		assert.True(t, def.Contains(video.CodecMagicYUV))
		assert.True(t, def.Contains(video.CodecVFW))
		assert.True(t, def.Contains("V_MS/VFW/FOURCC"))
	})
	t.Run("ContainsWindowsMedia", func(t *testing.T) {
		def := video.NewFormats(DefaultExclude)
		assert.True(t, def.Contains("asf"))
		assert.True(t, def.Contains("wmv"))
		assert.False(t, def.Contains("mp4"))
	})
	t.Run("AdditionalCodecs", func(t *testing.T) {
		def := video.NewFormats(DefaultExclude)
		for _, name := range []string{"cfhd", "CineForm", "rasc", "apac", "cook"} {
			assert.True(t, def.Contains(name), name)
		}
	})
	t.Run("RoundTrips", func(t *testing.T) {
		// DefaultExclude must round-trip through NewFormats.String() so that
		// CLI defaults and config-report output stay in sync.
		assert.Equal(t, DefaultExclude, video.NewFormats(DefaultExclude).String())
	})
}

func TestExclude(t *testing.T) {
	// Snapshot and restore the package state so tests don't leak.
	saved := Exclude()
	t.Cleanup(func() { SetExclude(saved) })

	t.Run("DefaultBlocksMagicYUV", func(t *testing.T) {
		SetExclude(video.NewFormats(DefaultExclude))
		assert.True(t, Exclude().Contains(video.CodecMagicYUV))
		assert.False(t, Exclude().Contains(video.CodecAvc1))
	})
	t.Run("InputFormats", func(t *testing.T) {
		SetExclude(video.NewFormats(DefaultExclude))
		assert.NotContains(t, strings.Split(encode.InputFormatWhitelist(), ","), "asf")
		SetExclude(video.NewFormats("magy, vfw"))
		assert.Contains(t, strings.Split(encode.InputFormatWhitelist(), ","), "asf")
	})
	t.Run("EmptyAllowsEverything", func(t *testing.T) {
		SetExclude(video.NewFormats(""))
		assert.False(t, Exclude().Contains(video.CodecMagicYUV))
	})
	t.Run("CustomList", func(t *testing.T) {
		SetExclude(video.NewFormats("avi, hap"))
		assert.True(t, Exclude().Contains("avi"))
		assert.True(t, Exclude().Contains("hap"))
		assert.False(t, Exclude().Contains(video.CodecMagicYUV))
	})
}

func TestExclude_Concurrent(t *testing.T) {
	// Hammer Exclude()/SetExclude() from multiple goroutines to verify
	// `go test -race` stays clean. Each Store publishes a distinct map.
	saved := Exclude()
	t.Cleanup(func() { SetExclude(saved) })

	const writers, readers, iters = 4, 8, 200
	var wg sync.WaitGroup

	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(seed int) {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				if seed%2 == j%2 {
					SetExclude(video.NewFormats("magicyuv"))
				} else {
					SetExclude(video.NewFormats("avi, hap"))
				}
			}
		}(i)
	}

	for i := 0; i < readers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				_ = Exclude().Contains("magicyuv", "avi", "hap")
			}
		}()
	}

	wg.Wait()
}

// TestExclude_Codecs runs the still extraction, a transcode, and ffprobe on videos with and without an excluded codec.
func TestExclude_Codecs(t *testing.T) {
	ffmpegBin, ffprobeBin := testProbeBins(t)
	saved := Exclude()

	t.Cleanup(func() {
		SetExclude(saved)
		encode.SetInputBin("")
	})

	encode.SetInputBin(ffmpegBin)
	dir := t.TempDir()

	// writeClip encodes a short clip with the specified video and audio codecs.
	writeClip := func(t *testing.T, name, format, videoCodec, pixFmt, audioCodec string) string {
		t.Helper()
		fileName := filepath.Join(dir, name)
		// #nosec G204 -- arguments are test constants.
		out, err := exec.Command(ffmpegBin, "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc=size=128x96:rate=5", "-f", "lavfi",
			"-i", "sine", "-t", "1", "-c:v", videoCodec, "-pix_fmt", pixFmt, "-c:a", audioCodec, "-f", format, fileName).CombinedOutput()
		require.NoError(t, err, string(out))
		return fileName
	}

	// process returns the errors of the still extraction, the transcode, and ffprobe.
	process := func(t *testing.T, fileName string) (still, transcode, probe error) {
		t.Helper()
		jpegName, avcName := fileName+".jpg", fileName+".avc"
		_, still = ExtractJpegImageCmd(fileName, jpegName, encode.NewPreviewImageOptions(ffmpegBin, 0)).CombinedOutput()
		assert.Equal(t, still == nil, os.Remove(jpegName) == nil)
		cmd, _, err := TranscodeCmd(fileName, avcName, encode.NewVideoOptions(ffmpegBin, encode.SoftwareAvc, 1920, encode.DefaultQuality,
			encode.PresetFast, "", encode.DefaultMapVideo, encode.DefaultMapAudio))
		require.NoError(t, err)
		_, transcode = cmd.CombinedOutput()
		_ = os.Remove(avcName)
		_, probe = ProbeDisplay(ffprobeBin, fileName, encode.DefaultMapVideo)
		return still, transcode, probe
	}

	cineForm := writeClip(t, "cineform.mov", "mov", "cfhd", "yuv422p10le", "pcm_s16le")
	renamed := filepath.Join(dir, "renamed.mp4")
	require.NoError(t, os.Link(cineForm, renamed))
	mpeg4 := writeClip(t, "mpeg4.mp4", "mp4", "mpeg4", "yuv420p", "aac")

	for _, fileName := range []string{cineForm, renamed} {
		t.Run(filepath.Base(fileName), func(t *testing.T) {
			SetExclude(video.NewFormats(DefaultExclude))
			still, transcode, probe := process(t, fileName)
			assert.Error(t, still)
			assert.Error(t, transcode)
			require.Error(t, probe)
			assert.Contains(t, probe.Error(), "Codec (cfhd) not on whitelist '...'")
			assert.Less(t, len(probe.Error()), 512)

			SetExclude(video.NewFormats("magy, vfw"))
			still, transcode, probe = process(t, fileName)
			assert.NoError(t, still)
			assert.NoError(t, transcode)
			assert.NoError(t, probe)
		})
	}
	t.Run("Allowed", func(t *testing.T) {
		SetExclude(video.NewFormats(DefaultExclude))
		still, transcode, probe := process(t, mpeg4)
		assert.NoError(t, still)
		assert.NoError(t, transcode)
		assert.NoError(t, probe)
	})
	t.Run("ExcludedAudio", func(t *testing.T) {
		SetExclude(video.NewFormats("aac"))
		still, transcode, probe := process(t, mpeg4)
		assert.NoError(t, still)
		assert.Error(t, transcode)
		assert.Error(t, probe)
	})
}
