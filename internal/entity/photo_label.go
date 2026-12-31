package entity

import (
	"errors"

	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/ai/classify"
)

// PhotoLabels is a convenience alias for lists of PhotoLabel relations.
type PhotoLabels []PhotoLabel

// PhotoLabel represents the many-to-many relation between Photo and Label.
// Labels are weighted by uncertainty (100 - confidence).
type PhotoLabel struct {
	PhotoID     uint   `gorm:"primaryKey;autoIncrement:false;size:32" json:"PhotoID,omitempty" yaml:"PhotoID"`
	LabelID     uint   `gorm:"primaryKey;autoIncrement:false;index;size:32" json:"LabelID,omitempty" yaml:"LabelID"`
	LabelSrc    string `gorm:"type:bytes;size:8;" json:"LabelSrc,omitempty" yaml:"LabelSrc,omitempty"`
	Uncertainty int    `gorm:"type:int;size:16" json:"Uncertainty" yaml:"Uncertainty"`
	Topicality  int    `gorm:"type:int;size:16;default:0;" json:"Topicality" yaml:"Topicality,omitempty"`
	NSFW        int    `gorm:"type:int;size:16;column:nsfw;default:0;" json:"NSFW,omitempty" yaml:"NSFW,omitempty"`
	Photo       *Photo `gorm:"-:migration" json:"-" yaml:"-"`
	Label       *Label `gorm:"-:migration" json:"Label,omitempty" yaml:"-"`
}

// TableName returns the database table name for PhotoLabel.
func (PhotoLabel) TableName() string {
	return "photos_labels"
}

// NewPhotoLabel registers a new PhotoLabel relation with an uncertainty and source.
func NewPhotoLabel(photoID, labelID uint, uncertainty int, source string) *PhotoLabel {
	result := &PhotoLabel{
		PhotoID:     photoID,
		LabelID:     labelID,
		Uncertainty: uncertainty,
		LabelSrc:    source,
	}

	return result
}

// Updates mutates multiple columns in the database and clears cached copies, retrying after a deadlock.
func (m *PhotoLabel) Updates(values any) error {
	if m == nil {
		return errors.New("photo label must not be nil - you may have found a bug")
	} else if !m.HasID() {
		return errors.New("photo label ID must not be empty - you may have found a bug")
	}

	if err := RetryDeadlock("update photo label", func() error {
		return UnscopedDb().Model(m).UpdateColumns(values).Error
	}); err != nil {
		return err
	}

	FlushCachedPhotoLabel(m)
	return nil
}

// Update mutates a single column in the database and clears cached copies, retrying after a deadlock.
func (m *PhotoLabel) Update(attr string, value any) error {
	if m == nil {
		return errors.New("photo label must not be nil - you may have found a bug")
	} else if !m.HasID() {
		return errors.New("photo label ID must not be empty - you may have found a bug")
	}

	if err := RetryDeadlock("update photo label", func() error {
		return UnscopedDb().Model(m).UpdateColumn(attr, value).Error
	}); err != nil {
		return err
	}

	FlushCachedPhotoLabel(m)
	return nil
}

// Save updates the record in the database or inserts a new record if it does not already exist.
func (m *PhotoLabel) Save() error {
	if m.Photo != nil {
		// Clear the eager-loaded Photo pointer so GORM does not attempt to persist it again.
		m.Photo = nil
	}

	if m.Label == nil {
		// Do nothing.
	} else if !m.Label.SetName(m.Label.LabelName) {
		return ErrInvalidName
	}

	return Db().Save(m).Error
}

// Create inserts a new row into the database without touching cache state.
func (m *PhotoLabel) Create() error {
	FlushCachedPhotoLabel(m)
	return Db().Create(m).Error
}

// AfterCreate flushes the label cache once a relation has been persisted.
func (m *PhotoLabel) AfterCreate(tx *gorm.DB) error {
	FlushCachedPhotoLabel(m)
	return nil
}

// AfterUpdate flushes the label cache after a relation change.
func (m *PhotoLabel) AfterUpdate(tx *gorm.DB) (err error) {
	FlushCachedPhotoLabel(m)
	return
}

// Delete removes the label reference and clears the cache, retrying after a deadlock.
func (m *PhotoLabel) Delete() error {
	if err := RetryDeadlock("delete photo label", func() error {
		return Db().Delete(m).Error
	}); err != nil {
		return err
	}

	FlushCachedPhotoLabels(PhotoLabels{*m})
	return nil
}

// AfterDelete flushes the label cache when a label is deleted.
func (m *PhotoLabel) AfterDelete(tx *gorm.DB) (err error) {
	FlushCachedPhotoLabel(m)
	return
}

// PhotoLabelKeys returns the photo and label IDs of the labels that match the condition.
func PhotoLabelKeys(db *gorm.DB, query string, args ...any) (keys PhotoLabels, err error) {
	err = db.Model(&PhotoLabel{}).Select("photo_id, label_id").Where(query, args...).Find(&keys).Error
	return keys, err
}

// DeletePhotoLabels deletes the labels that match the condition, clears their cached copies, and returns how
// many were deleted, retrying after a deadlock. It reads the matching rows first, so nothing is written if
// there are none; use DeleteLabelAssignments for all rows of a label.
func DeletePhotoLabels(query string, args ...any) (deleted int64, err error) {
	keys, err := PhotoLabelKeys(UnscopedDb(), query, args...)

	if err != nil || len(keys) == 0 {
		return 0, err
	}

	if err = RetryDeadlock("delete photo labels", func() error {
		res := UnscopedDb().Where(query, args...).Delete(&PhotoLabel{})
		deleted = res.RowsAffected
		return res.Error
	}); err != nil {
		return 0, err
	}

	FlushCachedPhotoLabels(keys)

	return deleted, nil
}

// DeleteLabelAssignments removes a label from all photos and flushes the photo label cache, retrying after a
// deadlock.
func DeleteLabelAssignments(labelId uint) error {
	if labelId == 0 {
		return errors.New("invalid label id")
	}

	if err := RetryDeadlock("delete label assignments", func() error {
		return UnscopedDb().Where("label_id = ?", labelId).Delete(&PhotoLabel{}).Error
	}); err != nil {
		return err
	}

	FlushPhotoLabelCache()

	return nil
}

// HasID tests if both a photo and label ID are set.
func (m *PhotoLabel) HasID() bool {
	if m == nil {
		return false
	}

	return m.PhotoID > 0 && m.LabelID > 0
}

// CacheKey returns a string key for caching the entity.
func (m *PhotoLabel) CacheKey() string {
	return photoLabelCacheKey(m.PhotoID, m.LabelID)
}

// FirstOrCreatePhotoLabel returns the existing row, inserts a new row, or nil in case of errors.
func FirstOrCreatePhotoLabel(m *PhotoLabel) *PhotoLabel {
	if m == nil {
		return nil
	} else if !m.HasID() {
		return nil
	}

	// Try to find and return an existing label. Otherwise, create a new one and return it.
	if result, err := FindPhotoLabel(m.PhotoID, m.LabelID, true); err == nil {
		return result
	}

	// Drop stale negative cache entries before retrying through the database.
	FlushCachedPhotoLabel(m)

	if createErr := m.Create(); createErr == nil {
		return m
	} else if result, err := FindPhotoLabel(m.PhotoID, m.LabelID, false); err == nil {
		return result
	} else {
		log.Errorf("photo-label: %s (find or create)", createErr)
	}

	return nil
}

// FirstOrCreateStoredPhotoLabel works like FirstOrCreatePhotoLabel, but looks for the row in the database instead
// of the cache, since other processes may have changed it. Use it for labels that are added by users.
func FirstOrCreateStoredPhotoLabel(m *PhotoLabel) *PhotoLabel {
	FlushCachedPhotoLabel(m)

	return FirstOrCreatePhotoLabel(m)
}

// ClassifyLabel returns the label as a classify.Label.
func (m *PhotoLabel) ClassifyLabel() classify.Label {
	if m.Label == nil {
		log.Errorf("photo-label: classify label is nil (photo id %d, label id %d) - you may have found a bug", m.PhotoID, m.LabelID)
		return classify.Label{}
	}

	result := classify.Label{
		Name:           m.Label.LabelName,
		Source:         m.LabelSrc,
		Uncertainty:    m.Uncertainty,
		Topicality:     m.Topicality,
		Priority:       m.Label.LabelPriority,
		NSFW:           m.Label.LabelNSFW,
		NSFWConfidence: m.NSFW,
	}

	return result
}
