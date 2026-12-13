package api

import (
	"mime/multipart"
	"net/http"
	"path"
	"time"

	"github.com/dustin/go-humanize/english"
	"github.com/gabriel-vasile/mimetype"
	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/thumb/avatar"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs/disk"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// UploadUserAvatar updates the avatar image of the specified user.
//
//	@Summary		upload a new avatar image for a user
//	@Description	Accepts a single PNG or JPEG file (max 20 MB) in a multipart form field named "files" and sets it as the user's avatar.
//	@Id				UploadUserAvatar
//	@Tags			Users
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			uid						path		string	true	"user uid"
//	@Param			files					formData	file	true	"avatar image (png or jpeg, <= 20 MB)"
//	@Success		200						{object}	entity.User
//	@Failure		400,401,403,404,413,429	{object}	i18n.Response
//	@Router			/api/v1/users/{uid}/avatar [post]
func UploadUserAvatar(router *gin.RouterGroup) {
	router.POST("/users/:uid/avatar", func(c *gin.Context) {
		start := time.Now()
		conf := get.Config()

		if conf.Demo() || conf.DisableSettings() {
			AbortForbidden(c)
			return
		}

		// Require user management or own-account access.
		s := AuthAny(c, acl.ResourceUsers, acl.Permissions{acl.ActionManage, acl.AccessOwn})

		if s.Abort(c) {
			return
		}

		// Check whether the session may manage all user accounts.
		isAdmin := s.GrantsAll(acl.ResourceUsers, acl.ManageAllPermissions)
		uid := clean.UID(c.Param("uid"))

		// Non-admin users may only change their own avatar.
		if !isAdmin && s.GetUser().UserUID != uid {
			event.AuditErr([]string{ClientIP(c), "session %s", "upload avatar", "user does not match"}, s.RefID)
			AbortForbidden(c)
			return
		}

		// Abort if there is not enough free storage to upload a new avatar.
		if conf.InsufficientStorage() {
			event.AuditErr([]string{ClientIP(c), "session %s", "upload avatar", status.InsufficientStorage}, s.RefID)
			Abort(c, http.StatusInsufficientStorage, i18n.ErrInsufficientStorage)
			return
		}

		// Parse upload form.
		LimitRequestBodyBytes(c, MaxAvatarUploadBytes)

		f, err := multipartForm(c)

		if err != nil {
			if IsRequestBodyTooLarge(err) {
				event.AuditWarn([]string{ClientIP(c), "session %s", "upload avatar", "request too large"}, s.RefID)
				AbortRequestTooLarge(c, i18n.ErrFileTooLarge)
				return
			}

			event.AuditErr([]string{ClientIP(c), "session %s", "upload avatar", status.Error(err)}, s.RefID)
			Abort(c, http.StatusBadRequest, i18n.ErrUploadFailed)
			return
		}

		// Remove the temporary files of the form once the request has been handled.
		defer removeMultipartForm(f)

		// Check number of files.
		files := f.File["files"]

		if len(files) != 1 {
			Abort(c, http.StatusBadRequest, i18n.ErrUploadFailed)
			return
		}

		// Find user entity to update.
		m := entity.FindUserByUID(uid)

		if m == nil {
			Abort(c, http.StatusNotFound, i18n.ErrUserNotFound)
			return
		}

		// Get user upload folder.
		uploadDir, err := conf.UserUploadPath(uid, "")

		if err != nil {
			event.AuditErr([]string{ClientIP(c), "session %s", "upload avatar", "failed to create folder", status.Error(err)}, s.RefID)
			Abort(c, http.StatusBadRequest, i18n.ErrUploadFailed)
			return
		}

		file := files[0]
		var fileName string

		// The user avatar must be a PNG or JPEG image with a maximum size of 20 MB.
		if file.Size > 20000000 {
			event.AuditWarn([]string{ClientIP(c), "session %s", "upload avatar", "file size exceeded"}, s.RefID)
			Abort(c, http.StatusBadRequest, i18n.ErrFileTooLarge)
			return
		} else if mimeType, mimeErr := detectUploadedFileType(file); mimeErr != nil {
			event.AuditErr([]string{ClientIP(c), "session %s", "upload avatar", status.Error(mimeErr)}, s.RefID)
			Abort(c, http.StatusBadRequest, i18n.ErrUploadFailed)
			return
		} else {
			switch {
			case mimeType.Is(header.ContentTypePng), mimeType.Is(header.ContentTypeAPng):
				fileName = "avatar.png"
			case mimeType.Is(header.ContentTypeJpeg):
				fileName = "avatar.jpg"
			default:
				event.AuditWarn([]string{ClientIP(c), "session %s", "upload avatar", "mime %s", status.Unsupported}, s.RefID, mimeType)
				Abort(c, http.StatusBadRequest, i18n.ErrUnsupportedFormat)
				return
			}
		}

		// Get absolute file path.
		filePath := path.Join(uploadDir, fileName)

		// Save avatar image.
		if err = c.SaveUploadedFile(file, filePath); err != nil {
			// Report a disk-full write failure as insufficient storage so the cause is clear.
			if disk.IsNoSpace(err) {
				disk.FlushFree()
				event.AuditErr([]string{ClientIP(c), "session %s", "upload avatar", status.InsufficientStorage}, s.RefID)
				Abort(c, http.StatusInsufficientStorage, i18n.ErrInsufficientStorage)
				return
			}

			event.AuditErr([]string{ClientIP(c), "session %s", "upload avatar", "failed to save %s"}, s.RefID, clean.Log(filePath))
			Abort(c, http.StatusBadRequest, i18n.ErrUploadFailed)
			return
		} else {
			event.AuditInfo([]string{ClientIP(c), "session %s", "upload avatar", "saved as %s"}, s.RefID, clean.Log(filePath))
		}

		// Set user avatar image.
		if err = avatar.SetUserImage(m, filePath, entity.SrcManual, conf.ThumbCachePath()); err != nil {
			event.AuditErr([]string{ClientIP(c), "session %s", "upload avatar", status.Error(err)}, s.RefID)
		}

		// Clear session cache to update user details.
		s.ClearCache()

		// Show success message.
		log.Infof("avatar: uploaded %s in %s", english.Plural(len(files), "file", "files"), time.Since(start))

		// Return updated user profile.
		c.JSON(http.StatusOK, entity.FindUserByUID(uid))
	})
}

// detectUploadedFileType returns the content type of an uploaded file and closes it again, since a
// file above the in-memory threshold of the multipart parser is opened as a temporary file.
func detectUploadedFileType(file *multipart.FileHeader) (*mimetype.MIME, error) {
	f, err := file.Open()

	if err != nil {
		return nil, err
	}

	defer f.Close()

	return mimetype.DetectReader(f)
}
