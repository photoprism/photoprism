package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/dustin/go-humanize/english"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/thumb/crop"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/i18n"
)

// Checks if background worker runs less than once per hour.
func wakeupIntervalTooHigh(c *gin.Context) bool {
	if conf := get.Config(); conf.Unsafe() {
		return false
	} else if i := conf.WakeupInterval(); i > time.Hour {
		Abort(c, http.StatusForbidden, i18n.ErrWakeupInterval, i.String())
		return true
	} else {
		return false
	}
}

// faceMigrationRunning refuses a request with 409 while a face migration holds the lock, and
// reports whether it did.
//
// A migration replaces every face cluster in one transaction, so these rows are the migration's
// for its duration. The refusal is the response rather than a log line: an authenticated caller
// can repeat it, and the operator running the migration already has its own output.
func faceMigrationRunning(c *gin.Context) bool {
	if get.Config().FacesLocked() == "" {
		return false
	}

	log.Debugf("faces: refused %s while a migration is running", clean.Log(c.FullPath()))
	AbortMigrationInProgress(c)

	return true
}

// findFileMarker returns the file and marker entity matching the api request for an authorized session.
func findFileMarker(c *gin.Context, s *entity.Session) (file *entity.File, marker *entity.Marker, err error) {
	// Check feature flags.
	conf := get.Config()
	if !conf.Settings().Features.People {
		AbortFeatureDisabled(c)
		return nil, nil, errors.New("feature disabled")
	}

	// Find marker.
	if uid := c.Param("marker_uid"); uid == "" {
		AbortBadRequest(c)
		return nil, nil, errors.New("bad request")
	} else if marker, err = query.MarkerByUID(uid); err != nil {
		AbortEntityNotFound(c)
		return nil, nil, fmt.Errorf("uid %s %s", uid, err)
	} else if marker.FileUID == "" {
		AbortEntityNotFound(c)
		return nil, marker, errors.New("marker file missing")
	}

	// Find the file, limited to the file's photo within the session's shared scope.
	file, ok := findSessionFile(c, s, marker.FileUID, "faces", "find marker file")

	if !ok {
		return nil, marker, errors.New("marker file not found")
	}

	// A marker naming a person the session may not see is reported as not found, so a write cannot
	// answer with an identity a read withholds. Not found rather than forbidden, matching how the
	// subject handlers answer for the same person.
	if marker.WithheldFromSession(s) {
		AbortEntityNotFound(c)
		return file, marker, errors.New("marker withheld")
	}

	return file, marker, nil
}

// markerSubjectSrcAccepted reports whether a marker request may name a face with the subject source it
// carries. A request without a name, or with the stored name and source, chooses no new name or source,
// and the automatic source applies no name.
func markerSubjectSrcAccepted(name, subjSrc string, frm form.Marker) bool {
	if n := clean.Name(frm.MarkerName); n == "" || n == clean.Name(name) && frm.SubjSrc == subjSrc || frm.SubjSrc == entity.SrcAuto {
		return true
	}

	return entity.SrcSubjects[frm.SubjSrc] >= entity.SrcPriority[entity.SrcBatch]
}

// CreateMarker adds a new file area marker to assign faces or other subjects.
//
// See internal/form/marker.go for the values required to create a new marker.
//
//	@Tags		Files
//	@Produce	json
//	@Success	201								{object}	entity.Marker
//	@Failure	400,401,403,404,409,413,429,500	{object}	i18n.Response
//	@Router		/api/v1/markers [post]
func CreateMarker(router *gin.RouterGroup) {
	router.POST("/markers", func(c *gin.Context) {
		s := Auth(c, acl.ResourceFiles, acl.ActionUpdate)

		// Abort if permission is not granted.
		if s.Abort(c) {
			return
		}

		// Abort if a face migration is replacing the clusters this would write to.
		if faceMigrationRunning(c) {
			return
		}

		// Initialize form.
		frm := form.Marker{
			FileUID:       "",
			MarkerType:    entity.MarkerFace,
			MarkerSrc:     entity.SrcManual,
			MarkerReview:  false,
			MarkerInvalid: false,
		}

		// Initialize form.
		LimitRequestBodyBytes(c, MaxMutationRequestBytes)

		if err := c.BindJSON(&frm); err != nil {
			if IsRequestBodyTooLarge(err) {
				AbortRequestTooLarge(c, i18n.ErrBadRequest)
				return
			}

			AbortBadRequest(c, err)
			return
		}

		// Find the related file, limited to the file's photo within the session's shared scope.
		file, ok := findSessionFile(c, s, frm.FileUID, "faces", "create marker")

		if !ok {
			return
		} else if file.FileHash == "" {
			// Require a file with a hash for the marker thumbnail.
			AbortEntityNotFound(c)
			return
		}

		// Validate form values.
		if err := frm.Validate(); err != nil {
			AbortBadRequest(c, err)
			return
		} else if frm.W <= 0 || frm.H <= 0 {
			log.Errorf("faces: width and height must be greater than zero")
			AbortBadRequest(c)
			return
		} else if !markerSubjectSrcAccepted("", entity.SrcAuto, frm) {
			log.Debugf("faces: cannot name marker with subject source %s", clean.Log(entity.SrcString(frm.SubjSrc)))
			AbortBadRequest(c)
			return
		}

		if frm.MarkerSrc != entity.SrcManual || frm.MarkerType != entity.MarkerFace {
			AbortBadRequest(c)
			return
		}

		// Create new face marker area.
		area := crop.NewArea("face", frm.X, frm.Y, frm.W, frm.H)

		// Create new marker entity.
		marker := entity.NewMarker(*file, area, "", entity.SrcManual, entity.MarkerFace, entity.MarkerSize(area, *file), 100)

		// Apply the requested review state.
		marker.MarkerReview = frm.MarkerReview

		changed := trackPhotos(c, s, photoprism.PhotoDetails|photoprism.PhotoPeople|photoprism.PhotoItems, file.PhotoUID)
		defer recordPhotos(c, changed, activity.ActionPhoto)()

		// Update marker from form values.
		if err := marker.Create(); err != nil {
			AbortBadRequest(c, err)
			return
		}

		// Update marker subject if a name was provided.
		if strings.TrimSpace(frm.MarkerName) == "" {
			log.Infof("faces: added new %s marker", clean.Log(marker.MarkerType))
		} else if changed, saveErr := marker.SaveForm(frm); saveErr != nil {
			log.Errorf("faces: %s (update marker)", saveErr)
			AbortSaveFailed(c)
			return
		} else if changed {
			if updateErr := query.UpdateSubjectCovers(true); updateErr != nil {
				log.Errorf("faces: %s (update covers)", updateErr)
			}

			if updateErr := entity.UpdateSubjectCounts(true); updateErr != nil {
				log.Errorf("faces: %s (update counts)", updateErr)
			}
		}

		// Update photo metadata.
		if !file.FilePrimary {
			log.Infof("faces: skipped updating photo for non-primary file")
		} else if p, err := query.PhotoByUID(file.PhotoUID); err != nil {
			log.Errorf("faces: %s (find photo)", err)
		} else if err := p.GenerateAndSaveTitle(); err != nil {
			log.Errorf("faces: %s (update photo title)", err)
		} else {
			// Publish updated photo entity.
			PublishPhotoEvent(StatusUpdated, file.PhotoUID)
		}

		// Display success message.
		event.SuccessMsg(i18n.MsgChangesSaved)

		// Return new marker with location header.
		header.SetLocation(c, c.FullPath(), marker.MarkerUID)
		c.JSON(http.StatusCreated, marker.RedactForSession(s))
	})
}

// UpdateMarker updates an existing file area marker to assign faces or other subjects.
//
//	@Summary	update a marker (face/subject region)
//	@Id			UpdateMarker
//	@Tags		Files
//	@Accept		json
//	@Produce	json
//	@Param		marker_uid					path		string		true	"marker uid"
//	@Param		marker						body		form.Marker	true	"marker properties"
//	@Success	200							{object}	entity.Marker
//	@Failure	400,401,403,404,409,413,429	{object}	i18n.Response
//	@Router		/api/v1/markers/{marker_uid} [put]
func UpdateMarker(router *gin.RouterGroup) {
	router.PUT("/markers/:marker_uid", func(c *gin.Context) {
		// Authorized before the lock, so a request that is refused never holds it.
		s := Auth(c, acl.ResourceFiles, acl.ActionUpdate)

		if s.Abort(c) {
			return
		}

		// Abort if workers runs less than once per hour.
		if wakeupIntervalTooHigh(c) {
			return
		}

		// Read before the lock, so a body that arrives slowly is not waited for under it.
		body, ok := readRequestBody(c, MaxMutationRequestBytes)

		if !ok {
			return
		}

		// Abort if another update is running.
		if err := mutex.UpdatePeople.Start(); err != nil {
			AbortBusy(c)
			return
		}

		defer mutex.UpdatePeople.Stop()

		file, marker, err := findFileMarker(c, s)

		if err != nil {
			log.Debugf("faces: %s (find marker to update)", err)
			return
		}

		// Abort if a face migration is replacing the clusters this would write to.
		if faceMigrationRunning(c) {
			return
		}

		// Initialize form.
		frm, err := form.NewMarker(*marker)

		if err != nil {
			log.Errorf("faces: %s (create marker form)", err)
			AbortSaveFailed(c)
			return
		}

		if err = binding.JSON.BindBody(body, &frm); err != nil {
			log.Errorf("faces: %s (bind marker form)", err)
			AbortBadRequest(c, err)
			return
		}

		// Validate form values.
		if err = frm.Validate(); err != nil {
			log.Errorf("faces: %s (validate updated marker)", err)
			AbortBadRequest(c, err)
			return
		} else if !markerSubjectSrcAccepted(marker.MarkerName, marker.SubjSrc, frm) {
			log.Debugf("faces: cannot name marker with subject source %s", clean.Log(entity.SrcString(frm.SubjSrc)))
			AbortBadRequest(c)
			return
		}

		photoChanges := trackPhotos(c, s, photoprism.PhotoDetails|photoprism.PhotoPeople|photoprism.PhotoItems, file.PhotoUID)

		// A name also applies to the other faces in the cluster.
		if clean.Name(frm.MarkerName) != "" && (frm.MarkerName != marker.MarkerName || marker.SubjUID == "") {
			photoChanges.Add(photoprism.PhotoPeople, facePhotos(marker.FaceID, ""))
		}

		defer recordPhotos(c, photoChanges, activity.ActionPhoto)()

		// A new name can rename the person in all pictures, or name the cluster.
		renamed := trackItems(c, s, activity.ChannelSubject, marker.SubjUID, photoprism.FaceTarget(marker.FaceID))
		defer func() { renamed.RecordUpdates(c.Writer.Status()) }()

		// Update marker from form values.
		if changed, saveErr := marker.SaveForm(frm); saveErr != nil {
			log.Errorf("faces: %s (update marker)", saveErr)
			AbortSaveFailed(c)
			return
		} else if changed {
			if marker.FaceID != "" && marker.SubjUID != "" && entity.SrcSubjects[marker.SubjSrc] >= entity.SrcPriority[entity.SrcBatch] {
				if res, err := get.Faces().OptimizeFor(marker.SubjUID); err != nil {
					log.Errorf("faces: %s (optimize)", err)
				} else if res.Merged > 0 {
					log.Infof("faces: merged %s", english.Plural(res.Merged, "cluster", "clusters"))
				}
			}

			if updateErr := query.UpdateSubjectCovers(true); updateErr != nil {
				log.Errorf("faces: %s (update covers)", updateErr)
			}

			if updateErr := entity.UpdateSubjectCounts(true); updateErr != nil {
				log.Errorf("faces: %s (update counts)", updateErr)
			}
		}

		// Update photo metadata.
		if !file.FilePrimary {
			log.Infof("faces: skipped updating photo for non-primary file")
		} else if p, err := query.PhotoByUID(file.PhotoUID); err != nil {
			log.Errorf("faces: %s (find photo)", err)
		} else if err := p.GenerateAndSaveTitle(); err != nil {
			log.Errorf("faces: %s (update photo title)", err)
		} else {
			// Notify clients.
			PublishPhotoEvent(StatusUpdated, file.PhotoUID)
		}

		// Display success message.
		event.SuccessMsg(i18n.MsgChangesSaved)

		// Return updated marker, shaped like a read: the name submitted here may resolve to a
		// person the session may not see.
		c.JSON(http.StatusOK, marker.RedactForSession(s))
	})
}

// ClearMarkerSubject removes the subject association from a marker.
//
//	@Summary	clear the subject of a marker
//	@Id			ClearMarkerSubject
//	@Tags		Files
//	@Produce	json
//	@Param		marker_uid				path		string	true	"marker uid"
//	@Success	200						{object}	entity.Marker
//	@Failure	400,401,403,404,409,429	{object}	i18n.Response
//	@Router		/api/v1/markers/{marker_uid}/subject [delete]
func ClearMarkerSubject(router *gin.RouterGroup) {
	router.DELETE("/markers/:marker_uid/subject", func(c *gin.Context) {
		// Authorized before the lock, so a request that is refused never holds it.
		s := Auth(c, acl.ResourceFiles, acl.ActionUpdate)

		if s.Abort(c) {
			return
		}

		// Abort if workers runs less than once per hour.
		if wakeupIntervalTooHigh(c) {
			return
		}

		// Abort if another update is running.
		if err := mutex.UpdatePeople.Start(); err != nil {
			AbortBusy(c)
			return
		}

		defer mutex.UpdatePeople.Stop()

		file, marker, err := findFileMarker(c, s)

		if err != nil {
			log.Debugf("faces: %s (find marker to clear subject)", err)
			return
		}

		// Abort if a face migration is replacing the clusters this would write to.
		if faceMigrationRunning(c) {
			return
		}

		changed := trackPhotos(c, s, photoprism.PhotoDetails|photoprism.PhotoPeople|photoprism.PhotoItems|photoprism.PhotoOrphans, file.PhotoUID)
		changed.Add(photoprism.PhotoPeople, facePhotos(marker.FaceID, ""))
		defer recordPhotos(c, changed, activity.ActionPhoto)()

		if err := marker.ClearSubject(entity.SrcManual); err != nil {
			log.Errorf("faces: %s (clear marker subject)", err)
			AbortSaveFailed(c)
			return
		} else if err := query.UpdateSubjectCovers(true); err != nil {
			log.Errorf("faces: %s (update covers)", err)
		} else if err := entity.UpdateSubjectCounts(true); err != nil {
			log.Errorf("faces: %s (update counts)", err)
		}

		// Update photo metadata.
		if !file.FilePrimary {
			log.Infof("faces: skipped updating photo for non-primary file")
		} else if p, err := query.PhotoByUID(file.PhotoUID); err != nil {
			log.Errorf("faces: %s (find photo)", err)
		} else if err := p.GenerateAndSaveTitle(); err != nil {
			log.Errorf("faces: %s (update photo title)", err)
		} else {
			// Notify clients.
			PublishPhotoEvent(StatusUpdated, file.PhotoUID)
		}

		event.SuccessMsg(i18n.MsgChangesSaved)

		c.JSON(http.StatusOK, marker.RedactForSession(s))
	})
}
