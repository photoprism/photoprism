package api

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/dustin/go-humanize/english"
	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/ai/nsfw"
	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/fs/disk"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/txt"
)

// UploadUserFiles adds files to the user's upload folder from where they can be processed and indexed.
//
//	@Summary	upload files to a user's upload folder
//	@Id			UploadUserFiles
//	@Tags		Users, Files
//	@Accept		multipart/form-data
//	@Produce	json
//	@Param		uid						path		string	true	"user uid"
//	@Param		token					path		string	true	"upload token"
//	@Param		files					formData	file	true	"one or more files to upload (repeat the field for multiple files)"
//	@Success	200						{object}	i18n.Response
//	@Failure	400,401,403,413,429,507	{object}	i18n.Response
//	@Router		/api/v1/users/{uid}/upload/{token} [post]
func UploadUserFiles(router *gin.RouterGroup) {
	router.POST("/users/:uid/upload/:token", func(c *gin.Context) {
		conf := get.Config()

		// Abort in public mode or when the upload feature is disabled.
		if conf.ReadOnly() || !conf.Settings().Features.Upload {
			Abort(c, http.StatusForbidden, i18n.ErrReadOnly)
			return
		}

		// Check if the account owner is allowed to upload files.
		s := AuthAny(c, acl.ResourceFiles, acl.Permissions{acl.ActionManage, acl.ActionUpload})

		if s.Abort(c) {
			return
		}

		uid := clean.UID(c.Param("uid"))

		// Users may only upload files for their own account.
		if s.GetUser().UserUID != uid {
			event.AuditErr([]string{ClientIP(c), "session %s", "upload files", "user does not match"}, s.RefID)
			AbortForbidden(c)
			return
		}

		// Users whose access is limited to their base path need an upload path.
		if uploadPathDenied(s.GetUser()) {
			event.AuditErr([]string{ClientIP(c), "session %s", "upload files", "no upload path", status.Denied}, s.RefID)
			AbortForbidden(c)
			return
		}

		// Abort if there is not enough free storage to upload new files.
		if conf.InsufficientStorage() {
			event.AuditErr([]string{ClientIP(c), "session %s", "upload files", status.InsufficientStorage}, s.RefID)
			Abort(c, http.StatusInsufficientStorage, i18n.ErrInsufficientStorage)
			return
		}

		start := time.Now()
		token := clean.Token(c.Param("token"))
		batch := uploadBatchName(s, token)

		if batch == "" {
			Abort(c, http.StatusBadRequest, i18n.ErrUploadFailed)
			return
		}

		if totalSizeLimit := conf.UploadLimitBytes(); totalSizeLimit > 0 {
			LimitRequestBodyBytes(c, totalSizeLimit+MaxMultipartOverheadBytes)
		}

		f, err := multipartForm(c)

		if err != nil {
			if IsRequestBodyTooLarge(err) {
				log.Errorf("upload: %s", clean.Error(err))
				AbortRequestTooLarge(c, i18n.ErrFileTooLarge)
				return
			}

			log.Errorf("upload: %s", clean.Error(err))
			Abort(c, http.StatusBadRequest, i18n.ErrUploadFailed)
			return
		}

		// Remove the temporary files of the form once the request has been handled.
		defer RemoveMultipartForm(f)

		// Publish upload start event.
		event.Publish("upload.start", event.Data{"uid": s.UserUID, "time": start})

		files := f.File["files"]

		// Parse the client-side modification time, if any, so it can be preserved on the staged files.
		var uploadMtime time.Time

		if lastModified := c.Request.Header.Get(header.XLastModified); lastModified != "" {
			if mtime, mtimeErr := parseUploadMtime(lastModified); mtimeErr != nil {
				log.Warnf("upload: ignored invalid %s header (%s)", header.XLastModified, clean.Error(mtimeErr))
			} else {
				uploadMtime = mtime
			}
		}

		var uploads, written []string
		var screened bool

		mutex.BeginUploadRequest(batch)
		defer mutex.EndUploadRequest(batch)

		// Removes the files of a request that ends before its files were screened, also on a panic.
		defer func() {
			if !screened {
				discardUnscreenedUploads(written)
			}
		}()

		// Compose upload path.
		uploadDir, err := conf.UserUploadBatchPath(s.UserUID, batch)

		if err != nil {
			log.Errorf("upload: failed to create storage folder (%s)", clean.Error(err))
			Abort(c, http.StatusBadRequest, i18n.ErrUploadFailed)
			return
		}

		mutex.UserUploads.Store(true)

		// Operator extension settings can further restrict the supported upload formats.
		allowedExt := conf.UploadAllow()
		rejectArchives := !conf.UploadArchives()
		rejectRaw := conf.DisableRaw()
		resolutionLimit := conf.ResolutionLimit()
		fileSizeLimit := conf.OriginalsLimitBytes()
		totalSizeLimit := conf.UploadLimitBytes()

		// Save uploaded files and append their names
		// to "uploads" if they pass all checks.
		for _, file := range files {
			baseName := filepath.Base(file.Filename)
			destName := path.Join(uploadDir, baseName)
			fileType := fs.FileType(baseName)

			// Reject unsupported files and files with extensions that aren't allowed.
			switch {
			case !clean.PortableName(baseName):
				log.Errorf("upload: rejected %s because of unsupported characters", clean.Log(baseName))
				continue
			case fs.FileNameHidden(baseName):
				log.Errorf("upload: rejected %s because it is hidden", clean.Log(baseName))
				continue
			case fileType == fs.TypeUnknown:
				log.Errorf("upload: rejected %s because it has an unsupported file extension", clean.Log(baseName))
				continue
			case !uploadSidecarAllowed(baseName):
				log.Errorf("upload: rejected %s because its sidecar format is not supported", clean.Log(baseName))
				continue
			case allowedExt.Excludes(fileType.DefaultExt()):
				log.Errorf("upload: rejected %s because its extension is not allowed", clean.Log(baseName))
				continue
			case fileSizeLimit > 0 && file.Size > fileSizeLimit:
				log.Errorf("upload: rejected %s because its size exceeds the file size limit", clean.Log(baseName))
				continue
			}

			// Save uploaded file in the user upload path.
			written = append(written, destName)

			if err = c.SaveUploadedFile(file, destName); err != nil {
				log.Debugf("upload: %s in %s", clean.Error(err), clean.Log(baseName))

				// Report a disk-full write failure as insufficient storage so the cause is clear.
				if disk.IsNoSpace(err, uploadDir) {
					disk.FlushFree()
					event.AuditErr([]string{ClientIP(c), "session %s", "upload files", status.InsufficientStorage}, s.RefID)
					Abort(c, http.StatusInsufficientStorage, i18n.ErrInsufficientStorage)
					return
				}

				log.Errorf("upload: failed to save %s", clean.Log(baseName))
				Abort(c, http.StatusBadRequest, i18n.ErrUploadFailed)
				return
			} else {
				log.Debugf("upload: saved %s in user upload path", clean.Log(baseName))
				event.Publish("upload.saved", event.Data{"uid": s.UserUID})
			}

			// Preserve the original modification time, if known, so indexing can fall back to it.
			if !uploadMtime.IsZero() {
				if mtimeErr := setUploadFileMtime(destName, uploadMtime); mtimeErr != nil {
					log.Warnf("upload: failed to set modification time for %s (%s)", clean.Log(baseName), clean.Error(mtimeErr))
				} else {
					log.Debugf("upload: preserved modification time for %s", clean.Log(baseName))
				}
			}

			// Extract contents if the uploaded file is an archive.
			if ext := fs.ArchiveExt(baseName); ext != "" {
				if rejectArchives {
					logWarn("upload", os.Remove(destName))
					log.Errorf("upload: rejected %s because archive uploads are disabled", clean.Log(baseName))
					continue
				}

				if totalSizeLimit == 0 {
					logWarn("upload", os.Remove(destName))
					log.Errorf("upload: rejected %s because the total upload size limit has been reached", clean.Log(baseName))
					continue
				}

				zipFiles, skippedFiles, zipErr := fs.Unzip(destName, uploadDir, fileSizeLimit, totalSizeLimit, uploadArchiveEntryAllowed)
				written = append(written, zipFiles...)

				logWarn("upload", os.Remove(destName))

				if zipErr != nil {
					log.Errorf("upload: failed to extract files from %s (%s)", clean.Log(baseName), clean.Error(zipErr))
				}

				if len(skippedFiles) > 0 {
					log.Errorf("upload: could not extract %d entries from %s due to upload restrictions (%s)", len(skippedFiles), clean.Log(baseName), clean.LogNames(skippedFiles))
				}

				if len(zipFiles) == 0 {
					continue
				}

				for _, destName = range zipFiles {
					baseName = filepath.Base(destName)
					fileType = fs.FileType(baseName)

					// Reject unsupported files and files with extensions that aren't allowed.
					if baseName == "" {
						log.Errorf("upload: rejected unzipped file because it has no file name")
					} else if fs.FileNameHidden(baseName) {
						logWarn("upload", os.Remove(destName))
						log.Errorf("upload: rejected unzipped file %s because it is hidden", clean.Log(baseName))
					} else if fs.ArchiveExt(baseName) != "" && fs.FileExists(destName) {
						logWarn("upload", os.Remove(destName))
						log.Errorf("upload: rejected unzipped file %s because archives in archives are not extracted", clean.Log(baseName))
					} else if fileType == fs.TypeUnknown {
						logWarn("upload", os.Remove(destName))
						log.Errorf("upload: rejected unzipped file %s because it has an unsupported file extension", clean.Log(baseName))
					} else if allowedExt.Excludes(fileType.DefaultExt()) {
						logWarn("upload", os.Remove(destName))
						log.Errorf("upload: rejected unzipped file %s because its extension is not allowed", clean.Log(baseName))
					} else if totalSizeLimit, err = UploadCheckFile(destName, rejectRaw, resolutionLimit, totalSizeLimit); err != nil {
						log.Errorf("upload: %s", clean.Error(err))
					} else {
						// Add to the list of uploaded files after having verified that
						// the unzipped file has the correct extension and format.
						uploads = append(uploads, destName)
					}
				}
			} else if totalSizeLimit, err = UploadCheckFile(destName, rejectRaw, resolutionLimit, totalSizeLimit); err != nil {
				log.Errorf("upload: %s", clean.Error(err))
			} else {
				// Add to the list of uploaded files after having verified that
				// the uploaded file has the correct extension and format.
				uploads = append(uploads, destName)
			}
		}

		// Check if the uploaded file may contain inappropriate content.
		if len(uploads) > 0 && !conf.UploadNSFW() {
			screeningStatus := nsfw.StatusSafe
			screenedNames := make(screenedFiles, len(uploads))

			for _, filename := range uploads {
				screeningStatus = aggregateNSFWStatus(screeningStatus, screenUpload(uploadDir, filename, screenedNames))
			}

			if rejectNSFWUpload(screeningStatus) {
				removeScreenedUploads(uploads)
				Abort(c, http.StatusForbidden, i18n.ErrOffensiveUpload)
				return
			} else if screeningStatus == nsfw.StatusUnavailable {
				auditUndecidedUpload(c, s)
			}

			recordScreenedUploads(uploadDir, screenedNames)
		}

		screened = true
		elapsed := time.Since(start)

		// Log number of successfully uploaded files.
		log.Infof("library: uploaded %s in %s", english.Plural(len(uploads), "file", "files"), elapsed)

		c.JSON(http.StatusOK, i18n.NewResponse(http.StatusOK, i18n.MsgFilesUploadedIn, len(uploads), int(elapsed.Seconds())))
	})
}

// uploadPathDenied reports whether the user may not upload files because their access is limited to
// their base path and they have no upload path.
func uploadPathDenied(u *entity.User) bool {
	return u.RequiresBasePath() && u.GetUploadPath() == ""
}

// uploadBatchName returns the name of the folder in which the session stages the files it uploads with
// the token, or an empty string if they do not name one.
func uploadBatchName(s *entity.Session, token string) string {
	if s == nil || s.RefID == "" || token == "" {
		return ""
	}

	return clean.Token(s.RefID + token)
}

// discardUpload removes the folder in which the session staged the files uploaded with the token.
func discardUpload(s *entity.Session, token string) {
	batch := uploadBatchName(s, token)

	if batch == "" {
		return
	}

	dir, err := get.Config().UserUploadBatchDir(s.UserUID, batch)

	if err != nil {
		return
	}

	forgetScreenedUploads(dir)

	if err = os.RemoveAll(dir); err != nil {
		log.Warnf("upload: failed to remove staged files (%s)", clean.Error(err))
	} else {
		log.Infof("upload: removed rejected files of upload %s", clean.Log(batch))
	}
}

// MaxUploadAlbums is the number of distinct albums an upload or import may add its files to.
const MaxUploadAlbums = 100

// uploadAlbums returns the albums that files the session uploads or imports may be added to, without
// duplicates and at most MaxUploadAlbums: titles, which resolve among the user's own albums or create a
// new one, and the UIDs of regular albums the session can see.
func uploadAlbums(c *gin.Context, s *entity.Session, albums []string) []string {
	result := make([]string, 0, min(len(albums), MaxUploadAlbums))
	seen := make(map[string]struct{}, len(albums))
	denied, skipped := 0, 0

	for _, album := range albums {
		if _, ok := seen[album]; ok || album == "" {
			continue
		}

		seen[album] = struct{}{}

		if len(result) >= MaxUploadAlbums {
			skipped++
		} else if !rnd.IsUID(album, entity.AlbumUID) {
			result = append(result, album)
		} else if found, err := query.AlbumByUID(album); err == nil && found.HasID() && found.IsDefault() && !found.Deleted() && found.VisibleToSession(s) {
			result = append(result, album)
		} else {
			denied++
		}
	}

	if denied > 0 {
		event.AuditWarn([]string{ClientIP(c), "session %s", "add files to %s", status.Denied}, s.RefID, english.Plural(denied, "album", "albums"))
	}

	if skipped > 0 {
		event.AuditWarn([]string{ClientIP(c), "session %s", "add files to %s above the limit of %d", status.Skipped}, s.RefID, english.Plural(skipped, "album", "albums"), MaxUploadAlbums)
	}

	return result
}

// UploadCheckFile checks if the file is supported, has the correct extension, and does not exceed
// the resolution limit in megapixels, which is read from the image header where available.
func UploadCheckFile(destName string, rejectRaw bool, resolutionLimit int, totalSizeLimit int64) (remainingSizeLimit int64, err error) {
	baseName := filepath.Base(destName)

	if fs.FileType(baseName) != fs.TypeUnknown && !uploadSidecarAllowed(baseName) {
		logWarn("upload", os.Remove(destName))
		return totalSizeLimit, fmt.Errorf("rejected %s because its sidecar format is not supported", clean.Log(baseName))
	}

	if mediaFile, mediaErr := photoprism.NewMediaFile(destName); mediaErr != nil {
		logWarn("upload", os.Remove(destName))
		return totalSizeLimit, fmt.Errorf("rejected %s (%w)", clean.Log(baseName), mediaErr)
	} else if typeErr := mediaFile.CheckType(); errors.Is(typeErr, fs.ErrRawContent) {
		logWarn("upload", os.Remove(destName))
		return totalSizeLimit, fmt.Errorf("rejected %s because its format is not supported", clean.Log(baseName))
	} else if typeErr != nil {
		logWarn("upload", os.Remove(destName))
		return totalSizeLimit, fmt.Errorf("rejected %s (%w)", clean.Log(baseName), typeErr)
	} else if rejectRaw && mediaFile.IsRaw() {
		logWarn("upload", os.Remove(destName))
		return totalSizeLimit, fmt.Errorf("rejected %s because raw support is disabled", clean.Log(baseName))
	} else if resolution := uploadMegapixels(mediaFile); resolutionLimit > 0 && resolution > resolutionLimit {
		logWarn("upload", os.Remove(destName))
		return totalSizeLimit, fmt.Errorf("rejected %s because it exceeds the resolution limit (%d / %d MP)", clean.Log(baseName), resolution, resolutionLimit)
	} else if scanErr := fs.CheckJpegScansFile(destName); scanErr != nil {
		logWarn("upload", os.Remove(destName))
		return totalSizeLimit, fmt.Errorf("rejected %s because its format is not supported", clean.Log(baseName))
	} else if totalSizeLimit < 0 {
		return -1, nil
	} else if remainingSizeLimit = totalSizeLimit - mediaFile.FileSize(); totalSizeLimit == 0 || remainingSizeLimit < 1 {
		logWarn("upload", os.Remove(destName))
		return 0, fmt.Errorf("rejected %s because the total upload size limit has been reached", clean.Log(baseName))
	} else {
		return remainingSizeLimit, nil
	}
}

// uploadMegapixels returns the resolution in megapixels, decoded from the format of the content where the
// file type is not decoded natively, and otherwise read by MediaFile.Megapixels. Videos return 0, and RAW files
// too unless their content is a PNG, GIF, BMP or WebP image, since RAW formats can be TIFF or embed a JPEG.
func uploadMegapixels(m *photoprism.MediaFile) (resolution int) {
	if m == nil || m.IsVideo() {
		return 0
	}

	defer func() {
		if r := recover(); r != nil {
			resolution = 0
		}
	}()

	raw := m.IsRaw()

	if raw || !m.IsImageNative() {
		cfg, format, err := fs.DecodeImageConfigFile(m.FileName())

		switch {
		case err != nil:
		case raw && (format == "jpeg" || format == "tiff"):
		default:
			return media.Megapixels(cfg.Width, cfg.Height)
		}
	}

	if raw {
		return 0
	}

	return m.Megapixels()
}

// ProcessUserUpload triggers processing and import of previously uploaded files.
//
//	@Summary	process previously uploaded files for a user
//	@Id			ProcessUserUpload
//	@Tags		Users, Files
//	@Accept		json
//	@Produce	json
//	@Param		uid										path		string				true	"user uid"
//	@Param		token									path		string				true	"upload token"
//	@Param		options									body		form.UploadOptions	true	"processing options"
//	@Success	200										{object}	i18n.Response
//	@Failure	400,401,403,404,409,413,429,500,503,507	{object}	i18n.Response
//	@Router		/api/v1/users/{uid}/upload/{token} [put]
func ProcessUserUpload(router *gin.RouterGroup) {
	router.PUT("/users/:uid/upload/:token", func(c *gin.Context) {
		s := AuthAny(c, acl.ResourceFiles, acl.Permissions{acl.ActionManage, acl.ActionUpload})

		if s.Abort(c) {
			return
		}

		// Users may only upload their own files.
		if s.GetUser().UserUID != clean.UID(c.Param("uid")) {
			AbortForbidden(c)
			return
		}

		// Users whose access is limited to their base path need an upload path.
		if uploadPathDenied(s.GetUser()) {
			event.AuditErr([]string{ClientIP(c), "session %s", "import uploads", "no upload path", status.Denied}, s.RefID)
			AbortForbidden(c)
			return
		}

		conf := get.Config()

		if conf.ReadOnly() || !conf.Settings().Features.Import {
			AbortFeatureDisabled(c)
			return
		}

		start := time.Now()

		var frm form.UploadOptions

		// Assign and validate request form values.
		LimitRequestBodyBytes(c, MaxUploadOptionsRequestBytes)

		if err := c.BindJSON(&frm); err != nil {
			if IsRequestBodyTooLarge(err) {
				AbortRequestTooLarge(c, i18n.ErrBadRequest)
				return
			}

			AbortBadRequest(c, err)
			return
		}

		// Reads the rest of the body, so that a disconnect ends the wait for a processing slot.
		discardRequestBody(c)

		token := clean.Token(c.Param("token"))
		batch := uploadBatchName(s, token)

		if batch == "" {
			Abort(c, http.StatusBadRequest, i18n.ErrUploadFailed)
			return
		}

		mutex.BeginUploadProcessing(batch)
		defer mutex.EndUploadProcessing(batch)

		uploadPath, err := conf.UserUploadBatchDir(s.UserUID, batch)

		if err != nil {
			log.Errorf("upload: invalid storage folder (%s)", clean.Error(err))
			Abort(c, http.StatusBadRequest, i18n.ErrUploadFailed)
			return
		}

		// Only existing batches can be processed; they are created by uploading files, not here.
		if _, statErr := os.Lstat(uploadPath); os.IsNotExist(statErr) {
			log.Warnf("upload: found no staged files to process in upload %s", clean.Log(batch))
			Abort(c, http.StatusNotFound, i18n.ErrUploadFailed)
			return
		} else if errors.Is(statErr, syscall.ENAMETOOLONG) {
			log.Errorf("upload: failed to access storage folder (%s)", clean.Error(statErr))
			Abort(c, http.StatusBadRequest, i18n.ErrUploadFailed)
			return
		} else if statErr != nil {
			log.Errorf("upload: failed to access storage folder (%s)", clean.Error(statErr))
			Abort(c, http.StatusInternalServerError, i18n.ErrUploadFailed)
			return
		}

		// Discard the staged files if they are rejected, since they can never be imported.
		if err = pruneUploadSidecars(uploadPath); err != nil {
			log.Errorf("upload: could not prepare staged files (%s)", clean.Error(err))

			if errors.Is(err, errUploadSymlink) {
				discardUpload(s, token)
			}

			Abort(c, http.StatusBadRequest, i18n.ErrUploadFailed)
			return
		}

		// Files whose names equal the name of another file in the same folder, ignoring case, are not imported.
		if dups := removeCaseDuplicates(uploadPath); len(dups) > 0 {
			event.AuditWarn([]string{ClientIP(c), "session %s", "upload files", "skipped %s whose names differ only in case (%s)", status.Skipped}, s.RefID, english.Plural(len(dups), "file", "files"), clean.LogNames(dups))
			log.Warnf("upload: skipped %s whose names differ only in case (%s)", english.Plural(len(dups), "file", "files"), clean.LogNames(dups))
		}

		// Wait for a free processing slot, unless the number of uploads processed at the same time is unlimited.
		if limit := conf.UploadWorkers(); limit > 0 {
			release, waitErr := mutex.AcquireUploadWorker(c.Request.Context(), limit)

			if waitErr != nil {
				log.Debugf("upload: stopped waiting to process upload %s (%s)", clean.Log(batch), clean.Error(waitErr))
				Abort(c, http.StatusServiceUnavailable, i18n.ErrBusy)
				return
			}

			defer release()
		}

		// Staged files without a screening record are screened before they are imported. This needs the processing
		// slot, since it is as demanding as the import.
		if !conf.UploadNSFW() {
			if refused, screenErr := screenStagedUploads(c, s, conf, uploadPath); screenErr != nil {
				log.Errorf("upload: could not screen staged files (%s)", clean.Error(screenErr))
				Abort(c, http.StatusInternalServerError, i18n.ErrUploadFailed)
				return
			} else if refused {
				Abort(c, http.StatusForbidden, i18n.ErrOffensiveUpload)
				return
			}
		}

		imp := get.Import()

		// Get destination folder.
		var destFolder string
		if destFolder = s.GetUser().GetUploadPath(); destFolder == "" {
			destFolder = conf.ImportDest()
		}

		// Move uploaded files to the destination folder.
		event.InfoMsg(i18n.MsgProcessingUpload)
		opt := photoprism.ImportOptionsUpload(uploadPath, destFolder)

		// Add imported files to albums if allowed.
		switch {
		case len(frm.Albums) == 0:
			// Do nothing.
		case albumChangesAllowed(s):
			opt.Albums = uploadAlbums(c, s, frm.Albums)
			log.Debugf("upload: adding files to album %s", clean.Log(txt.JoinAnd(opt.Albums)))
		default:
			auditAlbumChangesSkipped(c, s, "upload files")
		}

		// Set user UID if known.
		if s.UserUID != "" {
			opt.UID = s.UserUID
		}

		// Start import.
		imported, importErr := imp.Run(opt)

		// Delete empty import directory.
		if fs.DirIsEmpty(uploadPath) {
			if err = os.Remove(uploadPath); err != nil {
				event.SystemError([]string{"upload", "delete empty folder %s", "%s"}, clean.Log(uploadPath), clean.ErrorFull(err))
			} else {
				forgetScreenedUploads(uploadPath)
				event.SystemInfo([]string{"upload", "deleted empty folder %s"}, clean.Log(uploadPath))
			}
		}

		// Update moments if files have been imported.
		if imported.Processed() == 0 {
			event.SystemInfo([]string{"upload", "found no new files in %s"}, clean.Log(uploadPath))
		} else {
			if moments := get.Moments(); moments == nil {
				log.Warnf("upload: moments service not set - you may have found a bug")
			} else if workerErr := moments.Start(); workerErr != nil {
				log.Warnf("moments: %s", clean.Error(workerErr))
			}

			// Show the folders files were imported to; the covers are updated below.
			get.FlushFolderLists(entity.RootOriginals)
		}

		elapsed := time.Since(start)

		if importErr != nil {
			log.Warnf("upload: %s", clean.Error(importErr))
		} else {
			log.Infof("library: imported %s in %s", english.Plural(imported.Processed(), "file", "files"), elapsed)

			// Show success message.
			event.PublishSuccessMsg(i18n.MsgUploadProcessed)
			event.PublishCompleted([]string{"import.completed", "index.completed", "upload.completed"}, opt.UID, "", int(elapsed.Seconds()))
		}

		// Refresh what depends on the files that were imported, also if the import stopped early.
		if importErr == nil || imported.Processed() > 0 {
			if importErr != nil {
				event.PublishCompleted([]string{"import.completed", "index.completed"}, opt.UID, "", int(elapsed.Seconds()))
			}

			// Update album YAML backups and notify clients of the changes.
			for _, album := range opt.Albums {
				find := entity.AlbumSearch(album, album, entity.AlbumManual)
				find.CreatedBy = opt.UID

				if a := entity.FindAlbum(find); a != nil {
					SaveAlbumYaml(a)
					PublishAlbumEvent(StatusUpdated, a.AlbumUID)
				}
			}

			// Update the user interface.
			UpdateClientConfig()

			// Update album, label, and subject cover thumbs.
			if coversErr := query.UpdateCovers(); coversErr != nil {
				log.Warnf("upload: %s (update covers)", clean.Error(coversErr))
			}
		}

		// Report an import that did not run or did not import all files, which remain staged for another request.
		if importErr != nil {
			switch {
			case errors.Is(importErr, status.ErrInsufficientStorage):
				Abort(c, http.StatusInsufficientStorage, i18n.ErrInsufficientStorage)
			case errors.Is(importErr, photoprism.ErrImportBusy), errors.Is(importErr, status.ErrCanceled):
				Abort(c, http.StatusServiceUnavailable, i18n.ErrBusy)
			case errors.Is(importErr, photoprism.ErrImportDest), errors.Is(importErr, photoprism.ErrImportPath):
				Abort(c, http.StatusBadRequest, i18n.ErrUploadFailed)
			default:
				Abort(c, http.StatusInternalServerError, i18n.ErrUploadFailed)
			}

			return
		}

		c.JSON(http.StatusOK, i18n.NewResponse(http.StatusOK, i18n.MsgUploadProcessed))
	})
}

// logUploadNsfwErr writes an upload content check that could not run to the system log, as the
// upload is accepted and the error names the configured model.
func logUploadNsfwErr(filename string, err error) {
	event.SystemWarn([]string{"nsfw", "upload", "could not check %s", "%s"}, clean.Log(filepath.Base(filename)), clean.Error(err))
}

// rejectNSFWUpload reports whether a screening decision must reject the batch.
func rejectNSFWUpload(status nsfw.Status) bool {
	return status == nsfw.StatusUnsafe
}

// aggregateNSFWStatus combines screening decisions with unsafe taking highest priority.
func aggregateNSFWStatus(current, next nsfw.Status) nsfw.Status {
	if current == nsfw.StatusUnsafe || next == nsfw.StatusUnsafe {
		return nsfw.StatusUnsafe
	}

	if current == nsfw.StatusUnavailable || next == nsfw.StatusUnavailable {
		return nsfw.StatusUnavailable
	}

	return nsfw.StatusSafe
}

// nsfwUploadStatus reports the screening decision for an uploaded file.
// An explicitly unconfigured detector admits the file as safe.
func nsfwUploadStatus(fileName string) nsfw.Status {
	if vision.Config == nil {
		log.Debugf("nsfw: no detector configured, %s was not screened", clean.Log(filepath.Base(fileName)))
		return nsfw.StatusSafe
	}
	configured := vision.Config.Model(vision.ModelTypeNsfw)
	if configured == nil || configured.Disabled {
		log.Debugf("nsfw: no detector configured, %s was not screened", clean.Log(filepath.Base(fileName)))
		return nsfw.StatusSafe
	}
	previews, cleanup, previewErr := nsfwUploadPreview(fileName)
	if cleanup != nil {
		defer cleanup()
	}

	// Each preview is classified on its own, as some request formats carry one image, and an unsafe one decides.
	screening, undecided := nsfw.StatusSafe, previewErr
	if previewErr != nil {
		screening = nsfw.StatusUnavailable
	}
	for _, preview := range previews {
		results, err := vision.DetectNSFWUpload([]string{preview}, media.SrcLocal)

		if errors.Is(err, nsfw.ErrNotConfigured) {
			log.Debugf("nsfw: no detector configured, %s was not screened", clean.Log(filepath.Base(fileName)))
			return nsfw.StatusSafe
		}

		var result nsfw.Result

		switch {
		case err != nil:
			result = nsfw.Unavailable(clean.Error(err))
		case len(results) < 1:
			result = nsfw.Unavailable("no result")
		default:
			result = results[0]
		}

		if result.IsUnsafe() {
			log.Infof("nsfw: %s might be offensive", clean.Log(filepath.Base(fileName)))
			return nsfw.StatusUnsafe
		} else if !result.IsSafe() {
			screening = nsfw.StatusUnavailable
			if undecided == nil {
				undecided = errors.New(result.Reason)
			}
		}

		// A detector that failed is not asked again for the remaining previews.
		if err != nil {
			break
		}
	}

	if undecided != nil {
		logUploadNsfwErr(fileName, undecided)
	}

	return screening
}

// discardUnscreenedUploads removes the files a request wrote before it ended without screening them, in
// reverse order so that extracted folders are empty when their turn comes.
func discardUnscreenedUploads(files []string) {
	for _, filename := range slices.Backward(files) {
		if err := os.Remove(filename); err != nil && !os.IsNotExist(err) && !errors.Is(err, syscall.ENAMETOOLONG) {
			log.Warnf("upload: failed to remove unscreened file %s", clean.Log(filepath.Base(filename)))
		}
	}
}

// removeScreenedUploads deletes the files of an upload request rejected by content screening.
func removeScreenedUploads(uploads []string) {
	for _, filename := range uploads {
		if err := os.Remove(filename); err != nil {
			log.Errorf("nsfw: could not delete %s", clean.Log(filepath.Base(filename)))
		}
	}
}

var nsfwUploadPreview = uploadScreeningPreview

// uploadScreeningPreview returns temporary JPEG renditions of the previews indexing may show for an
// uploaded media file; names returned with an error are classified as well.
func uploadScreeningPreview(fileName string) ([]string, func(), error) {
	mediaFile, err := photoprism.NewMediaFile(fileName)
	if err != nil {
		return nil, nil, err
	}
	if !mediaFile.IsMedia() {
		return nil, func() {}, nil
	}
	return get.Convert().TempPreviews(mediaFile)
}
