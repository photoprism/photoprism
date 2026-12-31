package api

import (
	"errors"
	iofs "io/fs"
	"net/http"
	"path/filepath"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/i18n"
)

// ChangeFileOrientation changes the orientation of a file.
//
//	@Summary	changes the orientation of a file
//	@Id			ChangeFileOrientation
//	@Tags		Files
//	@Accept		json
//	@Produce	json
//	@Success	200								{object}	entity.Photo
//	@Failure	400,401,403,404,409,413,429,500	{object}	i18n.Response
//	@Param		uid								path		string		true	"photo uid"
//	@Param		fileuid							path		string		true	"file uid"
//	@Param		file							body		form.File	true	"file orientation"
//	@Router		/api/v1/photos/{uid}/files/{fileuid}/orientation [put]
func ChangeFileOrientation(router *gin.RouterGroup) {
	router.PUT("/photos/:uid/files/:file_uid/orientation", func(c *gin.Context) {
		s := Auth(c, acl.ResourceFiles, acl.ActionUpdate)

		if s.Abort(c) {
			return
		}

		conf := get.Config()

		// Abort in read-only mode or if editing is disabled.
		if conf.ReadOnly() || !conf.Settings().Features.Edit {
			c.AbortWithStatusJSON(http.StatusForbidden, i18n.NewResponse(http.StatusForbidden, i18n.ErrReadOnly))
			return
		} else if conf.DisableExifTool() {
			c.AbortWithStatusJSON(http.StatusInternalServerError, "exiftool is disabled")
			return
		}

		photoUid := clean.UID(c.Param("uid"))
		fileUid := clean.UID(c.Param("file_uid"))

		// Limit the edit to a file of the photo in the request within the session scope.
		m, ok := findPhotoFile(c, s, photoUid, fileUid, "files", "change orientation")

		if !ok {
			return
		}

		// Init form with model values
		frm, err := form.NewFile(m)

		if err != nil {
			log.Errorf("files: %s (change orientation)", clean.Error(err))
			Abort(c, http.StatusInternalServerError, i18n.ErrSaveFailed)
			return
		}

		// Assign and validate request form values.
		LimitRequestBodyBytes(c, MaxMutationRequestBytes)

		if err = c.BindJSON(&frm); err != nil {
			if IsRequestBodyTooLarge(err) {
				AbortRequestTooLarge(c, i18n.ErrBadRequest)
				return
			}

			Abort(c, http.StatusBadRequest, i18n.ErrBadRequest)
			return
		}

		// Update orientation if it was changed.
		if m.Orientation() != frm.Orientation() {
			// Indexing must not run during a face migration, so nothing is changed while one holds the lock.
			if faceMigrationRunning(c) {
				return
			}

			fileName := photoprism.FileName(m.FileRoot, m.FileName)
			mf, fileErr := photoprism.NewMediaFile(fileName)

			// The original must exist.
			if fileErr != nil {
				// The cause is logged without the path, which names the file only by its base name.
				var pathErr *iofs.PathError

				if errors.As(fileErr, &pathErr) {
					fileErr = pathErr.Err
				}

				log.Errorf("files: %s (change orientation of %s)", clean.Error(fileErr), clean.Log(filepath.Base(m.FileName)))
				Abort(c, http.StatusNotFound, i18n.ErrFileNotFound)
				return
			}

			changed := trackPhotos(c, s, photoprism.PhotoFiles, m.PhotoUID)
			defer func() { changed.Record(activity.ActionFile, c.Writer.Status()) }()

			// Update file header.
			if fileErr = mf.ChangeOrientation(frm.Orientation()); errors.Is(fileErr, photoprism.ErrOrientationUnsupported) {
				log.Debugf("files: %s in %s (change orientation)", fileErr, clean.Log(mf.BaseName()))
				Abort(c, http.StatusBadRequest, i18n.ErrUnsupportedFormat)
				return
			} else if fileErr != nil {
				log.Errorf("files: %s in %s (change orientation)", clean.Error(fileErr), clean.Log(mf.BaseName()))
				Abort(c, http.StatusInternalServerError, i18n.ErrSaveFailed)
				return
			}

			// Update index.
			ind := get.Index()
			indOpt := photoprism.IndexOptionsSingle(conf)
			indOpt.Actor = ActivityActor(c, s)

			if res := ind.FileName(mf.FileName(), indOpt); res.Failed() {
				log.Errorf("file: %s in %s (change orientation)", res.Err, clean.Log(mf.BaseName()))

				AbortSaveFailed(c)

				// The original was changed, although the index does not have the new orientation yet.
				changed = nil
				photoprism.RecordPhotoChanges(ActivityActor(c, s), activity.ActionFile, c.Writer.Status(), []photoprism.PhotoChange{{
					PhotoUID: m.PhotoUID, FileUID: m.FileUID, Changes: changes.Changes{"Orientation": {Old: m.Orientation(), New: frm.Orientation()}},
				}})

				return
			}
		}

		// Return updated photo.
		p, err := query.PhotoPreloadByUID(m.PhotoUID)

		if err != nil {
			AbortEntityNotFound(c)
			return
		}

		PublishPhotoEvent(StatusUpdated, m.PhotoUID)

		p.RedactForSession(s)
		c.JSON(http.StatusOK, p)
	})
}
