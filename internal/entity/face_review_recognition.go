package entity

import (
	"errors"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/photoprism/photoprism/internal/ai/face"
)

// FaceReviewChange belongs to one completed edit. The worker keeps the
// original cluster for feedback, without storing embeddings in undo history.
type FaceReviewChange struct {
	Before, After FaceReviewState
	namedGroup    bool
	createdFace   bool
}

// PrepareFaceReview links the selected examples and returns the single person
// whose manual clusters should be optimized. Rejections have no target.
func PrepareFaceReview(changes []*FaceReviewChange) (string, error) {
	var target string
	groups := make(map[string][]*FaceReviewChange)
	var sources []string
	ids := make([]string, 0, len(changes))
	byID := make(map[string]*FaceReviewChange, len(changes))
	for _, c := range changes {
		if c.After.MarkerInvalid {
			continue
		}
		if c.After.SubjUID != "" {
			if target != "" && c.After.SubjUID != target {
				return "", errors.New("face review has multiple target people")
			}
			target = c.After.SubjUID
			if c.Before.FaceID != "" && c.Before.SubjUID == "" {
				groups[c.Before.FaceID] = append(groups[c.Before.FaceID], c)
			}
		}
		if c.Before.FaceID != "" && c.Before.SubjUID != "" && c.Before.SubjUID != c.After.SubjUID {
			sources = append(sources, c.Before.FaceID)
		}
		ids = append(ids, c.After.MarkerUID)
		byID[c.After.MarkerUID] = c
	}

	// ApplyFaceReview detached the changed markers. An unselected member
	// (including one outside the session's scope) keeps its group unnamed.
	var result error
	for id, group := range groups {
		if err := nameReviewedGroup(id, target, group); err != nil {
			result = errors.Join(result, err)
		}
	}

	conflicts := make(map[string]*reviewCollision)
	for page := range slices.Chunk(sources, 500) {
		var clusters Faces
		if err := Db().Where("id IN ?", page).Find(&clusters).Error; err != nil {
			return "", errors.Join(result, err)
		}
		for i := range clusters {
			conflicts[clusters[i].ID] = &reviewCollision{cluster: &clusters[i]}
		}
	}
	created := make(map[string]bool)
	linked := false
	for page := range slices.Chunk(ids, 100) {
		var markers Markers
		if err := Db().Omit("LandmarksJSON").Where("marker_uid IN ?", page).Find(&markers).Error; err != nil {
			return "", errors.Join(result, err)
		}
		for i := range markers {
			m := &markers[i]
			c := byID[m.MarkerUID]
			if FaceReviewSnapshot(m).RevisionState() != c.After.RevisionState() {
				continue
			}
			if v := conflicts[c.Before.FaceID]; v != nil && v.cluster.SubjUID == c.Before.SubjUID && v.cluster.SubjUID != m.SubjUID {
				v.consider(m)
			}
			if m.SubjUID == "" {
				continue
			}
			if m.FaceID == "" {
				if err := c.linkExample(m); err != nil {
					result = errors.Join(result, err)
				}
			}
			// A repeated crop in the same batch may reuse an example
			// created for another marker. The last undo releases it.
			if c.createdFace {
				created[c.After.FaceID] = true
			} else if created[c.After.FaceID] {
				c.createdFace = true
			}
			linked = linked || c.After.FaceID != ""
		}
	}
	for _, v := range conflicts {
		if v.example != nil {
			_, err := v.cluster.resolveCollision(v.example, v.cluster.EmbedModel, false)
			result = errors.Join(result, err)
		}
	}
	if !linked {
		target = ""
	}
	return target, result
}

// Prefer a collision that changes future matching over a record-only one.
// Retain its embedding until this batch ends, never the gallery row or file.
type reviewCollision struct {
	cluster  *Face
	example  face.Embeddings
	distance float64
}

func (v *reviewCollision) consider(m *Marker) {
	embeddings := m.Embeddings()
	ok, d := v.cluster.Match(embeddings, m.EmbedModel)
	if !ok {
		return
	}
	// ResolveCollision marks very close pairs as ambiguous, but the
	// interval between ambiguity and the minimum useful radius is inert.
	effective := func(dist float64) bool {
		return dist < face.AmbiguityDist() || dist-face.Epsilon > face.CollisionDist
	}
	if v.example != nil {
		incoming, stored := effective(d), effective(v.distance)
		if (!incoming && stored) || (incoming == stored && d >= v.distance) {
			return
		}
	}
	v.example, v.distance = embeddings, d
}

// nameReviewedGroup claims an empty group and puts its reviewed members
// back in one transaction. An incomplete selection instead seeds individual
// examples without propagating the person's name to the rest of the group.
func nameReviewedGroup(id, target string, changes []*FaceReviewChange) error {
	claimed := false
	err := Db().Transaction(func(tx *gorm.DB) error {
		members := tx.Model(&Marker{}).Select("1").Where("face_id = ?", id)
		res := tx.Model(&Face{}).Where("id = ? AND COALESCE(subj_uid, '') = ''", id).
			Where("NOT EXISTS (?)", members).Update("subj_uid", target)
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		for _, c := range changes {
			var current Marker
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Omit("EmbeddingsJSON", "LandmarksJSON").Where("marker_uid = ?", c.After.MarkerUID).Take(&current).Error; err != nil {
				return err
			}
			if current.FaceID != "" || FaceReviewSnapshot(&current).RevisionState() != c.After.RevisionState() {
				return ErrFaceReviewStale
			}
			res = tx.Model(&current).
				UpdateColumns(Values{"face_id": id, "face_dist": c.Before.FaceDist, "matched_at": TimeStamp()})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return ErrFaceReviewStale
			}
		}
		claimed = true
		return nil
	})
	if err == nil && claimed {
		for _, c := range changes {
			c.namedGroup = true
			c.After.FaceID, c.After.FaceDist = id, c.Before.FaceDist
		}
	}
	return err
}

// linkExample seeds a single manual example, never a library-wide match.
// Each marker contributes exactly one embedding in the active model.
func (c *FaceReviewChange) linkExample(m *Marker) error {
	if !m.Clusterable() || !face.ModelsComparable(m.EmbedModel, face.EmbeddingModelName()) ||
		!face.ValidEmbeddings(m.Embeddings(), face.ExpectedDims()) {
		return nil
	}
	f := NewFace(m.SubjUID, SrcManual, m.Embeddings(), m.EmbedModel)
	if f.ID == "" || f.SkipMatching() {
		return nil
	}
	candidate := f
	f = FirstOrCreateFace(candidate)
	if f == nil {
		return errors.New("could not store reviewed face")
	}
	if f.SubjUID != m.SubjUID || f.SkipMatching() {
		return nil
	}
	return c.linkCluster(f.ID, 0, f == candidate)
}

func (c *FaceReviewChange) linkCluster(id string, distance float64, created bool) error {
	after, err := updateReviewedMarker(c.After, func(_ *gorm.DB, current FaceReviewState) (FaceReviewState, error) {
		if current.FaceID != c.After.FaceID {
			return FaceReviewState{}, ErrFaceReviewStale
		}
		current.FaceID, current.FaceDist, current.MatchedAt = id, distance, Now()
		return current, nil
	})
	if err == nil {
		c.After = after
		c.createdFace = created
	}
	return err
}

// MatchReviewed moves only the manually assigned examples covered by the
// batch. Leave all other matching to the regular face worker.
func (m *Face) MatchReviewed(changes []*FaceReviewChange, created bool) error {
	if m.SkipMatching() || m.SubjUID == "" {
		return nil
	}
	ids := make([]string, 0, len(changes))
	byUID := make(map[string]*FaceReviewChange, len(changes))
	for _, c := range changes {
		if c.After.SubjUID == m.SubjUID && c.After.SubjSrc == SrcManual && !c.After.MarkerInvalid {
			ids = append(ids, c.After.MarkerUID)
			byUID[c.After.MarkerUID] = c
		}
	}
	for page := range slices.Chunk(ids, 100) {
		var markers Markers
		if err := Db().Omit("LandmarksJSON").Where("marker_uid IN ?", page).Find(&markers).Error; err != nil {
			return err
		}
		for i := range markers {
			marker := &markers[i]
			c := byUID[marker.MarkerUID]
			if marker.FaceID != c.After.FaceID || FaceReviewSnapshot(marker).RevisionState() != c.After.RevisionState() {
				continue
			}
			if ok, dist := m.Match(marker.Embeddings(), marker.EmbedModel); ok {
				if err := c.linkCluster(m.ID, dist, created); err != nil && !errors.Is(err, ErrFaceReviewStale) {
					return err
				}
			}
		}
	}
	return nil
}
