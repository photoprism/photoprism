package entity

import (
	"errors"
	"reflect"
	"slices"
	"time"

	"gorm.io/gorm"
)

// NeedsRefresh reports whether the photo was changed or added since the metadata worker last checked it.
func (m *Photo) NeedsRefresh() bool {
	return m.CheckedAt == nil
}

// MarkPhotosForRefresh makes the metadata worker refresh the photos in its next run, retrying after a deadlock.
func MarkPhotosForRefresh(ids []uint) (err error) {
	for batch := range slices.Chunk(ids, BatchSize()) {
		err = errors.Join(err, RetryDeadlock("mark photos for refresh", func() error {
			return UnscopedDb().Model(&Photo{}).Where("id IN (?)", batch).UpdateColumn("checked_at", nil).Error
		}))
	}

	return err
}

// Outdated reports whether the stored photo was saved, changed its state, was marked to be checked again, or was
// deleted permanently after it was loaded.
func (m *Photo) Outdated() (bool, error) {
	stored := Photo{}

	// Not every change of the state also changes the update time.
	if err := UnscopedDb().Select("updated_at", "checked_at", "deleted_at", "photo_private", "photo_favorite", "photo_stack").
		Take(&stored, "id = ?", m.ID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return true, nil
	} else if err != nil {
		return false, err
	}

	return stored.UpdatedAt.After(m.UpdatedAt) ||
		stored.CheckedAt == nil && m.CheckedAt != nil ||
		stored.DeletedAt.Valid != m.DeletedAt.Valid ||
		stored.PhotoPrivate != m.PhotoPrivate ||
		stored.PhotoFavorite != m.PhotoFavorite ||
		stored.PhotoStack != m.PhotoStack, nil
}

// Optimize updates picture metadata, enriching titles, keywords, and locations according to the supplied flags.
// If the picture needs a refresh, or this is forced, it first updates the labels assigned by its texts. It reports
// an update if the picture, its labels, or its keywords have changed.
func (m *Photo) Optimize(mergeMeta, mergeUuid, estimateLocation, force bool, hooks ...PhotoMergeHook) (updated bool, merged Photos, err error) {
	if !m.HasID() {
		return false, merged, errors.New("photo: cannot maintain, id is empty")
	}

	// Keep a snapshot so we can detect whether anything changed.
	current := *m

	if m.HasLatLng() && !m.HasLocation() {
		m.UpdateLocation()
	}

	if original, photos, mergeErr := m.Merge(mergeMeta, mergeUuid, hooks...); mergeErr != nil {
		return updated, merged, mergeErr
	} else if len(photos) > 0 && original.ID == m.ID {
		merged = photos

		// The labels of the merged photos now belong to this one.
		m.PreloadLabels("Label.LabelCategories")
		current.Labels = m.Labels
	} else if len(photos) > 0 && original.ID != m.ID {
		return false, photos, nil
	}

	refresh := force || m.NeedsRefresh()

	// The photo must be checked again if this fails, as its labels are not updated otherwise.
	if refresh {
		if err = m.UpdateLabels(); err != nil {
			return false, merged, err
		}

		// Labels are stored separately, so a change does not require saving the photo.
		updated = !reflect.DeepEqual(m.Labels, current.Labels)
		current.Labels = m.Labels
	}

	// Estimate the location if it is unknown and this feature is enabled.
	if estimateLocation && SrcPriority[m.PlaceSrc] <= SrcPriority[SrcEstimate] {
		m.EstimateLocation(force)
	}

	// Get image classification labels.
	labels := m.ClassifyLabels()

	m.UpdateDateFields()

	if updateErr := m.GenerateTitle(labels); updateErr != nil {
		log.Info(updateErr)
	}

	if changed, indexErr := m.updateKeywords(); indexErr != nil {
		log.Errorf("photo: %s", indexErr.Error())
	} else if changed {
		updated = true
	}

	// Hidden photos get a new score when they have a valid primary file again.
	if m.PhotoQuality >= 0 || m.hasValidPrimary() {
		m.PhotoQuality = m.QualityScore()
	}

	checked := Now()
	unchanged := reflect.DeepEqual(*m, current)

	// A photo that was changed in the meantime keeps its new values, and is refreshed in the next run.
	if refresh || updated || !unchanged {
		if outdated, findErr := m.Outdated(); findErr != nil {
			return updated, merged, findErr
		} else if outdated {
			return updated, merged, m.Update("CheckedAt", nil)
		}
	}

	// Skip persistence when nothing changed besides the indexing timestamps.
	if unchanged {
		return updated, merged, m.setChecked(checked)
	}

	// Ensure IndexedAt remains set even when CheckedAt gets refreshed.
	m.IndexedAt = m.Indexed()
	m.CheckedAt = &checked

	// Persist the updated metadata to the database.
	return true, merged, m.Save()
}

// setChecked stores when the photo was checked, unless it was marked to be checked again since it was loaded.
func (m *Photo) setChecked(checked time.Time) error {
	stmt := UnscopedDb().Model(m)

	if m.CheckedAt != nil {
		stmt = stmt.Where("checked_at IS NOT NULL")
	}

	return stmt.UpdateColumns(Values{"IndexedAt": m.Indexed(), "CheckedAt": &checked}).Error
}
