package api

import (
	"net/http"
	"path"
	"slices"
	"time"

	"github.com/dustin/go-humanize/english"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/i18n"
)

// restrictPhotoSelection narrows frm.Photos to the pictures the session may access, so a batch
// action stays within the session's shared scope, mirroring the single-photo and album update
// gates. SelectedPhotoUIDsForSession is client and user role aware and returns the input without a
// query for full-access sessions, so admins incur no overhead. It returns false and reports the
// selection as not found when the scoped selection is empty or the lookup fails.
func restrictPhotoSelection(c *gin.Context, s *entity.Session, frm *form.Selection) bool {
	scoped, err := query.SelectedPhotoUIDsForSession(frm.Photos, s)

	if err != nil || len(scoped) == 0 {
		AbortEntityNotFound(c)
		return false
	}

	frm.Photos = scoped

	return true
}

// BatchPhotosArchive moves multiple photos to the archive, skipping hidden photos.
//
//	@Summary	moves multiple photos to the archive; hidden photos are skipped
//	@Id			BatchPhotosArchive
//	@Tags		Photos
//	@Accept		json
//	@Produce	json
//	@Success	200							{object}	i18n.Response
//	@Failure	400,401,403,404,413,429,500	{object}	i18n.Response
//	@Param		photos						body		form.Selection	true	"Photo Selection"
//	@Router		/api/v1/batch/photos/archive [post]
func BatchPhotosArchive(router *gin.RouterGroup) {
	router.POST("/batch/photos/archive", func(c *gin.Context) {
		s := Auth(c, acl.ResourcePhotos, acl.ActionDelete)

		if s.Abort(c) {
			return
		}

		if featureArchive.Disabled(c, s) {
			return
		}

		var frm form.Selection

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

		// Refuse selection entries that are not UIDs of their field's kind.
		if err := query.ValidateSelection(frm); err != nil {
			AbortBadRequest(c, err)
			return
		}

		if len(frm.Photos) == 0 {
			Abort(c, http.StatusBadRequest, i18n.ErrNoItemsSelected)
			return
		}

		// Restrict the selection to the session's shared scope.
		if !restrictPhotoSelection(c, s, &frm) {
			return
		}

		if !archivePhotoSelection(c, s, &frm) {
			return
		}

		c.JSON(http.StatusOK, i18n.NewResponse(http.StatusOK, i18n.MsgSelectionArchived))
	})
}

// archivePhotoSelection archives the selected photos that are not hidden, which archiving would turn into removed
// ones, saves their sidecar files if enabled, and publishes the change. The selection must already be limited to the
// session's scope; it returns false after aborting the request.
func archivePhotoSelection(c *gin.Context, s *entity.Session, frm *form.Selection) bool {
	// Skip hidden photos, which archiving would turn into removed ones.
	if hidden, err := query.HiddenPhotoUIDs(frm.Photos); err != nil {
		log.Errorf("archive: %s", err)
		AbortEntityNotFound(c)
		return false
	} else if len(hidden) > 0 {
		skip := make(map[string]struct{}, len(hidden))

		for _, uid := range hidden {
			skip[uid] = struct{}{}
		}

		frm.Photos = slices.DeleteFunc(frm.Photos, func(uid string) bool { _, found := skip[uid]; return found })
		log.Infof("archive: skipped %s", english.Plural(len(hidden), "hidden photo", "hidden photos"))

		if len(frm.Photos) == 0 {
			Abort(c, http.StatusBadRequest, i18n.ErrNoItemsSelected)
			return false
		}
	}

	log.Infof("photos: archiving %s", clean.Log(frm.String()))

	archived := trackArchiving(frm.Photos)
	defer func() { archived.record(c, s, activity.ActionArchive) }()

	if get.Config().SidecarYaml() {
		// Fetch selection from index.
		photos, err := query.SelectedPhotosForSession(*frm, s)

		if err != nil {
			AbortEntityNotFound(c)
			return false
		}

		archived.Add(photos.UIDs())

		for _, p := range photos {
			if p.IsHidden() {
				continue
			} else if archiveErr := p.Archive(); archiveErr != nil {
				log.Errorf("archive: %s", archiveErr)
			} else {
				SaveSidecarYaml(p)
			}
		}
	} else if err := entity.Db().Where("photo_uid IN (?)", frm.Photos).Where("NOT (" + entity.PhotoHiddenCond + ")").Delete(&entity.Photo{}).Error; err != nil {
		log.Errorf("archive: failed to archive %d pictures (%s)", len(frm.Photos), err)
		AbortSaveFailed(c)
		return false
	} else if err = entity.Db().Model(&entity.PhotoAlbum{}).
		Where("photo_uid IN (SELECT photo_uid FROM photos WHERE photo_uid IN (?) AND deleted_at IS NOT NULL)", frm.Photos).
		UpdateColumn("hidden", true).Error; err != nil {
		log.Errorf("archive: failed to flag %d pictures as hidden (%s)", len(frm.Photos), err)
	}

	// Update precalculated photo and file counts.
	entity.UpdateCountsAsync()

	// Update album, subject, and label cover thumbs.
	query.UpdateCoversAsync()

	UpdateClientConfig()

	event.EntitiesArchived("photos", frm.Photos)

	return true
}

// BatchPhotosRestore restores multiple photos from the archive.
//
//	@Summary	restores multiple photos from the archive
//	@Id			BatchPhotosRestore
//	@Tags		Photos
//	@Accept		json
//	@Produce	json
//	@Success	200							{object}	i18n.Response
//	@Failure	400,401,403,404,413,429,500	{object}	i18n.Response
//	@Param		photos						body		form.Selection	true	"Photo Selection"
//	@Router		/api/v1/batch/photos/restore [post]
func BatchPhotosRestore(router *gin.RouterGroup) {
	router.POST("/batch/photos/restore", func(c *gin.Context) {
		s := Auth(c, acl.ResourcePhotos, acl.ActionDelete)

		if s.Abort(c) {
			return
		}

		if featureArchive.Disabled(c, s) {
			return
		}

		var frm form.Selection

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

		// Refuse selection entries that are not UIDs of their field's kind.
		if err := query.ValidateSelection(frm); err != nil {
			AbortBadRequest(c, err)
			return
		}

		if len(frm.Photos) == 0 {
			Abort(c, http.StatusBadRequest, i18n.ErrNoItemsSelected)
			return
		}

		// Restrict the selection to the session's shared scope.
		if !restrictPhotoSelection(c, s, &frm) {
			return
		}

		log.Infof("photos: restoring %s", clean.Log(frm.String()))

		archived := trackArchived(frm.Photos)
		defer func() { archived.record(c, s, activity.ActionRestore) }()

		if get.Config().SidecarYaml() {
			// Fetch selection from index.
			photos, err := query.SelectedPhotosForSession(frm, s)

			if err != nil {
				AbortEntityNotFound(c)
				return
			}

			archived.Add(photos.UIDs())

			for _, p := range photos {
				if err = p.Restore(); err != nil {
					log.Errorf("restore: %s", err)
				} else {
					SaveSidecarYaml(p)
				}
			}
		} else if err := entity.Db().Unscoped().Model(&entity.Photo{}).Where("photo_uid IN (?)", frm.Photos).
			UpdateColumn("deleted_at", gorm.Expr("NULL")).Error; err != nil {
			log.Errorf("restore: %s", err)
			AbortSaveFailed(c)
			return
		}

		// Update precalculated photo and file counts.
		entity.UpdateCountsAsync()

		// Update album, subject, and label cover thumbs.
		query.UpdateCoversAsync()

		UpdateClientConfig()

		event.EntitiesRestored("photos", frm.Photos)

		c.JSON(http.StatusOK, i18n.NewResponse(http.StatusOK, i18n.MsgSelectionRestored))
	})
}

// BatchPhotosApprove approves multiple photos that are currently under review.
//
//	@Summary	approves multiple photos that are currently under review
//	@Id			BatchPhotosApprove
//	@Tags		Photos
//	@Accept		json
//	@Produce	json
//	@Success	200						{object}	i18n.Response
//	@Failure	400,401,403,404,413,429	{object}	i18n.Response
//	@Param		photos					body		form.Selection	true	"Photo Selection"
//	@Router		/api/v1/batch/photos/approve [post]
func BatchPhotosApprove(router *gin.RouterGroup) {
	router.POST("/batch/photos/approve", func(c *gin.Context) {
		s := Auth(c, acl.ResourcePhotos, acl.ActionUpdate)

		if s.Abort(c) {
			return
		}

		var frm form.Selection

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

		// Refuse selection entries that are not UIDs of their field's kind.
		if err := query.ValidateSelection(frm); err != nil {
			AbortBadRequest(c, err)
			return
		}

		if len(frm.Photos) == 0 {
			Abort(c, http.StatusBadRequest, i18n.ErrNoItemsSelected)
			return
		}

		// Restrict the selection to the session's shared scope.
		if !restrictPhotoSelection(c, s, &frm) {
			return
		}

		log.Infof("photos: approving %s", clean.Log(frm.String()))

		// Fetch selection from index.
		photos, err := query.SelectedPhotosForSession(frm, s)

		if err != nil {
			AbortEntityNotFound(c)
			return
		}

		// Approving an archived picture restores it.
		pending := unapproved(photos)
		archived, changed := trackArchived(pending), trackPhotos(c, s, photoprism.PhotoDetails, pending...)
		defer func() { archived.record(c, s, activity.ActionRestore) }()
		defer recordPhotos(c, changed, activity.ActionBatch)()

		var approved entity.Photos

		for _, p := range photos {
			if err = p.Approve(); err != nil {
				log.Errorf("approve: %s", err)
			} else {
				approved = append(approved, p)
				SaveSidecarYaml(p)
			}
		}

		UpdateClientConfig()

		event.EntitiesUpdated("photos", approved.UIDs())

		c.JSON(http.StatusOK, i18n.NewResponse(http.StatusOK, i18n.MsgSelectionApproved))
	})
}

// BatchPhotosPrivate toggles private state of multiple photos.
//
//	@Summary	toggles private state of multiple photos
//	@Id			BatchPhotosPrivate
//	@Tags		Photos
//	@Accept		json
//	@Produce	json
//	@Success	200							{object}	i18n.Response
//	@Failure	400,401,403,404,413,429,500	{object}	i18n.Response
//	@Param		photos						body		form.Selection	true	"Photo Selection"
//	@Router		/api/v1/batch/photos/private [post]
func BatchPhotosPrivate(router *gin.RouterGroup) {
	router.POST("/batch/photos/private", func(c *gin.Context) {
		s := AuthAccess(c, acl.ResourcePhotos, acl.ActionUpdate, acl.Permissions{acl.AccessPrivate})

		if s.Abort(c) {
			return
		}

		var frm form.Selection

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

		// Refuse selection entries that are not UIDs of their field's kind.
		if err := query.ValidateSelection(frm); err != nil {
			AbortBadRequest(c, err)
			return
		}

		if len(frm.Photos) == 0 {
			Abort(c, http.StatusBadRequest, i18n.ErrNoItemsSelected)
			return
		}

		// Restrict the selection to the session's shared scope.
		if !restrictPhotoSelection(c, s, &frm) {
			return
		}

		log.Infof("photos: updating private flag for %s", clean.Log(frm.String()))

		record := recordPhotos(c, trackPhotos(c, s, photoprism.PhotoDetails, frm.Photos...), activity.ActionBatch)
		defer record()

		if err := entity.Db().Model(&entity.Photo{}).Where("photo_uid IN (?)", frm.Photos).UpdateColumn("photo_private",
			gorm.Expr("CASE WHEN photo_private THEN FALSE ELSE TRUE END")).Error; err != nil {
			log.Errorf("private: %s", err)
			AbortSaveFailed(c)
			return
		}

		record()

		// Update precalculated photo and file counts.
		entity.UpdateCountsAsync()

		// Fetch selection from index.
		if photos, err := query.SelectedPhotosForSession(frm, s); err == nil {
			for _, p := range photos {
				SaveSidecarYaml(p)
			}

			event.EntitiesUpdated("photos", photos.UIDs())
		}

		UpdateClientConfig()

		FlushCoverCache()

		c.JSON(http.StatusOK, i18n.NewResponse(http.StatusOK, i18n.MsgSelectionProtected))
	})
}

// BatchPhotosDelete permanently removes the selected photos in the requested state, archived by default, hidden
// while the Archive feature is disabled, or any, which archives them first while it is enabled, or all archived photos.
//
//	@Summary	permanently removes selected archived photos, hidden photos with state "hidden" while archiving is disabled, selected photos in any state with state "any", or all archived photos
//	@Id			BatchPhotosDelete
//	@Tags		Photos
//	@Accept		json
//	@Produce	json
//	@Success	200							{object}	i18n.Response
//	@Failure	400,401,403,404,413,429,500	{object}	i18n.Response
//	@Param		photos						body		form.DeleteSelection	true	"All or Photo Selection; optional state: archived (default if missing or empty), hidden, or any (photos field only)"
//	@Router		/api/v1/batch/photos/delete [post]
func BatchPhotosDelete(router *gin.RouterGroup) {
	router.POST("/batch/photos/delete", func(c *gin.Context) {
		s := Auth(c, acl.ResourcePhotos, acl.ActionDelete)

		if s.Abort(c) {
			return
		}

		if get.Config().ReadOnly() {
			AbortFeatureDisabled(c)
			return
		}

		if featureDelete.Disabled(c, s) {
			return
		}

		var frm form.DeleteSelection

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
		frm.Selection = frm.Selection.Unique()

		// Refuse selection entries that are not UIDs of their field's kind.
		if err := query.ValidateSelection(frm.Selection); err != nil {
			AbortBadRequest(c, err)
			return
		}

		// Delete only pictures in the requested state, archived by default; deleting all covers archived ones only,
		// and pictures in any state must be named in the photos field.
		state, stateErr := frm.DeleteState()

		if stateErr != nil || state != form.StateArchived && frm.All || state == form.StateAny && !frm.PhotosOnly() {
			AbortBadRequest(c)
			return
		}

		archive := featureArchive.Enabled()
		seesHidden := search.SessionSeesHidden(s)

		// Hidden pictures are deleted only while the Archive feature is disabled and if the session may see them.
		if state == form.StateHidden && (archive || !seesHidden) {
			Abort(c, http.StatusBadRequest, i18n.ErrNoItemsSelected)
			return
		}

		deleteStart := time.Now()

		var photos entity.Photos
		var err error

		// Abort if user wants to delete all but does not have sufficient privileges.
		if frm.All && (s.NoUser() || !s.GrantsAll(acl.ResourcePhotos, acl.ManageAllPermissions)) {
			AbortForbidden(c)
			return
		}

		// Restrict an explicit selection to the session's shared scope.
		if !frm.All && len(frm.Photos) > 0 && !restrictPhotoSelection(c, s, &frm.Selection) {
			return
		}

		// Get selection or all archived photos if f.All is true.
		switch {
		case len(frm.Photos) == 0 && !frm.All:
			Abort(c, http.StatusBadRequest, i18n.ErrNoItemsSelected)
			return
		case frm.All:
			photos, err = query.ArchivedPhotos(1000000, 0)
		default:
			photos, err = query.SelectedPhotosForSession(frm.Selection, s)
		}

		if err != nil {
			log.Errorf("archive: %s", err)
			Abort(c, http.StatusBadRequest, i18n.ErrNoItemsSelected)
			return
		}

		deleteState := photoDeleteStateFor(state, archive, seesHidden)

		// While the Archive feature is enabled, pictures in any state are archived first and then deleted as archived.
		if state == form.StateAny && archive {
			if photos, err = archiveBeforeDelete(c, s, frm.Selection, photos); c.IsAborted() {
				return
			} else if err != nil {
				log.Errorf("archive: %s", err)
				Abort(c, http.StatusBadRequest, i18n.ErrNoItemsSelected)
				return
			}
		}

		// Skip the selected photos that are not in the requested state.
		deletable := photos.Filter(deleteState.match)

		if len(deletable) < len(photos) {
			log.Infof("archive: skipped %s not in the requested state", english.Plural(len(photos)-len(deletable), "selected photo", "selected photos"))
			photos = deletable
		}

		// Abort if no photos were found.
		if len(photos) == 0 {
			Abort(c, http.StatusBadRequest, i18n.ErrNoItemsSelected)
			return
		}

		log.Infof("archive: deleting %s", english.Plural(len(photos), "photo", "photos"))

		deleted, numFiles := deletePhotosPermanently(c, s, photos, deleteState, state)

		if numFiles > 0 || len(deleted) > 0 {
			log.Infof("archive: deleted %s and %s [%s]", english.Plural(numFiles, "file", "files"), english.Plural(len(deleted), "photo", "photos"), time.Since(deleteStart))
		}

		// Any photos deleted?
		if len(deleted) > 0 {
			config.FlushUsageCache()

			// Update precalculated photo and file counts.
			entity.UpdateCountsAsync()

			UpdateClientConfig()

			event.EntitiesDeleted("photos", deleted.UIDs())
		}

		if frm.All {
			recordEmptyArchive(c, s, len(photos), len(deleted), numFiles)
		}

		c.JSON(http.StatusOK, i18n.NewResponse(http.StatusOK, i18n.MsgPermanentlyDeleted))
	})
}

// photoDeleteState selects the photos a permanent delete accepts: cond for their current rows and match, which
// checks the same in Go, for the selected ones.
type photoDeleteState struct {
	cond  string
	match func(*entity.Photo) bool
}

// Photo states a permanent delete accepts; TestPhotoStateConds checks that each condition and method agree.
var (
	deleteArchived   = photoDeleteState{cond: entity.PhotoArchivedCond, match: (*entity.Photo).IsArchived}
	deleteHidden     = photoDeleteState{cond: entity.PhotoHiddenCond, match: (*entity.Photo).IsHidden}
	deleteNotRemoved = photoDeleteState{cond: entity.PhotoNotRemovedCond, match: (*entity.Photo).IsNotRemoved}
	deleteNotHidden  = photoDeleteState{cond: entity.PhotoNotHiddenCond, match: (*entity.Photo).IsNotHidden}
)

// photoDeleteStateFor returns the photos a permanent delete in the requested state accepts. With form.StateAny,
// these are the archived ones while the Archive feature is enabled, since the selection is archived first, and
// otherwise those not removed, hidden ones only if the session may see them.
func photoDeleteStateFor(state string, archive, seesHidden bool) photoDeleteState {
	switch {
	case state == form.StateHidden:
		return deleteHidden
	case state != form.StateAny || archive:
		return deleteArchived
	case seesHidden:
		return deleteNotRemoved
	default:
		return deleteNotHidden
	}
}

// archiveBeforeDelete archives the selected photos that are neither archived, hidden nor removed, and returns the
// selection read again, so those a delete does not reach stay archived. If archiving fails, it aborts the request
// and returns no photos and no error, so callers check c.IsAborted() first.
func archiveBeforeDelete(c *gin.Context, s *entity.Session, frm form.Selection, photos entity.Photos) (entity.Photos, error) {
	uids := photos.Filter((*entity.Photo).IsActive).UIDs()

	if len(uids) == 0 {
		return photos, nil
	} else if !archivePhotoSelection(c, s, &form.Selection{Photos: uids}) {
		return nil, nil
	}

	return query.SelectedPhotosForSession(frm, s)
}

// deletablePhoto returns the current row of a photo if it matches the condition; tests may replace it.
var deletablePhoto = query.DeletablePhoto

// deletePhotosPermanently deletes the photos that are in the requested state when they are reached, using their
// current rows, and returns the deleted photos with the number of files removed. It stops at the first photo whose
// state cannot be read. The audit entry of each photo names the state the client requested.
func deletePhotosPermanently(c *gin.Context, s *entity.Session, photos entity.Photos, state photoDeleteState, requested string) (deleted entity.Photos, numFiles int) {
	entry := NewActivity(c, s, activity.ChannelDelete, activity.ActionDelete)
	entry.Status = http.StatusOK

	if entry.Data != nil {
		entry.Data["state"] = requested
	}

	for _, selected := range photos {
		// Delete only photos that are still in the requested state.
		p, err := deletablePhoto(selected.ID, state.cond)

		if err != nil {
			log.Errorf("archive: %s (%s)", clean.Log(selected.PhotoUID), clean.Error(err))
			break
		} else if p == nil {
			log.Infof("archive: skipped %s, no longer in the requested state", clean.Log(selected.PhotoUID))
			continue
		}

		// Report file deletion.
		event.AuditWarn([]string{ClientIP(c), "%s", "delete", "%s", "state %s"}, clean.LogQuote(s.UserName), clean.Log(path.Join(p.PhotoPath, p.PhotoName+"*")), requested)

		// Remove all related files from storage.
		n, err := photoprism.DeletePhotoRecorded(p, true, true, entry)

		numFiles += n

		if err != nil {
			log.Errorf("delete: %s", err)
		} else {
			deleted = append(deleted, p)
		}
	}

	return deleted, numFiles
}
