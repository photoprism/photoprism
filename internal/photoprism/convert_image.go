package photoprism

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gabriel-vasile/mimetype"

	"github.com/photoprism/photoprism/internal/ffmpeg"
	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/fs/disk"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/media/projection"
	"github.com/photoprism/photoprism/pkg/proc"
)

// ToImage converts a media file to a directly supported image file format.
func (w *Convert) ToImage(f *MediaFile, force bool) (result *MediaFile, err error) {
	if f == nil {
		return nil, fmt.Errorf("convert: no media file provided for processing - you may have found a bug")
	}

	switch {
	case !f.Exists():
		return nil, fmt.Errorf("convert: %s not found", clean.Log(f.RootRelName()))
	case f.Empty():
		return nil, fmt.Errorf("convert: %s is empty", clean.Log(f.RootRelName()))
	case f.IsThumb():
		return nil, fmt.Errorf("convert: %s is a thumbnail image", clean.Log(f.RootRelName()))
	}

	if f.IsPreviewImage() {
		return f, nil
	}

	var imageName string

	// An existing preview is returned unless "force" is true and it is a sidecar that can be replaced.
	preview := findPreviewImage(f.FileName(), w.conf.SidecarPath(), w.conf.OriginalsPath(), false, fs.ImagePng, fs.ImageJpeg)

	if preview != nil && (!force || !preview.InSidecar()) {
		return preview, nil
	}

	// Refuse an image whose header declares more pixels than any decoder or converter may read.
	if err = f.CheckPixelBudget(); err != nil {
		log.Infof("convert: %s", clean.Error(err))
		return nil, err
	}

	if preview != nil {
		if removeErr := preview.Remove(); removeErr != nil {
			return preview, fmt.Errorf("convert: failed removing %s (%s)", clean.Log(preview.RootRelName()), removeErr)
		}

		log.Infof("convert: replacing %s", clean.Log(preview.RootRelName()))
		imageName = preview.FileName()

		// Vector graphics are rendered to PNG, also when an older preview is a JPEG.
		if f.IsVector() && fs.LowerExt(imageName) != fs.ExtPng {
			imageName, _ = fs.FileName(f.FileName(), w.conf.SidecarPath(), w.conf.OriginalsPath(), fs.ExtPng)
		}
	} else {
		switch {
		case f.IsVector():
			if !w.conf.VectorEnabled() {
				return nil, fmt.Errorf("convert: vector graphics support disabled (%s)", clean.Log(f.RootRelName()))
			}
			imageName, _ = fs.FileName(f.FileName(), w.conf.SidecarPath(), w.conf.OriginalsPath(), fs.ExtPng)
		default:
			imageName, _ = fs.FileName(f.FileName(), w.conf.SidecarPath(), w.conf.OriginalsPath(), fs.ExtJpeg)
		}
	}

	// Refuse to write a new file if storage is read-only or insufficient.
	if !w.conf.SidecarWritable() {
		return nil, fmt.Errorf("convert: disabled in read-only mode (%s)", clean.Log(f.RootRelName()))
	} else if w.conf.InsufficientStorage() {
		return nil, status.ErrInsufficientStorage
	}

	fileName := f.RelName(w.conf.OriginalsPath())
	fileOrientation := media.KeepOrientation
	fileProjection := projection.Unknown
	xmpName := fs.SidecarXMP.Find(f.FileName(), false)

	// Publish file conversion event.
	publishConverting(f, fileName, filepath.Base(xmpName))

	start := time.Now()

	// PNG, GIF, BMP, TIFF, HEIC/HEIF, AVIF, and WebP are handled natively, JPEG XL where vipsJpegXL allows, and
	// HEIC/HEIF and AVIF only with item codings libvips decodes in-process.
	if f.IsImageOther() && !f.heifExternal() || w.vipsJpegXL(f) {
		log.Infof("convert: converting %s to %s (%s)", clean.Log(filepath.Base(fileName)), clean.Log(filepath.Base(imageName)), f.FileType())

		// Create PNG or JPEG image from source file.
		switch fs.LowerExt(imageName) {
		case fs.ExtPng:
			_, err = thumb.Png(f.FileName(), imageName, f.Orientation())
		case fs.ExtJpeg:
			_, err = thumb.Jpeg(f.FileName(), imageName, f.Orientation())
		default:
			return nil, fmt.Errorf("convert: unsupported target format %s (%s)", fs.LowerExt(imageName), clean.Log(f.RootRelName()))
		}

		// Check result.
		switch {
		case err == nil:
			log.Infof("convert: %s created in %s (%s)", clean.Log(filepath.Base(imageName)), time.Since(start), f.FileType())
			return NewMediaFile(imageName)
		case errors.Is(err, fs.ErrImageTooLarge):
			log.Infof("convert: %s", clean.Error(err))
			return nil, err
		case !convertFallback(f, err):
			return nil, disk.AsInsufficientStorage(err, filepath.Dir(imageName))
		}
	}

	// Run external commands for other formats.
	var cmds ConvertCmds
	var useMutex bool
	var expectedMime string

	switch fs.LowerExt(imageName) {
	case fs.ExtPng:
		cmds, useMutex, err = w.PngConvertCmds(f, imageName)
		expectedMime = header.ContentTypePng
	case fs.ExtJpeg:
		cmds, useMutex, err = w.JpegConvertCmds(f, imageName, xmpName)
		expectedMime = header.ContentTypeJpeg
	default:
		return nil, fmt.Errorf("convert: unsupported target format %s (%s)", fs.LowerExt(imageName), clean.Log(f.RootRelName()))
	}

	if err != nil {
		return nil, err
	} else if len(cmds) == 0 {
		return nil, fmt.Errorf("file type %s not supported", f.FileType())
	}

	if useMutex {
		// Make sure only one command is executed at a time.
		// See https://photo.stackexchange.com/questions/105969/darktable-cli-fails-because-of-locked-database-file
		w.cmdMutex.Lock()
		defer w.cmdMutex.Unlock()
	}

	if fs.FileExistsNotEmpty(imageName) {
		return NewMediaFile(imageName)
	}

	// One budget for the whole file, shared by the converters tried for it, so that the time a
	// single file can occupy does not grow with the number of candidates.
	budget := NewConvertBudget(w.conf.ConvertTimeout())

	// Temporary files of the converters, which a stopped converter leaves behind, are removed with this folder.
	tempDir, tempErr := os.MkdirTemp(w.conf.TempPath(), "convert-")

	if tempErr != nil {
		log.Debugf("convert: %s (create temporary folder)", clean.Error(tempErr))
		tempDir = ""
	} else {
		defer func() {
			if removeErr := os.RemoveAll(tempDir); removeErr != nil {
				log.Debugf("convert: %s (remove temporary folder)", clean.Error(removeErr))
			}
		}()
	}

	// The error of an earlier candidate is returned when the last one writes no output.
	var candidateErr error
	created := false

	// Try compatible converters.
	for i, c := range cmds {
		if err != nil {
			candidateErr = err
		}

		// Fetch command output.
		out := proc.NewHead(previewOutputLimit(w.conf.OriginalsLimitBytes()))
		stderr := proc.NewTail(0)

		cmd := c.Cmd
		cmd.Stdout = out
		cmd.Stderr = stderr
		cmd.Env = append(cmd.Env, w.cmdEnv(tempDir)...)

		// Further candidates, e.g. a second ExifTool extraction, are logged at debug level.
		if i == 0 {
			log.Infof("convert: converting %s to %s (%s)", clean.Log(filepath.Base(fileName)), clean.Log(filepath.Base(imageName)), proc.Name(cmd))
		} else {
			log.Debugf("convert: trying %s for %s", proc.Name(cmd), clean.Log(filepath.Base(imageName)))
		}

		// Log exact command in debug mode.
		log.Debug(clean.Cmd(cmd))

		// Run convert command within the decode memory budget; output above the limit stops it and is reported as the reason.
		if err = runConvertCmd(c, budget, stderr.String, tempDir); out.Exceeded() {
			err = fmt.Errorf("%s: %w", proc.Name(cmd), proc.ErrOutputTooLarge)
		}

		if err != nil {
			LogConvertError(err, cmd, clean.Log(filepath.Base(imageName)))

			// A command that was stopped, or that failed after it began writing, can leave an
			// incomplete file behind. It is removed so the next candidate is judged on its own
			// output and a later pass does not adopt it as a finished rendition.
			RemoveConvertOutput(imageName, cmd)

			if convertCandidateFinal(err) {
				break
			}

			continue
		}

		// Most converters write the target file themselves; the ExifTool extractions write to stdout.
		direct := fs.FileExistsNotEmpty(imageName)
		res := out.Bytes()

		if !direct && (len(res) < 512 || !mimetype.Detect(res).Is(expectedMime)) {
			continue
		}

		// Reject output flagged untrustworthy by its stderr (e.g. a RawTherapee render of an
		// unsupported sensor) so the loop falls back to the next converter.
		if c.StderrRejected(stderr.String()) {
			log.Debugf("convert: discarding %s from %s (untrustworthy output)", clean.Log(filepath.Base(imageName)), proc.Name(cmd))
			if direct {
				RemoveConvertOutput(imageName, cmd)
			}
			continue
		}

		if !direct {
			if err = w.publishImageOutput(c, res, imageName, budget); err != nil {
				log.Debugf("convert: discarding %s from %s (%s)", clean.Log(filepath.Base(imageName)), proc.Name(cmd), clean.Error(err))

				if convertCandidateFinal(err) {
					break
				}

				continue
			}
		} else if err = checkOutputLimits(imageName, w.conf.ResolutionLimit()); err != nil {
			// The limits are checked before the verification, which decodes the image.
			log.Debugf("convert: discarding %s from %s (%s)", clean.Log(filepath.Base(imageName)), proc.Name(cmd), clean.Error(err))
			RemoveConvertOutput(imageName, cmd)

			if convertCandidateFinal(err) {
				break
			}

			continue
		} else if c.VerifyImage {
			// Reject undecodable output so the loop tries the next converter instead of indexing a
			// file whose thumbnails will fail.
			if err = thumb.Verify(imageName); err != nil {
				log.Debugf("convert: discarding undecodable %s from %s (%s)", clean.Log(filepath.Base(imageName)), proc.Name(cmd), clean.Error(err))
				RemoveConvertOutput(imageName, cmd)

				if convertCandidateFinal(err) {
					break
				}

				continue
			}
		}

		log.Infof("convert: %s created in %s (%s)", clean.Log(filepath.Base(imageName)), time.Since(start), proc.Name(cmd))
		fileOrientation = c.Orientation
		fileProjection = c.Projection
		created = true
		break
	}

	if !created && err == nil {
		err = candidateErr
	}

	// Ok? The temporary files of the converters are removed before free space is checked for a full disk.
	if err != nil {
		if tempDir != "" {
			_ = os.RemoveAll(tempDir)
		}

		return nil, disk.AsInsufficientStorage(err, filepath.Dir(imageName))
	}

	// Create a MediaFile instance from the generated file.
	if result, err = NewMediaFile(imageName); err != nil {
		return result, err
	}

	// Change the Exif orientation of the generated file if required.
	if fileOrientation == media.ResetOrientation {
		if err = result.ChangeOrientation(1); err != nil {
			log.Warnf("convert: %s in %s (change orientation)", err, clean.Log(result.RootRelName()))
		}
	}

	// Dewarp the JPEG a fisheye DNG was developed to above, since FFmpeg cannot develop RAW itself.
	// Best effort: an unsupported layout or a failed dewarp leaves the developed JPEG usable.
	if f.FisheyeDng() && result.IsJpeg() {
		developedProjection := projection.Unknown
		stacked := false
		switch {
		case result.DualFisheyeLayout():
			developedProjection = projection.DualFisheye
		case result.StackedDualFisheyeLayout():
			developedProjection = projection.DualFisheye
			stacked = true
		case result.FisheyeLayout():
			developedProjection = projection.Fisheye
		}

		if developedProjection.Unknown() {
			log.Warnf("convert: unsupported developed fisheye layout in %s", clean.Log(result.RootRelName()))
		} else if dewarpErr := w.dewarpFileInPlace(result.FileName(), developedProjection, stacked, w.fisheyeFov(f), w.fisheyeRoll(f)); dewarpErr != nil {
			log.Warnf("convert: %s in %s (dewarp)", clean.Error(dewarpErr), clean.Log(result.RootRelName()))
		} else {
			fileProjection = projection.Equirectangular
		}
	}

	// Tag a dewarped derivative with GPano metadata and an ExifTool JSON sidecar, so the indexer
	// reads its projection through the normal metadata pipeline.
	// Reload afterwards because those writes changed the file's cached size and hash.
	if fileProjection.Equal(projection.Equirectangular.String()) {
		result.SetVisualProjection(projection.Equirectangular)

		if projErr := w.writeEquirectangularProjection(result.FileName()); projErr != nil {
			log.Warnf("convert: %s in %s (write projection)", clean.Error(projErr), clean.Log(result.RootRelName()))
		}

		if reloaded, reloadErr := NewMediaFile(result.FileName()); reloadErr == nil {
			reloaded.SetVisualProjection(projection.Equirectangular)
			result = reloaded
		}

		if _, jsonErr := w.ToJson(result, false); jsonErr != nil {
			log.Warnf("convert: %s in %s (create json)", clean.Error(jsonErr), clean.Log(result.RootRelName()))
		}
	}

	return result, nil
}

// resolutionLimitError reports converter output above the resolution limit.
type resolutionLimitError struct {
	mp, limit int
}

// Error returns the error message with the megapixels of the output and the limit.
func (e resolutionLimitError) Error() string {
	return fmt.Sprintf("%s (%d / %d MP)", fs.ErrImageTooLarge, e.mp, e.limit)
}

// Unwrap returns fs.ErrImageTooLarge.
func (e resolutionLimitError) Unwrap() error {
	return fs.ErrImageTooLarge
}

// checkOutputLimits returns an error if the header of converter output exceeds resolutionLimit megapixels, if the
// limit is positive, or if the output exceeds the pixel budget, the JPEG scan limit or the decode memory budget
// checked by thumb.CheckRendition.
func checkOutputLimits(fileName string, resolutionLimit int) error {
	if resolutionLimit > 0 {
		if cfg, _, err := fs.DecodeImageConfigFile(fileName); err == nil {
			if mp := media.Megapixels(cfg.Width, cfg.Height); mp > resolutionLimit {
				return resolutionLimitError{mp: mp, limit: resolutionLimit}
			}
		}
	}

	if err := thumb.CheckRendition(fileName); errors.Is(err, fs.ErrImageTooLarge) || errors.Is(err, fs.ErrImageTooComplex) {
		return err
	}

	return nil
}

// convertCandidateFinal reports whether a candidate's error ends the list of converters: output above the
// resolution limit, so that upload screening classifies the same candidate, or a wait for decode memory that
// timed out, which the next candidate would wait for too.
func convertCandidateFinal(err error) bool {
	return errors.As(err, &resolutionLimitError{}) || errors.Is(err, fs.ErrDecodeBusy)
}

// convertFallback reports whether external converters may create the preview after libvips failed with err.
// TIFF, WebP, HEIC/HEIF, AVIF and JPEG XL keep the fallback, since libvips support varies between runtimes,
// unless libvips refused the image as too large, which is final, or timed out waiting for decode memory, since
// a converter would add another full decode to the load.
func convertFallback(f *MediaFile, err error) bool {
	switch {
	case errors.Is(err, fs.ErrImageTooLarge), errors.Is(err, fs.ErrDecodeBusy):
		return false
	default:
		return f.IsTiff() || f.IsWebp() || f.IsHeic() || f.IsAvif() || f.IsJpegXL()
	}
}

// writeEquirectangularProjection tags the specified file as an equirectangular 360° image using
// ExifTool GPano metadata, so the indexer records its projection and routes it to the sphere viewer.
func (w *Convert) writeEquirectangularProjection(fileName string) error {
	if !w.conf.ExifToolEnabled() {
		return nil
	}

	// #nosec G204 -- arguments are built from validated config and file paths.
	cmd := exec.Command(w.conf.ExifToolBin(),
		"-q", "-overwrite_original",
		"-XMP-GPano:ProjectionType=equirectangular",
		"-XMP-GPano:UsePanoramaViewer=true",
		fileName,
	)
	cmd.Env = append(cmd.Env, fmt.Sprintf("HOME=%s", w.conf.CmdCachePath()))

	stderr := proc.NewTail(0)
	cmd.Stderr = stderr

	if err := proc.Run(cmd, w.conf.ConvertTimeout()); err != nil {
		if s := strings.TrimSpace(stderr.String()); s != "" {
			return fmt.Errorf("%w: %s", err, s)
		}
		return err
	}

	return nil
}

// dewarpFileInPlace dewarps a fisheye image to equirectangular with the FFmpeg v360 filter, writing
// to a staged sibling and publishing it over the original because FFmpeg cannot read and write the
// same path in one pass. Stacked inputs are rearranged before applying the spherical profile.
func (w *Convert) dewarpFileInPlace(fileName string, inputProjection projection.Type, stacked bool, fov, roll int) error {
	if !w.conf.FFmpegEnabled() {
		return errors.New("ffmpeg is disabled")
	} else if fs.IsSymlink(fileName) {
		return errors.New("refusing to replace a symbolic link")
	}

	tmpName, err := fs.CreateStageFile(fileName)

	if err != nil {
		return err
	}

	published := false

	defer func() {
		if !published {
			_ = os.Remove(tmpName)
		}
	}()

	filter := ffmpeg.V360DualFisheyeToEquirect(fov, roll)
	if inputProjection.Equal(projection.Fisheye.String()) {
		filter = ffmpeg.V360FisheyeToEquirect(fov, roll)
	}

	opt := &encode.Options{Bin: w.conf.FFmpegBin(), SizeLimit: min(w.conf.JpegSize(), 15360)}
	cmd := ffmpeg.DewarpFisheyeToJpegCmd(fileName, tmpName, filter, opt)
	if stacked && inputProjection.Equal(projection.DualFisheye.String()) {
		cmd = ffmpeg.DewarpStackedDualFisheyeToJpegCmd(fileName, tmpName, fov, roll, opt)
	}
	cmd.Env = append(cmd.Env, fmt.Sprintf("HOME=%s", w.conf.CmdCachePath()))

	stderr := proc.NewTail(0)
	cmd.Stderr = stderr

	if err := proc.Run(cmd, w.conf.ConvertTimeout()); err != nil {
		if s := strings.TrimSpace(stderr.String()); s != "" {
			return fmt.Errorf("%w: %s", err, s)
		}
		return err
	}

	if !fs.FileExistsNotEmpty(tmpName) {
		return errors.New("no output produced")
	}

	if err = fs.PublishFile(tmpName, fileName, true); err != nil {
		return err
	}

	published = true

	return nil
}

// publishImageOutput writes converter output to a staged sibling of the image file, verifies it and
// writes a missing source orientation within the budget as the command requires, and then publishes it.
func (w *Convert) publishImageOutput(c *ConvertCmd, data []byte, imageName string, budget *ConvertBudget) (err error) {
	staged, err := fs.OpenStageFile(imageName)

	if err != nil {
		return err
	}

	stagedName := staged.Name()
	published := false

	// Remove only the files this call created, on every way out including a panic.
	defer func() {
		names := []string{stagedName + exifToolTmpSuffix}

		if !published {
			names = append(names, stagedName)
		}

		for _, name := range names {
			if removeErr := os.Remove(name); removeErr != nil && !os.IsNotExist(removeErr) {
				log.Tracef("convert: %s", clean.Error(removeErr))
			}
		}
	}()

	if _, err = staged.Write(data); err != nil {
		_ = staged.Close()
		return err
	} else if err = staged.Close(); err != nil {
		return err
	}

	// The limits are checked before the verification, which decodes the image.
	if err = checkOutputLimits(stagedName, w.conf.ResolutionLimit()); err != nil {
		return err
	} else if c.VerifyImage {
		if err = thumb.Verify(stagedName); err != nil {
			return fmt.Errorf("undecodable (%w)", err)
		}
	}

	// The preview is published either way, untagged if the orientation cannot be written.
	if c.SourceOrientation != 0 {
		if written, tagErr := w.writeMissingOrientation(stagedName, c.SourceOrientation, budget); tagErr != nil {
			log.Warnf("convert: %s in %s (write orientation)", clean.Error(tagErr), clean.Log(filepath.Base(imageName)))
		} else if !written {
			log.Debugf("convert: orientation of %s left unchanged", clean.Log(filepath.Base(imageName)))
		}
	}

	// A link fails when the name is taken, so a non-empty regular file that appeared meanwhile is used
	// rather than replaced, while a symlink or directory at that name fails the candidate.
	if err = fs.PublishFile(stagedName, imageName, false); err == nil {
		published = true
	} else if errors.Is(err, os.ErrExist) && fs.FileExistsNotEmpty(imageName) && !fs.IsSymlink(imageName) {
		return nil
	}

	return err
}

// vipsJpegXL reports whether a JPEG XL file is read with libvips, which is only the case when "djxl"
// is unavailable: some libvips builds report JPEG XL support but mis-render files without erroring.
func (w *Convert) vipsJpegXL(f *MediaFile) bool {
	return f.IsJpegXL() && thumb.JpegXLSupported() && w.conf.JpegXLEnabled() && w.conf.JpegXLDecoderBin() == ""
}
