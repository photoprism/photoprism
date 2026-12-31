package entity

import (
	"strings"
	"time"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/txt"
)

// NonPhotographicKeywords names the keywords that mark a picture as not a photograph.
var NonPhotographicKeywords = map[string]bool{
	"screenshot":  true,
	"screenshots": true,
	"info":        true,
}

var (
	year2008 = time.Date(2008, 1, 1, 0, 0, 0, 0, time.UTC)
	year2012 = time.Date(2012, 1, 1, 0, 0, 0, 0, time.UTC)
)

// QualityScore returns the heuristic review score derived from favorites, trusted metadata, age, and resolution.
func (m *Photo) QualityScore() (score int) {
	if m.PhotoFavorite {
		score += 3
	}

	if SrcPriority[m.TakenSrc] > SrcPriority[SrcEstimate] {
		score++
	}

	if m.TrustedLocation() {
		score++
	}

	if m.TakenAt.Before(year2008) {
		score++
	} else if m.TakenAt.Before(year2012) && m.PhotoResolution >= 1 {
		score++
	} else if m.PhotoResolution >= 2 {
		score++
	}

	if !m.IsNonPhotographic() {
		score++
	}

	if score < 3 && (m.PhotoType != MediaImage || m.PhotoIso > 0 || m.PhotoExposure != "" || m.EditedAt != nil) {
		score = 3
	}

	return score
}

// UpdateQuality recomputes the quality score and persists it unless the photo is already deleted/invalid.
func (m *Photo) UpdateQuality() error {
	if m.DeletedAt.Valid || m.PhotoQuality < 0 {
		return nil
	}

	m.PhotoQuality = m.QualityScore()

	if !m.HasID() {
		return nil
	}

	return m.Update("PhotoQuality", m.PhotoQuality)
}

// hasValidPrimary reports whether the photo has a valid primary file, so that it does not have to be hidden.
func (m *Photo) hasValidPrimary() bool {
	var count int64

	if err := UnscopedDb().Model(&File{}).Where("files.photo_id = ?", m.ID).Where(FilePrimaryValidCond).Count(&count).Error; err != nil {
		log.Errorf("photo: %s (find primary file of %s)", clean.Error(err), m.String())
	}

	return count > 0
}

// IsNonPhotographic checks whether the image looks like a non-photographic asset based on type and keywords.
func (m *Photo) IsNonPhotographic() (result bool) {
	if m.PhotoType == MediaUnknown || m.PhotoType == MediaVector || m.PhotoType == MediaAnimated || m.PhotoType == MediaDocument {
		return true
	}

	details := m.GetDetails()

	if details.Keywords != "" {
		keywords := txt.Words(details.Keywords)

		for _, w := range keywords {
			w = strings.ToLower(w)

			if _, ok := NonPhotographicKeywords[w]; ok {
				result = true
				break
			}
		}
	}

	return result
}
