package ffmpeg

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/internal/meta"
	"github.com/photoprism/photoprism/pkg/proc"
)

// ProbeTimeout is the time limit for reading the stream metadata and first frame of a video file with ffprobe.
var ProbeTimeout = time.Minute

// probeSideData represents the stream and frame side data that ffprobe reports in JSON format.
type probeSideData struct {
	Type          string `json:"side_data_type"`
	DisplayMatrix string `json:"displaymatrix"`
	CropTop       int    `json:"crop_top"`
	CropBottom    int    `json:"crop_bottom"`
	CropLeft      int    `json:"crop_left"`
	CropRight     int    `json:"crop_right"`
}

// probeResult represents the streams and frames that ffprobe reports in JSON format.
type probeResult struct {
	Streams []struct {
		Index    int             `json:"index"`
		SideData []probeSideData `json:"side_data_list"`
	} `json:"streams"`
	Frames []struct {
		CropTop    *int            `json:"crop_top"`
		CropBottom *int            `json:"crop_bottom"`
		CropLeft   *int            `json:"crop_left"`
		CropRight  *int            `json:"crop_right"`
		SideData   []probeSideData `json:"side_data_list"`
	} `json:"frames"`
}

// Display describes how FFmpeg automatically transforms the decoded frames of a video stream for display.
type Display struct {
	Orientation int          // Exif orientation of the display matrix, or encode.OrientationUnknown.
	Crop        encode.Crop  // Container cropping, e.g. the clean aperture of a QuickTime file.
	CodecCrop   *encode.Crop // Bitstream cropping, e.g. the 8 rows that pad 1080p H.264 to 1088 rows, nil if not reported.
}

// Side data types that ffprobe reports for the container cropping of a stream and the display matrix of a frame.
const (
	sideDataFrameCropping = "Frame Cropping"
	sideDataDisplayMatrix = "3x3 displaymatrix"
)

// ProbeDisplay returns the orientation and cropping that FFmpeg automatically applies to display the video
// stream selected by mapVideo, with encode.OrientationUnknown and an error if they cannot be determined, e.g.
// because the display matrix is not a multiple of 90 degrees. The first frame is decoded without cropping, so
// it reports the bitstream cropping and also carries a display orientation stored in the bitstream (SEI).
func ProbeDisplay(ffprobeBin, fileName, mapVideo string) (display Display, err error) {
	display.Orientation = encode.OrientationUnknown

	if ffprobeBin == "" {
		return display, errors.New("ffprobe is not available")
	} else if fileName == "" {
		return display, errors.New("empty filename")
	}

	spec, err := streamSpecifier(mapVideo)

	if err != nil {
		return display, err
	}

	args := append([]string{"-v", "error", "-apply_cropping", "0", "-select_streams", spec, "-read_intervals", "%+#1", "-of", "json", "-show_entries",
		"stream=index:stream_side_data=side_data_type,crop_top,crop_bottom,crop_left,crop_right:" +
			"frame=crop_top,crop_bottom,crop_left,crop_right:frame_side_data=side_data_type,displaymatrix"},
		encode.InputFormatArgs(fileName)...)
	args = append(args, fileName)

	// #nosec G204 -- command arguments are built from validated options and paths.
	cmd := exec.Command(ffprobeBin, args...)

	stdout := proc.NewHead(meta.JSONFileLimit())
	stderr := proc.NewTail(0)
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	if err = proc.Run(cmd, ProbeTimeout); stdout.Exceeded() {
		return display, fmt.Errorf("ffprobe failed: %w", proc.ErrOutputTooLarge)
	} else if err != nil {
		if s := strings.TrimSpace(encode.CleanOutput(stderr.String())); s != "" {
			return display, fmt.Errorf("ffprobe failed: %s", s)
		}

		return display, fmt.Errorf("ffprobe failed: %w", err)
	}

	return parseProbeDisplay(stdout.Bytes())
}

// parseProbeDisplay returns the orientation and bitstream cropping of the first frame and the container
// cropping of the stream in the JSON output of ffprobe, see ProbeDisplay. More than one stream is rejected,
// since the video filter would apply the same transformation to all of them.
func parseProbeDisplay(data []byte) (display Display, err error) {
	var result probeResult

	unknown := Display{Orientation: encode.OrientationUnknown}

	if err = json.Unmarshal(data, &result); err != nil {
		return unknown, fmt.Errorf("ffprobe returned invalid json: %w", err)
	}

	switch {
	case len(result.Streams) == 0:
		return unknown, errors.New("no video stream found")
	case len(result.Streams) > 1:
		return unknown, errors.New("more than one video stream selected")
	case len(result.Frames) == 0:
		return unknown, errors.New("no video frame found")
	}

	for _, sd := range result.Streams[0].SideData {
		if sd.Type != sideDataFrameCropping {
			continue
		} else if sd.CropTop < 0 || sd.CropBottom < 0 || sd.CropLeft < 0 || sd.CropRight < 0 {
			return unknown, errors.New("invalid frame cropping")
		}

		display.Crop = encode.Crop{Top: sd.CropTop, Bottom: sd.CropBottom, Left: sd.CropLeft, Right: sd.CropRight}
	}

	frame := result.Frames[0]

	// Versions of ffprobe that do not report the bitstream cropping of frames omit the fields.
	if frame.CropTop != nil && frame.CropBottom != nil && frame.CropLeft != nil && frame.CropRight != nil {
		if *frame.CropTop < 0 || *frame.CropBottom < 0 || *frame.CropLeft < 0 || *frame.CropRight < 0 {
			return unknown, errors.New("invalid bitstream cropping")
		}

		display.CodecCrop = &encode.Crop{Top: *frame.CropTop, Bottom: *frame.CropBottom, Left: *frame.CropLeft, Right: *frame.CropRight}
	}

	display.Orientation = encode.OrientationNormal

	for _, sd := range frame.SideData {
		if sd.Type != sideDataDisplayMatrix {
			continue
		}

		m, matrixErr := parseDisplayMatrix(sd.DisplayMatrix)

		if matrixErr != nil {
			return unknown, matrixErr
		} else if display.Orientation = encode.DisplayMatrixOrientation(m); display.Orientation == encode.OrientationUnknown {
			return unknown, errors.New("unsupported display matrix")
		}
	}

	return display, nil
}

// streamSpecifier returns the ffprobe stream specifier for an FFmpeg "-map" value of the first input,
// e.g. "v:0" for "0:v:0" or "0:v:0?".
func streamSpecifier(mapVideo string) (string, error) {
	spec, found := strings.CutPrefix(strings.TrimSuffix(mapVideo, "?"), "0:")

	if !found || spec == "" || strings.ContainsAny(spec, "[] ") {
		return "", fmt.Errorf("unsupported video stream mapping %q", mapVideo)
	}

	return spec, nil
}

// parseDisplayMatrix parses the 3x3 display matrix in the hex dump format of ffprobe, i.e. three lines
// with an offset label followed by three integers each.
func parseDisplayMatrix(s string) (m [9]int32, err error) {
	var n int

	for line := range strings.SplitSeq(strings.TrimSpace(s), "\n") {
		_, values, found := strings.Cut(line, ":")

		if !found {
			return m, fmt.Errorf("invalid display matrix line %q", line)
		}

		for field := range strings.FieldsSeq(values) {
			if n >= len(m) {
				return m, errors.New("display matrix has too many values")
			}

			v, parseErr := strconv.ParseInt(field, 10, 32)

			if parseErr != nil {
				return m, fmt.Errorf("invalid display matrix value %q", field)
			}

			m[n] = int32(v)
			n++
		}
	}

	if n != len(m) {
		return m, fmt.Errorf("display matrix has %d values instead of %d", n, len(m))
	}

	return m, nil
}
