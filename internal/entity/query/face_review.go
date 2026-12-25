package query

import (
	"errors"
	"slices"

	"github.com/photoprism/photoprism/internal/entity"
)

// FinalizeFaceReview refreshes only the affected primary photos and performs
// library-wide maintenance once, after all successful corrections or undos.
// Retain orphan subjects so an undo can restore the last marker of a person.
func FinalizeFaceReview(photoUIDs []string) error {
	entity.UpdateFaces.Store(true)
	var result error
	for page := range slices.Chunk(uniqueUIDs(photoUIDs), 100) {
		var photos entity.Photos
		if err := preloadPhotoAssociations(Db().Where("photo_uid IN ?", page)).Find(&photos).Error; err != nil {
			result = errors.Join(result, err)
			continue
		}
		if err := entity.RefreshFaceReviewMetadata(photos); err != nil {
			result = errors.Join(result, err)
		}
	}
	return errors.Join(result, UpdateSubjectCovers(true), entity.UpdateSubjectCounts(true))
}
