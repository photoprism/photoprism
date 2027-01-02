package photoprism

import (
	"errors"
	"slices"
	"time"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// RecordPhotoMerge returns a hook that records merged pictures if at least one of those that are removed existed before the
// specified start of the run, or at any time if it is zero. The entry names only these as removed.
func RecordPhotoMerge(actor activity.Actor, since time.Time) entity.PhotoMergeHook {
	return func(photos entity.Photos) func() {
		if !TracksPhotoChanges() || len(photos) < 2 {
			return func() {}
		}

		kept := photos[0].PhotoUID
		removed := existingPhotos(photos[1:], since)

		if len(removed) == 0 {
			return func() {}
		}

		t := TrackPhotos(actor, PhotoDetails|PhotoLabels|PhotoAlbums, kept)
		t.Add(PhotoFiles, func() ([]string, error) { return removed.UIDs(), nil })

		// The files of the removed pictures belong to the remaining one afterwards.
		file := photoFileUID(kept)

		return func() { t.recordMerge(kept, file, removed) }
	}
}

// photoFileUID returns the UID of the file that stands for a picture, or an empty string if there is none.
func photoFileUID(photoUID string) string {
	files, err := query.PhotoFileNames([]string{photoUID})

	if err != nil {
		event.SystemError([]string{"audit", "read names of files", status.Error(err)})
	}

	return files[photoUID].FileUID
}

// existingPhotos returns the pictures without those that the current run has created. One that an entry already names, e.g.
// because somebody has changed it meanwhile, is returned as well.
func existingPhotos(photos entity.Photos, since time.Time) entity.Photos {
	var fresh []string

	for _, p := range photos {
		if isFreshPhoto(p, since) {
			fresh = append(fresh, p.PhotoUID)
		}
	}

	named, err := query.AuditEventTargets(fresh)

	if err != nil {
		event.SystemError([]string{"audit", "find entries for merged pictures", status.Error(err)})
		return photos
	}

	return slices.DeleteFunc(slices.Clone(photos), func(p *entity.Photo) bool {
		return slices.Contains(fresh, p.PhotoUID) && !slices.Contains(named, p.PhotoUID)
	})
}

// isFreshPhoto reports whether a picture was created since the specified time, and its details were neither edited nor
// optimized. When in doubt, e.g. without a time, it is not fresh.
func isFreshPhoto(p *entity.Photo, since time.Time) bool {
	// A creation time restored from a backup can be in the future.
	return !since.IsZero() && p.EditedAt == nil && p.CheckedAt == nil && !p.CreatedAt.Before(since) && !p.CreatedAt.After(time.Now())
}

// recordMerge records what a merge has changed: the values that the remaining picture has gained, the title and caption
// of the removed ones, and the files that were moved. The file is that which stands for the remaining picture.
func (t *PhotoTracker) recordMerge(kept, file string, removed entity.Photos) {
	if t == nil {
		return
	}

	var gone []string

	// A statement can have failed, so only those that are removed now are recorded as such.
	if err := entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid IN (?) AND deleted_at IS NOT NULL", removed.UIDs()).
		Pluck("photo_uid", &gone).Error; err != nil {
		t.err = errors.Join(t.err, err)
	}

	items, ok := t.compare(activity.ActionMerge, 0)

	if !ok || len(items) == 0 && len(gone) == 0 {
		return
	}

	target := activity.Target{UID: kept}
	moved := make(map[string][]activity.Target)

	for _, item := range items {
		if item.FileUID == "" {
			target.Changes = item.Changes
		} else if item.PhotoUID != kept {
			moved[item.PhotoUID] = append(moved[item.PhotoUID], activity.Target{UID: item.FileUID, Changes: item.Changes})
		}
	}

	targets := []activity.Target{target}

	// This file is a target as well, so that it is named with those that were moved.
	if file != "" {
		targets = append(targets, activity.Target{UID: file})
	}

	count := 1

	for _, photo := range removed {
		var lost changes.Changes

		if slices.Contains(gone, photo.PhotoUID) {
			lost = lostValues(photo)
		} else if len(moved[photo.PhotoUID]) == 0 {
			continue
		}

		count++
		targets = append(append(targets, activity.Target{UID: photo.PhotoUID, Changes: lost}), moved[photo.PhotoUID]...)
	}

	e := photoEntry(t.actor, activity.ActionMerge, 0)
	e.Targets, e.Data = targets, map[string]any{"count": count, "into": kept}

	activity.Record(AddFileNames(e))
}

// lostValues returns the title and caption of a removed picture, if it has any, with their source.
func lostValues(photo *entity.Photo) changes.Changes {
	lost := make(changes.Changes, 2)

	if photo.PhotoTitle != "" {
		lost["Title"] = changes.Change{Old: photo.PhotoTitle, New: "", OldSrc: photo.TitleSrc, NewSrc: photo.TitleSrc}
	}

	if photo.PhotoCaption != "" {
		lost["Caption"] = changes.Change{Old: photo.PhotoCaption, New: "", OldSrc: photo.CaptionSrc, NewSrc: photo.CaptionSrc}
	}

	return lost
}
