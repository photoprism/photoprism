package encode

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/media/video"
	"github.com/photoprism/photoprism/pkg/proc"
)

// decodersOutput is an excerpt of the output of "ffmpeg -decoders".
const decodersOutput = `Decoders:
 V..... = Video
 .....D = Supports direct rendering method 1
 ------
 V..... libdav1d             dav1d AV1 decoder by VideoLAN (codec av1)
 VF...D cfhd                 GoPro CineForm HD
 VFS..D h264                 H.264 / AVC / MPEG-4 AVC / MPEG-4 part 10
 V..... h264_cuvid           Nvidia CUVID H264 decoder (codec h264)
 V....D h264_qsv             H264 video (Intel Quick Sync Video acceleration) (codec h264)
 VFS..D magicyuv             MagicYUV video
 A....D aac                  AAC (Advanced Audio Coding)
 A....D aac_fixed            AAC (Advanced Audio Coding) (codec aac)
 A....D cook                 Cook / Cooker / Gecko (RealAudio G2)
 S..... srt                  SubRip subtitle (codec subrip)
`

// resetInputCodecs restores the decoder settings after the test.
func resetInputCodecs(t *testing.T) {
	t.Helper()

	inputCodecs.Lock()
	bin, exclude := inputCodecs.bin, inputCodecs.exclude
	inputCodecs.Unlock()

	t.Cleanup(func() {
		SetInputBin("")
		SetInputBin(bin)
		setInputCodecExclude(exclude)
	})

	SetInputBin("")
}

// fakeDecodersBin creates a program that counts its runs in the returned log file, prints the specified output
// and exits with the specified code.
func fakeDecodersBin(t *testing.T, output, code string) (bin, runs string) {
	t.Helper()

	dir := t.TempDir()
	bin, runs = filepath.Join(dir, "ffmpeg"), filepath.Join(dir, "runs.log")
	script := "#!/bin/sh\necho \"$*\" >> '" + runs + "'\ncat <<'EOF'\n" + output + "EOF\nexit " + code + "\n"

	// #nosec G306 -- the script must be executable.
	require.NoError(t, os.WriteFile(bin, []byte(script), 0o700))

	return bin, runs
}

// countRuns returns the number of lines in the specified log file.
func countRuns(fileName string) int {
	// #nosec G304 -- the file is created by the test.
	data, _ := os.ReadFile(fileName)
	return strings.Count(string(data), "\n")
}

func TestParseDecoders(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		decoders := parseDecoders(decodersOutput)
		require.Len(t, decoders, 10)
		assert.Equal(t, decoder{name: "libdav1d", codec: "av1"}, decoders[0])
		assert.Equal(t, decoder{name: "cfhd", codec: "cfhd"}, decoders[1])
		assert.Equal(t, decoder{name: "h264_qsv", codec: "h264"}, decoders[4])
		assert.Equal(t, decoder{name: "aac_fixed", codec: "aac"}, decoders[7])
	})
	t.Run("NoSeparator", func(t *testing.T) {
		assert.Empty(t, parseDecoders("Unrecognized option 'decoders'.\n"))
	})
	t.Run("NoDecoders", func(t *testing.T) {
		assert.Empty(t, parseDecoders("Decoders:\n ------\n\n"))
	})
}

func TestAllowedDecoders(t *testing.T) {
	decoders := parseDecoders(decodersOutput)

	t.Run("Names", func(t *testing.T) {
		list := allowedDecoders(decoders, video.NewFormats("cfhd, cook, magy, vfw, asf"))
		assert.Equal(t, "libdav1d,h264,h264_cuvid,h264_qsv,aac,aac_fixed,srt", list)
	})
	t.Run("AllDecodersOfCodec", func(t *testing.T) {
		list := allowedDecoders(decoders, video.NewFormats("avc, aac, av1"))
		assert.Equal(t, "cfhd,magicyuv,cook,srt", list)
	})
	t.Run("DecoderName", func(t *testing.T) {
		list := allowedDecoders(decoders, video.NewFormats("h264_qsv"))
		assert.Contains(t, strings.Split(list, ","), "h264")
		assert.NotContains(t, strings.Split(list, ","), "h264_qsv")
	})
	t.Run("None", func(t *testing.T) {
		assert.Equal(t, "none", allowedDecoders(decoders[1:2], video.NewFormats("cfhd")))
	})
}

func TestReadDecoders(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		bin, runs := fakeDecodersBin(t, decodersOutput, "0")
		decoders, err := readDecoders(bin)
		require.NoError(t, err)
		assert.Len(t, decoders, 10)
		assert.Equal(t, 1, countRuns(runs))
	})
	t.Run("FFmpeg", func(t *testing.T) {
		bin, err := exec.LookPath(FFmpegBin)
		if err != nil {
			t.Skip("ffmpeg not found")
		}
		decoders, err := readDecoders(bin)
		require.NoError(t, err)
		assert.Contains(t, decoders, decoder{name: "h264", codec: "h264"})
		assert.Contains(t, decoders, decoder{name: "aac", codec: "aac"})
	})
	t.Run("Failed", func(t *testing.T) {
		bin, _ := fakeDecodersBin(t, decodersOutput, "1")
		_, err := readDecoders(bin)
		assert.Error(t, err)
	})
	t.Run("NoDecoders", func(t *testing.T) {
		bin, _ := fakeDecodersBin(t, "Decoders:\n", "0")
		_, err := readDecoders(bin)
		assert.EqualError(t, err, "no decoders found")
	})
	t.Run("NotFound", func(t *testing.T) {
		_, err := readDecoders(filepath.Join(t.TempDir(), "ffmpeg"))
		assert.Error(t, err)
	})
}

func TestInputCodecWhitelist(t *testing.T) {
	resetInputCodecs(t)

	t.Run("ReadOnce", func(t *testing.T) {
		bin, runs := fakeDecodersBin(t, decodersOutput, "0")
		setInputCodecExclude(video.NewFormats("cfhd"))
		SetInputBin(bin)
		assert.Equal(t, 0, countRuns(runs))
		list := InputCodecWhitelist()
		assert.Equal(t, "libdav1d,h264,h264_cuvid,h264_qsv,magicyuv,aac,aac_fixed,cook,srt", list)
		assert.Equal(t, list, InputCodecWhitelist())
		SetInputBin(bin)
		setInputCodecExclude(video.NewFormats("cfhd, cook"))
		assert.Equal(t, "libdav1d,h264,h264_cuvid,h264_qsv,magicyuv,aac,aac_fixed,srt", InputCodecWhitelist())
		assert.Equal(t, 1, countRuns(runs))
	})
	t.Run("NothingExcluded", func(t *testing.T) {
		bin, runs := fakeDecodersBin(t, decodersOutput, "0")
		setInputCodecExclude(video.NewFormats(""))
		SetInputBin(bin)
		assert.Empty(t, InputCodecWhitelist())
		assert.Equal(t, 0, countRuns(runs))
	})
	t.Run("NoBinary", func(t *testing.T) {
		setInputCodecExclude(video.NewFormats("cfhd"))
		SetInputBin("")
		assert.Empty(t, InputCodecWhitelist())
	})
	t.Run("OtherBinary", func(t *testing.T) {
		setInputCodecExclude(video.NewFormats("cfhd"))
		first, _ := fakeDecodersBin(t, decodersOutput, "0")
		SetInputBin(first)
		assert.Contains(t, InputCodecWhitelist(), "h264_cuvid")
		second, _ := fakeDecodersBin(t, " ------\n VFS..D h264 H.264\n VF...D cfhd GoPro CineForm HD\n", "0")
		SetInputBin(second)
		assert.Equal(t, "h264", InputCodecWhitelist())
	})
	t.Run("Failure", func(t *testing.T) {
		orig := log
		logger, hook := logtest.NewNullLogger()
		log = logger
		t.Cleanup(func() { log = orig })

		bin, runs := fakeDecodersBin(t, "", "1")
		setInputCodecExclude(video.NewFormats("cfhd"))
		SetInputBin(bin)
		assert.Empty(t, InputCodecWhitelist())
		assert.Empty(t, InputCodecArgs())
		assert.Equal(t, []string{"-format_whitelist", InputFormatWhitelist(), "-i", "/a/b.mp4"}, InputArgs("/a/b.mp4"))
		assert.Equal(t, 1, countRuns(runs))

		// The decoders are requested again after a while, without another warning.
		inputCodecs.Lock()
		inputCodecs.retryAt = time.Now().Add(-time.Second)
		inputCodecs.Unlock()
		assert.Empty(t, InputCodecWhitelist())
		assert.Equal(t, 2, countRuns(runs))
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, logrus.WarnLevel, hook.LastEntry().Level)
	})
	t.Run("Concurrent", func(t *testing.T) {
		bin, runs := fakeDecodersBin(t, decodersOutput, "0")
		SetInputBin(bin)

		var wg sync.WaitGroup

		for range 8 {
			wg.Go(func() {
				SetInputExclude(video.NewFormats("cfhd"))
				assert.NotContains(t, strings.Split(InputCodecWhitelist(), ","), "cfhd")
			})
		}

		wg.Wait()
		assert.Equal(t, 1, countRuns(runs))
	})
}

func TestInputCodecArgs(t *testing.T) {
	resetInputCodecs(t)

	bin, _ := fakeDecodersBin(t, " ------\n VFS..D h264 H.264\n VF...D cfhd GoPro CineForm HD\n", "0")
	setInputCodecExclude(video.NewFormats("cfhd"))

	t.Run("Unknown", func(t *testing.T) {
		assert.Empty(t, InputCodecArgs())
	})
	t.Run("EveryInputFormat", func(t *testing.T) {
		SetInputBin(bin)
		expected := []string{"-codec_whitelist", "h264"}
		assert.Equal(t, expected, InputCodecArgs())
		for _, fileName := range []string{"/a/b.mp4", "/a/b.jpg", "/a/b.insp", "/a/b.insv", "/a/b.lrv", "/a/b.mjpeg"} {
			args := InputArgs(fileName)
			assert.Equal(t, append(expected, "-i", fileName), args[len(args)-4:])
		}
	})
}

func TestSetInputBin(t *testing.T) {
	resetInputCodecs(t)

	t.Run("Success", func(t *testing.T) {
		SetInputBin("/usr/bin/ffmpeg")
		assert.Equal(t, "/usr/bin/ffmpeg", inputCodecs.bin)
	})
}

func TestSetInputCodecExclude(t *testing.T) {
	resetInputCodecs(t)

	t.Run("SetInputExclude", func(t *testing.T) {
		SetInputExclude(video.NewFormats("cook"))
		assert.True(t, inputCodecs.exclude.Contains("cook"))
	})
}

func TestCleanOutput(t *testing.T) {
	t.Run("Codec", func(t *testing.T) {
		s := "[cfhd @ 0x1] Codec (cfhd) not on whitelist 'h264,hevc,aac'\n    Last message repeated 1 times\nError"
		assert.Equal(t, "[cfhd @ 0x1] Codec (cfhd) not on whitelist '...'\n    Last message repeated 1 times\nError", CleanOutput(s))
	})
	t.Run("Tail", func(t *testing.T) {
		message := "Codec (cfhd) not on whitelist '" + strings.Repeat("h264_qsv,", 20) + "aac'\nError"
		for limit := len(message) - 1; limit > 60; limit-- {
			tail := proc.NewTail(limit)
			_, _ = tail.Write([]byte(message))
			assert.NotContains(t, CleanOutput(tail.String()), "h264_qsv,h264_qsv", limit)
			assert.True(t, strings.HasSuffix(CleanOutput(tail.String()), "...'\nError"), limit)
		}
		assert.Equal(t, "[...] Error, failed", CleanOutput("[...] Error, failed"))
	})
	t.Run("CutOff", func(t *testing.T) {
		assert.Equal(t, "Codec (cfhd) not on whitelist '...\nError", CleanOutput("Codec (cfhd) not on whitelist 'h264,he\nError"))
	})
	t.Run("Unchanged", func(t *testing.T) {
		assert.Equal(t, "Invalid data found when processing input", CleanOutput("Invalid data found when processing input"))
		assert.Empty(t, CleanOutput(""))
	})
}

func TestLogCmd(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		cmd := exec.Command("ffmpeg", "-codec_whitelist", "h264,hevc", "-i", "/a/b c.mp4", "out.jpg")
		cmd.Path = "ffmpeg"
		assert.Equal(t, "ffmpeg -codec_whitelist ... -i /a/b c.mp4 out.jpg", LogCmd(cmd))
	})
	t.Run("Nil", func(t *testing.T) {
		assert.Empty(t, LogCmd(nil))
	})
}
