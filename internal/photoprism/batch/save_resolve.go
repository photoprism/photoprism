package batch

import (
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/clean"
)

// resolveBatchItemValues pre-creates album and label references so later per-photo work only
// performs relation changes instead of issuing duplicate lookup/create queries for every photo.
// Albums it creates record userUid as their creator.
func resolveBatchItemValues(values *PhotosForm, userUid string) {
	if values == nil {
		return
	}

	resolveAlbumValues(&values.Albums, userUid)
	resolveLabelValues(&values.Labels)
}

// resolveAlbumValues pre-creates album UIDs for add actions so ApplyAlbums only performs
// membership changes instead of repeated title lookups.
func resolveAlbumValues(items *Items, userUid string) {
	if items == nil || items.Action != ActionUpdate {
		return
	}

	items.ResolveValuesByTitle(func(title, action string) string {
		if action != ActionAdd || title == "" {
			return ""
		}

		return ensureAlbumUID(title, userUid)
	})
}

// resolveLabelValues pre-creates label UIDs for add actions to avoid recreating the same
// labels per photo when batch updates run.
func resolveLabelValues(items *Items) {
	if items == nil || items.Action != ActionUpdate {
		return
	}

	items.ResolveValuesByTitle(func(title, action string) string {
		if action != ActionAdd || title == "" {
			return ""
		}

		return ensureLabelUID(title)
	})
}

// ensureAlbumUID returns the UID of the album with the provided title, restoring a deleted one or
// creating it with userUid as its creator. Returns an empty string on failure.
// The lookup is library-wide: Find limits it to the creator's albums once CreatedBy is set.
func ensureAlbumUID(title, userUid string) string {
	if title == "" {
		return ""
	}

	album := entity.NewUserAlbum(title, entity.AlbumManual, entity.DefaultOrderAlbum, entity.OwnerUnknown)

	if existing := album.Find(); existing != nil && existing.HasID() {
		if existing.Deleted() {
			if err := existing.Restore(); err != nil {
				log.Errorf("batch: failed to restore album %s: %s", clean.Log(title), err)
				return ""
			}
		}
		return existing.AlbumUID
	}

	album.CreatedBy = userUid

	if err := album.Create(); err != nil {
		log.Errorf("batch: failed to create album %s: %s", clean.Log(title), err)
		return ""
	}

	return album.AlbumUID
}

// ensureLabelUID resolves or creates a label for the given title and returns
// its UID, restoring deleted labels when necessary. Routes through
// FirstOrCreateLabel (homophone-safe) so distinct names sharing a slug stay distinct.
func ensureLabelUID(title string) string {
	if title == "" {
		return ""
	}

	label := entity.FirstOrCreateLabel(entity.NewLabel(title, 0))

	if label == nil || !label.HasUID() {
		log.Errorf("batch: failed to resolve label %s", clean.Log(title))
		return ""
	}

	if label.Deleted() {
		if restoreErr := label.Restore(); restoreErr != nil {
			log.Errorf("batch: failed to restore label %s: %s", clean.Log(title), restoreErr)
			return ""
		}
	}

	return label.LabelUID
}
