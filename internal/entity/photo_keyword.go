package entity

import (
	"errors"
	"slices"

	"gorm.io/gorm/clause"
)

// PhotoKeyword represents the many-to-many relation between Photo and Keyword.
type PhotoKeyword struct {
	PhotoID   uint `gorm:"primaryKey;autoIncrement:false;size:32"`
	KeywordID uint `gorm:"primaryKey;autoIncrement:false;index;size:32"`
}

// TableName returns the entity table name.
func (PhotoKeyword) TableName() string {
	return "photos_keywords"
}

// NewPhotoKeyword returns a new PhotoKeyword relation ready for persistence.
func NewPhotoKeyword(photoID, keywordID uint) *PhotoKeyword {
	result := &PhotoKeyword{
		PhotoID:   photoID,
		KeywordID: keywordID,
	}

	return result
}

// Create inserts a new row to the database.
func (m *PhotoKeyword) Create() error {
	return Db().Create(m).Error
}

// Delete removes the keyword reference.
func (m *PhotoKeyword) Delete() error {
	return Db().Delete(m).Error
}

// SetPhotoKeywords assigns the keywords to the photo and removes all others. It compares them with the stored
// rows and writes only the differences, first those to be removed, retrying after a deadlock. It reports whether
// there were any.
func SetPhotoKeywords(photoId uint, keywordIds []uint) (changed bool, err error) {
	if photoId == 0 {
		return false, errors.New("invalid photo id")
	}

	var stored []uint

	if err = UnscopedDb().Model(&PhotoKeyword{}).Where("photo_id = ?", photoId).Pluck("keyword_id", &stored).Error; err != nil {
		return false, err
	}

	var added []PhotoKeyword

	for _, id := range keywordIds {
		if !slices.Contains(stored, id) {
			added = append(added, *NewPhotoKeyword(photoId, id))
		}
	}

	removed := slices.DeleteFunc(stored, func(id uint) bool { return slices.Contains(keywordIds, id) })

	for batch := range slices.Chunk(removed, BatchSize()) {
		err = errors.Join(err, RetryDeadlock("remove photo keywords", func() error {
			return UnscopedDb().Where("photo_id = ? AND keyword_id IN (?)", photoId, batch).Delete(&PhotoKeyword{}).Error
		}))
	}

	// Different words may have the same keyword, and another save may have added a row in the meantime.
	for batch := range slices.Chunk(added, BatchSize()) {
		err = errors.Join(err, RetryDeadlock("add photo keywords", func() error {
			return UnscopedDb().Clauses(clause.OnConflict{DoNothing: true}).Create(&batch).Error
		}))
	}

	return len(removed) > 0 || len(added) > 0, err
}
