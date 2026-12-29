package api

import (
	"net/http"
	"path/filepath"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/api/download"
	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TODO: GET /api/v1/dl/file/:hash
// TODO: GET /api/v1/dl/photo/:uid
// TODO: GET /api/v1/dl/album/:uid

// DownloadName returns the download file name type.
func DownloadName(c *gin.Context) customize.DownloadName {
	switch c.Query("name") {
	case "file":
		return customize.DownloadNameFile
	case "share":
		return customize.DownloadNameShare
	case "original":
		return customize.DownloadNameOriginal
	default:
		return get.Config().Settings().Download.Name
	}
}

// GetDownload returns the raw file data.
//
//	@Summary	returns the raw file data
//	@Id			GetDownload
//	@Tags		Images, Files
//	@Produce	application/octet-stream,video/mp4
//	@Failure	403,404	{file}		image/svg+xml
//	@Failure	429,507	{object}	i18n.Response
//	@Success	200		{file}		application/octet-stream
//	@Param		file	path		string	true	"file hash or unique download id"
//	@Param		t		query		string	false	"download token"
//	@Param		name	query		string	false	"attachment name type (file, share, original)"
//	@Param		format	query		string	false	"avc returns an MPEG-4 AVC rendition of a video, live photo, or animated image"
//	@Router		/api/v1/dl/{file} [get]
func GetDownload(router *gin.RouterGroup) {
	router.GET("/dl/:file", func(c *gin.Context) {
		id := clean.Token(c.Param("file"))

		// Check for temporary download if the file is identified by a UUID string.
		if rnd.IsUUID(id) {
			fileName, fileErr := download.Find(id)

			if fileErr != nil {
				AbortForbidden(c)
				return
			} else if DownloadLimitExceeded(c) {
				return
			} else if !fs.FileExists(fileName) {
				AbortNotFound(c)
				return
			}

			c.FileAttachment(fileName, filepath.Base(fileName))
			return
		}

		// If the file is identified by its hash, the request must be authorized: a valid "?t=" download
		// token, or a Portal JWT in the request header.
		// The hash addresses a picture's original file and this is the URL the web client uses, so a scope
		// naming either resource authorizes the download.
		sess, valid := AuthDownload(c, acl.Resources{acl.ResourceFiles, acl.ResourcePhotos})
		if !valid && DownloadRateLimited(c) {
			limiter.AbortJSON(c)
			return
		} else if !valid || downloadRefused(c, sess) {
			c.Data(http.StatusForbidden, "image/svg+xml", brokenIconSvg)
			recordDownloadDenied(c, DownloadSession(c), activity.ActionOriginal, map[string]any{"hash": id})
			return
		} else if DownloadLimitExceeded(c) {
			return
		}

		// Withhold files the session may not see, checked before the file is resolved so a not-visible
		// hash and an unknown hash return the identical 404 — a token holder cannot probe which files
		// exist by hash. FileDownloadable scopes an identified session and limits a coarse token to public.
		if visible, vErr := search.FileDownloadable(id, sess); vErr != nil || !visible {
			c.Data(http.StatusNotFound, "image/svg+xml", brokenIconSvg)
			recordDownloadDenied(c, sess, activity.ActionOriginal, map[string]any{"hash": id})
			return
		}

		f, err := query.FileByHash(id)

		// Every negative path returns the identical SVG 404 so an unknown hash is indistinguishable
		// from one hidden or missing (no existence disclosure to a valid token holder).
		if err != nil || !f.Exportable(sess) {
			c.Data(http.StatusNotFound, "image/svg+xml", brokenIconSvg)
			recordDownloadDenied(c, sess, activity.ActionOriginal, map[string]any{"hash": id})
			return
		}

		fileName := photoprism.FileName(f.FileRoot, f.FileName)

		if !fs.FileExists(fileName) {
			log.Errorf("download: file %s is missing", clean.Log(f.FileName))
			c.Data(404, "image/svg+xml", brokenIconSvg)

			// Set missing flag so that the file doesn't show up in search results anymore.
			logErr("download", f.Update("FileMissing", true))

			return
		}

		switch c.Query("format") {
		case "":
			c.FileAttachment(fileName, f.DownloadName(DownloadName(c), 0))
			recordFileDownload(c, sess, f, "")
		case DownloadFormatAvc:
			sendAvcDownload(c, f, sess)
		default:
			c.Data(http.StatusNotFound, "image/svg+xml", brokenIconSvg)
		}
	})
}
