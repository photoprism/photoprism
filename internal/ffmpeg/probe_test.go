package ffmpeg

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/proc"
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

// testPaddedFixture creates a 1080p H.264 video, which is coded with 1088 rows, and applies the optional
// bitstream filter to it.
func testPaddedFixture(t *testing.T, ffmpegBin, bsf string) string {
	t.Helper()

	destName := filepath.Join(t.TempDir(), "padded.mp4")
	args := []string{"-hide_banner", "-nostdin", "-y", "-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=25", "-frames:v", "25",
		"-c:v", "libx264", "-pix_fmt", "yuv420p"}

	if bsf != "" {
		args = append(args, "-bsf:v", bsf)
	}

	// #nosec G204 -- test arguments are constants and temporary paths.
	out, err := exec.Command(ffmpegBin, append(args, destName)...).CombinedOutput()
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

// TestProbeDisplay_OutputLimit verifies that ffprobe output above the JSON limit is refused.
func TestProbeDisplay_OutputLimit(t *testing.T) {
	t.Run("AboveLimit", func(t *testing.T) {
		t.Setenv("PHOTOPRISM_JSON_LIMIT", "1024")
		script := filepath.Join(t.TempDir(), "ffprobe")
		require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\nhead -c 100000 /dev/zero | tr '\\0' ' '\necho '{}'\n"), 0o700)) //nolint:gosec // test script
		_, err := ProbeDisplay(script, fs.Abs("./testdata/25fps.vp9"), encode.DefaultMapVideo)
		assert.ErrorIs(t, err, proc.ErrOutputTooLarge)
	})
	t.Run("WithinLimit", func(t *testing.T) {
		t.Setenv("PHOTOPRISM_JSON_LIMIT", "1024")
		script := filepath.Join(t.TempDir(), "ffprobe")
		require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\necho '{\"streams\":[{\"index\":0}],\"frames\":[]}'\n"), 0o700)) //nolint:gosec // test script
		_, err := ProbeDisplay(script, fs.Abs("./testdata/25fps.vp9"), encode.DefaultMapVideo)
		assert.NotErrorIs(t, err, proc.ErrOutputTooLarge)
	})
}

// TestProbeDisplay_StderrTail verifies that a failing ffprobe is reported with the end of its error output.
func TestProbeDisplay_StderrTail(t *testing.T) {
	t.Run("StderrTail", func(t *testing.T) {
		// A failing ffprobe that floods stderr is reported with the end of its output.
		script := filepath.Join(t.TempDir(), "ffprobe")
		require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\nhead -c 1000000 /dev/zero | tr '\\0' 'a' >&2\necho 'Invalid data found when processing input' >&2\nexit 1\n"), 0o700)) //nolint:gosec // test script
		_, err := ProbeDisplay(script, fs.Abs("./testdata/25fps.vp9"), encode.DefaultMapVideo)
		require.Error(t, err)
		assert.True(t, strings.HasSuffix(err.Error(), "Invalid data found when processing input"))
		assert.Contains(t, err.Error(), proc.TailPrefix)
		assert.Less(t, len(err.Error()), proc.TailLimit+100)
	})
}

func TestProbeDisplay(t *testing.T) {
	ffmpegBin, ffprobeBin := testProbeBins(t)

	t.Run("NoDisplayMatrix", func(t *testing.T) {
		display, err := ProbeDisplay(ffprobeBin, fs.Abs("./testdata/25fps.vp9"), encode.DefaultMapVideo)
		require.NoError(t, err)
		assert.Equal(t, encode.OrientationNormal, display.Orientation)
		assert.True(t, display.Crop.IsZero())
		assert.Equal(t, &encode.Crop{}, display.CodecCrop)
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
			display, err := ProbeDisplay(ffprobeBin, fileName, "0:v:0?")
			require.NoError(t, err)
			assert.Equal(t, c.expected, display.Orientation, "rotation %d, hflip %t", c.rotation, c.hflip)
		}
	})
	t.Run("BitstreamCropping", func(t *testing.T) {
		// H.264 encodes 1080 rows as 1088 coded rows, with the 8 rows of padding cropped at the bottom.
		paddedName := testPaddedFixture(t, ffmpegBin, "")
		display, err := ProbeDisplay(ffprobeBin, testDisplayFixtureFrom(t, ffmpegBin, paddedName, 90, false), encode.DefaultMapVideo)
		require.NoError(t, err)
		assert.Equal(t, encode.OrientationRotate270, display.Orientation)
		assert.True(t, display.Crop.IsZero())
		assert.Equal(t, &encode.Crop{Bottom: 8}, display.CodecCrop)

		// Cropping at the top and left is stored in the bitstream the same way.
		display, err = ProbeDisplay(ffprobeBin, testPaddedFixture(t, ffmpegBin, "h264_metadata=crop_left=16:crop_top=8"), encode.DefaultMapVideo)
		require.NoError(t, err)
		assert.Equal(t, encode.OrientationNormal, display.Orientation)
		assert.Equal(t, &encode.Crop{Top: 8, Bottom: 8, Left: 16}, display.CodecCrop)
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
		display, err := ProbeDisplay(ffprobeBin, destName, encode.DefaultMapVideo)
		require.NoError(t, err)
		assert.Equal(t, encode.OrientationRotate270, display.Orientation)
	})
	t.Run("MultipleStreams", func(t *testing.T) {
		srcName := fs.Abs("./testdata/25fps.vp9")
		destName := filepath.Join(t.TempDir(), "two.mkv")
		// #nosec G204 -- test arguments are constants and temporary paths.
		out, err := exec.Command(ffmpegBin, "-hide_banner", "-nostdin", "-y", "-i", srcName, "-i", srcName,
			"-map", "0:v", "-map", "1:v", "-c", "copy", destName).CombinedOutput()
		require.NoError(t, err, string(out))
		display, err := ProbeDisplay(ffprobeBin, destName, "0:v")
		assert.ErrorContains(t, err, "more than one video stream selected")
		assert.Equal(t, encode.OrientationUnknown, display.Orientation)
		display, err = ProbeDisplay(ffprobeBin, destName, "0:v:1")
		require.NoError(t, err)
		assert.Equal(t, encode.OrientationNormal, display.Orientation)
	})
	t.Run("NoFFprobe", func(t *testing.T) {
		display, err := ProbeDisplay("", fs.Abs("./testdata/25fps.vp9"), encode.DefaultMapVideo)
		assert.Error(t, err)
		assert.Equal(t, encode.OrientationUnknown, display.Orientation)
	})
	t.Run("NoFilename", func(t *testing.T) {
		display, err := ProbeDisplay(ffprobeBin, "", encode.DefaultMapVideo)
		assert.Error(t, err)
		assert.Equal(t, encode.OrientationUnknown, display.Orientation)
	})
	t.Run("FileNotFound", func(t *testing.T) {
		display, err := ProbeDisplay(ffprobeBin, filepath.Join(t.TempDir(), "missing.mp4"), encode.DefaultMapVideo)
		assert.ErrorContains(t, err, "ffprobe failed")
		assert.Equal(t, encode.OrientationUnknown, display.Orientation)
	})
	t.Run("NoVideoStream", func(t *testing.T) {
		display, err := ProbeDisplay(ffprobeBin, fs.Abs("./testdata/25fps.vp9"), "0:v:1")
		assert.ErrorContains(t, err, "no video stream found")
		assert.Equal(t, encode.OrientationUnknown, display.Orientation)
	})
	t.Run("UnsupportedMapping", func(t *testing.T) {
		display, err := ProbeDisplay(ffprobeBin, fs.Abs("./testdata/25fps.vp9"), "[v]")
		assert.ErrorContains(t, err, "unsupported video stream mapping")
		assert.Equal(t, encode.OrientationUnknown, display.Orientation)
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
		display, err := parseProbeDisplay([]byte(data))
		require.NoError(t, err)
		assert.Equal(t, encode.OrientationRotate90, display.Orientation)
		assert.Equal(t, encode.Crop{Top: 66, Bottom: 66, Left: 88, Right: 88}, display.Crop)
	})
	t.Run("BitstreamCropping", func(t *testing.T) {
		data := `{"frames": [{"crop_top": 0, "crop_bottom": 8, "crop_left": 0, "crop_right": 0}], "streams": [{"index": 0}]}`
		display, err := parseProbeDisplay([]byte(data))
		require.NoError(t, err)
		assert.Equal(t, encode.OrientationNormal, display.Orientation)
		assert.True(t, display.Crop.IsZero())
		assert.Equal(t, &encode.Crop{Bottom: 8}, display.CodecCrop)
	})
	t.Run("BitstreamCroppingNotReported", func(t *testing.T) {
		// Versions of ffprobe that do not report the cropping of frames omit the fields.
		data := `{"frames": [{"crop_bottom": 8}], "streams": [{"index": 0}]}`
		display, err := parseProbeDisplay([]byte(data))
		require.NoError(t, err)
		assert.Equal(t, encode.OrientationNormal, display.Orientation)
		assert.Nil(t, display.CodecCrop)
	})
	t.Run("InvalidBitstreamCropping", func(t *testing.T) {
		data := `{"frames": [{"crop_top": 0, "crop_bottom": 8, "crop_left": -16, "crop_right": 0}],
			"streams": [{"index": 0, "side_data_list": [{"side_data_type": "Frame Cropping", "crop_top": 8}]}]}`
		display, err := parseProbeDisplay([]byte(data))
		assert.ErrorContains(t, err, "invalid bitstream cropping")
		assert.Equal(t, Display{Orientation: encode.OrientationUnknown}, display)
	})
	t.Run("NoSideData", func(t *testing.T) {
		display, err := parseProbeDisplay([]byte(`{"frames": [{}], "streams": [{"index": 0, "side_data_list": [{"side_data_type": "CPB properties"}]}]}`))
		require.NoError(t, err)
		assert.Equal(t, encode.OrientationNormal, display.Orientation)
		assert.True(t, display.Crop.IsZero())
		assert.Nil(t, display.CodecCrop)
	})
	t.Run("UnsupportedMatrix", func(t *testing.T) {
		data := `{"frames": [{"side_data_list": [{"side_data_type": "3x3 displaymatrix", "displaymatrix": "\n00000000: 46341 46341 0\n00000001: -46341 46341 0\n00000002: 0 0 1073741824\n"}]}],
			"streams": [{"index": 0, "side_data_list": [{"side_data_type": "Frame Cropping", "crop_top": 8}]}]}`
		display, err := parseProbeDisplay([]byte(data))
		assert.ErrorContains(t, err, "unsupported display matrix")
		assert.Equal(t, encode.OrientationUnknown, display.Orientation)
		assert.True(t, display.Crop.IsZero())
	})
	t.Run("InvalidMatrix", func(t *testing.T) {
		data := `{"frames": [{"crop_bottom": 8, "side_data_list": [{"side_data_type": "3x3 displaymatrix", "displaymatrix": "0 1 2"}]}], "streams": [{"index": 0}]}`
		display, err := parseProbeDisplay([]byte(data))
		assert.Error(t, err)
		assert.Equal(t, Display{Orientation: encode.OrientationUnknown}, display)
	})
	t.Run("InvalidCrop", func(t *testing.T) {
		data := `{"frames": [{}], "streams": [{"index": 0, "side_data_list": [{"side_data_type": "Frame Cropping", "crop_top": -1}]}]}`
		display, err := parseProbeDisplay([]byte(data))
		assert.ErrorContains(t, err, "invalid frame cropping")
		assert.Equal(t, encode.OrientationUnknown, display.Orientation)
	})
	t.Run("InvalidJson", func(t *testing.T) {
		display, err := parseProbeDisplay([]byte("{"))
		assert.ErrorContains(t, err, "invalid json")
		assert.Equal(t, encode.OrientationUnknown, display.Orientation)
	})
	t.Run("NoStreams", func(t *testing.T) {
		display, err := parseProbeDisplay([]byte(`{"frames": [{}], "streams": []}`))
		assert.ErrorContains(t, err, "no video stream found")
		assert.Equal(t, encode.OrientationUnknown, display.Orientation)
	})
	t.Run("MultipleStreams", func(t *testing.T) {
		display, err := parseProbeDisplay([]byte(`{"frames": [{}], "streams": [{"index": 0}, {"index": 1}]}`))
		assert.ErrorContains(t, err, "more than one video stream selected")
		assert.Equal(t, encode.OrientationUnknown, display.Orientation)
	})
	t.Run("NoFrames", func(t *testing.T) {
		display, err := parseProbeDisplay([]byte(`{"streams": [{"index": 0}]}`))
		assert.ErrorContains(t, err, "no video frame found")
		assert.Equal(t, encode.OrientationUnknown, display.Orientation)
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
