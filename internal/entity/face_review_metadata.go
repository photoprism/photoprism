package entity

import (
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/photoprism/photoprism/pkg/txt"
)

// RefreshFaceReviewMetadata processes a page of photos with their labels,
// details and locations preloaded. Resolve marker names once for both titles and
// keywords and avoid loading any face embeddings while reading the batch.
func RefreshFaceReviewMetadata(photos Photos) error {
	if len(photos) == 0 {
		return nil
	}
	ids := make([]uint, 0, len(photos))
	for _, p := range photos {
		ids = append(ids, p.ID)
	}

	var rows []struct {
		PhotoID    uint
		SubjUID    string
		MarkerName string
		SubjName   string
	}
	err := Db().Table("files f").
		Select("f.photo_id, m.subj_uid, m.marker_name, s.subj_name").
		Joins("JOIN markers m ON m.file_uid = f.file_uid AND m.marker_type = ? AND m.marker_invalid = FALSE", MarkerFace).
		Joins("LEFT JOIN subjects s ON s.subj_uid = m.subj_uid AND s.deleted_at IS NULL").
		Where("f.photo_id IN ? AND f.file_primary = TRUE AND f.deleted_at IS NULL AND f.file_missing = FALSE", ids).
		Order("f.photo_id, m.x, m.marker_uid").Scan(&rows).Error
	if err != nil {
		return err
	}
	withheld, err := FindWithheldPeople()
	if err != nil {
		return err
	}

	count := make(map[uint]int, len(photos))
	names := make(map[uint][]string, len(photos))
	for _, row := range rows {
		count[row.PhotoID]++
		// Apply the same visibility rule as Markers.SubjectNames, even for
		// unlinked markers and when a link and its carried name disagree.
		if withheld.Withholds(row.SubjUID, row.MarkerName) {
			continue
		}
		name := row.MarkerName
		if name == "" {
			name = row.SubjName
		}
		if name != "" {
			names[row.PhotoID] = append(names[row.PhotoID], name)
		}
	}

	// Load existing links once. A repeated edit or undo must use the actual
	// links even if an earlier bulk delete left the relation cache populated.
	var links []PhotoKeyword
	if err := Db().Where("photo_id IN ?", ids).Find(&links).Error; err != nil {
		return err
	}
	existing := make(map[uint][]uint, len(ids))
	for _, link := range links {
		existing[link.PhotoID] = append(existing[link.PhotoID], link.KeywordID)
	}
	var result error
	for _, p := range photos {
		people := txt.UniqueNames(names[p.ID])
		// A manual title is retained, but its caption may be automatic.
		_ = p.generateTitle(p.ClassifyLabels(), people)
		// A full Save would overwrite intervening edits to unrelated fields
		// and unnecessarily re-resolve the primary file. Guard the sources
		// in SQL as well, in case a manual edit arrived during the batch.
		values := Values{"photo_faces": count[p.ID], "updated_at": Now()}
		if p.TitleSrc == SrcAuto {
			values["photo_title"] = gorm.Expr("CASE WHEN COALESCE(title_src, '') = ? THEN ? ELSE photo_title END", SrcAuto, p.PhotoTitle)
		}
		if p.CaptionSrc == SrcAuto {
			values["photo_caption"] = gorm.Expr("CASE WHEN COALESCE(caption_src, '') = ? THEN ? ELSE photo_caption END", SrcAuto, p.PhotoCaption)
		}
		if p.Details == nil {
			p.Details = &Details{PhotoID: p.ID}
		}
		wanted := p.keywordIDs(txt.Words(strings.Join(people, " ")))
		if err = p.saveFaceReviewMetadata(values, existing[p.ID], wanted); err != nil {
			result = errors.Join(result, err)
		}
	}
	return result
}

func (m *Photo) saveFaceReviewMetadata(values Values, existing, wanted []uint) error {
	add := make(map[uint]bool, len(wanted))
	for _, id := range wanted {
		add[id] = true
	}
	var remove []uint
	for _, id := range existing {
		if !add[id] {
			remove = append(remove, id)
		}
		delete(add, id)
	}
	err := Db().Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&Photo{}).Where("id = ? AND photo_uid = ?", m.ID, m.PhotoUID).UpdateColumns(values).Error; err != nil {
			return err
		}
		if len(remove) > 0 {
			if err := tx.Where("photo_id = ? AND keyword_id IN ?", m.ID, remove).Delete(&PhotoKeyword{}).Error; err != nil {
				return err
			}
		}
		if len(add) == 0 {
			return nil
		}
		links := make([]PhotoKeyword, 0, len(add))
		for id := range add {
			links = append(links, PhotoKeyword{PhotoID: m.ID, KeywordID: id})
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&links, 100).Error
	})
	if err == nil {
		for _, id := range remove {
			FlushCachedPhotoKeyword(NewPhotoKeyword(m.ID, id))
		}
	}
	return err
}
