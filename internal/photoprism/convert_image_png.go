package photoprism

import (
	"fmt"
	"os/exec"
	"strconv"

	"github.com/photoprism/photoprism/internal/ffmpeg"
	"github.com/photoprism/photoprism/internal/ffmpeg/encode"
)

// PngConvertCmds returns commands for converting a media file to PNG, if possible.
func (w *Convert) PngConvertCmds(f *MediaFile, pngName string) (result ConvertCmds, useMutex bool, err error) {
	result = NewConvertCmds()

	if f == nil {
		return result, useMutex, fmt.Errorf("no media file provided for processing - you may have found a bug")
	}

	// Add suitable conversion commands depending on the file type, codec, runtime environment, and configuration.
	fileExt := f.Extension()
	maxSize := strconv.Itoa(w.conf.PngSize())

	// Unlike JpegConvertCmds, this builder does not have a Darktable/RawTherapee renderer or an embedded preview
	// fallback for converting RAW images to PNG — see internal/raw/README.md for more information.
	if f.IsRaw() && w.conf.RawEnabled() {
		log.Debugf("convert: PNG is not a supported target format for %s files", f.FileType().ToUpper())
	}

	// On a Mac, use the Apple Scriptable image processing system to convert images to PNG,
	// see https://ss64.com/osx/sips.html.
	if f.IsHeif() && w.conf.SipsEnabled() && w.sipsExclude.Allow(fileExt) {
		result = append(result, NewConvertCmd(
			// #nosec G204 -- arguments are built from validated config and file paths.
			exec.Command(w.conf.SipsBin(), "-Z", maxSize, "-s", "format", "png", "--out", pngName, f.FileName())),
		)
	}

	// Use FFmpeg to extract video stills from videos, e.g. to use them as cover images.
	if f.IsAnimated() && !f.IsWebp() && w.conf.FFmpegEnabled() && w.FFmpegAllowed(f) {
		// Use "ffmpeg" to extract a PNG still image from the video.
		result = append(result, NewConvertCmd(
			ffmpeg.ExtractPngImageCmd(f.FileName(), pngName, encode.NewPreviewImageOptions(w.conf.FFmpegBin(), f.Duration()))),
		)
	}

	// Use "heif-dec" or "heif-convert" to convert HEIC/HEIF and AVIF image files to PNG.
	if (f.IsHeic() || f.IsAvif()) && w.conf.HeifConvertEnabled() {
		result = append(result, f.heifDecodeCmd(
			// #nosec G204 -- arguments are built from validated config and file paths.
			exec.Command(w.conf.HeifConvertBin(), f.FileName(), pngName)).
			WithOrientation(w.conf.HeifConvertOrientation()),
		)
	}

	// Use "djxl" to convert JPEG XL images as a fallback when libvips lacks native support.
	if f.IsJpegXL() && w.conf.JpegXLEnabled() && w.conf.JpegXLDecoderBin() != "" {
		result = append(result, NewConvertCmd(
			// #nosec G204 -- arguments are built from validated config and file paths.
			exec.Command(w.conf.JpegXLDecoderBin(), f.FileName(), pngName)),
		)
	}

	// Use librsvg to convert SVG vector graphics to PNG if installed and enabled. The file is passed on standard
	// input, so that it is rendered from its own content only.
	if w.conf.RsvgConvertEnabled() && f.IsSVG() {
		args := append(w.svgSizeArgs(f), "-f", "png", "-o", pngName)
		result = append(result, NewConvertCmd(
			// #nosec G204 -- arguments are built from validated config and file paths.
			exec.Command(w.conf.RsvgConvertBin(), args...)).
			WithStdinFile(f.FileName()),
		)
	}

	// Use ImageMagick for other media file formats if the type, extension, and file names are allowed.
	if w.conf.ImageMagickEnabled() && w.imageMagickExclude.Allow(fileExt) && magickNames(f.FileName(), pngName) && !markupContent(f.FileName()) {
		resize := fmt.Sprintf("%dx%d>", w.conf.PngSize(), w.conf.PngSize())
		switch {
		case f.IsImage() && !f.IsJpegXL() && !f.IsRaw() && !f.IsHeif():
			args := append(w.imagePageArgs(w.conf.PngSize()), magickImageName(f.FileName()), "-flatten", "-resize", resize, pngName)
			result = append(result, NewConvertCmd(
				// #nosec G204 -- arguments are built from validated config and file paths.
				exec.Command(w.conf.ImageMagickBin(), args...)),
			)
		case f.IsVector() && !f.IsSVG() && w.conf.VectorEnabled():
			// SVG is rendered with rsvg-convert only.
			args := append(w.vectorPageArgs(f, w.conf.PngSize()), f.FileName()+"[0]", "-resize", resize, pngName)
			result = append(result, NewConvertCmd(
				// #nosec G204 -- arguments are built from validated config and file paths.
				exec.Command(w.conf.ImageMagickBin(), args...)),
			)
		case f.IsDocument():
			args := append(append([]string{"-colorspace", "sRGB"}, w.documentPageArgs(f, w.conf.PngSize())...), f.FileName()+"[0]", "-background", "white", "-alpha", "remove", "-alpha", "off", "-resize", resize, pngName)
			result = append(result, NewConvertCmd(
				// #nosec G204 -- arguments are built from validated config and file paths.
				exec.Command(w.conf.ImageMagickBin(), args...)),
			)
		}
	}

	// No suitable converter found?
	if len(result) == 0 {
		if f.IsAnimated() && w.conf.FFmpegEnabled() && !w.FFmpegAllowed(f) {
			return result, useMutex, fmt.Errorf("format %s is on the FFmpeg exclude list", w.ffmpegExclude.Match(f.MetaData().Codec, f.VideoInfo().VideoCodec, f.FileType().String()))
		}
		return result, useMutex, fmt.Errorf("file type %s not supported", f.FileType())
	}

	// Log convert command in trace mode only as it exposes server internals.
	for i, cmd := range result {
		if i == 0 {
			log.Tracef("convert: %s", cmd.String())
		} else {
			log.Tracef("convert: %s (alternative)", cmd.String())
		}
	}

	return result, useMutex, nil
}
