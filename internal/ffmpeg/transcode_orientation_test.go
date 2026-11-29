package ffmpeg

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/pkg/fs"
)

// testPsnrAverage matches the average PSNR that the FFmpeg "psnr" filter logs, e.g. "average:38.1" or "average:inf".
var testPsnrAverage = regexp.MustCompile(`average:(inf|[0-9.]+)`)

// testOrientationPsnr returns the average PSNR of the transcoded file compared with the source as FFmpeg
// rotates it automatically, and fails the test if the frame sizes differ.
func testOrientationPsnr(t *testing.T, ffmpegBin, destName, srcName string) float64 {
	t.Helper()

	// #nosec G204 -- test arguments are constants and temporary paths.
	out, err := exec.Command(ffmpegBin, "-hide_banner", "-nostdin", "-i", destName, "-i", srcName,
		"-lavfi", "[0:v]setpts=N/25/TB[a];[1:v]setpts=N/25/TB[b];[a][b]psnr", "-f", "null", "-").CombinedOutput()
	require.NoError(t, err, string(out))

	m := testPsnrAverage.FindSubmatch(out)
	require.NotNil(t, m, string(out))

	if string(m[1]) == "inf" {
		return 100
	}

	psnr, err := strconv.ParseFloat(string(m[1]), 64)
	require.NoError(t, err)

	return psnr
}

// TestTranscodeCmd_Orientation checks that hardware encoders which keep frames on the GPU display rotated
// and mirrored videos like the automatic rotation of FFmpeg. It requires PHOTOPRISM_FFMPEG_TEST_ENCODER.
func TestTranscodeCmd_Orientation(t *testing.T) {
	var encoder encode.Encoder
	var device string

	switch os.Getenv("PHOTOPRISM_FFMPEG_TEST_ENCODER") {
	case "vaapi":
		encoder = encode.VaapiAvc
	case "intel":
		encoder, device = encode.IntelAvc, "/dev/dri/renderD128"
	default:
		t.Skip("requires PHOTOPRISM_FFMPEG_TEST_ENCODER=vaapi or intel")
	}

	ffmpegBin, ffprobeBin := testProbeBins(t)

	sources := map[string]string{"Vp9": fs.Abs("./testdata/25fps.vp9")}

	// VA-API decodes formats without hardware support in software and uploads the frames.
	if encoder == encode.VaapiAvc {
		mpeg4Name := filepath.Join(t.TempDir(), "mpeg4.mp4")
		// #nosec G204 -- test arguments are constants and temporary paths.
		out, err := exec.Command(ffmpegBin, "-hide_banner", "-nostdin", "-y", "-i", sources["Vp9"], "-c:v", "mpeg4", "-q:v", "2", mpeg4Name).CombinedOutput()
		require.NoError(t, err, string(out))
		sources["Mpeg4"] = mpeg4Name
	}

	t.Run("BitstreamOrientation", func(t *testing.T) {
		// The display orientation SEI of H.264 is only visible in the decoded frames. VA-API may fail when
		// FFmpeg rebuilds its filter graph for the matrix, as the caller then retries in system memory.
		fixtureName := filepath.Join(t.TempDir(), "sei.mp4")
		// #nosec G204 -- test arguments are constants and temporary paths.
		out, err := exec.Command(ffmpegBin, "-hide_banner", "-nostdin", "-y", "-i", sources["Vp9"], "-frames:v", "25",
			"-c:v", "libx264", "-bsf:v", "h264_metadata=display_orientation=insert:rotate=90", fixtureName).CombinedOutput()
		require.NoError(t, err, string(out))

		opt := encode.NewVideoOptions(ffmpegBin, encoder, 1500, encode.DefaultQuality, encode.PresetFast, device, "", "")
		opt.Orientation, opt.Crop, err = ProbeDisplay(ffprobeBin, fixtureName, opt.MapVideo)
		require.NoError(t, err)
		require.Equal(t, encode.OrientationRotate270, opt.Orientation)

		destName := filepath.Join(t.TempDir(), "dest.mp4")
		cmd, _, err := TranscodeCmd(fixtureName, destName, opt)
		require.NoError(t, err)

		if out, err = cmd.CombinedOutput(); err != nil && encoder == encode.VaapiAvc {
			t.Logf("vaapi: %s", err)
			return
		}

		require.NoError(t, err, string(out))
		assert.Greater(t, testOrientationPsnr(t, ffmpegBin, destName, fixtureName), 30.0)
	})

	for name, srcName := range sources {
		for _, rotation := range []int{0, 90, 180, 270} {
			for _, hflip := range []bool{false, true} {
				t.Run(name+strconv.Itoa(rotation)+map[bool]string{false: "", true: "HFlip"}[hflip], func(t *testing.T) {
					fixtureName := testDisplayFixtureFrom(t, ffmpegBin, srcName, rotation, hflip)
					destName := filepath.Join(t.TempDir(), "dest.mp4")

					opt := encode.NewVideoOptions(ffmpegBin, encoder, 1500, encode.DefaultQuality, encode.PresetFast, device, "", "")

					var err error
					opt.Orientation, opt.Crop, err = ProbeDisplay(ffprobeBin, fixtureName, opt.MapVideo)
					require.NoError(t, err)

					cmd, _, err := TranscodeCmd(fixtureName, destName, opt)
					require.NoError(t, err)

					out, err := cmd.CombinedOutput()
					require.NoError(t, err, string(out))

					psnr := testOrientationPsnr(t, ffmpegBin, destName, fixtureName)
					assert.Greater(t, psnr, 30.0, "orientation %d", opt.Orientation)
				})
			}
		}
	}
}
