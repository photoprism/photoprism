package batch

import (
	"errors"
	"fmt"
	"time"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/txt"
)

// PhotoSaveRequest bundles the context required to persist a batch update for a single photo.
type PhotoSaveRequest struct {
	Photo  *entity.Photo
	Form   *form.Photo
	Values *PhotosForm

	// LabelsChanged reports whether labels were added, removed, or rejected.
	LabelsChanged bool
}

// SaveBatchResult describes the outcome of PrepareAndSavePhotos so callers can publish events
// and build responses without re-walking the selection.
type SaveBatchResult struct {
	Requests     []*PhotoSaveRequest
	Results      []bool
	Preloaded    map[string]*entity.Photo
	UpdatedCount int
	SavedAny     bool
	Stats        MutationStats
}

// MutationStats captures how many photos received supporting mutations and
// how many errors occurred while applying them.
type MutationStats struct {
	AlbumMutations int
	LabelMutations int
	AlbumErrors    int
	LabelErrors    int
}

// ErrBatchEditBusy is returned when another batch edit is already running.
var ErrBatchEditBusy = errors.New("edit already running")

// ErrBatchEditCanceled is returned when a batch edit was canceled (e.g. during shutdown).
var ErrBatchEditCanceled = errors.New("edit canceled")

// NewPhotoSaveRequest converts the batch values into a form.Photo and bundles it with the
// target entity so callers outside this package do not have to depend on ConvertToPhotoForm.
func NewPhotoSaveRequest(photo *entity.Photo, values *PhotosForm) (*PhotoSaveRequest, error) {
	if values == nil {
		return nil, fmt.Errorf("batch: values are required")
	}

	frm, err := ConvertToPhotoForm(photo, values)
	if err != nil {
		return nil, err
	}

	return &PhotoSaveRequest{Photo: photo, Form: frm, Values: values}, nil
}

// PreparePhotoSaveRequests converts the given selection into save requests, ensuring each photo
// entity is hydrated and album/label actions are applied once per selection. The returned map is
// the (possibly newly populated) preloaded set so callers can reuse it for response rendering.
// Albums it creates record userUid, the UID of the user who sent the request, as their creator.
func PreparePhotoSaveRequests(photos search.PhotoResults, preloaded map[string]*entity.Photo, values *PhotosForm, userUid string) ([]*PhotoSaveRequest, map[string]*entity.Photo, MutationStats) {
	if values == nil {
		return nil, preloaded, MutationStats{}
	}

	// Pre-create any album/label add targets so Apply* can reuse resolved UIDs per photo.
	resolveBatchItemValues(values, userUid)

	if preloaded == nil {
		preloaded = map[string]*entity.Photo{}
	}

	log.Infof("batch: updating %d photos", len(photos))

	saveRequests := make([]*PhotoSaveRequest, 0, len(photos))
	stats := MutationStats{}

	for _, result := range photos {
		photoID := result.PhotoUID

		if photoID == "" {
			continue
		}

		fullPhoto := preloaded[photoID]

		if fullPhoto == nil {
			loaded, err := query.PhotoPreloadByUID(photoID)
			if err != nil {
				log.Errorf("batch: failed to load photo %s: %s", photoID, err)
				continue
			}
			fullPhoto = &loaded
			preloaded[photoID] = fullPhoto
		}

		saveReq, err := NewPhotoSaveRequest(fullPhoto, values)

		if err != nil {
			log.Errorf("batch: failed to build save request for photo %s: %s", photoID, err)
			continue
		}

		saveRequests = append(saveRequests, saveReq)

		if values.Albums.Action == ActionUpdate {
			if errs := ApplyAlbums(fullPhoto, values.Albums); errs != nil {
				log.Errorf("batch: failed to update albums for photo %s: (%s)", photoID, errs)
				stats.AlbumErrors += len(errs)
			}

			if len(values.Albums.Items) > 0 {
				stats.AlbumMutations++
			}
		}

		if values.Labels.Action == ActionUpdate {
			changed, errs := ApplyLabels(fullPhoto, values.Labels)
			saveReq.LabelsChanged = changed

			if errs != nil {
				log.Errorf("batch: failed to update labels for photo %s (%s)", photoID, errs)
				stats.LabelErrors += len(errs)
			}

			if len(values.Labels.Items) > 0 {
				stats.LabelMutations++
			}
		}
	}

	return saveRequests, preloaded, stats
}

// PrepareAndSavePhotos hydrates the photo selection, applies album/label mutations, builds save
// requests, and persists the changes in one step. It returns a SaveBatchResult so callers can run
// follow-up work (events, cache flushes) without re-querying state. Albums it creates record
// userUid as their creator.
func PrepareAndSavePhotos(photos search.PhotoResults, preloaded map[string]*entity.Photo, values *PhotosForm, userUid string) (*SaveBatchResult, error) {
	start := time.Now()
	result := &SaveBatchResult{Preloaded: preloaded}

	if values == nil {
		if result.Preloaded == nil {
			result.Preloaded = map[string]*entity.Photo{}
		}
		return result, nil
	}

	if err := mutex.BatchEdit.Start(); err != nil {
		return nil, ErrBatchEditBusy
	}

	defer mutex.BatchEdit.Stop()

	// Prevent concurrent metadata worker runs while batch updates are being applied.
	mutex.MetaWorker.Cancel()

	requests, preloaded, mutationStats := PreparePhotoSaveRequests(photos, result.Preloaded, values, userUid)

	result.Requests = requests
	result.Preloaded = preloaded
	result.Stats = mutationStats

	if len(requests) == 0 {
		return result, nil
	}

	saveResults, err := SavePhotos(requests)

	// The labels are stored already, also if saving the other values failed.
	markLabelChanges(requests, saveResults)

	if err != nil {
		return nil, err
	}

	result.Results = saveResults

	for i, saved := range saveResults {
		if saved {
			result.UpdatedCount++
			result.SavedAny = true
			log.Debugf("batch: successfully updated photo %s", requests[i].Photo.PhotoUID)
		}
	}

	// Regenerate the denormalized file search index for photos whose date or time zone changed,
	// so newest/oldest sorting reflects the new dates immediately; the batch save path otherwise
	// leaves files.time_index stale until the metadata worker runs. Done once per batch to keep
	// the per-photo work out of the save loop.
	if result.SavedAny && batchChangesTime(values) {
		photoIDs := make([]uint, 0, len(requests))
		for i, saved := range saveResults {
			if saved && requests[i] != nil && requests[i].Photo != nil && requests[i].Photo.ID > 0 {
				photoIDs = append(photoIDs, requests[i].Photo.ID)
			}
		}
		entity.RegenerateIndexForPhotoIDs(photoIDs)
	}

	var logFields []string

	if result.UpdatedCount > 0 {
		logFields = append(logFields, fmt.Sprintf("metadata (%d/%d)", result.UpdatedCount, len(photos)))
	}

	if result.Stats.LabelMutations > 0 {
		entry := fmt.Sprintf("labels (%d/%d)", result.Stats.LabelMutations, len(photos))
		if result.Stats.LabelErrors > 0 {
			entry = fmt.Sprintf("%s with %d errors", entry, result.Stats.LabelErrors)
		}
		logFields = append(logFields, entry)
	}

	if result.Stats.AlbumMutations > 0 {
		entry := fmt.Sprintf("albums (%d/%d)", result.Stats.AlbumMutations, len(photos))
		if result.Stats.AlbumErrors > 0 {
			entry = fmt.Sprintf("%s with %d errors", entry, result.Stats.AlbumErrors)
		}
		logFields = append(logFields, entry)
	}

	if len(logFields) > 0 {
		log.Infof("batch: updated photo %s [%s]", txt.JoinAnd(logFields), time.Since(start))
	} else {
		log.Infof("batch: no photos have been updated [%s]", time.Since(start))
	}

	// Update YAML backups for all albums referenced in the current batch request.
	if result.Stats.AlbumMutations > 0 {
		updateAlbumBackups(values)
	}

	return result, nil
}

// markLabelChanges makes the metadata worker refresh the photos whose labels have changed, unless saving other
// values has marked them already. Failures are only logged, since the changes have been saved.
func markLabelChanges(requests []*PhotoSaveRequest, saved []bool) {
	var photos []*entity.Photo
	var ids []uint

	for i, req := range requests {
		// The photo in memory does not tell whether the stored one is marked.
		if req != nil && req.LabelsChanged && req.Photo != nil && !saved[i] {
			photos = append(photos, req.Photo)
			ids = append(ids, req.Photo.ID)
		}
	}

	if err := entity.MarkPhotosForRefresh(ids); err != nil {
		log.Warnf("batch: %s (mark photos for refresh)", clean.Error(err))
		return
	}

	for _, photo := range photos {
		photo.CheckedAt = nil
	}
}

// batchChangesDate reports whether the batch updates any calendar date field (day, month, or year).
// It is the shared source of truth for the date-mutating field set: convert.go recomputes TakenAtLocal
// from it and batchChangesTime extends it with the time zone. Keep it aligned with the fields actually
// applied in convert.go so date and sort-order handling never silently drift apart.
func batchChangesDate(values *PhotosForm) bool {
	if values == nil {
		return false
	}

	return values.PhotoDay.Action == ActionUpdate ||
		values.PhotoMonth.Action == ActionUpdate ||
		values.PhotoYear.Action == ActionUpdate
}

// batchChangesTime reports whether the batch updates any date or time zone field, which requires
// regenerating the denormalized file search index so newest/oldest sorting reflects the new dates.
// The time zone is included on top of the date fields because it shifts the derived UTC instant (and
// thus the file sort key) even when the naive TakenAtLocal is left unchanged.
func batchChangesTime(values *PhotosForm) bool {
	return batchChangesDate(values) || (values != nil && values.TimeZone.Action == ActionUpdate)
}

// SavePhotos persists the batch updates described by the provided requests while skipping the
// heavyweight per-photo maintenance performed by entity.SavePhotoForm. It only updates the
// columns that actually changed, flags the photo for background metadata refresh by clearing
// CheckedAt, and updates the shared counts once per batch instead of once per photo.
func SavePhotos(requests []*PhotoSaveRequest) ([]bool, error) {
	results := make([]bool, len(requests))
	anySaved := false

	for i, req := range requests {
		if mutex.BatchEdit.Canceled() {
			return results, ErrBatchEditCanceled
		}

		saved, err := savePhoto(req)

		if err != nil {
			return results, err
		}

		results[i] = saved

		if saved {
			anySaved = true
		}
	}

	if anySaved {
		entity.UpdateCountsAsync()
	}

	return results, nil
}
