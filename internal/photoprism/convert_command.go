package photoprism

import (
	"os/exec"
	"strings"

	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/media/projection"
)

// ConvertCmd represents a command to be executed for converting a MediaFile.
// including any options to be used for this.
type ConvertCmd struct {
	Cmd               *exec.Cmd
	Orientation       media.Orientation
	SourceOrientation int
	VerifyImage       bool
	RejectStderr      []string
	Projection        projection.Type
	DecodeEstimate    int64
	HeifOutput        string
	HeifIndex         int
	HeifOutputs       int
	StdinFile         string
}

// String returns the conversion command as string e.g. for logging, so a caller needs no
// rendering of its own. A file for standard input is appended like in a shell.
func (c *ConvertCmd) String() string {
	if c.StdinFile != "" {
		return encode.LogCmd(c.Cmd) + " < " + clean.Log(c.StdinFile)
	}

	return encode.LogCmd(c.Cmd)
}

// WithOrientation sets the media Orientation after successful conversion.
func (c *ConvertCmd) WithOrientation(o media.Orientation) *ConvertCmd {
	c.Orientation = media.ParseOrientation(o, c.Orientation)
	return c
}

// ResetOrientation resets the media Orientation after successful conversion.
func (c *ConvertCmd) ResetOrientation() *ConvertCmd {
	return c.WithOrientation(media.ResetOrientation)
}

// WithSourceOrientation sets the EXIF orientation to write to output that has none. Values outside
// 2..8 clear it, since 1 is the default.
func (c *ConvertCmd) WithSourceOrientation(o int) *ConvertCmd {
	if o >= 2 && o <= 8 {
		c.SourceOrientation = o
	} else {
		c.SourceOrientation = 0
	}

	return c
}

// WithDecodeEstimate sets the memory the command is estimated to need, which is admitted within the decode
// memory budget before it runs.
func (c *ConvertCmd) WithDecodeEstimate(bytes int64) *ConvertCmd {
	c.DecodeEstimate = max(bytes, 0)
	return c
}

// Admit waits until the decode estimate of the command fits within the decode memory budget, and returns the
// function that releases it.
func (c *ConvertCmd) Admit() (release func(), err error) {
	return fs.AcquireDecode(c.DecodeEstimate)
}

// WithStdinFile sets the file that is passed to the command on standard input and opened when it runs.
func (c *ConvertCmd) WithStdinFile(fileName string) *ConvertCmd {
	c.StdinFile = fileName
	return c
}

// WithImageVerification marks the command's output for a decode check before acceptance,
// so corrupt embedded previews are rejected and the loop tries the next command.
func (c *ConvertCmd) WithImageVerification() *ConvertCmd {
	c.VerifyImage = true
	return c
}

// WithProjection records the visual projection of the command's output so it can be written to
// the generated file after a successful conversion, e.g. to tag a dewarped derivative equirectangular.
func (c *ConvertCmd) WithProjection(p projection.Type) *ConvertCmd {
	c.Projection = p
	return c
}

// WithStderrRejection rejects the command's output when the end of its stderr that callers keep
// (proc.TailLimit) contains any of the given substrings, even on a zero exit code, so the loop
// tries the next converter.
func (c *ConvertCmd) WithStderrRejection(patterns ...string) *ConvertCmd {
	c.RejectStderr = append(c.RejectStderr, patterns...)
	return c
}

// StderrRejected reports whether the given stderr output matches a rejection pattern.
func (c *ConvertCmd) StderrRejected(stderr string) bool {
	if stderr == "" {
		return false
	}

	for _, pattern := range c.RejectStderr {
		if pattern != "" && strings.Contains(stderr, pattern) {
			return true
		}
	}

	return false
}

// NewConvertCmd returns a new file converter command with default options.
func NewConvertCmd(cmd *exec.Cmd) *ConvertCmd {
	if cmd == nil {
		return nil
	}

	return &ConvertCmd{
		Cmd:         cmd,                   // File conversion command.
		Orientation: media.KeepOrientation, // Keep the orientation by default.
	}
}

// ConvertCmds represents a list of possible ConvertCommand commands for converting a MediaFile, sorted by priority.
type ConvertCmds []*ConvertCmd

// NewConvertCmds returns a new, empty list of ConvertCommand commands.
func NewConvertCmds() ConvertCmds {
	return make(ConvertCmds, 0, 8)
}
