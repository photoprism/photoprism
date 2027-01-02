package photoprism

import (
	"errors"
	"fmt"

	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// IndexMain indexes the main file from a group of related files and returns the result.
func IndexMain(related *RelatedFiles, ind *Index, o IndexOptions) (result IndexResult) {
	// Skip if main file is nil.
	if related.Main == nil {
		result.Err = fmt.Errorf("index: no main media file for %s", clean.Log(related.String()))
		result.Status = IndexFailed
		return result
	}

	f := related.Main

	// Check mime type, file size, and resolution.
	if typeErr := f.CheckType(); typeErr != nil {
		// Skip files if the filename extension does not match their mime type,
		// see https://github.com/photoprism/photoprism/issues/3518 for details.
		result.Err = indexSkipped{fmt.Errorf("index: skipped %s because it %w", clean.Log(f.RootRelName()), typeErr), f.FileName()}
		result.Status = IndexFailed
		return result
	} else if _, limitErr := f.ExceedsBytes(o.ByteLimit); limitErr != nil {
		result.Err = indexSkipped{fmt.Errorf("index: %w", limitErr), f.FileName()}
		result.Status = IndexFailed
		return result
	} else if _, limitErr = f.ExceedsResolution(o.ResolutionLimit); limitErr != nil {
		result.Err = indexSkipped{fmt.Errorf("index: %w", limitErr), f.FileName()}
		result.Status = IndexFailed
		return result
	}

	warnInsta360LensNotVideo("index", f)

	// Create JSON sidecar file, if needed.
	if jsonErr := f.CreateExifToolJson(ind.convert); jsonErr != nil {
		log.Warnf("index: %s", clean.Error(jsonErr))
	}

	// Create JPEG sidecar for media files in other formats so that thumbnails can be created. The left
	// lens preview of a capture completed in this run is replaced only if FFmpeg can create the new one.
	forcePreview := forceDewarpPreview(f, o.Rescan) ||
		ind.conf.FFmpegEnabled() && ind.convert.FFmpegAllowed(f) && insta360StalePreview(f, related.Files)
	if o.Convert && f.IsMedia() && (!f.HasPreviewImage() || forcePreview) {
		if img, imgErr := ind.convert.ToImage(f, forcePreview); imgErr != nil {
			// Stop the run instead of masking a full disk as a generic preview error.
			if errors.Is(imgErr, status.ErrInsufficientStorage) {
				ind.abortInsufficientStorage()
				result.Err = imgErr
				result.Status = IndexFailed
				return result
			}

			// A size refusal, e.g. of converter output above the resolution limit, and an unsupported compression are
			// reported like an original above the limit.
			if errors.Is(imgErr, fs.ErrImageTooLarge) || errors.Is(imgErr, fs.ErrBmpCompression) {
				result.Err = indexSkipped{fmt.Errorf("index: no preview for %s (%w)", clean.Log(f.RootRelName()), imgErr), f.FileName()}
				result.Status = IndexFailed
				return result
			}

			// A conversion that timed out waiting for decode memory is left for the next index run.
			if result.Err = previewError(f.RootRelName(), imgErr); errors.Is(imgErr, fs.ErrDecodeBusy) {
				log.Warn(result.Err)
			} else {
				log.Error(result.Err)
			}

			result.Status = IndexFailed
			return result
		} else if img == nil {
			log.Debugf("index: skipped creating preview image for %s", clean.Log(f.RootRelName()))
		} else if _, limitErr := img.ExceedsResolution(o.ResolutionLimit); limitErr != nil {
			result.Err = indexSkipped{fmt.Errorf("index: %w", limitErr), f.FileName()}
			result.Status = IndexFailed
			return result
		} else {
			log.Debugf("index: created %s", clean.Log(img.BaseName()))

			// Report 360° originals whose new preview shows the raw lens frames.
			if img.InSidecar() && insta360ExpectsDewarp(f) && img.visualProjection.Unknown() {
				log.Warnf("index: %s could not be dewarped to an equirectangular preview", clean.Log(f.RootRelName()))
			}

			if imgErr = img.GenerateThumbnails(ind.thumbPath(), false); imgErr != nil {
				// Stop the run instead of masking a full disk as a generic thumbnail error.
				if errors.Is(imgErr, status.ErrInsufficientStorage) {
					ind.abortInsufficientStorage()
					result.Err = imgErr
					result.Status = IndexFailed
					return result
				}

				result.Err = fmt.Errorf("index: failed to generate thumbnails for %s (%s)", clean.Log(f.RootRelName()), imgErr.Error())
				log.Error(result.Err)
				result.Status = IndexFailed
				return result
			}

			if forcePreview {
				ind.forgetReplacedPreview(img)
			}

			img.SetRelatedMain(f)
			related.Files = append(related.Files, img)
		}
	}

	// Generate the playable equirectangular AVC while the index worker is already running in the
	// background. This prevents the HTTP video endpoint from doing an expensive v360 conversion.
	if o.Convert && f.DewarpableInsv() {
		if avc, avcErr := ind.convert.ToAvc(f, ind.conf.FFmpegEncoder(), false, o.Rescan); errors.Is(avcErr, status.ErrInsufficientStorage) {
			ind.abortInsufficientStorage()
			result.Err = avcErr
			result.Status = IndexFailed
			return result
		} else if avcErr != nil {
			log.Warnf("index: could not create equirectangular video for %s (%s)", clean.Log(f.RootRelName()), clean.Error(avcErr))
		} else if avc != nil {
			related.Files = append(related.Files, avc)
		}
	}

	// Index main MediaFile.
	exists := ind.files.Exists(f.RootRelName(), f.Root())
	f.SetRelatedMain(f)
	result = ind.MediaFile(f, o, "", "")

	// Save file error.
	if fileUid, err := result.FileError(); err != nil {
		query.SetFileError(fileUid, clean.Error(err))
	}

	// Log index result.
	if result.Failed() {
		log.Error(result.Err)

		if exists {
			log.Errorf("index: %s to update main %s file %s", result, f.FileType(), clean.Log(f.RootRelName()))
		} else {
			log.Errorf("index: %s to add main %s file %s", result, f.FileType(), clean.Log(f.RootRelName()))
		}
	} else {
		log.Infof("index: %s main %s file %s", result, f.FileType(), clean.Log(f.RootRelName()))
	}

	return result
}

// forceDewarpPreview reports whether forced indexing should replace a recognized 360° preview.
func forceDewarpPreview(f *MediaFile, rescan bool) bool {
	return rescan && f != nil && (f.DewarpableInsv() || f.IsInsp() && f.DualFisheyeLayout() || f.FisheyeDng())
}

// previewError returns the error indexing reports for a file whose preview image could not be created,
// naming the cause only when the conversion timed out waiting for decode memory.
func previewError(relName string, err error) error {
	if errors.Is(err, fs.ErrDecodeBusy) {
		return fmt.Errorf("index: could not create preview image for %s (%w)", clean.Log(relName), err)
	}

	return fmt.Errorf("index: could not create preview image for %s", clean.Log(relName))
}
