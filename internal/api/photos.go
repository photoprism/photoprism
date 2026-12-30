package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/server/limiter"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/geo"
	"github.com/photoprism/photoprism/pkg/i18n"
)

// SaveSidecarYaml saves the photo metadata to a YAML sidecar file.
func SaveSidecarYaml(photo *entity.Photo) {
	if photo == nil {
		log.Debugf("api: photo is nil (update yaml)")
		return
	} else if !photo.HasID() {
		log.Debugf("api: photo has no ID (update yaml)")
		return
	}

	conf := get.Config()

	// Check if saving YAML sidecar files is enabled.
	if !conf.SidecarYaml() {
		return
	}

	// Write photo metadata to YAML sidecar file.
	_ = photo.SaveSidecarYaml(conf.OriginalsPath(), conf.SidecarPath())
}

// GetPhoto returns picture details as JSON.
//
//	@Summary	returns picture details as JSON
//	@Id			GetPhoto
//	@Tags		Photos
//	@Produce	json
//	@Success	200				{object}	entity.Photo
//	@Failure	401,403,404,429	{object}	i18n.Response
//	@Param		uid				path		string	true	"Photo UID"
//	@Router		/api/v1/photos/{uid} [get]
func GetPhoto(router *gin.RouterGroup) {
	router.GET("/photos/:uid", func(c *gin.Context) {
		s := Auth(c, acl.ResourcePhotos, acl.ActionView)

		if s.Abort(c) {
			return
		}

		uid := clean.UID(c.Param("uid"))

		// Limit access to pictures within the session's shared scope, consistent with how photo
		// search filters results. Pictures outside the scope are reported as not found.
		if visible, err := search.PhotoVisibleToSession(uid, s); err != nil || !visible {
			AbortEntityNotFound(c)
			return
		}

		p, err := query.PhotoPreloadByUID(uid)

		if err != nil {
			AbortEntityNotFound(c)
			return
		}

		// Limit the response to what the session is entitled to see; shared-only sessions get a
		// reduced view (full-access sessions are unaffected).
		p.RedactForSession(s)

		c.IndentedJSON(http.StatusOK, p)
	})
}

// UpdatePhoto updates picture details and returns them as JSON.
//
//	@Summary	updates picture details and returns them as JSON
//	@Id			UpdatePhoto
//	@Tags		Photos
//	@Accept		json
//	@Produce	json
//	@Success	200							{object}	entity.Photo
//	@Failure	400,401,403,404,413,429,500	{object}	i18n.Response
//	@Param		uid							path		string		true	"Photo UID"
//	@Param		photo						body		form.Photo	true	"properties to be updated (only submit values that should be changed)"
//	@Router		/api/v1/photos/{uid} [put]
func UpdatePhoto(router *gin.RouterGroup) {
	router.PUT("/photos/:uid", func(c *gin.Context) {
		s := Auth(c, acl.ResourcePhotos, acl.ActionUpdate)

		if s.Abort(c) {
			return
		}

		if featureEdit.Disabled(c, s) {
			return
		}

		uid := clean.UID(c.Param("uid"))

		// Limit access to pictures within the session's shared scope, mirroring album updates. This
		// runs before the lookup and form binding so out-of-scope requests have no side effects.
		// PhotoSessionSeesEverything is query-free and client and user role aware, so full-access
		// sessions skip the per-photo check and restricted sessions stay within their shared scope.
		if !search.PhotoSessionSeesEverything(s) {
			if visible, vErr := search.PhotoVisibleToSession(uid, s); vErr != nil || !visible {
				AbortForbidden(c)
				return
			}
		}

		m, err := query.PhotoByUID(uid)

		if err != nil {
			AbortEntityNotFound(c)
			return
		}

		// 1) Init form with model values
		frm, err := form.NewPhoto(m)

		if err != nil {
			Abort(c, http.StatusInternalServerError, i18n.ErrSaveFailed)
			return
		}

		// Start from the stored details, so that a request changes only the details it sends.
		details := m.Details.Form()
		frm.Details = details

		// 2) Assign and validate request form values.
		LimitRequestBodyBytes(c, MaxMutationRequestBytes)

		if err = c.BindJSON(&frm); err != nil {
			if IsRequestBodyTooLarge(err) {
				AbortRequestTooLarge(c, i18n.ErrBadRequest)
				return
			}

			Abort(c, http.StatusBadRequest, i18n.ErrBadRequest)
			return
		}

		// Reject a changed position that is out of range and clip a minor overshoot; an unchanged stored position
		// does not block other changes.
		if frm.PhotoLat != m.PhotoLat || frm.PhotoLng != m.PhotoLng {
			if !geo.CoordinatesInRange(frm.PhotoLat, frm.PhotoLng) {
				Abort(c, http.StatusBadRequest, i18n.ErrBadRequest)
				return
			}

			frm.PhotoLat, frm.PhotoLng, _ = geo.NormalizeCoordinateBounds(frm.PhotoLat, frm.PhotoLng)
		}

		assignDetailsPhotoID(&frm, details, m.ID)

		// A new position can add a label.
		record := recordPhotos(c, trackPhotos(c, s, photoprism.PhotoDetails|photoprism.PhotoLabels|photoprism.PhotoItems, uid), activity.ActionPhoto)
		defer record()

		// 3) Save model with values from form
		if err = entity.SavePhotoForm(&m, frm); err != nil {
			Abort(c, http.StatusInternalServerError, i18n.ErrSaveFailed)
			return
		} else if frm.PhotoPrivate {
			FlushCoverCache()
		}

		record()

		PublishPhotoEvent(StatusUpdated, uid)

		event.SuccessMsg(i18n.MsgChangesSaved)

		p, err := query.PhotoPreloadByUID(uid)

		if err != nil {
			AbortEntityNotFound(c)
			return
		}

		SaveSidecarYaml(&p)

		UpdateClientConfig()

		p.RedactForSession(s)
		c.JSON(http.StatusOK, p)
	})
}

// GetPhotoDownload returns the primary file matching that belongs to the photo.
//
//	@Summary	returns the primary file matching that belongs to the photo
//	@Id			GetPhotoDownload
//	@Tags		Images, Files
//	@Produce	application/octet-stream
//	@Failure	403,404	{file}		image/svg+xml
//	@Failure	429		{object}	i18n.Response
//	@Success	200		{file}		application/octet-stream
//	@Param		uid		path		string	true	"photo uid"
//	@Router		/api/v1/photos/{uid}/dl [get]
func GetPhotoDownload(router *gin.RouterGroup) {
	router.GET("/photos/:uid/dl", func(c *gin.Context) {
		sess, valid := AuthDownload(c, acl.Resources{acl.ResourcePhotos})
		if !valid && DownloadRateLimited(c) {
			limiter.AbortJSON(c)
			return
		} else if !valid || downloadRefused(c, sess) {
			c.Data(http.StatusForbidden, "image/svg+xml", brokenIconSvg)
			recordDownloadDenied(c, DownloadSession(c), activity.ActionOriginal, map[string]any{"picture": clean.UID(c.Param("uid"))})
			return
		} else if DownloadLimitExceeded(c) {
			return
		}

		uid := clean.UID(c.Param("uid"))

		// Withhold photos the session may not see, reported as not found so a token holder cannot probe
		// arbitrary photos by UID. PhotoDownloadable scopes an identified session and limits a coarse
		// token to public content.
		if visible, vErr := search.PhotoDownloadable(uid, sess); vErr != nil || !visible {
			c.Data(http.StatusNotFound, "image/svg+xml", photoIconSvg)
			recordDownloadDenied(c, sess, activity.ActionOriginal, map[string]any{"picture": uid})
			return
		}

		f, err := query.FileByPhotoUID(uid)

		if err != nil || !f.Exportable(sess) {
			c.Data(http.StatusNotFound, "image/svg+xml", photoIconSvg)
			recordDownloadDenied(c, sess, activity.ActionOriginal, map[string]any{"picture": uid})
			return
		}

		fileName := photoprism.FileName(f.FileRoot, f.FileName)

		if !fs.FileExists(fileName) {
			log.Errorf("photo: file %s is missing", clean.Log(f.FileName))
			c.Data(http.StatusNotFound, "image/svg+xml", photoIconSvg)

			// Set missing flag so that the file doesn't show up in search results anymore.
			logErr("photo", f.Update("FileMissing", true))

			return
		}

		c.FileAttachment(fileName, f.DownloadName(DownloadName(c), 0))
		recordFileDownload(c, sess, f, "")
	})
}

// GetPhotoYaml returns picture details as YAML.
//
//	@Summary	returns picture details as YAML
//	@Id			GetPhotoYaml
//	@Tags		Photos
//	@Produce	text/x-yaml
//	@Failure	401,403,404,429,500	{object}	i18n.Response
//	@Success	200					{file}		text/x-yaml
//	@Param		uid					path		string	true	"photo uid"
//	@Param		download			query		string	false	"returns the file as an attachment, which requires permission to download"
//	@Router		/api/v1/photos/{uid}/yaml [get]
func GetPhotoYaml(router *gin.RouterGroup) {
	router.GET("/photos/:uid/yaml", func(c *gin.Context) {
		s := AuthAccess(c, acl.ResourcePhotos, acl.ActionView, acl.Permissions{acl.AccessAll})

		if s.Abort(c) {
			return
		}

		if !s.SeesAnyDetail(acl.ResourcePhotos) {
			AbortForbidden(c)
			return
		}

		uid := clean.UID(c.Param("uid"))
		attachment := c.Query("download") != ""

		// Sending the file as an attachment is a download, which requires the matching permission.
		if attachment && attachmentDenied(s, acl.Resources{acl.ResourcePhotos}) {
			AbortForbidden(c)
			recordDownloadDenied(c, s, activity.ActionExport, map[string]any{"picture": uid, "format": "yaml"})
			return
		}

		// Limit access to pictures within the session's shared scope, consistent with photo search.
		if visible, err := search.PhotoVisibleToSession(uid, s); err != nil || !visible {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}

		p, err := query.PhotoPreloadByUID(uid)

		if err != nil {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}

		data, err := p.Yaml()

		if err != nil {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}

		if attachment {
			AddDownloadHeader(c, clean.UID(c.Param("uid"))+fs.ExtYml)
		}

		c.Data(http.StatusOK, "text/x-yaml; charset=utf-8", data)

		// The file contains all metadata, including the location.
		if attachment && activity.Enabled() {
			e := NewActivity(c, s, activity.ChannelDownload, activity.ActionExport)
			e.Data["format"], e.Data["size"] = "yaml", len(data)
			e.Targets = append(e.Targets, activity.Target{UID: p.PhotoUID})
			RecordDownload(c, photoprism.AddFileNames(e), p.PhotoUID+"|yaml")
		}
	})
}

// ApprovePhoto marks a photo in review as approved.
//
//	@Summary	marks a photo in review as approved
//	@Id			ApprovePhoto
//	@Tags		Photos
//	@Accept		json
//	@Produce	json
//	@Success	200					{object}	gin.H
//	@Failure	401,403,404,429,500	{object}	i18n.Response
//	@Param		uid					path		string	true	"photo uid"
//	@Router		/api/v1/photos/{uid}/approve [post]
func ApprovePhoto(router *gin.RouterGroup) {
	router.POST("/photos/:uid/approve", func(c *gin.Context) {
		s := Auth(c, acl.ResourcePhotos, acl.ActionUpdate)

		if s.Abort(c) {
			return
		}

		id := clean.UID(c.Param("uid"))

		// Limit access to pictures within the session's shared scope, mirroring photo and album
		// updates. The query-free PhotoSessionSeesEverything check lets full-access sessions skip the
		// per-photo lookup; restricted sessions (client and user role aware) stay within their scope.
		if !search.PhotoSessionSeesEverything(s) {
			if visible, vErr := search.PhotoVisibleToSession(id, s); vErr != nil || !visible {
				AbortForbidden(c)
				return
			}
		}

		m, err := query.PhotoByUID(id)

		if err != nil {
			AbortEntityNotFound(c)
			return
		}

		// Approving an archived picture restores it.
		archived, changed := trackArchived([]string{id}), trackPhotos(c, s, photoprism.PhotoDetails, id)
		defer func() { archived.record(c, s, activity.ActionRestore) }()
		defer recordPhotos(c, changed, activity.ActionPhoto)()

		if err := m.Approve(); err != nil {
			log.Errorf("photo: %s", err.Error())
			AbortSaveFailed(c)
			return
		}

		SaveSidecarYaml(&m)

		PublishPhotoEvent(StatusUpdated, id)

		// Shaped like every other picture response. This loader preloads no files, so there is no
		// marker to withhold here yet - the reduction it applies is the shared-only one.
		m.RedactForSession(s)

		c.JSON(http.StatusOK, gin.H{"photo": m})
	})
}

// PhotoPrimary sets the primary file for a photo.
//
//	@Summary	sets the primary file for a photo
//	@Id			PhotoPrimary
//	@Tags		Photos, Stacks
//	@Accept		json
//	@Produce	json
//	@Success	200					{object}	entity.Photo
//	@Failure	401,403,404,429,500	{object}	i18n.Response
//	@Param		uid					path		string	true	"photo uid"
//	@Param		fileuid				path		string	true	"file uid"
//	@Router		/api/v1/photos/{uid}/files/{fileuid}/primary [post]
func PhotoPrimary(router *gin.RouterGroup) {
	router.POST("/photos/:uid/files/:file_uid/primary", func(c *gin.Context) {
		s := Auth(c, acl.ResourcePhotos, acl.ActionUpdate)

		if s.Abort(c) {
			return
		}

		uid := clean.UID(c.Param("uid"))
		fileUid := clean.UID(c.Param("file_uid"))

		// Limit access to pictures within the session's shared scope. Full-access sessions skip the
		// query-free PhotoSessionSeesEverything check; restricted sessions stay within their scope.
		if !search.PhotoSessionSeesEverything(s) {
			if visible, vErr := search.PhotoVisibleToSession(uid, s); vErr != nil || !visible {
				AbortForbidden(c)
				return
			}
		}

		// The file must belong to the photo in the request.
		file, ok := findPhotoFile(c, s, uid, fileUid, "photo", "set primary file")

		if !ok {
			return
		}

		record := recordPhotos(c, trackPhotos(c, s, photoprism.PhotoFiles, uid), activity.ActionFile)
		defer record()

		if err := query.SetPhotoPrimary(uid, file.FileUID); err != nil {
			log.Errorf("photo: %s (set primary file)", clean.Error(err))
			AbortEntityNotFound(c)
			return
		}

		record()

		PublishPhotoEvent(StatusUpdated, uid)

		event.SuccessMsg(i18n.MsgChangesSaved)

		p, err := query.PhotoPreloadByUID(uid)

		if err != nil {
			AbortEntityNotFound(c)
			return
		}

		p.RedactForSession(s)
		c.JSON(http.StatusOK, p)
	})
}

// assignDetailsPhotoID applies changed details to the photo being updated when the request names no photo ID.
// A request that names another photo ID leaves the details unchanged.
func assignDetailsPhotoID(frm *form.Photo, stored form.Details, photoID uint) {
	if frm.Details.PhotoID == 0 && frm.Details != stored {
		frm.Details.PhotoID = photoID
	}
}
