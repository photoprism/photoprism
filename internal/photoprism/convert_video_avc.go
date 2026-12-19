package photoprism

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/ffmpeg"
	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/fs/disk"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/media/projection"
	"github.com/photoprism/photoprism/pkg/proc"
)

// transcodeErrorLines and transcodeErrorBytes limit the transcoder output a failed transcode adds to its error.
const (
	transcodeErrorLines = 4
	transcodeErrorBytes = 1024
)

// ToAvc converts a single video file to MPEG-4 AVC.
func (w *Convert) ToAvc(f *MediaFile, encoder encode.Encoder, noMutex, force bool) (file *MediaFile, err error) {
	return w.toAvc(f, encoder, noMutex, force, true)
}

// avcSource returns the file from which a transcoded version is made, which is the left lens
// for each member of a complete Insta360 video capture.
func avcSource(f *MediaFile) *MediaFile {
	if capture := FindInsta360Capture(f); capture != nil && capture.ValidPair() && capture.Left.CheckType() == nil {
		return capture.Left
	}

	return f
}

// avcType returns the type a transcode of f is written as: MP4 for animated images, AVC for videos.
func avcType(f *MediaFile) fs.Type {
	if f.IsAnimatedImage() {
		return fs.VideoMp4
	}

	return fs.VideoAvc
}

// FindAvc returns the name of an existing transcode of f in the folders the converter searches, or an
// empty string if there is none. For a transport stream, this includes the MPEG-4 container that
// ToAvc reuses when it holds playable AVC.
func (w *Convert) FindAvc(f *MediaFile) string {
	if f == nil {
		return ""
	}

	src := avcSource(f)

	if !src.IsAnimatedImage() && src.IsM2TS() {
		if mp4Name, err := fs.FilePath(src.FileName(), w.conf.SidecarPath(), w.conf.OriginalsPath(), fs.ExtMp4); err == nil &&
			fs.FileExistsNotEmpty(mp4Name) && w.avcContainer(mp4Name, clean.Log(src.RootRelName())) != nil {
			return mp4Name
		}
	}

	return w.findAvc(src)
}

// findAvc returns the name of an existing transcode made from src, which avcSource has already resolved.
func (w *Convert) findAvc(src *MediaFile) string {
	return avcType(src).FindFirst(src.FileName(), []string{w.conf.SidecarPath(), fs.PPHiddenPathname}, w.conf.OriginalsPath(), false)
}

// AvcName returns the file name a new transcode of f is written to, without creating its folder.
func (w *Convert) AvcName(f *MediaFile) (string, error) {
	if f == nil {
		return "", fmt.Errorf("convert: no media file provided for processing - you may have found a bug")
	}

	return w.avcName(avcSource(f))
}

// avcName returns the file name of a new transcode made from src, which avcSource has already resolved.
// A source in the media cache, such as the cached video of a live photo, gets its transcode next to it unless the
// cache holds the originals, so findAvc looks there first and cache cleanup removes it along with the source.
func (w *Convert) avcName(src *MediaFile) (string, error) {
	if cacheDir := w.conf.MediaCachePath(); fs.InDir(src.FileName(), cacheDir) && !fs.InDir(w.conf.OriginalsPath(), cacheDir) {
		return fs.FilePath(src.FileName(), "", "", avcType(src).DefaultExt())
	}

	return fs.FilePath(src.FileName(), w.conf.SidecarPath(), w.conf.OriginalsPath(), avcType(src).DefaultExt())
}

// toAvc validates and converts media, optionally coordinating transport-stream requests.
func (w *Convert) toAvc(f *MediaFile, encoder encode.Encoder, noMutex, force, coordinate bool) (file *MediaFile, err error) {
	// Abort if the source media file is nil.
	if f == nil {
		return nil, fmt.Errorf("convert: no media file provided for processing - you may have found a bug")
	}

	// Normalize every member of a complete Insta360 video capture to its canonical left lens so manual
	// conversion, background conversion, and playback all reuse one equirectangular AVC sidecar.
	f = avcSource(f)

	// Sanitized relative filename for use in logs.
	logFileName := clean.Log(f.RootRelName())

	// Abort if the source media file does not exist or its content does not match its type.
	if !f.Exists() {
		return nil, fmt.Errorf("convert: %s not found", logFileName)
	} else if f.Empty() {
		return nil, fmt.Errorf("convert: %s is empty", logFileName)
	} else if typeErr := f.CheckType(); typeErr != nil {
		log.Warnf("convert: skipping %s because it %s", logFileName, typeErr)
		return nil, fmt.Errorf("convert: %s %s", logFileName, typeErr)
	}

	// Skip files whose codec or container is on the FFmpeg exclude list.
	if !w.FFmpegAllowed(f) {
		format := clean.Log(w.ffmpegExclude.Match(f.MetaData().Codec, f.VideoInfo().VideoCodec, f.FileType().String()))
		log.Warnf("convert: skipping %s because format %s is on the FFmpeg exclude list", logFileName, format)
		return nil, fmt.Errorf("convert: format %s is excluded from FFmpeg processing", format)
	}

	if coordinate && f.IsM2TS() && w.conf.SidecarWritable() && !w.conf.InsufficientStorage() {
		return w.coordinatedTransport(f, encoder, noMutex, force)
	}

	// Convert MPEG-2 Transport Stream (M2TS) files to MPEG4 containers. Neither ExifTool nor the
	// video probe reports a codec for a transport stream, so whether one carries AVC is only known
	// after the conversion and cannot be decided from the source up front.
	if !f.IsAnimatedImage() && f.IsM2TS() && w.conf.SidecarWritable() && !w.conf.InsufficientStorage() {
		mp4File, mp4Err := w.avcFromM2TS(f, logFileName)

		if mp4Err != nil {
			return nil, mp4Err
		} else if mp4File != nil {
			return mp4File, nil
		}
	}

	// Find an existing transcode. Animated images are converted into an MPEG-4 container, videos into AVC.
	avcName := w.findAvc(f)

	mediaFile, err := NewMediaFile(avcName)

	// Return the AVC-encoded video file if it already exists.
	if mediaFile == nil || err != nil {
		// Do nothing.
	} else if mediaFile.IsVideo() && !mediaFile.Empty() && (!force || !mediaFile.InSidecar()) {
		// Return existing AVC file.
		log.Debugf("convert: %s has already been transcoded to MPEG-4 AVC", logFileName)
		return mediaFile, nil
	}

	// Check if the sidecar path is writable, otherwise no new AVC file can be created.
	if !w.conf.SidecarWritable() {
		return nil, fmt.Errorf("convert: cannot transcode %s because the sidecar path is not writable", logFileName)
	} else if w.conf.InsufficientStorage() {
		return nil, status.ErrInsufficientStorage
	}

	// Get relative filename for logging.
	relName := f.RelName(w.conf.OriginalsPath())

	// Create the sidecar folder of the new transcode.
	if avcName, err = w.avcName(f); err != nil {
		return nil, err
	} else if err = fs.MkdirAll(filepath.Dir(avcName)); err != nil {
		return nil, err
	}

	// Transcode into a staged sibling that is published only on success, so a partial file is never
	// found under the transcode name.
	avcDir := filepath.Dir(avcName)
	stagedName, err := fs.CreateStageFile(avcName)

	if disk.IsNoSpace(err, avcDir) {
		disk.FlushFree()
		return nil, status.ErrInsufficientStorage
	} else if err != nil {
		return nil, fmt.Errorf("convert: %s in %s (stage)", clean.Error(err), logFileName)
	}

	// Remove only the file this call created, on every way out including a panic.
	defer func() {
		if removeErr := os.Remove(stagedName); removeErr != nil && !os.IsNotExist(removeErr) {
			log.Warnf("convert: %s in %s (remove staged file)", clean.Error(removeErr), logFileName)
		}
	}()

	cmd, useMutex, err := w.TranscodeToAvcCmd(f, stagedName, encoder)

	// Return if an error occurred, which the caller logs.
	if err != nil {
		return nil, err
	}

	// Animated images and dewarped videos do not use a hardware encoder, so they are logged as software
	// transcodes and are not retried with the same command if they fail.
	if encoder != encode.SoftwareAvc && !slices.Contains(cmd.Args, encoder.String()) {
		encoder = encode.SoftwareAvc
	}

	// Make sure only one convert command runs at a time.
	if useMutex && !noMutex {
		w.cmdMutex.Lock()
		defer w.cmdMutex.Unlock()
	}

	// Check if target file already exists. A forced transcode replaces it when published, and an
	// empty file is replaced either way; anything else under the name is not transcoded over.
	if fs.FileExistsNotEmpty(avcName) {
		avcFile, avcErr := NewMediaFile(avcName)

		switch {
		case avcErr != nil:
			return avcFile, avcErr
		case !force || !avcFile.InSidecar():
			return avcFile, nil
		default:
			log.Infof("convert: replacing %s", clean.Log(avcFile.RootRelName()))
		}
	} else if !force && !replaceableAvc(avcName) {
		return nil, fmt.Errorf("convert: cannot replace %s", clean.Log(RootRelName(avcName)))
	}

	// Transcoding time tracks the length of the source, so it has a budget of its own, which is unset by
	// default. An animated image is converted rather than transcoded, so it is charged the conversion budget.
	budget := w.conf.TranscodeTimeout()

	if cmd.Path == w.conf.ImageMagickBin() {
		budget = w.conf.ConvertTimeout()
	}

	stderr := proc.NewTail(0)

	// run executes the command with the transcoding budget and returns an error if it fails or writes nothing.
	run := func(c *exec.Cmd) error {
		stderr.Reset()
		c.Stdout = io.Discard
		c.Stderr = stderr
		c.Env = append(c.Env, fmt.Sprintf("HOME=%s", w.conf.CmdCachePath()))

		// Log exact command for debugging in trace mode.
		log.Trace(clean.Cmd(c))

		if runErr := proc.Run(c, budget); runErr != nil {
			return withStderr(runErr, transcodeErrorOutput(stderr.String(), []string{f.FileName(), stagedName},
				[]string{w.conf.OriginalsPath(), w.conf.SidecarPath(), os.TempDir()}))
		} else if !fs.FileExistsNotEmpty(stagedName) {
			return fmt.Errorf("empty output")
		}

		return nil
	}

	publishConverting(f, relName, "")

	log.Infof("%s: transcoding %s to %s", encoder, clean.Log(relName), fs.VideoAvc)

	start := time.Now()
	err = run(cmd)
	failed := ""

	// Keeping VA-API frames on the GPU needs video processing features that some drivers lack, and fails if
	// the display matrix changes within the video, so it is retried with frames in system memory first.
	if err != nil && encoder == encode.VaapiAvc && slices.Contains(cmd.Args, "-hwaccel_output_format") && !disk.IsNoSpace(err, avcDir) {
		failed = stderr.String()
		log.Debugf("%s: %s for %s, retrying with frames in system memory", encoder, strings.TrimSpace(failed), logFileName)

		if retryCmd, _, retryErr := w.transcodeToAvcCmd(f, stagedName, encoder, false); retryErr != nil {
			err = retryErr
		} else {
			err = run(retryCmd)
		}
	}

	if err != nil {
		noSpace := disk.IsNoSpace(err, avcDir)

		// Log the transcoder output for debugging.
		if s := strings.TrimSpace(stderr.String()); s != "" {
			log.Debugf("%s: %s for %s", encoder, s, logFileName)
		}

		// Report an encoder that cannot be started once per process, as the software fallback below hides it otherwise.
		if encoder != encode.SoftwareAvc && transcodeDriversMissing(encoder, failed, stderr.String()) && firstTranscodeDriverWarning(encoder) {
			log.Warnf("%s: could not start the hardware encoder, its drivers or runtime libraries may be missing, the device may not be accessible, or the GPU may not support the requested settings, see %s", encoder, transcodeDriversDocsUrl)
		}

		// Log filename and transcoding time. A hardware encoder that falls back to software below is
		// logged as a warning only until it succeeds again, since an unusable GPU fails for every file.
		if encoder != encode.SoftwareAvc && !noSpace && !firstTranscodeFallback(encoder) {
			log.Debugf("%s: failed to transcode %s [%s]", encoder, clean.Log(relName), time.Since(start))
		} else {
			log.Warnf("%s: failed to transcode %s [%s]", encoder, clean.Log(relName), time.Since(start))
		}

		switch {
		case noSpace:
			// Do not retry on a full disk; surface the cause so the worker can abort the run.
			disk.FlushFree()
			return nil, status.ErrInsufficientStorage
		case encoder != encode.SoftwareAvc:
			// Retry in software within the current destination operation, which still replaces a
			// forced transcode, as the existing one is kept until a new one is published.
			if removeErr := os.Remove(stagedName); removeErr != nil && !os.IsNotExist(removeErr) {
				log.Warnf("convert: %s in %s (remove staged file)", clean.Error(removeErr), logFileName)
			}

			return w.toAvc(f, encode.SoftwareAvc, true, force, false)
		default:
			return nil, fmt.Errorf("convert: failed to transcode %s (%w)", logFileName, err)
		}
	}

	// Publish the transcode. Without force, a link fails when the name is taken, so a transcode that
	// appeared while this one was written is used rather than replaced.
	if err = fs.PublishFile(stagedName, avcName, force); errors.Is(err, os.ErrExist) && regularNotEmpty(avcName) {
		return NewMediaFile(avcName)
	} else if disk.IsNoSpace(err, avcDir) {
		disk.FlushFree()
		return nil, status.ErrInsufficientStorage
	} else if err != nil {
		return nil, fmt.Errorf("convert: %s in %s (publish)", clean.Error(err), logFileName)
	}

	// Log filename and transcoding time.
	log.Infof("%s: created %s [%s]", encoder, filepath.Base(avcName), time.Since(start))

	// Log the next fallback as a warning again, as the encoder works.
	if encoder != encode.SoftwareAvc {
		clearTranscodeFallback(encoder)
	}

	// Return AVC media file and keep the successful dewarp projection available to the indexer even
	// when ExifTool is disabled. Later reindexes infer the same value from source and sidecar paths.
	avcFile, avcErr := NewMediaFile(avcName)
	if avcErr == nil && f.DewarpableInsv() {
		avcFile.SetVisualProjection(projection.Equirectangular)
	}

	return avcFile, avcErr
}

// replaceableAvc reports whether a transcode may be published under the name without force: nothing
// is there yet, or an empty regular file.
func replaceableAvc(avcName string) bool {
	info, err := os.Lstat(avcName)

	return os.IsNotExist(err) || err == nil && info.Mode().IsRegular() && info.Size() == 0
}

// regularNotEmpty reports whether the name is a non-empty regular file, without following a link.
func regularNotEmpty(fileName string) bool {
	info, err := os.Lstat(fileName)

	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// avcFromM2TS returns the MPEG-4 container of a transport stream that carries AVC, and nil when the
// source has to be transcoded instead. The container is written under a name this call reserved and
// published only when it is kept, so one already in place is never rewritten or removed.
func (w *Convert) avcFromM2TS(f *MediaFile, logFileName string) (*MediaFile, error) {
	mp4Name, err := fs.FileName(f.FileName(), w.conf.SidecarPath(), w.conf.OriginalsPath(), fs.ExtMp4)

	if err != nil {
		return nil, fmt.Errorf("convert: %s in %s (remux)", err, clean.Log(f.RootRelName()))
	}

	// Reuse a container that is already in place. One holding no playable AVC belongs to whoever
	// wrote it and stays where it is.
	if fs.FileExistsNotEmpty(mp4Name) {
		return w.avcContainer(mp4Name, logFileName), nil
	}

	// Skip the conversion once a transcoding result is already in place, so a source that never
	// yields a playable container is converted once rather than on every request. The search is the
	// one the caller reuses from, and only a regular file counts, so a name that merely resolves to
	// one does not stand in for it.
	avcName := fs.VideoAvc.FindFirst(f.FileName(), []string{w.conf.SidecarPath(), fs.PPHiddenPathname}, w.conf.OriginalsPath(), false)

	if avcName != "" && fs.FileExistsNotEmpty(avcName) && !fs.IsSymlink(avcName) {
		return nil, nil
	}

	stagedName, err := fs.CreateStageFile(mp4Name)

	if err != nil {
		return nil, fmt.Errorf("convert: %s in %s (remux)", err, clean.Log(f.RootRelName()))
	}

	// Remove only the file this call created, on every way out including a panic.
	defer func() {
		if removeErr := os.Remove(stagedName); removeErr != nil && !os.IsNotExist(removeErr) {
			log.Warnf("convert: %s in %s (remove unused mp4)", clean.Error(removeErr), logFileName)
		}
	}()

	if err = ffmpeg.RemuxFile(f.FileName(), stagedName, w.RemuxOptions(fs.VideoMp4, true)); err != nil {
		return nil, fmt.Errorf("convert: %s in %s (remux)", err, clean.Log(f.RootRelName()))
	}

	// A container without playable AVC is never published: the source is transcoded instead, and
	// a transport stream carrying MPEG-2 rather than AVC (e.g. a JVC .tod) always takes this path.
	if w.avcContainer(stagedName, logFileName) == nil {
		return nil, nil
	}

	// A link fails when the name is taken, so a container that appeared while this one was written
	// is used rather than replaced.
	if err = fs.PublishFile(stagedName, mp4Name, false); errors.Is(err, os.ErrExist) {
		return w.avcContainer(mp4Name, logFileName), nil
	} else if err != nil {
		return nil, fmt.Errorf("convert: %s in %s (publish mp4)", clean.Error(err), logFileName)
	}

	mp4File, err := NewMediaFile(mp4Name)

	if err != nil {
		return nil, fmt.Errorf("convert: %s in %s (published mp4)", clean.Error(err), logFileName)
	}

	return mp4File, nil
}

// avcContainer returns the video file when it holds a playable AVC stream, and nil otherwise, since
// whether a converted transport stream carries AVC is only visible in its metadata.
func (w *Convert) avcContainer(fileName, logFileName string) *MediaFile {
	mp4File, err := NewMediaFile(fileName)

	if mp4File == nil || err != nil {
		log.Warnf("convert: %s could not be converted to mp4", logFileName)
	} else if jsonErr := mp4File.CreateExifToolJson(w); jsonErr != nil {
		log.Warnf("convert: %s in %s (create json)", jsonErr, logFileName)
	} else if jsonErr = mp4File.ReadExifToolJson(); jsonErr != nil {
		log.Warnf("convert: %s in %s (read json)", jsonErr, logFileName)
	} else if mp4File.MetaData().CodecAvc() {
		return mp4File
	}

	return nil
}

// TranscodeToAvcCmd returns the command for converting video files to MPEG-4 AVC.
func (w *Convert) TranscodeToAvcCmd(f *MediaFile, avcName string, encoder encode.Encoder) (result *exec.Cmd, useMutex bool, err error) {
	return w.transcodeToAvcCmd(f, avcName, encoder, true)
}

// transcodeToAvcCmd returns the command for converting video files to MPEG-4 AVC. Without gpuFrames, the
// VA-API encoder passes decoded frames through system memory, where FFmpeg rotates and crops them itself.
func (w *Convert) transcodeToAvcCmd(f *MediaFile, avcName string, encoder encode.Encoder, gpuFrames bool) (result *exec.Cmd, useMutex bool, err error) {
	fileExt := f.Extension()
	fileName := f.FileName()

	switch {
	case fileName == "":
		return nil, false, fmt.Errorf("convert: %s video filename is empty - you may have found a bug", f.FileType())
	case !f.IsAnimated():
		return nil, false, fmt.Errorf("convert: file type %s of %s cannot be transcoded", f.FileType(), clean.Log(f.BaseName()))
	}

	// Try to transcode animated WebP images with ImageMagick if the file names are allowed.
	if w.conf.ImageMagickEnabled() && f.IsWebp() && w.imageMagickExclude.Allow(fileExt) && magickNames(fileName, avcName) {
		info, infoErr := f.DecodeConfig()
		if infoErr != nil || info.Width <= 0 || info.Height <= 0 {
			return nil, false, fmt.Errorf("convert: cannot read WebP dimensions for %s", clean.Log(f.BaseName()))
		}

		// Coalesce before flattening transparency; pad the raw canvas for H.264 4:2:0 without cropping.
		geometry := fmt.Sprintf("%dx%d", info.Width+info.Width%2, info.Height+info.Height%2)
		args := []string{fileName, "-coalesce", "-background", "black", "-alpha", "remove", "-alpha", "off",
			"-gravity", "northwest", "-extent", geometry, "-define", "video:pixel-format=yuv420p", avcName}

		// #nosec G204 -- arguments are built from validated config and file paths.
		return exec.Command(w.conf.ImageMagickBin(), args...), false, nil
	}

	// Complete separate-lens captures are combined before dewarping. Single-file INSV originals are
	// dewarped only when their decoded frame is already a side-by-side ~2:1 dual-fisheye layout.
	capture := FindInsta360Capture(f)
	dewarpPair := capture != nil && capture.Left != nil && capture.Left.FileName() == f.FileName() && capture.Dewarpable()
	dewarpStreams := !dewarpPair && f.Insta360DualStream()
	dewarp := dewarpPair || dewarpStreams || f.IsInsv() && f.DualFisheyeLayout()

	if dewarp {
		encoder = encode.SoftwareAvc
	}

	// Use FFmpeg to transcode all other media files to AVC.
	var opt encode.Options
	if opt, err = w.conf.FFmpegOptions(encoder, w.AvcBitrate(f)); err != nil {
		return nil, false, fmt.Errorf("convert: failed to transcode %s (%s)", clean.Log(f.BaseName()), err)
	}

	if dewarp {
		opt.V360 = ffmpeg.V360DualFisheyeToEquirect(w.fisheyeFov(f), w.fisheyeRoll(f))
	} else if encoder == encode.IntelAvc || (encoder == encode.VaapiAvc && gpuFrames) {
		if opt, err = w.hardwareFrameOptions(f, opt); err != nil {
			return nil, false, fmt.Errorf("convert: failed to transcode %s (%s)", clean.Log(f.BaseName()), err)
		}
	}

	if dewarpPair {
		return ffmpeg.DewarpDualFisheyePairToAvcCmd(capture.Left.FileName(), capture.Right.FileName(), avcName, opt), true, nil
	} else if dewarpStreams {
		return ffmpeg.DewarpDualStreamToAvcCmd(fileName, avcName, opt), true, nil
	}

	return ffmpeg.TranscodeCmd(fileName, avcName, opt)
}

// hardwareFrameOptions sets the orientation and cropping that hardware encoders apply to frames kept on the
// GPU, which FFmpeg does not rotate or crop. Quick Sync has no path for frames in system memory, so a video
// with an unknown orientation, or with bitstream cropping at the top or left, is transcoded in software.
func (w *Convert) hardwareFrameOptions(f *MediaFile, opt encode.Options) (encode.Options, error) {
	display, err := ffmpeg.ProbeDisplay(w.conf.FFprobeBin(), f.FileName(), opt.MapVideo)

	if err != nil {
		log.Debugf("%s: %s in %s (probe display)", opt.Encoder, clean.Error(err), clean.Log(f.RootRelName()))
	}

	if opt.Encoder == encode.IntelAvc {
		switch {
		case display.Orientation == encode.OrientationUnknown:
			log.Infof("%s: unknown orientation of %s, using %s", opt.Encoder, clean.Log(f.RootRelName()), encode.SoftwareAvc)
			return w.conf.FFmpegOptions(encode.SoftwareAvc, w.AvcBitrate(f))
		case !qsvAppliesCodecCrop(display.CodecCrop):
			log.Infof("%s: %s is cropped at the top or left, using %s", opt.Encoder, clean.Log(f.RootRelName()), encode.SoftwareAvc)
			return w.conf.FFmpegOptions(encode.SoftwareAvc, w.AvcBitrate(f))
		}
	}

	opt.Orientation = display.Orientation
	opt.Crop = display.Crop
	opt.CodecCrop = display.CodecCrop

	return opt, nil
}

// qsvAppliesCodecCrop reports whether Quick Sync applies the bitstream cropping of decoded frames, which it
// does at the bottom and right; an unreported cropping is assumed to be such padding.
func qsvAppliesCodecCrop(crop *encode.Crop) bool {
	return crop == nil || crop.Top == 0 && crop.Left == 0
}

// fisheyeFov returns the v360 dewarp field of view in degrees for the given fisheye 360° file,
// preferring a per-camera default and falling back to the configured FFmpegFisheyeFov.
func (w *Convert) fisheyeFov(f *MediaFile) int {
	if f != nil {
		model := f.CameraModel()

		if model == "" && f.DualFisheye() {
			model = f.Insta360CameraModel()
		}

		if fov := entity.CameraFisheyeFov(f.CameraMake(), model); fov > 0 {
			return fov
		}
	}

	return w.conf.FFmpegFisheyeFov()
}

// fisheyeRoll returns a verified spherical roll correction for a compatible Insta360 original.
func (w *Convert) fisheyeRoll(f *MediaFile) int {
	if f == nil || !f.DualFisheye() && !f.FisheyeDng() {
		return 0
	}

	if capture := FindInsta360Capture(f); capture.ValidPair() {
		f = capture.Left
	} else if f.DualFisheye() && !f.DualFisheyeLayout() {
		return 0
	}

	model := f.Insta360CameraModel()
	if f.FisheyeDng() {
		model = f.CameraModel()
	}
	roll := entity.CameraFisheyeRoll(f.CameraMake(), model)

	if roll != 0 {
		log.Debugf("convert: using v360 profile insta360-one-rs (roll %d) for %s", roll, clean.Log(f.BaseName()))
	}

	return roll
}

// AvcBitrate returns the ideal AVC encoding bitrate in megabits per second for the output resolution, capped by
// the configured limit. Encoders that support a peak bitrate use it, so a video of unknown size gets the limit.
func (w *Convert) AvcBitrate(f *MediaFile) string {
	const defaultBitrate = "8M"

	limit := w.conf.FFmpegBitrate()
	quality := 12.0

	var bitrate int

	if f != nil {
		if width, height := float64(f.Width()), float64(f.Height()); width > 0 && height > 0 {
			// Transcoding scales the longer side down to the configured size limit.
			if longest, size := math.Max(width, height), float64(w.conf.FFmpegSize()); longest > size {
				width, height = width*size/longest, height*size/longest
			}

			bitrate = int(math.Ceil(width * height * quality / 1000000))
		}
	}

	switch {
	case bitrate <= 0 && limit > 0:
		bitrate = limit
	case bitrate <= 0:
		return defaultBitrate
	case limit > 0 && bitrate > limit:
		bitrate = limit
	}

	return fmt.Sprintf("%dM", bitrate)
}

// transcodeErrorOutput returns the first and last diagnostic lines of transcoder output that report an error, or
// the last lines if none does, with the given file names reduced to their base names, paths in the given folders made relative, and at
// most transcodeErrorBytes long. Indented lines, which list the input's streams and metadata, are skipped.
func transcodeErrorOutput(s string, fileNames, folders []string) string {
	// The first line of a truncated tail is partial and may be part of an indented line.
	if strings.HasPrefix(s, proc.TailPrefix) {
		if i := strings.IndexAny(s, "\n\r"); i >= 0 {
			s = s[i+1:]
		} else {
			s = ""
		}
	}

	for _, fileName := range fileNames {
		if fileName != "" {
			s = strings.ReplaceAll(s, fileName, filepath.Base(fileName))
		}
	}

	for _, folder := range folders {
		if folder = strings.TrimRight(folder, string(filepath.Separator)); folder != "" {
			s = strings.ReplaceAll(s, folder+string(filepath.Separator), "")
		}
	}

	var lines, errs []string

	for _, line := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if line == "" || line[0] == ' ' || line[0] == '\t' {
			continue
		} else if line = strings.TrimSpace(line); line == "" || transcodeOutputSkipped(line) {
			continue
		}

		lines = append(lines, line)

		if transcodeOutputError(line) {
			errs = append(errs, line)
		}
	}

	// Encoders print statistics when they close, after the reason a transcode failed, and the first error
	// line usually states its cause.
	if len(errs) > transcodeErrorLines {
		lines = append(errs[:1], errs[len(errs)-transcodeErrorLines+1:]...)
	} else if len(errs) > 0 {
		lines = errs
	} else if len(lines) > transcodeErrorLines {
		lines = lines[len(lines)-transcodeErrorLines:]
	}

	result := strings.Join(lines, "\n")

	if len(result) <= transcodeErrorBytes {
		return result
	}

	tail := proc.NewTail(transcodeErrorBytes)
	_, _ = tail.Write([]byte(result))

	return tail.String()
}

// transcodeOutputSkipped reports whether a transcoder output line is a header or progress line.
func transcodeOutputSkipped(line string) bool {
	for _, prefix := range []string{"Input #", "Output #", "Stream mapping:", "Press [q]", "frame=", "size="} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}

	return false
}

// transcodeOutputError reports whether a transcoder output line reports an error.
func transcodeOutputError(line string) bool {
	line = strings.ToLower(line)

	for _, word := range []string{"error", "fail", "no space", "invalid", "unknown encoder", "unknown decoder", "cannot", "could not", "unable", "not found", "not supported"} {
		if strings.Contains(line, word) {
			return true
		}
	}

	return false
}
