package photoprism

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/ai/classify"
	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/meta"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/media/projection"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/time/tz"
	"github.com/photoprism/photoprism/pkg/txt"
	"github.com/photoprism/photoprism/pkg/txt/clip"
)

// MediaFile indexes a single media file on behalf of the default owner.
func (ind *Index) MediaFile(m *MediaFile, o IndexOptions, originalName, photoUID string) (result IndexResult) {
	return ind.UserMediaFile(m, o, originalName, photoUID, entity.OwnerUnknown)
}

// UserMediaFile indexes a single media file for the provided owner, performing duplicate detection,
// metadata extraction, and database updates before returning an IndexResult describing the outcome.
func (ind *Index) UserMediaFile(m *MediaFile, o IndexOptions, originalName, photoUID, userUID string) (result IndexResult) {
	if m == nil {
		result.Status = IndexFailed
		result.Err = errors.New("index: no media file provided for processing - you may have found a bug")
		return result
	}

	// Skip file?
	if ind.files.Ignore(m.RootRelName(), m.Root(), m.ModTime(), o.Rescan) {
		// Skip known file.
		result.Status = IndexSkipped
		return result
	} else if o.FacesOnly && !o.DetectFaces && !o.ImportFaceTags {
		// Skip file when indexing faces only, but neither detection nor XMP import may run.
		result.Status = IndexSkipped
		return result
	} else if o.FacesOnly && !m.IsJpeg() && (!o.RegenerateFaces || !m.IsPreviewImage()) {
		// Skip non-jpeg file when indexing faces only, unless its markers are regenerated.
		result.Status = IndexSkipped
		return result
	}

	start := time.Now()

	var photoQuery, fileQuery *gorm.DB
	var locKeywords []string

	file, primaryFile := entity.File{}, entity.File{}

	photo := entity.NewUserPhoto(o.Stack, userUID)
	metaData := meta.NewData()
	labels := classify.Labels{}
	isNSFW := false
	stripSequence := Config().Settings().StackSequences() && o.Stack

	fileRoot, fileBase, filePath, fileName := m.PathNameInfo(stripSequence)
	fullBase := m.StackPrefix(false)
	stackNamed := fullBase != m.BasePrefix(false)
	ownBackup := false
	logName := clean.Log(fileName)
	fileSize, modTime, err := m.Stat()

	if err != nil {
		result.Status = IndexFailed
		result.Err = fmt.Errorf("index: %s not found (%s)", logName, err)
		return result
	}

	fileHash := ""
	fileChanged := true
	detailsSaved := true
	fileRenamed := false
	fileExists := false
	fileStacked := false

	photoExists := false

	event.Publish("index.indexing", event.Data{
		"uid":      o.UID,
		"action":   o.Action,
		"fileSize": fileSize,
		"fileName": fileName,
		"fileRoot": fileRoot,
		"baseName": filepath.Base(fileName),
	})

	// Try to find existing file by path and name.
	fileQuery = entity.UnscopedDb().First(&file, "file_name = ? AND (file_root = ? OR file_root = '')", fileName, fileRoot)
	fileExists = fileQuery.Error == nil

	// Try to find existing file by hash. Skip this for sidecar files, and files outside the originals folder.
	if !fileExists && !m.IsSidecar() && m.Root() == entity.RootOriginals {
		fileHash = m.Hash()

		// Hold a per-hash lock until indexing is complete, so concurrent workers
		// cannot miss the lookup below and index byte-identical files twice.
		if fileHash != "" {
			unlock := lockFileHash(fileHash)
			defer unlock()
		}

		fileQuery = entity.UnscopedDb().First(&file, "file_hash = ?", fileHash)

		indFileName := ""

		if fileQuery.Error == nil {
			fileExists = true
			indFileName = FileName(file.FileRoot, file.FileName)
		}

		if !fileExists {
			// Do nothing.
		} else if fs.FileExists(indFileName) {
			if err = entity.AddDuplicate(m.RootRelName(), m.Root(), m.Hash(), m.FileSize(), m.ModTime().Unix()); err != nil {
				log.Errorf("index: %s in %s", err, m.RootRelName())
			}

			result.Status = IndexDuplicate
			return result
		} else if err = file.Rename(m.RootRelName(), m.Root(), filePath, fileBase); err != nil {
			result.Status = IndexFailed
			result.Err = fmt.Errorf("index: %s in %s (rename)", err, logName)
			return result
		} else if renamedSidecars, err := m.RenameSidecarFiles(indFileName); err != nil {
			log.Errorf("index: %s in %s (rename sidecars)", err.Error(), logName)

			fileRenamed = true
		} else {
			for srcName, destName := range renamedSidecars {
				if err := query.RenameFile(entity.RootSidecar, srcName, entity.RootSidecar, destName); err != nil {
					log.Errorf("index: %s in %s (update sidecar index)", err.Error(), filepath.Join(entity.RootSidecar, srcName))
				}
			}

			fileRenamed = true
		}
	}

	// Hold a per-name lock until indexing is complete, so concurrent workers cannot both miss
	// the name lookup below and create two photos for files stacked under the same name.
	if !fileExists {
		unlockName := lockStackName(filePath, fullBase)
		defer unlockName()
	}

	// Find existing photo if a photo uid was provided or file has not been indexed yet...
	switch {
	case !fileExists && photoUID != "":
		// Find existing photo by UID.
		photoQuery = entity.UnscopedDb().First(&photo, "photo_uid = ?", photoUID)

		if photoQuery.Error == nil {
			// Found.
			fileStacked = true
		} else {
			// Log and return error if photo uid was not found.
			result.Status = IndexFailed
			result.Err = fmt.Errorf("index: failed indexing %s, unknown photo uid %s (%s)", logName, photoUID, photoQuery.Error)
			return result
		}
	case !fileExists:
		// Find existing photo by matching path and name.
		if photoQuery = entity.UnscopedDb().First(&photo, "photo_path = ? AND photo_name = ?", filePath, fullBase); photoQuery.Error == nil || fileBase == fullBase || !o.Stack {
			// Skip next query.
		} else if photoQuery = entity.UnscopedDb().First(&photo, "photo_path = ? AND photo_name = ? AND photo_stack > -1", filePath, fileBase); photoQuery.Error == nil {
			// Found.
			fileStacked = true
		}

		// A new file is not matched against the file names an existing photo owns, so if neither
		// photo name matches, only the unique ID and metadata strategies below can stack it.

		// Find existing photo by unique id or time and location?
		if o.Stack {
			// Same unique ID?
			if photoQuery.Error != nil && Config().Settings().StackUUID() && m.MetaData().HasDocumentID() {
				photoQuery = entity.UnscopedDb().First(&photo, "uuid <> '' AND uuid = ?", clean.Log(m.MetaData().DocumentID))

				if photoQuery.Error == nil {
					// Found.
					fileStacked = true
				}
			}

			// Matching location and time metadata?
			if photoQuery.Error != nil && Config().Settings().StackMeta() && m.MetaData().HasTimeAndPlace() {
				metaData = m.MetaData()
				photoQuery = entity.UnscopedDb().First(&photo, "photo_lat = ? AND photo_lng = ? AND taken_at = ? AND taken_src = 'meta' AND camera_serial = ?", metaData.Lat, metaData.Lng, metaData.TakenAt, metaData.CameraSerial)

				if photoQuery.Error == nil {
					// Found.
					fileStacked = true
				}
			}
		}
	case fileExists:
		// Find photo by the id or uid assigned to the file.
		switch {
		case file.PhotoID > 0:
			photoQuery = entity.UnscopedDb().First(&photo, "id = ?", file.PhotoID)
		case rnd.IsUID(file.PhotoUID, entity.PhotoUID):
			photoQuery = entity.UnscopedDb().First(&photo, "photo_uid = ?", file.PhotoUID)
		default:
			// Should never happen.
			result.Status = IndexFailed
			result.Err = fmt.Errorf("index: file %s has no photo id or uid assigned - you may have found a bug, please report", logName)
			return result
		}
	default:
		// Should never happen.
		result.Status = IndexFailed
		result.Err = fmt.Errorf("index: unexpectedly failed indexing %s - you may have found a bug, please report", logName)
		return result
	}

	// Found a photo?
	photoExists = photoQuery.Error == nil

	// Detect changes in existing files.
	if fileExists {
		// Detect and report changed photo UID.
		if photoExists && photoUID != "" && photoUID != file.PhotoUID {
			fileChanged = true
			log.Debugf("index: %s has new photo uid %s", clean.Log(m.BaseName()), photoUID)
		}

		// Detect and report file changes.
		switch {
		case fileRenamed:
			fileChanged = true
			log.Debugf("index: %s was renamed", clean.Log(m.BaseName()))
		case file.Changed(fileSize, modTime):
			fileChanged = true
			log.Debugf("index: %s was modified (new size %d, old size %d, new timestamp %d, old timestamp %d)", clean.Log(m.BaseName()), fileSize, file.FileSize, modTime.Unix(), file.ModTime)
		case file.Missing():
			fileChanged = true
			log.Debugf("index: %s was missing", clean.Log(m.BaseName()))
		}
	}

	// Update file <=> photo relationship if needed.
	if photoExists && (file.PhotoID != photo.ID || file.PhotoUID != photo.PhotoUID) {
		file.PhotoID = photo.ID
		file.PhotoUID = photo.PhotoUID
		file.PhotoTakenAt = photo.TakenAtLocal
	}

	// Skip unchanged files.
	if !fileChanged && photoExists && o.SkipUnchanged() || !photoExists && m.IsSidecar() {
		result.Status = IndexSkipped
		return result
	}

	// Remove file from duplicates table if exists.
	if err = entity.PurgeDuplicate(m.RootRelName(), m.Root()); err != nil {
		log.Errorf("index: %s in %s (purge duplicate)", err, m.RootRelName())
	}

	// Create default thumbnails if needed.
	if err = m.GenerateThumbnails(ind.thumbPath(), false); err != nil {
		result.Status = IndexFailed
		result.Err = fmt.Errorf("index: failed to generate thumbnails for %s (%s)", clean.Log(m.RootRelName()), err.Error())
		return result
	}

	// Fetch photo details such as keywords, subject, and artist.
	details := photo.GetDetails()

	// Try to recover photo metadata from backup if not exists.
	if !photoExists {
		photo.PhotoQuality = -1

		if o.Stack {
			photo.PhotoStack = entity.IsStackable
		}

		yamlDirs := []string{Config().SidecarPath(), fs.PPHiddenPathname}
		yamlNames := []string{fs.SidecarYaml.FindFirst(m.FileName(), yamlDirs, Config().OriginalsPath(), stripSequence)}

		// Backups are named after the photo, so files stacked under another name also try that name.
		if stackNamed {
			yamlNames = append(yamlNames, fs.SidecarYaml.FindFirst(filepath.Join(m.Dir(), fullBase), yamlDirs, Config().OriginalsPath(), false))
		}

		// Each backup is loaded into a copy, so only one applies: the first that restores a photo
		// UID, or else the file's own backup as a partial update.
		var restored *entity.Photo

		for i, yamlName := range yamlNames {
			if yamlName == "" {
				continue
			}

			candidate, candidateDetails := photo, *details
			candidate.Details = &candidateDetails

			// Backups omit a quality of 0, so a backup without one restores 0 rather than the initial -1.
			candidate.PhotoQuality = 0

			if err = candidate.LoadFromYaml(yamlName); err != nil {
				log.Errorf("index: %s in %s (restore from yaml)", err.Error(), logName)
			} else if candidate.HasUID() {
				photoExists = true
				ownBackup = stackNamed && i == 0
				restored = &candidate
				log.Infof("index: metadata of photo uid %s restored from %s", candidate.PhotoUID, clean.Log(filepath.Base(yamlName)))
				break
			} else if i == 0 {
				restored = &candidate
			}
		}

		if restored == nil {
			// Nothing to restore.
		} else if existing := entity.FindPhoto(entity.Photo{PhotoUID: restored.PhotoUID}); restored.HasUID() && existing != nil {
			// A backup of a photo that is in the database restores nothing, so the photo's state applies.
			photo = *existing
			details = photo.GetDetails()
			ownBackup = false
		} else {
			*details = *restored.Details
			restored.Details = details
			photo = *restored
		}
	}

	// Calculate SHA1 file hash if not exists.
	if fileHash == "" {
		fileHash = m.Hash()
	}

	// Update file hash references?
	if !fileExists || file.FileHash == "" || file.FileHash == fileHash {
		// Do nothing.
	} else if err := file.ReplaceHash(fileHash); err != nil {
		log.Errorf("index: %s while updating covers of %s", err, logName)
	}

	// Clear (previous) file error.
	file.FileError = ""

	// Flag first JPEG as primary file for this photo, or the combined preview of an Insta360 capture
	// whose primary file is a preview of its right lens or proxy; saving the file unflags the others.
	if !file.FilePrimary {
		if photoExists {
			if res := entity.UnscopedDb().Where("photo_id = ? AND file_primary = TRUE AND file_type IN (?) AND file_error = ''", photo.ID, media.PreviewExpr).First(&primaryFile); res.Error != nil {
				file.FilePrimary = m.IsPreviewImage()
			} else if capture := insta360PairPreview(m); capture != nil && capture.MemberPreview(primaryFile.FileName) {
				file.FilePrimary = true
			}
		} else {
			file.FilePrimary = m.IsPreviewImage()
		}
	}

	// Update photo path and name based on the main filename.
	if !fileStacked && (file.FilePrimary || photo.PhotoName == "") {
		// Clip to the shared path byte budget so photo_path stays byte-exact
		// with album_path for folder-album matching.
		photo.PhotoPath = entity.ClipPath(filePath)

		stackName, baseName := fileBase, m.BasePrefix(stripSequence)

		if !o.Stack || !stripSequence || photo.PhotoStack == entity.IsUnstacked {
			stackName, baseName = fullBase, m.BasePrefix(false)
		}

		// Photos restored from the file's own backup, and existing photos named after the file,
		// keep its base name when its stack name differs.
		if ownBackup || photoExists && photo.PhotoName == baseName {
			photo.PhotoName = baseName
		} else {
			photo.PhotoName = stackName
		}
	}

	// Set basic file information.
	file.FileRoot = fileRoot
	file.FileName = fileName
	file.FileHash = fileHash
	file.FileSize = fileSize

	// Set file original name if available.
	if originalName = clean.StripControl(originalName); originalName != "" {
		file.OriginalName = originalName
	}

	// Set photo original name based on file original name.
	if file.OriginalName != "" {
		photo.OriginalName = clean.StripControl(fs.StripKnownExt(file.OriginalName))
	}

	if photo.PhotoQuality == -1 && (file.FilePrimary || fileChanged) {
		// Restore pictures that have been purged automatically.
		photo.DeletedAt = entity.DeletedAt{}
	} else if o.SkipArchived && photo.DeletedAt.Valid && photo.HasID() {
		// Skip archived pictures for faster indexing, but add those restored from a backup.
		result.Status = IndexArchived
		result.PhotoID = photo.ID
		result.PhotoUID = photo.PhotoUID
		return result
	}

	// Extra labels to ba added when new files have a photo id.
	extraLabels := classify.Labels{}

	// Detect faces in images?
	if o.FacesOnly && (!photoExists || !fileExists || !file.FilePrimary || file.FileError != "") {
		// New and non-primary files can be skipped when updating faces only.
		result.Status = IndexSkipped
		return result
	} else if (o.DetectFaces || o.ImportFaceTags) && file.FilePrimary {
		// Process primary-file faces when AI detection and/or XMP face-tag import
		// is enabled. XMP import is independent of AI detection, so it still runs
		// when face detection is disabled or deferred to a background worker.
		if markers := file.Markers(); markers != nil {
			// Run the expensive AI face detection only when it is enabled.
			regenerated, regenFailed := false, false

			if o.DetectFaces && o.RegenerateFaces {
				if changes, regenErr := ind.regenerateFaces(m, &file, o.ImportFaceTags); regenErr != nil {
					log.Warnf("index: %s while regenerating faces in %s", clean.Error(regenErr), logName)
					o.FaceRegeneration.addError(file.FileUID)
					regenFailed = true
				} else {
					regenerated = changes.Changed()
					o.FaceRegeneration.add(file.FileUID, changes)
				}
			} else if o.DetectFaces {
				if faces := ind.Faces(m, markers.DetectedFaceCount()); len(faces) > 0 {
					file.AddFaces(faces)
				}
			}

			// Import face regions and names from XMP metadata onto the markers.
			xmpChanged := false
			// Not after a failed regeneration, whose markers may not have been loaded.
			if o.ImportFaceTags && file.FileHash != "" && !regenFailed {
				regions, collectErr := collectXmpFaces(m)
				if collectErr != nil {
					log.Warnf("index: %s while reading xmp face regions for %s", clean.Error(collectErr), logName)
				} else if n, reconcileErr := reconcileXmpFaces(regions, &file, markers); reconcileErr != nil {
					log.Warnf("index: %s while reconciling xmp face regions for %s", clean.Error(reconcileErr), logName)
				} else if n > 0 {
					xmpChanged = true
					log.Debugf("index: imported %d xmp face region(s) for %s", n, logName)
				}
			}

			// Skip when indexing faces only and nothing changed. A delete-only
			// reconcile or regeneration persists no unsaved marker, so both are
			// tracked separately to keep the recomputed face count from going stale.
			if !file.UnsavedMarkers() && !xmpChanged && !regenerated && o.FacesOnly {
				result.Status = IndexSkipped
				return result
			}

			// Update photo face count.
			photo.PhotoFaces = markers.ValidFaceCount()
		} else {
			log.Errorf("index: failed loading markers for %s", logName)
		}
	}

	// Remember whether a forced rescan needs to restore a live type from another file.
	wasLive := photo.HasMediaType(media.Live)

	// Reset photo metadata if this is a forced rescan.
	if o.Rescan && photoUID == "" {
		// Reset video duration.
		photo.ResetDuration()

		// Reset media type.
		photo.ResetMediaType(entity.SrcFile)
	}

	// Reset file perceptive diff and chroma percent.
	file.FileDiff = -1
	file.FileChroma = -1
	file.FileVideo = m.IsVideo()
	file.MediaType = m.MediaType().String()

	// Handle file types.
	switch {
	case m.IsPreviewImage():
		// Update color information, if available.
		if color, colorErr := m.Colors(Config().ThumbCachePath()); colorErr != nil {
			log.Debugf("%s while detecting colors", colorErr.Error())
			file.FileError = clip.Bytes(colorErr.Error(), txt.ClipError)
			file.FilePrimary = false
		} else {
			file.FileMainColor = color.MainColor.Name()
			file.FileColors = color.Colors.Hex()
			file.FileLuminance = color.Luminance.Hex()
			file.FileDiff = color.Luminance.Diff()
			file.FileChroma = color.Chroma.Value()

			if file.FilePrimary {
				photo.PhotoColor = color.MainColor.ID()
			}
		}

		// Update resolution and aspect ratio.
		if m.Width() > 0 && m.Height() > 0 {
			file.FileWidth = m.Width()
			file.FileHeight = m.Height()
			file.FileAspectRatio = m.AspectRatio()
			file.FilePortrait = m.Portrait()

			// Set photo resolution based on the largest media file.
			if res := m.Megapixels(); res > photo.PhotoResolution {
				photo.PhotoResolution = res
			}
		}

		// Previews of an Insta360 right lens show one lens, so a stored projection is cleared.
		if insta360RightLensSidecar(m) {
			file.FileProjection = ""
		}

		// Update file metadata.
		if data := m.MetaData(); data.Error == nil {
			file.FileCodec = data.Codec
			file.SetMediaUTC(mediaTimeUTC(data))
			file.SetProjection(m.VisualProjection(data.Projection).String())
			file.SetHDR(data.IsHDR())
			file.SetColorProfile(data.ColorProfile)
			file.SetSoftware(data.Software)

			// Clear stale frame data of JPEGs, so only current metadata or the embedded video sets it.
			if m.IsJpeg() {
				file.FileFrames = 0
				file.FileFPS = 0
				file.FileDuration = 0
			}

			// Get video metadata from embedded file?
			if !data.HasVideoEmbedded {
				if !data.MotionPhotoDisabled || !m.IsJpeg() {
					file.SetDuration(data.Duration)
					file.SetFPS(data.FPS)
					file.SetFrames(data.Frames)
				}
			} else if info := m.VideoInfo(); isMotionPhotoVideo(info) {
				file.SetDuration(info.Duration)
				file.SetFPS(info.FPS)
				file.SetFrames(info.Frames)

				// Change file and photo type to "live" if the file has a video embedded.
				file.FileVideo = true
				file.MediaType = entity.MediaLive

				// Set photo media type to "live".
				photo.SetMediaType(media.Live, entity.SrcFile)
			}

			if data.HasInstanceID() {
				log.Infof("index: %s has instance_id %s", logName, clean.Log(data.InstanceID))

				file.SetInstanceID(data.InstanceID)
			}

			if m.IsAnimatedImage() && file.FileDuration > photo.PhotoDuration {
				photo.PhotoDuration = file.FileDuration
			}
		}

		// If the file contains multiple images for an animation,
		// change the media type to "animated".
		if photo.HasMediaType(media.Image) && m.IsAnimatedImage() {
			photo.SetMediaType(media.Animated, entity.SrcAuto)
		} else if photo.PhotoType == "" {
			photo.SetMediaType(media.Image, entity.SrcAuto)
		}
	case m.IsXMP():
		if data, dataErr := meta.XMP(m.FileName()); dataErr == nil {
			// Update basic metadata.
			photo.SetTitle(data.Title, entity.SrcXmp)
			photo.SetCaption(data.Caption, entity.SrcXmp)
			photo.SetTakenAt(data.TakenAt, data.TakenAtLocal, data.TimeZone, entity.SrcXmp)
			photo.SetCoordinates(data.Lat, data.Lng, data.Altitude, entity.SrcXmp)
			photo.SetCameraSerial(data.CameraSerial)

			// Resolve the S2 cell when XMP provides GPS coordinates so subsequent
			// re-indexes find the cell in the local DB and do not trigger a live
			// geocoding request.
			if data.Lat != 0 || data.Lng != 0 {
				var locLabels classify.Labels
				locKeywords, locLabels = photo.UpdateLocation()
				labels = append(labels, locLabels...)
			}

			// Update metadata details.
			details.SetKeywords(data.Keywords.String(), entity.SrcXmp)
			details.SetNotes(data.Notes, entity.SrcXmp)
			details.SetSubject(data.Subject, entity.SrcXmp)
			details.SetArtist(data.Artist, entity.SrcXmp)
			details.SetCopyright(data.Copyright, entity.SrcXmp)
			details.SetLicense(data.License, entity.SrcXmp)

			// Software prefers embedded metadata: fill it from the sidecar only when none is set.
			if !details.HasSoftware() {
				details.SetSoftware(data.Software, entity.SrcXmp)
			}

			// Adopt the XMP DocumentID as the photo UUID. SrcXmp wins
			// over an auto-generated UUID assigned in the SrcMeta branch.
			// Real-world XMP DocumentIDs are often non-canonical (no dashes,
			// `adobe:docid:` or `xmp.did:` prefixes), so the strict UUID
			// check from data.HasDocumentID() is too narrow here.
			if data.DocumentID != "" {
				log.Infof("index: %s has document_id %s", logName, clean.Log(data.DocumentID))
				photo.SetDocumentID(data.DocumentID)
			}

			// Update camera, lens, and exposure from the sidecar.
			photo.SetCamera(entity.FirstOrCreateCamera(entity.NewCamera(data.CameraMake, data.CameraModel)), entity.SrcXmp)
			photo.SetLens(entity.FirstOrCreateLens(entity.NewLens(data.LensMake, data.LensModel)), entity.SrcXmp)
			photo.SetExposure(data.FocalLength, data.FNumber, data.Iso, data.Exposure, entity.SrcXmp)

			// Mirror sidecar identity metadata onto the primary file so the UI shows it on the visible
			// JPEG/HEIC row, writing only changed columns. Software prefers the file's own embedded
			// value; container properties (ColorProfile, Projection) are not mirrored.
			if primary, primaryErr := photo.PrimaryFile(); primaryErr == nil && primary != nil {
				prevInstanceID, prevSoftware := primary.InstanceID, primary.FileSoftware

				if data.InstanceID != "" {
					primary.SetInstanceID(data.InstanceID)
				}
				if primary.FileSoftware == "" {
					primary.SetSoftware(data.Software)
				}

				values := entity.Values{}
				if primary.InstanceID != prevInstanceID {
					log.Infof("index: %s has instance_id %s", logName, clean.Log(primary.InstanceID))
					values["instance_id"] = primary.InstanceID
				}
				if primary.FileSoftware != prevSoftware {
					values["file_software"] = primary.FileSoftware
				}
				if len(values) > 0 {
					values["updated_at"] = entity.Now()
					if saveErr := primary.Updates(values); saveErr != nil {
						log.Warnf("index: %s could not save primary file metadata (%s)", logName, saveErr)
					}
				}
			}

			// Update externally marked as favorite.
			if data.Favorite {
				_ = photo.SetFavorite(data.Favorite)
			}
		} else {
			log.Warn(dataErr.Error())
			file.FileError = clip.Bytes(dataErr.Error(), txt.ClipError)
		}
	case m.IsRaw(), m.IsImage():
		if data := m.MetaData(); data.Error == nil {
			// Update basic metadata.
			photo.SetTitle(data.Title, entity.SrcMeta)
			photo.SetCaption(data.Caption, entity.SrcMeta)
			setTakenAtMeta(&photo, data)
			photo.SetCoordinates(data.Lat, data.Lng, data.Altitude, entity.SrcMeta)
			photo.SetCameraSerial(data.CameraSerial)

			// Update metadata details.
			details.SetKeywords(data.Keywords.String(), entity.SrcMeta)
			details.SetNotes(data.Notes, entity.SrcMeta)
			details.SetSubject(data.Subject, entity.SrcMeta)
			details.SetArtist(data.Artist, entity.SrcMeta)
			details.SetCopyright(data.Copyright, entity.SrcMeta)
			details.SetLicense(data.License, entity.SrcMeta)
			details.SetSoftware(data.Software, entity.SrcMeta)

			if data.HasDocumentID() && photo.UUID == "" {
				log.Infof("index: %s has document_id %s", logName, clean.Log(data.DocumentID))

				photo.SetDocumentID(data.DocumentID)
			}

			if data.HasInstanceID() {
				log.Infof("index: %s has instance_id %s", logName, clean.Log(data.InstanceID))

				file.SetInstanceID(data.InstanceID)
			}

			file.FileCodec = data.Codec
			file.FileWidth = m.Width()
			file.FileHeight = m.Height()
			file.FileAspectRatio = m.AspectRatio()
			file.FilePortrait = m.Portrait()
			file.SetMediaUTC(mediaTimeUTC(data))
			file.SetPages(data.Pages)
			file.SetProjection(m.VisualProjection(data.Projection).String())
			file.SetHDR(data.IsHDR())
			file.SetColorProfile(data.ColorProfile)
			file.SetSoftware(data.Software)

			// Fisheye 360° DNGs are dual-fisheye; detection reads make/model/lens/projection, so it
			// runs inside this metadata-ok block to avoid an extra MetaData() call and a projection
			// tag on a file whose EXIF failed (leaving 0x0 dimensions).
			if m.FisheyeDng() {
				file.SetProjection(m.FisheyeDngProjection().String())
			}

			// Keep image sequence timing separate from embedded video timing.
			switch {
			case !m.isStillHeic() || (!data.MotionPhotoDisabled && !data.HasVideoEmbedded):
				file.SetDuration(data.Duration)
				file.SetFPS(data.FPS)
				file.SetFrames(data.Frames)

				if m.IsAnimatedImage() {
					photo.PhotoDuration = max(photo.PhotoDuration, file.FileDuration)
				}
			case data.HasVideoEmbedded && isMotionPhotoVideo(m.VideoInfo()):
				info := m.VideoInfo()
				file.SetDuration(info.Duration)
				file.SetFPS(info.FPS)
				file.SetFrames(info.Frames)

				// Change file and photo type to "live" if the file has a video embedded.
				file.FileVideo = true
				file.MediaType = entity.MediaLive

				// If the file also contains a video, set photo media type to "live".
				photo.SetMediaType(media.Live, entity.SrcFile)
			default:
				file.FileDuration = 0
				file.FileFPS = 0
				file.FileFrames = 0

				// If the file does not contain a video, set the media type to "image".
				photo.SetMediaType(media.Image, entity.SrcAuto)
			}

			// Set photo resolution based on the largest media file.
			if res := m.Megapixels(); res > photo.PhotoResolution {
				photo.PhotoResolution = res
			}

			photo.SetCamera(entity.FirstOrCreateCamera(entity.NewCamera(m.CameraMake(), m.CameraModel())), entity.SrcMeta)
			photo.SetLens(entity.FirstOrCreateLens(entity.NewLens(m.LensMake(), m.LensModel())), entity.SrcMeta)
			photo.SetExposure(m.FocalLength(), m.FNumber(), m.Iso(), m.Exposure(), entity.SrcMeta)
		}

		// If the media type is still set to "image" and has not been
		// manually modified, then check and update it as needed.
		if photo.HasMediaType(media.Image) {
			switch {
			case m.IsAnimatedImage():
				photo.SetMediaType(media.Animated, entity.SrcAuto)
			case m.IsRaw():
				photo.SetMediaType(media.Raw, entity.SrcAuto)
			case m.IsLive(photo.PhotoDuration):
				photo.SetMediaType(media.Live, entity.SrcAuto)
			case m.IsVector():
				photo.SetMediaType(media.Vector, entity.SrcAuto)
			}
		}

		// Insta360 .insp originals with a ~2:1 frame store dual-fisheye 360° content; record the projection
		// regardless of metadata errors (these files often lack EXIF) so the dewarped derivative routes
		// correctly. Single-lens shots have other dimensions and are not labeled.
		if m.DualFisheye() && m.DualFisheyeLayout() {
			file.SetProjection(projection.DualFisheye.String())
		} else if m.DualFisheye() && file.FileProjection == projection.DualFisheye.String() {
			file.FileProjection = ""
		}
	case m.IsVector():
		if data := m.MetaData(); data.Error == nil {
			// Update basic metadata.
			photo.SetTitle(data.Title, entity.SrcMeta)
			photo.SetCaption(data.Caption, entity.SrcMeta)
			setTakenAtMeta(&photo, data)

			// Update metadata details.
			details.SetKeywords(data.Keywords.String(), entity.SrcMeta)
			details.SetNotes(data.Notes, entity.SrcMeta)
			details.SetSubject(data.Subject, entity.SrcMeta)
			details.SetArtist(data.Artist, entity.SrcMeta)
			details.SetCopyright(data.Copyright, entity.SrcMeta)
			details.SetLicense(data.License, entity.SrcMeta)
			details.SetSoftware(data.Software, entity.SrcMeta)

			if data.HasDocumentID() && photo.UUID == "" {
				log.Infof("index: %s has document_id %s", logName, clean.Log(data.DocumentID))

				photo.SetDocumentID(data.DocumentID)
			}

			if data.HasInstanceID() {
				log.Infof("index: %s has instance_id %s", logName, clean.Log(data.InstanceID))

				file.SetInstanceID(data.InstanceID)
			}

			file.FileCodec = data.Codec
			file.FileWidth = m.Width()
			file.FileHeight = m.Height()
			file.FileAspectRatio = m.AspectRatio()
			file.FilePortrait = m.Portrait()
			file.SetMediaUTC(mediaTimeUTC(data))
			file.SetPages(data.Pages)
			file.SetProjection(m.VisualProjection(data.Projection).String())
			file.SetHDR(data.IsHDR())
			file.SetColorProfile(data.ColorProfile)
			file.SetSoftware(data.Software)

			// Set photo resolution based on the largest media file.
			if res := m.Megapixels(); res > photo.PhotoResolution {
				photo.PhotoResolution = res
			}
		}

		// Set photo media type to "vector".
		photo.SetMediaType(media.Vector, entity.SrcAuto)
	case m.IsDocument():
		if data := m.MetaData(); data.Error == nil {
			photo.SetTitle(data.Title, entity.SrcMeta)
			photo.SetCaption(data.Caption, entity.SrcMeta)
			setTakenAtMeta(&photo, data)

			// Update metadata details.
			details.SetKeywords(data.Keywords.String(), entity.SrcMeta)
			details.SetNotes(data.Notes, entity.SrcMeta)
			details.SetSubject(data.Subject, entity.SrcMeta)
			details.SetArtist(data.Artist, entity.SrcMeta)
			details.SetCopyright(data.Copyright, entity.SrcMeta)
			details.SetLicense(data.License, entity.SrcMeta)
			details.SetSoftware(data.Software, entity.SrcMeta)

			if data.HasDocumentID() && photo.UUID == "" {
				log.Infof("index: %s has document_id %s", logName, clean.Log(data.DocumentID))

				photo.SetDocumentID(data.DocumentID)
			}

			if data.HasInstanceID() {
				log.Infof("index: %s has instance_id %s", logName, clean.Log(data.InstanceID))

				file.SetInstanceID(data.InstanceID)
			}

			file.FileCodec = data.Codec
			file.FileWidth = m.Width()
			file.FileHeight = m.Height()
			file.FileAspectRatio = m.AspectRatio()
			file.FilePortrait = m.Portrait()
			file.SetMediaUTC(mediaTimeUTC(data))
			file.SetPages(data.Pages)
			file.SetColorProfile(data.ColorProfile)
			file.SetSoftware(data.Software)

			// Set photo resolution based on the largest media file.
			if res := m.Megapixels(); res > photo.PhotoResolution {
				photo.PhotoResolution = res
			}
		}

		// Set photo media type to "document".
		photo.SetMediaType(media.Document, entity.SrcAuto)
	case m.IsVideo():
		// Use the verified MOV duration before deriving timing from the frame rate.
		validateLivePair := Config().LivePhotoPairing() != config.LivePhotoPairLegacy
		var liveDuration time.Duration
		if validateLivePair && m.IsLive(0) {
			liveDuration = m.VideoInfo().Duration
			file.SetDuration(liveDuration)
		}

		if data := m.MetaData(); data.Error == nil {
			photo.SetTitle(data.Title, entity.SrcMeta)
			photo.SetCaption(data.Caption, entity.SrcMeta)
			setTakenAtMeta(&photo, data)
			photo.SetCoordinates(data.Lat, data.Lng, data.Altitude, entity.SrcMeta)
			photo.SetCameraSerial(data.CameraSerial)

			// Update metadata details.
			details.SetKeywords(data.Keywords.String(), entity.SrcMeta)
			details.SetNotes(data.Notes, entity.SrcMeta)
			details.SetSubject(data.Subject, entity.SrcMeta)
			details.SetArtist(data.Artist, entity.SrcMeta)
			details.SetCopyright(data.Copyright, entity.SrcMeta)
			details.SetLicense(data.License, entity.SrcMeta)
			details.SetSoftware(data.Software, entity.SrcMeta)

			if data.HasDocumentID() && photo.UUID == "" {
				log.Infof("index: %s has document_id %s", logName, clean.Log(data.DocumentID))

				photo.SetDocumentID(data.DocumentID)
			}

			if data.HasInstanceID() {
				log.Infof("index: %s has instance_id %s", logName, clean.Log(data.InstanceID))

				file.SetInstanceID(data.InstanceID)
			}

			file.FileCodec = data.Codec
			file.FileWidth = m.Width()
			file.FileHeight = m.Height()
			file.FileAspectRatio = m.AspectRatio()
			file.FilePortrait = m.Portrait()
			file.SetMediaUTC(mediaTimeUTC(data))
			if liveDuration == 0 {
				file.SetDuration(data.Duration)
			}
			file.SetFPS(data.FPS)
			file.SetFrames(data.Frames)
			file.SetProjection(m.VisualProjection(data.Projection).String())
			file.SetHDR(data.IsHDR())
			file.SetColorProfile(data.ColorProfile)
			file.SetSoftware(data.Software)

			// Set photo resolution based on the largest media file.
			if res := m.Megapixels(); res > photo.PhotoResolution {
				photo.PhotoResolution = res
			}

			if file.FileDuration > photo.PhotoDuration {
				photo.PhotoDuration = file.FileDuration
			}

			photo.SetCamera(entity.FirstOrCreateCamera(entity.NewCamera(m.CameraMake(), m.CameraModel())), entity.SrcMeta)
			photo.SetLens(entity.FirstOrCreateLens(entity.NewLens(m.LensMake(), m.LensModel())), entity.SrcMeta)
			photo.SetExposure(m.FocalLength(), m.FNumber(), m.Iso(), m.Exposure(), entity.SrcMeta)
		}

		// Rebuild the live duration without the old value of the current MOV.
		checkLiveStack := validateLivePair && m.IsMov() && (wasLive || o.Rescan)
		if liveDuration > 0 || checkLiveStack {
			liveDuration = max(liveDuration, ind.otherLiveDuration(&photo, file.ID))
		} else if !validateLivePair && photo.PhotoDuration > 0 && m.IsLive(photo.PhotoDuration) {
			liveDuration = photo.PhotoDuration
		}

		switch {
		case liveDuration > 0:
			photo.PhotoDuration = liveDuration
			photo.SetMediaType(media.Live, entity.SrcAuto)
		case checkLiveStack && photo.TypeSrc == entity.SrcAuto && photo.HasMediaType(media.Live):
			// Replace a legacy automatic live type even though video has lower priority.
			photo.PhotoType = entity.MediaVideo
		default:
			photo.SetMediaType(media.Video, entity.SrcAuto)
		}

		// Insta360 .insv originals store dual-fisheye 360° content; record the projection regardless
		// of metadata errors (these files often lack EXIF) so the dewarped transcode routes correctly.
		if m.DualFisheye() {
			file.SetProjection(projection.DualFisheye.String())
		}

		// Set the video dimensions from the primary image if it could not be determined from the video metadata.
		// If there is no primary image yet, File.UpdateVideoInfos() sets the fields in retrospect when there is one.
		if file.FileWidth == 0 && primaryFile.FileWidth > 0 {
			file.FileWidth = primaryFile.FileWidth
			file.FileHeight = primaryFile.FileHeight
			file.FileAspectRatio = primaryFile.FileAspectRatio
			file.FilePortrait = primaryFile.FilePortrait
		}

		// Set the video appearance from the primary image. In a future version, a still image extracted from the
		// video could be used for this purpose if the primary image is not directly derived from the video file,
		// e.g. in live photo stacks, see https://github.com/photoprism/photoprism/pull/3588#issuecomment-1683429455
		if primaryFile.FileDiff > 0 {
			file.FileMainColor = primaryFile.FileMainColor
			file.FileColors = primaryFile.FileColors
			file.FileLuminance = primaryFile.FileLuminance
			file.FileDiff = primaryFile.FileDiff
			file.FileChroma = primaryFile.FileChroma
		}
	}

	// Only live captures contribute to the duration of an embedded Motion Photo.
	if file.MediaType == entity.MediaLive {
		photo.PhotoDuration = max(m.VideoInfo().Duration, ind.otherLiveDuration(&photo, file.ID))
	} else if o.Rescan && photoUID == "" && (m.IsImage() || m.IsRaw()) && photo.TypeSrc == entity.SrcAuto {
		if duration := ind.otherLiveDuration(&photo, file.ID); duration > 0 {
			photo.SetMediaType(media.Live, entity.SrcAuto)
			photo.PhotoDuration = max(photo.PhotoDuration, duration)
		}
	}

	// Set taken date based on file mod time or name if other metadata is missing.
	if m.IsMedia() && entity.SrcPriority[photo.TakenSrc] <= entity.SrcPriority[entity.SrcName] {
		if data := m.MetaData(); data.Error == nil && data.TakenAt.Year() > 1000 {
			// Use the capture time of any file in the stack, including files that are not primary.
			photo.SetTakenAt(data.TakenAt, data.TakenAtLocal, data.TimeZone, entity.SrcMeta)
		} else if taken := txt.DateFromFilePath(photo.OriginalName); !taken.IsZero() {
			// Try to extract time from original file name first.
			photo.SetTakenAt(taken, taken, tz.Local, entity.SrcName)
		} else if takenAt, takenAtLocal, takenSrc := m.TakenAt(); takenSrc == entity.SrcName {
			photo.SetTakenAt(takenAt, takenAtLocal, tz.Local, entity.SrcName)
		} else if takenSrc != entity.SrcModified && !takenAt.IsZero() && !takenAtLocal.IsZero() {
			// A modify time is only set with its time zone by setTakenAtMeta, never from a JPEG or PNG that is not primary.
			photo.SetTakenAt(takenAt, takenAtLocal, tz.Local, takenSrc)
		}
	}

	// File obviously exists: remove deleted and missing flags.
	file.DeletedAt = entity.DeletedAt{}
	file.FileMissing = false

	// Previews files are used for rendering thumbnails and image classification, plus sidecar files if they exist.
	if file.FilePrimary {
		primaryFile = file

		// Classify images if the run enables automatic labels.
		if o.GenerateLabels {
			labels = m.GenerateLabels(entity.SrcAuto)

			// Append labels from other sources such as face detection.
			if len(extraLabels) > 0 {
				labels = append(labels, extraLabels...)
			}

			isNSFW = labelsMarkNSFW(labels, o.DetectNSFWLabels)
		}

		// Decouple NSFW detection from label generation.
		if !photoExists {
			if isNSFW || o.DetectNsfw && detectNsfwOnIndex(m) {
				photo.PhotoPrivate = true
			}
		}

		// Read metadata from embedded Exif and JSON sidecar file, if exists.
		if data := m.MetaData(); data.Error == nil {
			// Update basic metadata.
			photo.SetTitle(data.Title, entity.SrcMeta)
			photo.SetCaption(data.Caption, entity.SrcMeta)
			setTakenAtMeta(&photo, data)
			photo.SetCoordinates(data.Lat, data.Lng, data.Altitude, entity.SrcMeta)
			photo.SetCameraSerial(data.CameraSerial)

			// Update metadata details.
			details.SetKeywords(data.Keywords.String(), entity.SrcMeta)
			details.SetNotes(data.Notes, entity.SrcMeta)
			details.SetSubject(data.Subject, entity.SrcMeta)
			details.SetArtist(data.Artist, entity.SrcMeta)
			details.SetCopyright(data.Copyright, entity.SrcMeta)
			details.SetLicense(data.License, entity.SrcMeta)
			details.SetSoftware(data.Software, entity.SrcMeta)

			if data.HasDocumentID() && photo.UUID == "" {
				log.Debugf("index: %s has document_id %s", logName, clean.Log(data.DocumentID))

				photo.SetDocumentID(data.DocumentID)
			}
		}

		photo.SetCamera(entity.FirstOrCreateCamera(entity.NewCamera(m.CameraMake(), m.CameraModel())), entity.SrcMeta)
		photo.SetLens(entity.FirstOrCreateLens(entity.NewLens(m.LensMake(), m.LensModel())), entity.SrcMeta)
		photo.SetExposure(m.FocalLength(), m.FNumber(), m.Iso(), m.Exposure(), entity.SrcMeta)

		var locLabels classify.Labels

		locKeywords, locLabels = photo.UpdateLocation()
		labels = append(labels, locLabels...)
	} else if !photoExists && o.DetectNsfw && !m.IsPreviewImage() {
		// A new photo whose main file is not a preview image is checked using its preview, since that is
		// indexed afterwards as a related file of a photo that then exists.
		if preview, previewErr := m.PreviewImage(); previewErr != nil {
			log.Debugf("index: %s in %s (detect nsfw)", clean.Error(previewErr), logName)
		} else if detectNsfwOnIndex(preview) {
			photo.PhotoPrivate = true
		}
	}

	if photo.UnknownLocation() {
		photo.Cell = &entity.UnknownLocation
		photo.CellID = entity.UnknownLocation.ID
	}

	if photo.UnknownPlace() {
		photo.Place = &entity.UnknownPlace
		photo.PlaceID = entity.UnknownPlace.ID
	}

	photo.UpdateDateFields()

	// Panorama?
	if file.Panorama() {
		photo.PhotoPanorama = true
	}

	// Update file properties.
	file.FileSidecar = m.IsSidecar()
	file.FileType = m.FileType().String()
	file.FileMime = m.ContentType()
	file.SetOrientation(m.Orientation(), entity.SrcMeta)
	file.ModTime = modTime.UTC().Truncate(time.Second).Unix()

	// Detect ICC color profile for JPEGs if still unknown at this point.
	if file.FileColorProfile == "" && fs.ImageJpeg.Equal(file.FileType) {
		file.SetColorProfile(m.ColorProfile())
	}

	// Update existing photo entity?
	if photo.HasID() {
		// Details that could not be stored are logged by SaveDetails and do not fail the file.
		if err = photo.Save(); err != nil && !errors.Is(err, entity.ErrDetailsNotSaved) {
			result.Status = IndexFailed
			result.Err = fmt.Errorf("index: %s in %s (update existing photo)", err, logName)
			return result
		}

		detailsSaved = err == nil
	} else {
		// Create a new photo entity or load the existing entity if it exists.
		if err = photo.Create(); err == nil || errors.Is(err, entity.ErrDetailsNotSaved) {
			detailsSaved = err == nil
		} else if p := entity.FindPhoto(photo); p == nil {
			result.Status = IndexFailed
			result.Err = fmt.Errorf("index: failed to create %s", logName)
			return result
		} else {
			log.Tracef("index: %s in %s (create photo)", err, logName)
			photo = *p
			details = photo.GetDetails()
		}

		if photo.PhotoPrivate {
			event.Publish("count.private", event.Data{
				"count": 1,
			})
		}

		switch photo.MediaType() {
		case media.Animated:
			event.Publish("count.animated", event.Data{
				"count": 1,
			})
		case media.Live:
			event.Publish("count.live", event.Data{
				"count": 1,
			})
		case media.Audio:
			event.Publish("count.audio", event.Data{
				"count": 1,
			})
		case media.Video:
			event.Publish("count.videos", event.Data{
				"count": 1,
			})
		case media.Document:
			event.Publish("count.documents", event.Data{
				"count": 1,
			})
		default:
			event.Publish("count.photos", event.Data{
				"count": 1,
			})
		}

		event.EntitiesCreated("photos", []string{photo.PhotoUID})
	}

	photo.AddLabels(labels)

	file.PhotoID = photo.ID
	result.PhotoID = photo.ID

	file.PhotoUID = photo.PhotoUID
	result.PhotoUID = photo.PhotoUID

	// Set photo properties based on primary file.
	if file.FilePrimary {
		photoLabels := photo.ClassifyLabels()

		if err = photo.GenerateTitle(photoLabels); err != nil {
			log.Debugf("%s in %s (update title)", err, logName)
		}

		w := txt.Words(details.Keywords)

		if !fs.IsGenerated(fileBase) {
			w = append(w, txt.FilenameKeywords(fileBase)...)
		}

		switch {
		case photo.OriginalName == "":
			// Do nothing.
		case fs.IsGenerated(photo.OriginalName):
			w = append(w, txt.FilenameKeywords(filepath.Dir(photo.OriginalName))...)
		default:
			w = append(w, txt.FilenameKeywords(photo.OriginalName)...)
		}

		w = append(w, txt.FilenameKeywords(filePath)...)
		w = append(w, locKeywords...)
		w = append(w, file.FileMainColor)

		details.Keywords = strings.Join(txt.UniqueWords(w), ", ")

		if details.Keywords != "" {
			log.Tracef("index: %s has keywords %s", logName, details.Keywords)
		} else {
			log.Tracef("index: found no keywords for %s", logName)
		}

		photo.PhotoQuality = photo.QualityScore()

		if err = photo.Save(); err != nil && !errors.Is(err, entity.ErrDetailsNotSaved) {
			result.Status = IndexFailed
			result.Err = fmt.Errorf("index: %s in %s (update metadata)", err, logName)
			return result
		}

		detailsSaved = err == nil

		if err = photo.UpdateLabels(); err != nil {
			log.Errorf("index: %s in %s (update labels)", err, logName)
		}

		if err = photo.IndexKeywords(); err != nil {
			log.Errorf("index: %s in %s (save keywords)", err, logName)
		}

		if err = query.AlbumEntryFound(photo.PhotoUID); err != nil {
			log.Errorf("index: %s in %s (remove missing flag from album entry)", err, logName)
		}
	} else if err = photo.UpdateQuality(); err != nil {
		result.Status = IndexFailed
		result.Err = fmt.Errorf("index: %s in %s (update quality)", err, logName)
		return result
	}

	result.Status = IndexUpdated

	// Files whose photo details could not be stored are indexed again in the next run,
	// since -1 matches no modification time on disk.
	if !detailsSaved {
		file.ModTime = -1
	}

	if fileQuery.Error == nil {
		file.UpdatedIn = int64(time.Since(start))

		if err = file.Save(); err != nil {
			result.Status = IndexFailed
			result.Err = fmt.Errorf("index: %s in %s (update existing file)", err, logName)
			return result
		}
	} else {
		file.CreatedIn = int64(time.Since(start))

		if err = file.Create(); err != nil {
			result.Status = IndexFailed
			result.Err = fmt.Errorf("index: %s in %s (add new file)", err, logName)
			return result
		}

		event.Publish("count.files", event.Data{
			"count": 1,
		})

		if fileStacked {
			result.Status = IndexStacked
		} else {
			result.Status = IndexAdded
		}
	}

	// Update related video files so they are properly grouped with the primary image in search results.
	if photo.HasMediaType(media.Video, media.Live) && file.FilePrimary {
		if updateErr := file.UpdateVideoInfos(); updateErr != nil {
			log.Errorf("index: %s in %s (update video infos)", updateErr, logName)
		}
	}

	result.FileID = file.ID
	result.FileUID = file.FileUID

	downloadedAs := fileName

	if originalName != "" {
		downloadedAs = originalName
	}

	if err = query.SetDownloadFileID(downloadedAs, file.ID); err != nil {
		log.Errorf("index: %s in %s (set download id)", err, logName)
	}

	if !o.Stack || photo.PhotoStack == entity.IsUnstacked {
		// Do nothing.
	} else if original, merged, err := photo.Merge(Config().Settings().StackMeta(), Config().Settings().StackUUID()); err != nil {
		log.Errorf("index: %s in %s (merge)", err.Error(), logName)
	} else {
		switch {
		case len(merged) == 1 && original.ID == photo.ID:
			log.Infof("index: merged one existing photo with %s", logName)
		case len(merged) > 1 && original.ID == photo.ID:
			log.Infof("index: merged %d existing photos with %s", len(merged), logName)
		case len(merged) > 0 && original.ID != photo.ID:
			log.Infof("index: merged %s with existing photo id %d", logName, original.ID)
			result.Status = IndexStacked
			return result
		}
	}

	// Create backup of picture metadata in sidecar YAML file. A changed XMP sidecar
	// merges into the photo while the unchanged primary file is skipped, so it refreshes
	// the backup itself; a rescan reindexes the primary file, which writes it anyway.
	if (file.FilePrimary || m.IsXMP() && !o.Rescan) && Config().SidecarYaml() {
		if err = photo.SaveSidecarYaml(Config().OriginalsPath(), Config().SidecarPath()); err != nil {
			log.Errorf("index: %s in %s (save as yaml)", err, logName)
		}
	}

	return result
}

// detectNsfwOnIndex reports whether the NSFW detector finds offensive content in a file being indexed,
// and warns when it cannot decide, so that the existing private flag is kept.
func detectNsfwOnIndex(m *MediaFile) bool {
	result := m.DetectNSFW()

	if result.IsUnavailable() {
		event.SystemWarn([]string{"index", "nsfw detection unavailable for %s (%s)"}, clean.Log(m.RootRelName()), clean.Log(result.Reason))
	}

	return result.IsUnsafe()
}

// labelsNSFWThreshold returns the configured threshold for NSFW flags from labels models.
func labelsNSFWThreshold() int {
	if vision.Config == nil {
		return vision.DefaultNSFWThreshold
	}

	return vision.Config.Thresholds.GetNSFW()
}

// labelsMarkNSFW reports label-derived unsafe content when detection is enabled.
func labelsMarkNSFW(labels classify.Labels, enabled bool) bool {
	return enabled && labels.IsNSFW(labelsNSFWThreshold())
}
