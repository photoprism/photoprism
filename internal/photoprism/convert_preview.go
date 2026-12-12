package photoprism

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/proc"
)

// UploadPreviewTimeout is the longest time upload screening spends converting one file to a
// temporary preview; conversion is stopped when it is reached.
const UploadPreviewTimeout = time.Minute

// uploadPreviewSize is the size of the rendition that upload screening classifies, the same as for indexing.
var uploadPreviewSize = thumb.SizeFit720

// uploadPreviewMinSide is the short side the default detector crops its input from, which a rendition of a
// wide or tall image keeps where the original has it.
const uploadPreviewMinSide = 256

// previewRendition renders screening renditions, overridden only in tests.
var previewRendition = thumb.Rendition

// TempPreview renders a request-scoped JPEG rendition of a media file for upload screening.
func (w *Convert) TempPreview(f *MediaFile) (fileName string, cleanup func(), err error) {
	if w == nil || w.conf == nil {
		return "", nil, fmt.Errorf("convert: no configuration provided")
	}

	return w.tempPreview(f, NewConvertBudget(w.previewBudget()))
}

// uploadPreviewLimit is the screening bound applied by previewBudget, overridden only in tests.
var uploadPreviewLimit = UploadPreviewTimeout

// previewBudget returns the time available for creating a temporary upload preview.
func (w *Convert) previewBudget() time.Duration {
	return uploadPreviewBudget(w.conf.ConvertTimeout(), uploadPreviewLimit)
}

// uploadPreviewBudget returns the smaller of the conversion timeout and the limit, or the limit
// when the conversion timeout is disabled, so that screening converters always have a deadline.
func uploadPreviewBudget(convertTimeout, limit time.Duration) time.Duration {
	if convertTimeout > 0 && convertTimeout < limit {
		return convertTimeout
	}

	return limit
}

// tempPreview renders a temporary JPEG rendition with libvips from images it reads natively and from
// the output of the converters otherwise, running them within the given budget or a new one if nil.
func (w *Convert) tempPreview(f *MediaFile, budget *ConvertBudget) (fileName string, cleanup func(), err error) {
	if w == nil || w.conf == nil {
		return "", nil, fmt.Errorf("convert: no configuration provided")
	}

	if budget == nil {
		budget = NewConvertBudget(w.previewBudget())
	}

	if f == nil || !f.Exists() || f.Empty() {
		return "", nil, fmt.Errorf("convert: invalid media file")
	}
	logName := clean.Log(filepath.Base(f.FileName()))

	tempDir, err := os.MkdirTemp(w.conf.TempPath(), "nsfw-preview-")
	if err != nil {
		return "", nil, fmt.Errorf("convert: failed to create preview directory for %s", logName)
	}

	// The directory is removed on every way out, including a panic, unless the caller owns it.
	owned := false
	removeDir := func() {
		if removeErr := os.RemoveAll(tempDir); removeErr != nil {
			log.Debugf("convert: failed to remove temporary preview of %s", logName)
		}
	}
	defer func() {
		if !owned {
			removeDir()
		}
	}()

	renditionName := filepath.Join(tempDir, "rendition.jpg")

	native := f.IsImageNative() || w.vipsJpegXL(f)

	if native {
		_, renderErr := previewRendition(f.FileName(), renditionName, uploadPreviewSize.Width, uploadPreviewSize.Height, uploadPreviewMinSide)
		if renderErr == nil {
			owned = true
			return renditionName, removeDir, nil
		}
		if errors.Is(renderErr, fs.ErrImageTooLarge) {
			log.Infof("convert: %s, creating a preview", clean.Error(renderErr))
		} else {
			log.Debugf("convert: creating a preview of %s (%s)", logName, clean.Error(renderErr))
		}
	}

	previewName := filepath.Join(tempDir, "preview.jpg")
	cmds, useMutex, err := w.JpegConvertCmds(f, previewName, "")
	if err != nil {
		return "", nil, err
	} else if native || !f.IsRaw() && w.conf.ImageMagickEnabled() && w.imageMagickExclude.Allow(f.Extension()) {
		// Embedded previews are screened only where indexing would show them too.
		cmds = withoutCmd(cmds, w.conf.ExifToolBin())
	}
	if useMutex {
		w.cmdMutex.Lock()
		defer w.cmdMutex.Unlock()
	}

	if previewFromCmds(cmds, previewName, renditionName, logName, budget, w.cmdEnv()) {
		owned = true
		return renditionName, removeDir, nil
	}

	if budget.Exhausted() {
		return "", nil, fmt.Errorf("convert: %w creating a preview of %s", proc.ErrTimeout, logName)
	}

	return "", nil, fmt.Errorf("convert: no usable preview for %s", logName)
}

// withoutCmd returns the conversion candidates that do not run the named program.
func withoutCmd(cmds ConvertCmds, bin string) ConvertCmds {
	result := NewConvertCmds()

	for _, candidate := range cmds {
		if bin == "" || filepath.Base(candidate.Cmd.Path) != filepath.Base(bin) {
			result = append(result, candidate)
		}
	}

	return result
}

// cmdEnv returns the environment variables for running conversion commands.
func (w *Convert) cmdEnv() []string {
	return []string{
		fmt.Sprintf("HOME=%s", w.conf.CmdCachePath()),
		fmt.Sprintf("LD_LIBRARY_PATH=%s", w.conf.CmdLibPath()),
	}
}

// previewFromCmds runs the candidates within the budget until one writes a JPEG to previewName, either
// directly or to stdout, from which a rendition can be rendered to renditionName, and reports whether one
// did. A nil env gives the commands an empty environment rather than the process environment.
func previewFromCmds(cmds ConvertCmds, previewName, renditionName, logName string, budget *ConvertBudget, env []string) bool {
	for _, candidate := range cmds {
		if budget.Exhausted() {
			return false
		}

		// Each candidate is judged on its own output, never on a file a previous one left behind.
		_ = os.Remove(previewName)
		_ = os.Remove(renditionName)
		var stdout, stderr bytes.Buffer
		candidate.Cmd.Stdout = &stdout
		candidate.Cmd.Stderr = &stderr
		candidate.Cmd.Env = append([]string{}, env...)
		cmdName := filepath.Base(candidate.Cmd.Path)
		if runErr := budget.Run(candidate.Cmd, nil); runErr != nil {
			if errors.Is(runErr, proc.ErrTimeout) {
				log.Warnf("convert: %s did not finish a preview of %s within the time allowed", cmdName, logName)
			} else {
				log.Debugf("convert: %s failed to create a preview of %s", cmdName, logName)
			}
			RemoveConvertOutput(previewName, candidate.Cmd)
			continue
		}
		if candidate.StderrRejected(stderr.String()) {
			continue
		}
		if !fs.FileExistsNotEmpty(previewName) {
			data := stdout.Bytes()
			if _, format, configErr := fs.DecodeImageConfigData(data); configErr != nil || format != "jpeg" {
				continue
			}
			if writeErr := os.WriteFile(previewName, data, fs.ModeFile); writeErr != nil {
				continue
			}
		}
		_, renderErr := previewRendition(previewName, renditionName, uploadPreviewSize.Width, uploadPreviewSize.Height, uploadPreviewMinSide)
		if renderErr == nil {
			_ = os.Remove(previewName)
			return true
		}
		log.Debugf("convert: %s in the %s preview of %s", clean.Error(renderErr), cmdName, logName)
	}

	return false
}
