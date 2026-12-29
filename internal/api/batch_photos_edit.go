package api

import (
	"errors"
	"net/http"

	"github.com/dustin/go-humanize/english"
	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/batch"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// BatchPhotosEdit returns and updates the metadata of multiple photos.
//
//	@Summary	returns and updates the metadata of multiple photos
//	@Id			BatchPhotosEdit
//	@Tags		Photos
//	@Accept		json
//	@Produce	json
//	@Success	200							{object}	batch.PhotosResponse
//	@Failure	400,401,403,404,413,429,500	{object}	i18n.Response
//	@Param		Request						body		batch.PhotosRequest	true	"photos selection and values"
//	@Router		/api/v1/batch/photos/edit [post]
func BatchPhotosEdit(router *gin.RouterGroup) {
	router.Match(MethodsPutPost, "/batch/photos/edit", func(c *gin.Context) {
		// Require update permissions and access to all photos.
		s := AuthAccess(c, acl.ResourcePhotos, acl.ActionUpdate, acl.Permissions{acl.AccessAll})

		if s.Abort(c) {
			return
		}

		if featureBatchEdit.Disabled(c, s) {
			return
		}

		var frm batch.PhotosRequest

		// Assign and validate request form values.
		LimitRequestBodyBytes(c, MaxBatchPhotosEditBytes)

		if err := c.BindJSON(&frm); err != nil {
			if IsRequestBodyTooLarge(err) {
				AbortRequestTooLarge(c, i18n.ErrBadRequest)
				return
			}

			AbortBadRequest(c, err)
			return
		}

		if len(frm.Photos) == 0 {
			Abort(c, http.StatusBadRequest, i18n.ErrNoItemsSelected)
			return
		}

		if frm.Values != nil && !frm.Values.CoordinatesInRange() {
			Abort(c, http.StatusBadRequest, i18n.ErrBadRequest)
			return
		}

		// Fetch selected photos from database.
		photos, count, err := search.BatchPhotos(frm.Photos, s)

		log.Debugf("batch: %s selected for editing", english.Plural(count, "photo", "photos"))

		// Abort if the selection holds an entry that is not a photo UID, or the pictures could not be loaded.
		if errors.Is(err, search.ErrInvalidId) || errors.Is(err, form.ErrTooManyItems) {
			AbortBadRequest(c, err)
			return
		} else if err != nil {
			log.Errorf("batch: %s (load selection)", clean.Error(err))
			AbortUnexpectedError(c)
			return
		}

		var preloadedPhotos map[string]*entity.Photo

		if hydrated, preloadErr := query.PhotoPreloadByUIDs(photos.UIDs()); preloadErr != nil {
			log.Errorf("batch: %s (preload selection)", preloadErr)
			AbortUnexpectedError(c)
			return
		} else {
			preloadedPhotos = mapPhotosByUID(hydrated)
		}

		var (
			saveRequests []*batch.PhotoSaveRequest
			saveResults  []bool
			savedAny     bool
			mutated      bool
		)

		// Skip album changes the session may not make, and save the other values.
		if frm.Values != nil && batchAlbumChangesRequested(frm.Values) && !albumChangesAllowed(s) {
			auditAlbumChangesSkipped(c, s, "batch edit")
			frm.Values.Albums = batch.Items{Items: []batch.Item{}, Action: batch.ActionNone}
		}

		if frm.Values != nil {
			// What was saved is recorded even if an error is returned.
			changed := trackPhotos(c, s, photoprism.PhotoAll, photos.UIDs()...)
			record := recordPhotos(c, changed, activity.ActionBatch)
			defer record()

			outcome, saveErr := batch.PrepareAndSavePhotos(photos, preloadedPhotos, frm.Values, s.UserUID)

			// Another edit is running, whose changes are not those of this request.
			if errors.Is(saveErr, batch.ErrBatchEditBusy) {
				changed.Discard()
			}

			switch {
			case errors.Is(saveErr, batch.ErrBatchEditBusy), errors.Is(saveErr, batch.ErrBatchEditCanceled):
				log.Warnf("batch: %s (save)", saveErr)
				AbortBusy(c)
				return
			case saveErr != nil:
				log.Errorf("batch: %s (save)", saveErr)
				event.AuditErr([]string{ClientIP(c), "session %s", "batch edit", status.Error(saveErr)}, s.RefID)
				AbortUnexpectedError(c)
				return
			}

			record()

			saveRequests = outcome.Requests
			saveResults = outcome.Results
			preloadedPhotos = outcome.Preloaded
			savedAny = outcome.SavedAny
			mutated = savedAny || outcome.Stats.AlbumMutations > 0 || outcome.Stats.LabelMutations > 0

			if n := len(saveRequests); n > 0 && mutated {
				event.AuditInfo([]string{ClientIP(c), "session %s", "batch edit", "update %s", status.Succeeded},
					s.RefID, english.Plural(n, "picture", "pictures"))
			}
		}

		// Refresh selection if core metadata changed; albums and labels are automatically refreshed.
		if savedAny {
			if photos, _, err = search.BatchPhotos(frm.Photos, s); err != nil {
				log.Errorf("batch: %s (refresh selection)", clean.Error(err))
			}
		}

		// Create batch edit form values form from photo metadata using the refreshed entities so
		// the response reflects persisted album/label edits without issuing per-photo queries.
		batchFrm := batch.NewPhotosFormWithEntities(photos, preloadedPhotos)

		if len(saveResults) > 0 {
			for i, saved := range saveResults {
				if !saved {
					continue
				}

				photo := preloadedPhotos[saveRequests[i].Photo.PhotoUID]

				if photo == nil {
					photo = saveRequests[i].Photo
				}

				SaveSidecarYaml(photo)
			}

			if savedAny {
				UpdateClientConfig()
				FlushCoverCache()
			}
		}

		// Signal frontend caches (Photo._cache LRU and any future per-UID
		// consumers) to drop the affected entries; emitting one event for
		// the whole batch avoids the per-UID event storm that calling
		// PublishPhotoEvent for each photo would produce. Fires whenever any
		// mutation landed — including label/album-only changes that leave
		// SaveBatchResult.Results[i] false but still alter visible state.
		if mutated && len(saveRequests) > 0 {
			affectedUIDs := make([]string, 0, len(saveRequests))
			for _, req := range saveRequests {
				if req != nil && req.Photo != nil && req.Photo.PhotoUID != "" {
					affectedUIDs = append(affectedUIDs, req.Photo.PhotoUID)
				}
			}

			if len(affectedUIDs) > 0 {
				event.EntitiesUpdated("photos", affectedUIDs)
			}
		}

		// Return models and form values.
		data := batch.PhotosResponse{
			Models: photos,
			Values: batchFrm,
		}

		c.JSON(http.StatusOK, data)
	})
}

// mapPhotosByUID converts the provided list into a UID keyed lookup map so repeated
// selections can reuse already preloaded entities instead of querying again.
func mapPhotosByUID(photos entity.Photos) map[string]*entity.Photo {
	result := make(map[string]*entity.Photo, len(photos))

	for _, e := range photos {
		if e == nil || e.PhotoUID == "" {
			continue
		}
		result[e.PhotoUID] = e
	}

	return result
}

// batchAlbumChangesRequested reports whether the values add pictures to albums or remove them from albums.
func batchAlbumChangesRequested(values *batch.PhotosForm) bool {
	return values != nil && values.Albums.Action == batch.ActionUpdate &&
		len(values.Albums.GetItemsByActions([]batch.Action{batch.ActionAdd, batch.ActionRemove})) > 0
}
