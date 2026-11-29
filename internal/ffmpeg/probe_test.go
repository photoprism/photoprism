package ffmpeg

import (
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/pkg/fs"
)

// testDisplayFixture remuxes the VP9 test video with the given display rotation (counterclockwise
// degrees) and horizontal flip, and returns the path of the new file.
func testDisplayFixture(t *testing.T, ffmpegBin string, rotation int, hflip bool) string {
	return testDisplayFixtureFrom(t, ffmpegBin, fs.Abs("./testdata/25fps.vp9"), rotation, hflip)
}

// testDisplayFixtureFrom remuxes the source video with the given display rotation and horizontal flip.
func testDisplayFixtureFrom(t *testing.T, ffmpegBin, srcName string, rotation int, hflip bool) string {
	t.Helper()

	destName := filepath.Join(t.TempDir(), "display.mp4")
	args := []string{"-hide_banner", "-nostdin", "-y", "-display_rotation", strconv.Itoa(rotation)}

	if hflip {
		args = append(args, "-display_hflip")
	}

	args = append(args, "-i", srcName, "-c", "copy", destName)

	// #nosec G204 -- test arguments are constants and temporary paths.
	out, err := exec.Command(ffmpegBin, args...).CombinedOutput()
	require.NoError(t, err, string(out))

	return destName
}

// testProbeBins returns the ffmpeg and ffprobe binaries, or skips the test if either is missing.
func testProbeBins(t *testing.T) (ffmpegBin, ffprobeBin string) {
	t.Helper()

	var err error

	if ffmpegBin, err = exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not found")
	} else if ffprobeBin, err = exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not found")
	}

	return ffmpegBin, ffprobeBin
}

func TestProbeDisplay(t *testing.T) {
	ffmpegBin, ffprobeBin := testProbeBins(t)

	t.Run("NoDisplayMatrix", func(t *testing.T) {
		orientation, crop, err := ProbeDisplay(ffprobeBin, fs.Abs("./testdata/25fps.vp9"), encode.DefaultMapVideo)
		require.NoError(t, err)
		assert.Equal(t, encode.OrientationNormal, orientation)
		assert.True(t, crop.IsZero())
	})
	t.Run("Orientations", func(t *testing.T) {
		cases := []struct {
			rotation int
			hflip    bool
			expected int
		}{
			{0, false, encode.OrientationNormal},
			{0, true, encode.OrientationFlipH},
			{90, false, encode.OrientationRotate270},
			{90, true, encode.OrientationTransverse},
			{180, false, encode.OrientationRotate180},
			{180, true, encode.OrientationFlipV},
			{270, false, encode.OrientationRotate90},
			{270, true, encode.OrientationTranspose},
		}

		for _, c := range cases {
			fileName := testDisplayFixture(t, ffmpegBin, c.rotation, c.hflip)
			orientation, _, err := ProbeDisplay(ffprobeBin, fileName, "0:v:0?")
			require.NoError(t, err)
			assert.Equal(t, c.expected, orientation, "rotation %d, hflip %t", c.rotation, c.hflip)
		}
	})
	t.Run("BitstreamOrientation", func(t *testing.T) {
		// The display orientation SEI of H.264 is not part of the stream side data, only of the frames.
		destName := filepath.Join(t.TempDir(), "sei.mp4")
		// #nosec G204 -- test arguments are constants and temporary paths.
		out, err := exec.Command(ffmpegBin, "-hide_banner", "-nostdin", "-y", "-i", fs.Abs("./testdata/25fps.vp9"), "-frames:v", "5",
			"-c:v", "libx264", "-bsf:v", "h264_metadata=display_orientation=insert:rotate=90", destName).CombinedOutput()
		if err != nil {
			t.Skipf("cannot create test file: %s", out)
		}
		orientation, _, err := ProbeDisplay(ffprobeBin, destName, encode.DefaultMapVideo)
		require.NoError(t, err)
		assert.Equal(t, encode.OrientationRotate270, orientation)
	})
	t.Run("MultipleStreams", func(t *testing.T) {
		srcName := fs.Abs("./testdata/25fps.vp9")
		destName := filepath.Join(t.TempDir(), "two.mkv")
		// #nosec G204 -- test arguments are constants and temporary paths.
		out, err := exec.Command(ffmpegBin, "-hide_banner", "-nostdin", "-y", "-i", srcName, "-i", srcName,
			"-map", "0:v", "-map", "1:v", "-c", "copy", destName).CombinedOutput()
		require.NoError(t, err, string(out))
		orientation, _, err := ProbeDisplay(ffprobeBin, destName, "0:v")
		assert.ErrorContains(t, err, "more than one video stream selected")
		assert.Equal(t, encode.OrientationUnknown, orientation)
		orientation, _, err = ProbeDisplay(ffprobeBin, destName, "0:v:1")
		require.NoError(t, err)
		assert.Equal(t, encode.OrientationNormal, orientation)
	})
	t.Run("NoFFprobe", func(t *testing.T) {
		orientation, _, err := ProbeDisplay("", fs.Abs("./testdata/25fps.vp9"), encode.DefaultMapVideo)
		assert.Error(t, err)
		assert.Equal(t, encode.OrientationUnknown, orientation)
	})
	t.Run("NoFilename", func(t *testing.T) {
		orientation, _, err := ProbeDisplay(ffprobeBin, "", encode.DefaultMapVideo)
		assert.Error(t, err)
		assert.Equal(t, encode.OrientationUnknown, orientation)
	})
	t.Run("FileNotFound", func(t *testing.T) {
		orientation, _, err := ProbeDisplay(ffprobeBin, filepath.Join(t.TempDir(), "missing.mp4"), encode.DefaultMapVideo)
		assert.ErrorContains(t, err, "ffprobe failed")
		assert.Equal(t, encode.OrientationUnknown, orientation)
	})
	t.Run("NoVideoStream", func(t *testing.T) {
		orientation, _, err := ProbeDisplay(ffprobeBin, fs.Abs("./testdata/25fps.vp9"), "0:v:1")
		assert.ErrorContains(t, err, "no video stream found")
		assert.Equal(t, encode.OrientationUnknown, orientation)
	})
	t.Run("UnsupportedMapping", func(t *testing.T) {
		orientation, _, err := ProbeDisplay(ffprobeBin, fs.Abs("./testdata/25fps.vp9"), "[v]")
		assert.ErrorContains(t, err, "unsupported video stream mapping")
		assert.Equal(t, encode.OrientationUnknown, orientation)
	})
}

func TestParseProbeDisplay(t *testing.T) {
	t.Run("RotationAndCrop", func(t *testing.T) {
		// ffprobe output for an iPhone video with a clean aperture.
		data := `{"frames": [{"side_data_list": [
			{"side_data_type": "3x3 displaymatrix", "displaymatrix": "\n00000000:            0       65536           0\n00000001:       -65536           0           0\n00000002:     94371840           0  1073741824\n"},
			{"side_data_type": "H.26[45] User Data Unregistered SEI message"}
		]}], "streams": [{"index": 0, "side_data_list": [
			{"side_data_type": "Frame Cropping", "crop_top": 66, "crop_bottom": 66, "crop_left": 88, "crop_right": 88},
			{"side_data_type": "Display Matrix"}
		]}]}`
		orientation, crop, err := parseProbeDisplay([]byte(data))
		require.NoError(t, err)
		assert.Equal(t, encode.OrientationRotate90, orientation)
		assert.Equal(t, encode.Crop{Top: 66, Bottom: 66, Left: 88, Right: 88}, crop)
	})
	t.Run("NoSideData", func(t *testing.T) {
		orientation, crop, err := parseProbeDisplay([]byte(`{"frames": [{}], "streams": [{"index": 0, "side_data_list": [{"side_data_type": "CPB properties"}]}]}`))
		require.NoError(t, err)
		assert.Equal(t, encode.OrientationNormal, orientation)
		assert.True(t, crop.IsZero())
	})
	t.Run("UnsupportedMatrix", func(t *testing.T) {
		data := `{"frames": [{"side_data_list": [{"side_data_type": "3x3 displaymatrix", "displaymatrix": "\n00000000: 46341 46341 0\n00000001: -46341 46341 0\n00000002: 0 0 1073741824\n"}]}],
			"streams": [{"index": 0, "side_data_list": [{"side_data_type": "Frame Cropping", "crop_top": 8}]}]}`
		orientation, crop, err := parseProbeDisplay([]byte(data))
		assert.ErrorContains(t, err, "unsupported display matrix")
		assert.Equal(t, encode.OrientationUnknown, orientation)
		assert.True(t, crop.IsZero())
	})
	t.Run("InvalidMatrix", func(t *testing.T) {
		data := `{"frames": [{"side_data_list": [{"side_data_type": "3x3 displaymatrix", "displaymatrix": "0 1 2"}]}], "streams": [{"index": 0}]}`
		orientation, _, err := parseProbeDisplay([]byte(data))
		assert.Error(t, err)
		assert.Equal(t, encode.OrientationUnknown, orientation)
	})
	t.Run("InvalidCrop", func(t *testing.T) {
		data := `{"frames": [{}], "streams": [{"index": 0, "side_data_list": [{"side_data_type": "Frame Cropping", "crop_top": -1}]}]}`
		orientation, _, err := parseProbeDisplay([]byte(data))
		assert.ErrorContains(t, err, "invalid frame cropping")
		assert.Equal(t, encode.OrientationUnknown, orientation)
	})
	t.Run("InvalidJson", func(t *testing.T) {
		orientation, _, err := parseProbeDisplay([]byte("{"))
		assert.ErrorContains(t, err, "invalid json")
		assert.Equal(t, encode.OrientationUnknown, orientation)
	})
	t.Run("NoStreams", func(t *testing.T) {
		orientation, _, err := parseProbeDisplay([]byte(`{"frames": [{}], "streams": []}`))
		assert.ErrorContains(t, err, "no video stream found")
		assert.Equal(t, encode.OrientationUnknown, orientation)
	})
	t.Run("MultipleStreams", func(t *testing.T) {
		orientation, _, err := parseProbeDisplay([]byte(`{"frames": [{}], "streams": [{"index": 0}, {"index": 1}]}`))
		assert.ErrorContains(t, err, "more than one video stream selected")
		assert.Equal(t, encode.OrientationUnknown, orientation)
	})
	t.Run("NoFrames", func(t *testing.T) {
		orientation, _, err := parseProbeDisplay([]byte(`{"streams": [{"index": 0}]}`))
		assert.ErrorContains(t, err, "no video frame found")
		assert.Equal(t, encode.OrientationUnknown, orientation)
	})
}

func TestStreamSpecifier(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		spec, err := streamSpecifier(encode.DefaultMapVideo)
		require.NoError(t, err)
		assert.Equal(t, "v:0", spec)
	})
	t.Run("Optional", func(t *testing.T) {
		spec, err := streamSpecifier("0:v:1?")
		require.NoError(t, err)
		assert.Equal(t, "v:1", spec)
	})
	t.Run("OtherInput", func(t *testing.T) {
		_, err := streamSpecifier("1:v:0")
		assert.Error(t, err)
	})
	t.Run("Label", func(t *testing.T) {
		_, err := streamSpecifier("[out]")
		assert.Error(t, err)
	})
	t.Run("Empty", func(t *testing.T) {
		_, err := streamSpecifier("0:")
		assert.Error(t, err)
	})
}

func TestParseDisplayMatrix(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		m, err := parseDisplayMatrix("\n00000000:            0       65536           0\n00000001:       -65536           0           0\n00000002:            0           0  1073741824\n")
		require.NoError(t, err)
		assert.Equal(t, [9]int32{0, 65536, 0, -65536, 0, 0, 0, 0, 1073741824}, m)
	})
	t.Run("TooFewValues", func(t *testing.T) {
		_, err := parseDisplayMatrix("00000000: 0 65536 0\n00000001: -65536 0 0\n")
		assert.ErrorContains(t, err, "6 values instead of 9")
	})
	t.Run("TooManyValues", func(t *testing.T) {
		_, err := parseDisplayMatrix("00000000: 0 1 0 0\n00000001: 1 0 0\n00000002: 0 0 1\n")
		assert.ErrorContains(t, err, "too many values")
	})
	t.Run("NoOffset", func(t *testing.T) {
		_, err := parseDisplayMatrix("0 1 0")
		assert.ErrorContains(t, err, "invalid display matrix line")
	})
	t.Run("NotANumber", func(t *testing.T) {
		_, err := parseDisplayMatrix("00000000: 0 x 0")
		assert.ErrorContains(t, err, "invalid display matrix value")
	})
	t.Run("Overflow", func(t *testing.T) {
		_, err := parseDisplayMatrix("00000000: 0 4294967296 0")
		assert.ErrorContains(t, err, "invalid display matrix value")
	})
}
