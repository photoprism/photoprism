package photoprism

import (
	"errors"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/entity"
)

// RecognizeFaceReview learns from one committed batch under the people lock.
// Only the assigned person needs the expensive cluster optimization.
func (w *Faces) RecognizeFaceReview(changes []*entity.FaceReviewChange) error {
	if w.Disabled() || w.conf.FacesLocked() != "" || w.conf.CheckFaceModelSuperseded() || face.EmbeddingsBlocked() {
		return nil
	}
	target, err := entity.PrepareFaceReview(changes)
	if target == "" {
		return err
	}
	review := make(map[string][]*entity.FaceReviewChange)
	for _, c := range changes {
		if id := c.After.FaceID; id != "" && c.After.SubjUID == target {
			review[id] = append(review[id], c)
		}
	}
	_, optimizeErr := w.optimizeFor(target, review)
	return errors.Join(err, optimizeErr)
}
