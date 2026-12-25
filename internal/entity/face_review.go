package entity

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrFaceReviewStale     = errors.New("face review no longer matches the stored marker or person")
	ErrFaceReviewUnchanged = errors.New("face review would not change the marker")
)

// FaceReviewState is a comparable server-side snapshot. It deliberately carries
// no embeddings or landmarks. Geometry and model names protect against applying
// a selection to a different detection after an index or model change.
type FaceReviewState struct {
	MarkerUID, FileUID, MarkerType, MarkerSrc string
	MarkerName, SubjUID, SubjSrc              string
	MarkerReview, MarkerInvalid               bool
	FaceID                                    string
	FaceDist                                  float64
	MatchedAt, CreatedAt, UpdatedAt           time.Time
	Thumb, EmbedModel, DetectModel            string
	X, Y, W, H                                float32
}

// FaceReviewSnapshot normalizes times so a queued revision survives a JSON round trip.
func FaceReviewSnapshot(m *Marker) FaceReviewState {
	if m == nil {
		return FaceReviewState{}
	}
	s := FaceReviewState{
		MarkerUID: m.MarkerUID, FileUID: m.FileUID, MarkerType: m.MarkerType, MarkerSrc: m.MarkerSrc,
		MarkerName: m.MarkerName, SubjUID: m.SubjUID, SubjSrc: m.SubjSrc,
		MarkerReview: m.MarkerReview, MarkerInvalid: m.MarkerInvalid,
		FaceID: m.FaceID, FaceDist: m.FaceDist,
		CreatedAt: m.CreatedAt.UTC(), UpdatedAt: m.UpdatedAt.UTC(),
		Thumb: m.Thumb, EmbedModel: m.EmbedModel, DetectModel: m.DetectModel,
		X: m.X, Y: m.Y, W: m.W, H: m.H,
	}
	if m.MatchedAt != nil {
		s.MatchedAt = m.MatchedAt.UTC()
	}
	return s
}

// RevisionState keeps fields a reviewer can act on. A recognition pass can
// refresh timestamps and distances without changing a single assignment.
// Unnamed groups are a review scope, so moving an unnamed face still matters.
func (s FaceReviewState) RevisionState() FaceReviewState {
	s.MatchedAt, s.UpdatedAt = time.Time{}, time.Time{}
	s.FaceDist = 0
	if s.SubjUID != "" || s.SubjSrc == SrcManual {
		s.FaceID = ""
	}
	return s
}

// ApplyFaceReview commits the selected identity without propagating it to
// related markers. The worker applies recognition feedback after the batch.
func ApplyFaceReview(expected FaceReviewState, action, subjectUID string) (FaceReviewState, error) {
	if expected.MarkerInvalid {
		return FaceReviewState{}, ErrFaceReviewStale
	}

	return updateReviewedMarker(expected, func(tx *gorm.DB, current FaceReviewState) (FaceReviewState, error) {
		next := current
		next.SubjSrc = SrcManual
		next.MarkerReview = false

		switch action {
		case "assign":
			person, err := reviewPerson(tx, subjectUID)
			if err != nil {
				return FaceReviewState{}, err
			}
			next.SubjUID, next.MarkerName = person.SubjUID, person.SubjName
		case "reject":
			if subjectUID != "" && subjectUID != expected.SubjUID {
				return FaceReviewState{}, ErrFaceReviewStale
			}
			if expected.SubjUID == "" && expected.MarkerName == "" {
				return FaceReviewState{}, ErrFaceReviewUnchanged
			}
			// The existing RejectedMatch convention keeps this a valid face and
			// prevents automatic matching from giving it the name back.
			next.SubjUID, next.MarkerName = "", ""
		case "invalid":
			next.SubjUID, next.MarkerName = "", ""
			next.MarkerInvalid = true
		default:
			return FaceReviewState{}, errors.New("unknown face review action")
		}

		if next == current {
			return FaceReviewState{}, ErrFaceReviewUnchanged
		}
		// Confirmation can retain an existing correct cluster. Otherwise
		// disconnect only this marker and leave the cluster untouched.
		if action != "assign" || next.SubjUID != expected.SubjUID {
			next.FaceID, next.FaceDist = "", -1
			next.MatchedAt = time.Time{}
		}
		return next, nil
	})
}

// Undo restores the selected marker. Release an originally unnamed group
// only after the last assignment to that person has been undone.
func (c *FaceReviewChange) Undo() error {
	expectedAfter, before := c.After, c.Before
	if before.MarkerUID != expectedAfter.MarkerUID || before.FileUID != expectedAfter.FileUID ||
		before.MarkerType != MarkerFace || before.CreatedAt != expectedAfter.CreatedAt || before.Thumb != expectedAfter.Thumb {
		return ErrFaceReviewStale
	}
	_, err := updateReviewedMarker(expectedAfter, func(tx *gorm.DB, _ FaceReviewState) (FaceReviewState, error) {
		if before.SubjUID != "" {
			person, err := reviewPerson(tx, before.SubjUID)
			if err != nil {
				return FaceReviewState{}, err
			}
			if before.MarkerName != "" && before.MarkerName != person.SubjName {
				return FaceReviewState{}, ErrFaceReviewStale
			}
		}
		// Never delete an existing or subsequently reused example. A new
		// orphaned midpoint could otherwise match the undone markers again.
		if c.createdFace && expectedAfter.FaceID != "" && expectedAfter.FaceID != before.FaceID {
			others := tx.Model(&Marker{}).Select("1").Where("face_id = ? AND marker_uid <> ?", expectedAfter.FaceID, before.MarkerUID)
			if err := tx.Where("id = ? AND subj_uid = ? AND face_src = ?", expectedAfter.FaceID, expectedAfter.SubjUID, SrcManual).
				Where("NOT EXISTS (?)", others).Delete(&Face{}).Error; err != nil {
				return FaceReviewState{}, err
			}
		}
		if before.FaceID != "" {
			var cluster Face
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Select("id", "subj_uid").Where("id = ?", before.FaceID).Take(&cluster).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				// The worker can purge an empty cluster before undo.
				before.FaceID, before.FaceDist, before.MatchedAt = "", -1, time.Time{}
				return before, nil
			} else if err != nil {
				return FaceReviewState{}, err
			}
			if cluster.SubjUID != "" && cluster.SubjUID != before.SubjUID && !(c.namedGroup && cluster.SubjUID == expectedAfter.SubjUID) {
				return FaceReviewState{}, ErrFaceReviewStale
			}
		}
		if c.namedGroup {
			other := tx.Model(&Marker{}).Select("1").
				Where("face_id = ? AND marker_uid <> ? AND subj_uid = ?", before.FaceID, before.MarkerUID, expectedAfter.SubjUID)
			if err := tx.Model(&Face{}).Where("id = ? AND subj_uid = ?", before.FaceID, expectedAfter.SubjUID).
				Where("NOT EXISTS (?)", other).Update("subj_uid", "").Error; err != nil {
				return FaceReviewState{}, err
			}
		}
		return before, nil
	})
	return err
}

// reviewPerson resolves an existing person by UID without creating, renaming
// or restoring a subject. A deleted target must not be silently recreated.
func reviewPerson(tx *gorm.DB, uid string) (Subject, error) {
	var person Subject
	if uid == "" {
		return person, ErrFaceReviewStale
	}
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("subj_uid", "subj_name").Where("subj_uid = ? AND subj_type = ?", uid, SubjPerson).
		Take(&person).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && strings.TrimSpace(person.SubjName) == "") {
		return person, ErrFaceReviewStale
	}
	return person, err
}

// updateReviewedMarker holds the selected row lock across the revision check
// and write. Marker geometry, source, embeddings and file links stay untouched.
func updateReviewedMarker(expected FaceReviewState, change func(*gorm.DB, FaceReviewState) (FaceReviewState, error)) (FaceReviewState, error) {
	if expected.MarkerUID == "" || expected.FileUID == "" || expected.MarkerType != MarkerFace {
		return FaceReviewState{}, ErrFaceReviewStale
	}

	var next FaceReviewState
	err := Db().Transaction(func(tx *gorm.DB) error {
		var current Marker
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Omit("EmbeddingsJSON", "LandmarksJSON").
			Where("marker_uid = ?", expected.MarkerUID).Take(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrFaceReviewStale
		} else if err != nil {
			return err
		}
		snapshot := FaceReviewSnapshot(&current)
		if snapshot.RevisionState() != expected.RevisionState() {
			return ErrFaceReviewStale
		}

		if next, err = change(tx, snapshot); err != nil {
			return err
		}
		next.UpdatedAt = Now()
		result := tx.Model(&Marker{}).
			Where("marker_uid = ? AND file_uid = ? AND marker_type = ?", expected.MarkerUID, expected.FileUID, MarkerFace).
			UpdateColumns(Values{
				"subj_uid": next.SubjUID, "marker_name": next.MarkerName, "subj_src": next.SubjSrc,
				"marker_review": next.MarkerReview, "marker_invalid": next.MarkerInvalid,
				"face_id": next.FaceID, "face_dist": next.FaceDist, "matched_at": TimePointer(next.MatchedAt),
				"updated_at": next.UpdatedAt,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrFaceReviewStale
		}
		return nil
	})
	if err != nil {
		return FaceReviewState{}, err
	}
	return next, nil
}
