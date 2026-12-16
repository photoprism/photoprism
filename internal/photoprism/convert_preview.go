package photoprism

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/photoprism/photoprism/internal/ffmpeg"
	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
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

// maxPreviewSidecars is the number of related XMP sidecars a RAW file is developed with for screening.
const maxPreviewSidecars = 4

// previewRendition renders screening renditions, overridden only in tests.
var previewRendition = thumb.Rendition

// TempPreviews renders request-scoped JPEG renditions of the previews indexing may show for a media file: one
// for most files, and for RAW files each embedded preview and the developed image, with and without a sidecar.
// Names returned with an error are the renditions rendered before it occurred; cleanup removes them.
func (w *Convert) TempPreviews(f *MediaFile) (fileNames []string, cleanup func(), err error) {
	if w == nil || w.conf == nil {
		return nil, nil, fmt.Errorf("convert: no configuration provided")
	}

	return w.tempPreviews(f, NewConvertBudget(w.previewBudget()))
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

// tempPreviews renders temporary JPEG renditions with libvips from images it reads natively and from
// the output of the converters otherwise, running them within the given budget or a new one if nil.
func (w *Convert) tempPreviews(f *MediaFile, budget *ConvertBudget) (fileNames []string, cleanup func(), err error) {
	if w == nil || w.conf == nil {
		return nil, nil, fmt.Errorf("convert: no configuration provided")
	}

	if budget == nil {
		budget = NewConvertBudget(w.previewBudget())
	}

	if f == nil || !f.Exists() || f.Empty() {
		return nil, nil, fmt.Errorf("convert: invalid media file")
	}
	logName := clean.Log(filepath.Base(f.FileName()))

	// An image that indexing refuses for its declared geometry is not rendered by the converters either.
	if err = f.CheckPixelBudget(); err != nil {
		log.Infof("convert: %s", clean.Error(err))
		return nil, nil, err
	}

	tempDir, err := os.MkdirTemp(w.conf.TempPath(), "nsfw-preview-")
	if err != nil {
		return nil, nil, fmt.Errorf("convert: failed to create preview directory for %s", logName)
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

	native := f.IsImageNative() && !f.heifExternal() || w.vipsJpegXL(f)

	if native {
		_, renderErr := previewRendition(f.FileName(), renditionName, uploadPreviewSize.Width, uploadPreviewSize.Height, uploadPreviewMinSide)
		if renderErr == nil {
			owned = true
			return []string{renditionName}, removeDir, nil
		}
		if errors.Is(renderErr, fs.ErrImageTooLarge) {
			log.Infof("convert: %s, creating a preview", clean.Error(renderErr))
		} else {
			log.Debugf("convert: creating a preview of %s (%s)", logName, clean.Error(renderErr))
		}
	}

	// RAW files are developed with the XMP sidecars the import may pair with them, and otherwise with one
	// without edits, since Darktable reads a sidecar named after the file when it is given none.
	var xmpNames []string
	xmpName, emptyName := "", ""
	if f.IsRaw() {
		if emptyName, err = writeEmptyXmp(tempDir); err != nil {
			return nil, nil, fmt.Errorf("convert: failed to prepare a preview of %s", logName)
		}
		if xmpNames = w.relatedXmps(f); len(xmpNames) > 0 {
			xmpName = xmpNames[0]
		} else {
			xmpName = emptyName
		}
	}

	// The preview of a video is taken at an offset that depends on the duration in the ExifTool JSON, which indexing
	// reads too, so it is created first and stays cached for the import. It gets half of the budget, so that the
	// previews can still be rendered if it does not finish.
	if f.IsVideo() || fs.IsAnimatedImage(f.FileName()) {
		if jsonErr := f.createExifToolJson(w, budget.Half()); jsonErr != nil {
			log.Debugf("convert: %s", clean.Error(jsonErr))
		}
	}

	cmds, previewName, useMutex, err := w.previewCmds(f, tempDir, xmpName)
	if err != nil {
		return nil, nil, err
	} else if native || !f.IsRaw() && w.conf.ImageMagickEnabled() && w.imageMagickExclude.Allow(f.Extension()) {
		// Embedded previews are screened only where indexing would show them too.
		_, cmds = splitCmds(cmds, w.conf.ExifToolBin())
	}
	if useMutex {
		w.cmdMutex.Lock()
		defer w.cmdMutex.Unlock()
	}

	// Indexing shows the first usable candidate, so one rendition stands for all of them; for RAW files
	// each embedded preview indexing falls back to is rendered as well.
	sidecarsExceeded := false
	type group struct {
		cmds ConvertCmds
		name string
	}
	groups := []group{{cmds, renditionName}}
	if f.IsRaw() {
		embedded, developers := splitCmds(cmds, w.conf.ExifToolBin())
		groups = nil
		for i, candidate := range embedded {
			groups = append(groups, group{ConvertCmds{candidate}, filepath.Join(tempDir, fmt.Sprintf("embedded-%d.jpg", i+1))})
		}
		groups = append(groups, group{developers, renditionName})

		// Darktable, which alone reads sidecars, also develops the file with each other related sidecar and
		// without one, since the import may pair any of them with it.
		if darktable, _ := splitCmds(developers, w.conf.DarktableBin()); len(xmpNames) > 0 && len(darktable) > 0 {
			others := append(slices.Clone(xmpNames[1:min(len(xmpNames), maxPreviewSidecars)]), emptyName)
			for i, other := range others {
				name := fmt.Sprintf("rendition-%d.jpg", i+2)
				if other == emptyName {
					name = "rendition-default.jpg"
				}
				if otherCmds, _, otherErr := w.JpegConvertCmds(f, previewName, other); otherErr == nil {
					_, otherDevelopers := splitCmds(otherCmds, w.conf.ExifToolBin())
					groups = append(groups, group{otherDevelopers, filepath.Join(tempDir, name)})
				}
			}
			sidecarsExceeded = len(xmpNames) > maxPreviewSidecars
		}
	}

	// Without the duration from its ExifTool JSON, a video is also screened at each other offset its preview may be
	// taken from.
	if f.IsVideo() && f.Duration() <= 0 && !w.conf.DisableExifTool() && w.conf.FFmpegEnabled() && w.FFmpegAllowed(f) {
		for i, d := range previewOffsetDurations {
			cmd := NewConvertCmd(ffmpeg.ExtractJpegImageCmd(f.FileName(), previewName, encode.NewPreviewImageOptions(w.conf.FFmpegBin(), d)))
			groups = append(groups, group{ConvertCmds{cmd}, filepath.Join(tempDir, fmt.Sprintf("offset-%d.jpg", i+1))})
		}
	}

	missed, refused := false, false
	for _, g := range groups {
		if len(g.cmds) == 0 {
			continue
		}
		rendered, limited := previewFromCmds(g.cmds, previewName, g.name, logName, budget, w.cmdEnv(tempDir), previewOutputLimit(w.conf.OriginalsLimitBytes()))
		refused = refused || limited
		switch {
		case rendered:
			fileNames = append(fileNames, g.name)
		case budget.Exhausted():
			missed = true
		}
	}

	switch {
	case missed:
		err = fmt.Errorf("convert: %w creating a preview of %s", proc.ErrTimeout, logName)
	case sidecarsExceeded:
		err = fmt.Errorf("convert: %s has more sidecars than are screened", logName)
	case refused:
		err = fmt.Errorf("convert: a preview of %s could not be rendered within the decode limits", logName)
	case len(fileNames) == 0:
		err = fmt.Errorf("convert: no usable preview for %s", logName)
	}

	if len(fileNames) == 0 {
		return nil, nil, err
	}

	owned = true
	return fileNames, removeDir, err
}

// previewOffsetDurations are durations for which encode.NewPreviewImageOptions returns each nonzero preview offset.
var previewOffsetDurations = []time.Duration{2 * time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

// emptyXmp is an XMP sidecar with an empty Darktable history, which develops a file without edits.
const emptyXmp = `<?xml version="1.0" encoding="UTF-8"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about="" xmlns:darktable="http://darktable.sf.net/" darktable:xmp_version="5" darktable:history_end="0"><darktable:history><rdf:Seq/></darktable:history></rdf:Description></rdf:RDF></x:xmpmeta>
`

// writeEmptyXmp writes the empty sidecar to dir and returns its file name.
func writeEmptyXmp(dir string) (string, error) {
	fileName := filepath.Join(dir, "empty.xmp")

	if err := os.WriteFile(fileName, []byte(emptyXmp), fs.ModeFile); err != nil {
		return "", err
	}

	return fileName, nil
}

// relatedXmps returns the XMP sidecars among the related files the import moves with a media file, the one the
// import pairs with the file first, since any of them may be paired with a RAW file.
func (w *Convert) relatedXmps(f *MediaFile) (fileNames []string) {
	related, err := f.RelatedFiles(w.conf.Settings().StackSequences())

	if err != nil {
		return nil
	}

	for file, sidecar := range xmpPairs(related.Files) {
		if file.FileName() == f.FileName() {
			fileNames = append(fileNames, sidecar.FileName())
		}
	}

	for _, file := range related.Files {
		if file.IsXMP() && !slices.Contains(fileNames, file.FileName()) {
			fileNames = append(fileNames, file.FileName())
		}
	}

	return fileNames
}

// splitCmds separates the conversion candidates that run the named program from the others, keeping their order.
func splitCmds(cmds ConvertCmds, bin string) (matching, other ConvertCmds) {
	matching, other = NewConvertCmds(), NewConvertCmds()

	for _, candidate := range cmds {
		if bin != "" && proc.Name(candidate.Cmd) == filepath.Base(bin) {
			matching = append(matching, candidate)
		} else {
			other = append(other, candidate)
		}
	}

	return matching, other
}

// previewCmds returns the converter commands for a screening preview in tempDir and the preview file name:
// those that render the PNG preview indexing shows for vector graphics, and the JPEG commands otherwise.
func (w *Convert) previewCmds(f *MediaFile, tempDir, xmpName string) (cmds ConvertCmds, previewName string, useMutex bool, err error) {
	if f.IsVector() {
		previewName = filepath.Join(tempDir, "preview.png")
		cmds, useMutex, err = w.PngConvertCmds(f, previewName)
	} else {
		previewName = filepath.Join(tempDir, "preview.jpg")
		cmds, useMutex, err = w.JpegConvertCmds(f, previewName, xmpName)
	}

	return cmds, previewName, useMutex, err
}

// cmdEnv returns the environment variables for running conversion commands, with tempDir as the folder for
// the temporary files of ImageMagick and its delegates, if not empty, so that they are removed with it.
func (w *Convert) cmdEnv(tempDir string) []string {
	env := []string{
		fmt.Sprintf("HOME=%s", w.conf.CmdCachePath()),
		fmt.Sprintf("LD_LIBRARY_PATH=%s", w.conf.CmdLibPath()),
	}

	if tempDir != "" {
		env = append(env, fmt.Sprintf("MAGICK_TEMPORARY_PATH=%s", tempDir), fmt.Sprintf("TMPDIR=%s", tempDir))
	}

	return env
}

// previewFromCmds runs the candidates within the budget until one writes an image to previewName, or a JPEG to
// stdout of at most outputLimit bytes, from which a rendition can be rendered to renditionName, and reports whether
// one did and whether an image was refused by the decode limits. A nil env gives the commands an empty environment.
func previewFromCmds(cmds ConvertCmds, previewName, renditionName, logName string, budget *ConvertBudget, env []string, outputLimit int64) (rendered, limited bool) {
	for _, candidate := range cmds {
		if budget.Exhausted() {
			return false, limited
		}

		// Each candidate is judged on its own output, never on a file a previous one left behind.
		_ = os.Remove(previewName)
		_ = os.Remove(renditionName)
		stdout := proc.NewHead(outputLimit)
		stderr := proc.NewTail(0)
		candidate.Cmd.Stdout = stdout
		candidate.Cmd.Stderr = stderr
		candidate.Cmd.Env = append([]string{}, env...)
		cmdName := proc.Name(candidate.Cmd)
		if runErr := runConvertCmd(candidate, budget, nil, filepath.Dir(previewName)); runErr != nil {
			if errors.Is(runErr, proc.ErrTimeout) {
				log.Warnf("convert: %s did not finish a preview of %s within the time allowed", cmdName, logName)
			} else if stdout.Exceeded() {
				log.Debugf("convert: %s failed to create a preview of %s (%s)", cmdName, logName, proc.ErrOutputTooLarge)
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
			return true, limited
		}
		limited = limited || errors.Is(renderErr, fs.ErrImageTooLarge) || errors.Is(renderErr, fs.ErrImageTooComplex) || errors.Is(renderErr, fs.ErrDecodeBusy)
		log.Debugf("convert: %s in the %s preview of %s", clean.Error(renderErr), cmdName, logName)
	}

	return false, limited
}
