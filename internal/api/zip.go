package api

import (
	"archive/zip"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/internal/workers"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// auditArchiveAccess records archive activity in the admin-only audit trail, with the session reference
// when the request resolved to one and the file name redacted.
func auditArchiveAccess(c *gin.Context, sess *entity.Session, action, outcome, baseName string) {
	name := clean.Log(clean.FileNameRedacted(baseName))

	if sess != nil {
		event.AuditInfo([]string{ClientIP(c), "session %s", string(acl.ResourcePhotos), action, outcome}, sess.RefID, name)
		return
	}

	event.AuditInfo([]string{ClientIP(c), string(acl.ResourcePhotos), action, outcome}, name)
}

// ZipCreate creates a zip file archive for download.
//
//	@Summary	creates a zip file archive for download
//	@Id			ZipCreate
//	@Tags		Download
//	@Produce	json
//	@Failure	400,403,404,413,429,500,507	{object}	i18n.Response
//	@Success	200							{file}		application/zip
//	@Router		/api/v1/zip [post]
func ZipCreate(router *gin.RouterGroup) {
	router.POST("/zip", func(c *gin.Context) {
		s := Auth(c, acl.ResourcePhotos, acl.ActionDownload)

		if s.Abort(c) {
			if s.HttpStatus() == http.StatusForbidden {
				recordDownloadDenied(c, refusedSession(c), activity.ActionZip, nil)
			}

			return
		}

		conf := get.Config()

		if !conf.Settings().Features.Download {
			AbortFeatureDisabled(c)
			recordDownloadDenied(c, s, activity.ActionZip, nil)
			return
		}

		var frm form.Selection
		start := time.Now()

		// Assign and validate request form values.
		LimitRequestBodyBytes(c, MaxSelectionRequestBytes)

		if err := c.BindJSON(&frm); err != nil {
			if IsRequestBodyTooLarge(err) {
				AbortRequestTooLarge(c, i18n.ErrBadRequest)
				return
			}

			AbortBadRequest(c, err)
			return
		}

		// Each entry of a field counts and acts once.
		frm = frm.Unique()

		// Read the rest of the body, so the server notices when the client leaves while the archive is built.
		discardRequestBody(c)

		if frm.Empty() {
			Abort(c, http.StatusBadRequest, i18n.ErrNoItemsSelected)
			return
		}

		// Configure file selection based on user settings.
		var selection query.FileSelection
		if conf.Settings().Download.Disabled {
			AbortFeatureDisabled(c)
			recordDownloadDenied(c, s, activity.ActionZip, nil)
			return
		} else if ArchiveLimitExceeded(c) {
			return
		} else {
			// The session's settings include the user's download preferences, which can only exclude files.
			content := conf.SessionSettings(s).Download
			selection = query.DownloadSelection(content.MediaRaw, content.MediaSidecar, content.Originals)
		}

		// Find files to download within the session's shared scope, consistent with how photo
		// search filters results.
		files, err := query.SelectedFilesForSession(frm, selection, s)

		if errors.Is(err, search.ErrInvalidId) || errors.Is(err, form.ErrTooManyItems) {
			AbortBadRequest(c, err)
			return
		} else if err != nil {
			Error(c, http.StatusBadRequest, err, i18n.ErrZipFailed)
			return
		} else if len(files) == 0 {
			Abort(c, http.StatusNotFound, i18n.ErrNoFilesForDownload)
			return
		}

		// Remove expired archives before checking the storage and adding another one.
		workers.RunPurgeArchives(conf)

		// Refuse to assemble a new download zip if storage is over quota or critically low.
		if conf.InsufficientStorage() {
			Abort(c, http.StatusInsufficientStorage, i18n.ErrInsufficientStorage)
			return
		}

		// Configure file names.
		dlName := DownloadName(c)
		// Build filesystem paths using filepath for OS compatibility.
		zipPath := filepath.Join(conf.TempPath(), fs.ZipDir)
		zipToken := rnd.Base36(8)
		zipBaseName := fmt.Sprintf("photoprism-download-%s-%s.zip", time.Now().Format("20060102-150405"), zipToken)
		zipFileName := filepath.Join(zipPath, zipBaseName)

		// Create temp directory.
		if err = os.MkdirAll(zipPath, 0700); err != nil {
			Error(c, http.StatusInternalServerError, err, i18n.ErrZipFailed)
			return
		}

		// Refuse the archive if it would leave too little free space where archives are written.
		var size int64

		for _, file := range files {
			size += file.FileSize
		}

		release, spaceOk := reserveArchiveSpace(zipPath, size)

		if !spaceOk {
			Abort(c, http.StatusInsufficientStorage, i18n.ErrInsufficientStorage)
			return
		}

		defer release()

		// Create new zip file.
		var newZipFile *os.File
		// #nosec G304 zip name derived from request
		if newZipFile, err = os.Create(zipFileName); err != nil {
			Error(c, http.StatusInternalServerError, err, i18n.ErrZipFailed)
			return
		}

		// Arm the periodic sweep, and keep the archive name while it is being built.
		mutex.TempArchives.Store(true)
		defer mutex.ArchivesInUse.Start(zipBaseName)()

		// An archive that is not completed is closed and removed on every way out.
		completed := false

		defer func() {
			if !completed {
				_ = newZipFile.Close()
				_ = os.Remove(zipFileName)
			}
		}()

		// Create zip writer.
		zipWriter := zip.NewWriter(newZipFile)

		aliases := newZipAliases()
		content := newArchiveContent(ActivityActor(c, s))

		// Add files to zip, and stop if the request ends, so the archive is removed.
		for _, file := range files {
			if c.Request.Context().Err() != nil {
				auditArchiveAccess(c, s, "create archive %s", status.Canceled, zipBaseName)
				c.Abort()
				return
			} else if file.FileName == "" {
				log.Warnf("download: %s cannot be downloaded (empty file name)", clean.Log(file.FileUID))
				continue
			} else if file.FileHash == "" {
				log.Warnf("download: %s cannot be downloaded (empty file hash)", clean.Log(file.FileName))
				continue
			}

			fileName := photoprism.FileName(file.FileRoot, file.FileName)
			alias := aliases.Name(&file, dlName)

			if fs.FileExists(fileName) {
				if zipErr := fs.ZipFile(zipWriter, fileName, alias, false); zipErr != nil {
					log.Errorf("download: failed to add %s (%s)", clean.Log(file.FileName), clean.Error(zipErr))
					Abort(c, http.StatusInternalServerError, i18n.ErrZipFailed)
					return
				}

				content.Add(&file)
				log.Infof("download: added %s as %s", clean.Log(file.FileName), clean.Log(alias))
			} else {
				log.Warnf("download: %s not found", clean.Log(file.FileName))
				logErr("download", file.Update("FileMissing", true))
			}
		}

		// Keep no archive the client can no longer fetch.
		if c.Request.Context().Err() != nil {
			auditArchiveAccess(c, s, "create archive %s", status.Canceled, zipBaseName)
			c.Abort()
			return
		}

		// Ensure all data is flushed to disk before responding to the client
		// to avoid rare races where the follow-up GET happens before the
		// zip writer/file have been fully closed.
		if cerr := zipWriter.Close(); cerr != nil {
			Error(c, http.StatusInternalServerError, cerr, i18n.ErrZipFailed)
			return
		}
		if ferr := newZipFile.Close(); ferr != nil {
			Error(c, http.StatusInternalServerError, ferr, i18n.ErrZipFailed)
			return
		}

		completed = true
		archives.Set(zipBaseName, content)

		elapsed := int(time.Since(start).Seconds())

		auditArchiveAccess(c, s, "create archive %s", status.Succeeded, zipBaseName)

		resp := i18n.NewResponse(http.StatusOK, i18n.MsgZipCreatedIn, elapsed)

		c.JSON(http.StatusOK, gin.H{"code": resp.Code, "message": resp.Message, "messageId": resp.MessageID, "messageParams": resp.MessageParams, "filename": zipBaseName})
	})
}

// ZipDownload returns a zip file archive after it has been created.
//
//	@Summary	returns a zip file archive after it has been created
//	@Id			ZipDownload
//	@Tags		Download
//	@Produce	application/zip
//	@Failure	403,404,429,500	{object}	i18n.Response
//	@Success	200				{file}		application/zip
//	@Param		filename		path		string	true	"zip archive filename returned by the POST /api/v1/zip endpoint"
//	@Router		/api/v1/zip/{filename} [get]
func ZipDownload(router *gin.RouterGroup) {
	router.GET("/zip/:filename", func(c *gin.Context) {
		sess, valid := AuthDownload(c, acl.Resources{acl.ResourcePhotos})

		if !valid && DownloadRateLimited(c) {
			limiter.AbortJSON(c)
			return
		} else if !valid {
			AbortForbidden(c)
			recordDownloadDenied(c, DownloadSession(c), activity.ActionZip, nil)
			return
		}

		conf := get.Config()
		zipBaseName := clean.FileName(filepath.Base(c.Param("filename")))
		zipPath := filepath.Join(conf.TempPath(), fs.ZipDir)
		zipFileName := filepath.Join(zipPath, zipBaseName)

		// Fetching a finished archive is free, as creating it was charged, but a name that is not found takes a token.
		if !fs.FileExists(zipFileName) {
			if DownloadLimitExceeded(c) {
				return
			}

			auditArchiveAccess(c, sess, "download %s", status.NotFound, zipBaseName)
			AbortEntityNotFound(c)
			return
		}

		// Keep the archive name while it is being fetched.
		fetchDone := mutex.ArchivesInUse.Start(zipBaseName)

		defer func(fileName, baseName string) {
			defer fetchDone()
			defer archives.Remove(baseName)

			// Wait a moment before deleting the zip file, just to be sure:
			// https://github.com/photoprism/photoprism/issues/2532
			time.Sleep(time.Second)

			// Remove the zip file to free up disk space.
			if err := os.Remove(fileName); err != nil {
				// Report the reason without the *os.PathError wrapper, which would name the server path.
				var pathErr *os.PathError

				if errors.As(err, &pathErr) {
					err = pathErr.Err
				}

				log.Warnf("download: failed to delete %s (%s)", clean.Log(clean.FileNameRedacted(baseName)), clean.Error(err))
			} else {
				log.Debugf("download: deleted %s", clean.Log(clean.FileNameRedacted(baseName)))
			}
		}(zipFileName, zipBaseName)

		var size int64

		if info, statErr := os.Stat(zipFileName); statErr == nil {
			size = info.Size()
		}

		// Another request can remove the archive while it is being sent.
		content := archives.Get(zipBaseName)
		err := sendArchive(c, zipFileName, zipBaseName)
		recordArchiveDownload(c, sess, content, zipBaseName, size, err)

		if err != nil {
			auditArchiveAccess(c, sess, "download %s", status.Canceled, zipBaseName)
			return
		}

		auditArchiveAccess(c, sess, "download %s", status.Succeeded, zipBaseName)
	})
}

// zipEntrySeqMax limits the number of sequence numbers tried for a free ZIP entry name.
const zipEntrySeqMax = 10000

// zipAliases records the ZIP entry names assigned so far, ignoring case, and the next sequence number per name.
type zipAliases struct {
	used map[string]bool
	next map[string]int
}

// newZipAliases returns an empty set of ZIP entry names.
func newZipAliases() *zipAliases {
	return &zipAliases{used: make(map[string]bool), next: make(map[string]int)}
}

// Name returns the download name of a file, numbered so that no earlier entry has it.
func (n *zipAliases) Name(file *entity.File, dlName customize.DownloadName) string {
	alias := file.DownloadName(dlName, 0)
	key := strings.ToLower(alias)

	for seq := n.next[key]; n.used[strings.ToLower(alias)] && seq < zipEntrySeqMax; {
		seq++
		n.next[key] = seq
		alias = file.DownloadName(dlName, seq)
	}

	n.used[strings.ToLower(alias)] = true

	return alias
}
