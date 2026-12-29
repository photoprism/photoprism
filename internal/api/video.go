package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/media/video"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// GetVideo returns a video, optionally limited to a byte range for streaming.
//
// Video URLs are capability URLs: the preview token authorizes the request and the file hash
// selects the video stream, so browsers and CDNs can cache responses without contacting the server.
// See https://docs.photoprism.app/developer-guide/api/tokens/#why-they-differ.
//
//	@Summary		returns a video, optionally limited to a byte range for streaming
//	@Description	For more information see:
//	@Description	- https://docs.photoprism.app/developer-guide/api/thumbnails/#video-endpoint-uri
//	@Id				GetVideo
//	@Produce		video/mp4
//	@Tags			Files, Videos
//	@Success		200			{file}		video/mp4
//	@Failure		400,403,404	{file}		image/svg+xml
//	@Failure		507			{object}	i18n.Response
//	@Param			hash		path		string	true	"SHA1 video file hash"
//	@Param			token		path		string	true	"user-specific security token provided with session"
//	@Param			format		path		string	true	"video format, e.g. mp4"
//	@Param			download	query		string	false	"returns the video as an attachment; failures then use 404 instead of a placeholder video"
//	@Param			name		query		string	false	"attachment name type (file, share, original)"
//	@Router			/api/v1/videos/{hash}/{token}/{format} [get]
func GetVideo(router *gin.RouterGroup) {
	router.GET("/videos/:hash/:token/:format", func(c *gin.Context) {
		fileHash := clean.Token(c.Param("hash"))
		attachment := c.Query("download") != ""

		// Check if a valid security token was provided.
		if InvalidPreviewToken(c, acl.Resources{acl.ResourcePhotos, acl.ResourceFiles}) {
			c.Data(http.StatusForbidden, "image/svg+xml", videoIconSvg)
			return
		}

		// Sending the video as an attachment is a download, which requires the matching permission, and which the
		// download settings may refuse.
		if attachment {
			if sess := previewTokenSession(c); attachmentDenied(sess, acl.Resources{acl.ResourcePhotos, acl.ResourceFiles}) || downloadRefused(c, PreviewSession(c)) {
				AddPreviewRefusalHeader(c)
				c.Data(http.StatusForbidden, "image/svg+xml", videoIconSvg)
				recordDownloadDenied(c, sess, activity.ActionExport, map[string]any{"hash": fileHash})
				return
			}
		}

		// Check if a valid file hash was provided.
		if !rnd.IsSHA(fileHash) {
			log.Debugf("video: invalid file hash %s", clean.Log(fileHash))
			AbortVideo(c, attachment)
			return
		}

		// Check if a supported video format was provided.
		formatName := clean.Token(c.Param("format"))
		format, ok := video.Types[formatName]

		if !ok {
			logVideoRefused("video: invalid format")
			c.Data(http.StatusBadRequest, "image/svg+xml", videoIconSvg)
			return
		}

		// Find media file by SHA hash.
		f, err := query.FileByHash(fileHash)

		if err != nil {
			logVideoRefused("video: requested file not found (%s)", clean.Error(err))
			AbortVideo(c, attachment)
			return
		}

		// If file is not a video, try to find the related video file.
		if !f.FileVideo {
			f, err = query.VideoByPhotoUID(f.PhotoUID)

			if err != nil {
				logVideoRefused("video: no playable file found (%s)", clean.Error(err))
				AbortVideo(c, attachment)
				return
			}
		}

		// Abort if the file has an error or no hash.
		if f.FileError != "" {
			// Rendered through the sanitizer, whichever writer stored the value.
			log.Errorf("video: file has error %s", clean.Log(f.FileError))
			AbortVideo(c, attachment)
			return
		} else if f.FileHash == "" {
			log.Errorf("video: file hash missing in index")
			AbortVideo(c, attachment)
			return
		}

		// Get app config.
		conf := get.Config()
		src := newVideoSource(f)

		// If the file has a hybrid photo/video format, try to find and send the embedded video data.
		if f.MediaType == entity.MediaLive {
			info, reader, embedErr := openEmbeddedVideo(f, src.FileName)

			if embedErr != nil {
				AbortVideo(c, attachment)
				return
			}

			defer reader.Close()

			if c.Request.Header.Get("Range") == "" && info.VideoCodec == format.Codec {
				AddVideoCacheHeader(c, conf.CdnVideo())
				c.DataFromReader(http.StatusOK, info.VideoSize(), info.VideoContentType(), reader, nil)

				if attachment {
					recordFileDownload(c, exportSession(c), f, formatName)
				}

				return
			}

			// Serve embedded videos from cache to allow streaming and transcoding.
			if src, embedErr = cacheEmbeddedVideo(conf, f, info, reader); embedErr != nil {
				AbortVideo(c, attachment)
				return
			}
		}

		videoFileName, contentType, videoErr := resolveVideo(conf, f, src, format, false)

		if errors.Is(videoErr, status.ErrInsufficientStorage) {
			Abort(c, http.StatusInsufficientStorage, i18n.ErrInsufficientStorage)
			return
		} else if videoErr != nil {
			AbortVideo(c, attachment)
			return
		}

		AddContentTypeHeader(c, contentType)

		// Add HTTP cache header.
		AddVideoCacheHeader(c, conf.CdnVideo())

		// Return requested content.
		if attachment {
			c.FileAttachment(videoFileName, f.DownloadName(DownloadName(c), 0))
			recordFileDownload(c, exportSession(c), f, downloadFormat(f, videoFileName, formatName))
		} else {
			c.File(videoFileName)
		}
	})
}

// videoRefusedWarning limits the warnings about refused video requests to one per interval.
var videoRefusedWarning = &rate.Sometimes{Interval: event.RateLimitWarnInterval}

// logVideoRefused logs a refused video request as a warning at most once per interval and at debug level
// otherwise, since requests can repeat.
func logVideoRefused(format string, args ...any) {
	event.WarnSometimes(log, videoRefusedWarning, format, args...)
}
