package query

import (
	"slices"

	"github.com/photoprism/photoprism/internal/entity"
)

// photoVisionStatesBatch overrides the number of photo IDs that PhotoVisionStates passes to one query
// if it is positive, e.g. in tests; otherwise BatchSize applies.
var photoVisionStatesBatch = 0

// PhotoVisionState holds the fields of a photo that decide whether a vision run has work to do for it.
type PhotoVisionState struct {
	ID              uint   `gorm:"column:id"`
	PhotoCaption    string `gorm:"column:photo_caption"`
	CaptionSrc      string `gorm:"column:caption_src"`
	PhotoPrivate    bool   `gorm:"column:photo_private"`
	GeneratedLabels bool   `gorm:"column:generated_labels"`
}

// ShouldGenerateCaption reports whether a caption from src may be generated without force,
// as Photo.ShouldGenerateCaption does for the loaded photo.
func (s PhotoVisionState) ShouldGenerateCaption(src entity.Src) bool {
	photo := entity.Photo{PhotoCaption: s.PhotoCaption, CaptionSrc: s.CaptionSrc}
	return photo.ShouldGenerateCaption(src, false)
}

// generatedLabelSources returns the label sources that Photo.ShouldGenerateLabels counts as generated.
func generatedLabelSources() []string {
	sources := make([]string, 0, len(entity.SrcGenerated))

	for src, priority := range entity.SrcGenerated {
		if priority > 0 {
			sources = append(sources, src)
		}
	}

	slices.Sort(sources)

	return sources
}

// PhotoVisionStates returns the vision state of the photos with the specified IDs, keyed by ID, including
// soft-deleted photos. GeneratedLabels is true when Photo.ShouldGenerateLabels(false) would return false.
func PhotoVisionStates(photoIDs []uint) (map[uint]PhotoVisionState, error) {
	result := make(map[uint]PhotoVisionState, len(photoIDs))

	if len(photoIDs) == 0 {
		return result, nil
	}

	generated := generatedLabelSources()
	batch := BatchSize()

	if photoVisionStatesBatch > 0 {
		batch = photoVisionStatesBatch
	}

	for start := 0; start < len(photoIDs); start += batch {
		var rows []PhotoVisionState

		if err := UnscopedDb().Table(entity.Photo{}.TableName()).
			Select("photos.id, photos.photo_caption, photos.caption_src, photos.photo_private, "+
				"EXISTS (SELECT 1 FROM photos_labels pl WHERE pl.photo_id = photos.id AND pl.uncertainty < 100 "+
				"AND (pl.label_src IN (?) OR (pl.label_src = ? AND photos.caption_src IN (?)))) AS generated_labels",
				generated, entity.SrcCaption, generated).
			Where("photos.id IN (?)", photoIDs[start:min(start+batch, len(photoIDs))]).
			Scan(&rows).Error; err != nil {
			return result, err
		}

		for _, row := range rows {
			result[row.ID] = row
		}
	}

	return result, nil
}
