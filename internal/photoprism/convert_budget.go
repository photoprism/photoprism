package photoprism

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/proc"
)

// ConvertBudget is the time available for converting one file, shared by the commands tried
// for it. Each run is charged against the remainder, so a chain of candidates cannot occupy
// the converter for the configured time once per candidate. A nil budget does not limit commands,
// so the Convert methods that run commands with a budget replace nil with one for their configured time.
type ConvertBudget struct {
	remaining time.Duration
	limited   bool
	parent    *ConvertBudget
}

// NewConvertBudget returns a budget for the given total, which may be 0 for no limit.
func NewConvertBudget(total time.Duration) *ConvertBudget {
	return &ConvertBudget{remaining: total, limited: total > 0}
}

// Remaining returns the time left in the budget, or 0 when it is not limited.
func (b *ConvertBudget) Remaining() time.Duration {
	if b == nil || !b.limited {
		return 0
	}

	if b.remaining < 0 {
		return 0
	}

	return b.remaining
}

// Half returns a budget for half of the remaining time, whose runs are charged to this budget as well, or this
// budget if it is not limited.
func (b *ConvertBudget) Half() *ConvertBudget {
	if b == nil || !b.limited {
		return b
	}

	return &ConvertBudget{remaining: b.Remaining() / 2, limited: true, parent: b}
}

// Exhausted reports whether a limited budget has no time left.
func (b *ConvertBudget) Exhausted() bool {
	return b != nil && b.limited && b.remaining <= 0
}

// Run executes the given command within the remaining budget and charges what it used.
//
// The stderr accessor is called only when the command fails, and its output is appended to the
// error, so a deadline stays recognizable to the caller.
func (b *ConvertBudget) Run(cmd *exec.Cmd, stderr func() string) error {
	if b == nil {
		return proc.Run(cmd, 0)
	}

	if b.Exhausted() {
		return fmt.Errorf("%w before %s ran", proc.ErrTimeout, proc.Name(cmd))
	}

	start := time.Now()
	err := proc.Run(cmd, b.Remaining())

	for p, elapsed := b, time.Since(start); p != nil; p = p.parent {
		if p.limited {
			p.remaining -= elapsed
		}
	}

	if err == nil {
		return nil
	}

	if stderr != nil {
		return withStderr(err, stderr())
	}

	return err
}

// withStderr appends the kept error output of a failed command to err, if there is any.
// It wraps rather than replaces err, since a stopped command has usually written to stderr too.
func withStderr(err error, stderr string) error {
	if s := strings.TrimSpace(encode.CleanOutput(stderr)); err != nil && s != "" {
		return fmt.Errorf("%w: %s", err, s)
	}

	return err
}

// runConvertCmd runs a conversion command within the budget once its decode estimate has been admitted. A heif-dec
// command writes to a new folder in tempDir, if not empty, from which the file of the primary image is moved,
// and a command with a file for standard input is run by runWithStdinFile.
func runConvertCmd(c *ConvertCmd, budget *ConvertBudget, stderr func() string, tempDir string) error {
	release, err := c.Admit()

	if err != nil {
		return err
	}

	defer release()

	if c.HeifOutput != "" && tempDir != "" {
		return runHeifDecode(c, budget, stderr, tempDir)
	}

	if c.StdinFile != "" {
		return runWithStdinFile(c, budget, stderr)
	}

	return budget.Run(c.Cmd, stderr)
}

// runWithStdinFile runs a conversion command with its input file on standard input. The file is open only while
// the command runs, and errors name it, since the command cannot.
func runWithStdinFile(c *ConvertCmd, budget *ConvertBudget, stderr func() string) error {
	file, err := os.Open(c.StdinFile)

	if err == nil {
		defer func() { _ = file.Close() }()

		c.Cmd.Stdin = file
		err = budget.Run(c.Cmd, stderr)
	}

	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(c.StdinFile), err)
	}

	return nil
}

// LogConvertError reports a failed conversion command, naming the deadline when one was hit so
// that a stopped command is distinguishable from input the tool could not read.
func LogConvertError(err error, cmd *exec.Cmd, logName string) {
	if err == nil {
		return
	}

	name := "converter"

	if cmd != nil {
		name = proc.Name(cmd)
	}

	if errors.Is(err, proc.ErrTimeout) {
		log.Warnf("convert: %s did not finish %s within the time allowed", name, logName)
		return
	}

	log.Debugf("convert: %s (%s)", clean.Error(err), name)
}

// RemoveConvertOutput deletes a conversion result that was not accepted, so that an incomplete
// file is not mistaken for a finished rendition by the next command or the next indexing pass.
func RemoveConvertOutput(fileName string, cmd *exec.Cmd) {
	if fileName == "" || !fs.FileExists(fileName) {
		return
	}

	if err := os.Remove(fileName); err != nil && !os.IsNotExist(err) {
		name := "converter"

		if cmd != nil {
			name = proc.Name(cmd)
		}

		log.Tracef("convert: %s (%s)", clean.Error(err), name)
	}
}

// RemuxOptions returns FFmpeg remux options carrying the configured transcoding budget, so a
// container rewrite is bounded the same way a transcode is.
func (w *Convert) RemuxOptions(container fs.Type, force bool) encode.Options {
	opt := encode.NewRemuxOptions(w.conf.FFmpegBin(), container, force)
	opt.Timeout = w.conf.TranscodeTimeout()

	return opt
}
