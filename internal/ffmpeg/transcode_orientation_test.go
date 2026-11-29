package ffmpeg

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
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

// testDisplayOptions sets the orientation and cropping that ProbeDisplay reports for the file.
func testDisplayOptions(t *testing.T, ffprobeBin, fileName string, opt *encode.Options) {
	t.Helper()

	display, err := ProbeDisplay(ffprobeBin, fileName, opt.MapVideo)
	require.NoError(t, err)

	opt.Orientation, opt.Crop, opt.CodecCrop = display.Orientation, display.Crop, display.CodecCrop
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

	// testSource is a video to rotate, with the size limit that keeps its frame size and whether VA-API
	// is expected to keep its frames on the GPU when they are rotated or upright.
	type testSource struct {
		fileName   string
		sizeLimit  int
		gpuRotated bool
		gpuUpright bool
	}

	vp9Name := fs.Abs("./testdata/25fps.vp9")

	// H.264 pads 1080 rows to 1088 coded rows, which some VA-API drivers do not crop when they rotate a frame.
	sources := map[string]testSource{
		"Vp9":        {vp9Name, 1500, true, true},
		"H264Padded": {testPaddedFixture(t, ffmpegBin, ""), 1920, false, true},
	}

	if encoder == encode.VaapiAvc {
		// Hardware frames cannot drop bitstream cropping at the top or left, so VA-API crops them in system memory.
		sources["H264CropTopLeft"] = testSource{testPaddedFixture(t, ffmpegBin, "h264_metadata=crop_left=16:crop_top=8"), 1920, false, false}

		// VA-API decodes formats without hardware support in software and uploads the frames.
		mpeg4Name := filepath.Join(t.TempDir(), "mpeg4.mp4")
		// #nosec G204 -- test arguments are constants and temporary paths.
		out, err := exec.Command(ffmpegBin, "-hide_banner", "-nostdin", "-y", "-i", vp9Name, "-c:v", "mpeg4", "-q:v", "2", mpeg4Name).CombinedOutput()
		require.NoError(t, err, string(out))
		sources["Mpeg4"] = testSource{mpeg4Name, 1500, true, true}
	}

	t.Run("BitstreamOrientation", func(t *testing.T) {
		// The display orientation SEI of H.264 is only visible in the decoded frames. VA-API may fail when
		// FFmpeg rebuilds its filter graph for the matrix, as the caller then retries in system memory.
		fixtureName := filepath.Join(t.TempDir(), "sei.mp4")
		// #nosec G204 -- test arguments are constants and temporary paths.
		out, err := exec.Command(ffmpegBin, "-hide_banner", "-nostdin", "-y", "-i", vp9Name, "-frames:v", "25",
			"-c:v", "libx264", "-bsf:v", "h264_metadata=display_orientation=insert:rotate=90", fixtureName).CombinedOutput()
		require.NoError(t, err, string(out))

		opt := encode.NewVideoOptions(ffmpegBin, encoder, 1500, encode.DefaultQuality, encode.PresetFast, device, "", "")
		testDisplayOptions(t, ffprobeBin, fixtureName, &opt)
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

	for name, src := range sources {
		for _, rotation := range []int{0, 90, 180, 270} {
			for _, hflip := range []bool{false, true} {
				t.Run(name+strconv.Itoa(rotation)+map[bool]string{false: "", true: "HFlip"}[hflip], func(t *testing.T) {
					fixtureName := testDisplayFixtureFrom(t, ffmpegBin, src.fileName, rotation, hflip)
					destName := filepath.Join(t.TempDir(), "dest.mp4")

					opt := encode.NewVideoOptions(ffmpegBin, encoder, src.sizeLimit, encode.DefaultQuality, encode.PresetFast, device, "", "")
					testDisplayOptions(t, ffprobeBin, fixtureName, &opt)

					cmd, _, err := TranscodeCmd(fixtureName, destName, opt)
					require.NoError(t, err)

					if encoder == encode.VaapiAvc {
						gpu := src.gpuRotated
						if opt.Orientation == encode.OrientationNormal {
							gpu = src.gpuUpright
						}

						assert.Equal(t, gpu, slices.Contains(cmd.Args, "-hwaccel_output_format"), "gpu frames")
					}

					out, err := cmd.CombinedOutput()
					require.NoError(t, err, string(out))

					psnr := testOrientationPsnr(t, ffmpegBin, destName, fixtureName)
					t.Logf("psnr %.1f dB, orientation %d", psnr, opt.Orientation)
					assert.Greater(t, psnr, 30.0, "orientation %d", opt.Orientation)

					// An upside-down transcode must not match, so the comparison would show a wrong orientation.
					if rotation == 180 && !hflip {
						control := testOrientationPsnr(t, ffmpegBin, destName, src.fileName)
						t.Logf("control psnr %.1f dB", control)
						assert.Less(t, control, 20.0, "control")
					}
				})
			}
		}
	}
}
