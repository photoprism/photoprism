package entity

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestFaceReviewRecognition(t *testing.T) {
	person := NewSubject("Reviewer "+rnd.GenerateUID('j'), SubjPerson, SrcManual)
	require.NoError(t, person.Create())
	t.Cleanup(func() {
		UnscopedDb().Delete(person)
		UnscopedDb().Where("subj_uid = ?", person.SubjUID).Delete(&Face{})
	})

	group := func(t *testing.T, seed uint64, subject string) *Face {
		t.Helper()
		f := NewFace(subject, SrcAuto, face.Embeddings{face.FixtureEmbedding(seed)}, face.EmbeddingModelName())
		require.NoError(t, f.Create())
		t.Cleanup(func() { UnscopedDb().Delete(&Face{}, "id = ?", f.ID) })
		return f
	}
	marker := func(t *testing.T, f *Face, seed uint64) *Marker {
		t.Helper()
		m := &Marker{FileUID: rnd.GenerateUID(FileUID), MarkerType: MarkerFace, MarkerSrc: SrcImage, SubjSrc: SrcAuto,
			FaceID: f.ID, SubjUID: f.SubjUID, Size: 500, Score: 100, X: 0.2, Y: 0.1, W: 0.3, H: 0.3, Thumb: rnd.GenerateUID('m')}
		m.SetEmbeddings(face.Embeddings{face.FixtureEmbeddingAt(f.Embedding(), face.CollisionDist/2, seed)}, face.EmbeddingModelName(), "")
		require.NoError(t, Db().Create(m).Error)
		t.Cleanup(func() { UnscopedDb().Delete(m) })
		return FindMarker(m.MarkerUID)
	}
	edit := func(t *testing.T, m *Marker, action string) *FaceReviewChange {
		t.Helper()
		before := FaceReviewSnapshot(m)
		target := person.SubjUID
		if action == "reject" {
			target = m.SubjUID
		}
		after, err := ApplyFaceReview(before, action, target)
		require.NoError(t, err)
		return &FaceReviewChange{Before: before, After: after}
	}
	t.Run("WholeGroupAndUndo", func(t *testing.T) {
		f := group(t, 91211, "")
		a, b := marker(t, f, 1), marker(t, f, 2)
		changes := []*FaceReviewChange{edit(t, a, "assign"), edit(t, b, "assign")}
		target, err := PrepareFaceReview(changes)
		require.NoError(t, err)
		require.Equal(t, person.SubjUID, target)
		require.Equal(t, target, FindFace(f.ID).SubjUID)
		for _, c := range changes {
			require.Equal(t, f.ID, FindMarker(c.After.MarkerUID).FaceID)
			require.NoError(t, c.Undo())
		}
		require.Empty(t, FindFace(f.ID).SubjUID)
		require.Empty(t, FindMarker(a.MarkerUID).SubjUID)
		require.Empty(t, FindMarker(b.MarkerUID).SubjUID)
	})
	t.Run("PartialGroup", func(t *testing.T) {
		f := group(t, 91212, "")
		a, b := marker(t, f, 3), marker(t, f, 4)
		c := edit(t, a, "assign")
		target, err := PrepareFaceReview([]*FaceReviewChange{c})
		require.NoError(t, err)
		require.Equal(t, person.SubjUID, target)
		require.Empty(t, FindFace(f.ID).SubjUID)
		require.Equal(t, FaceReviewSnapshot(b), FaceReviewSnapshot(FindMarker(b.MarkerUID)))
		named := FindMarker(a.MarkerUID)
		require.NotEmpty(t, named.FaceID)
		require.NotEqual(t, f.ID, named.FaceID)
		require.Equal(t, target, FindFace(named.FaceID).SubjUID)
		require.NoError(t, Db().Model(f).UpdateColumn("subj_uid", rnd.GenerateUID('j')).Error)
		require.ErrorIs(t, c.Undo(), ErrFaceReviewStale)
	})
	for _, action := range []string{"assign", "reject"} {
		t.Run(action, func(t *testing.T) {
			f := group(t, 91213, rnd.GenerateUID('j'))
			a, b := marker(t, f, 5), marker(t, f, 6)
			changes := []*FaceReviewChange{edit(t, a, action), edit(t, b, action)}
			target, err := PrepareFaceReview(changes)
			require.NoError(t, err)
			require.Equal(t, 1, FindFace(f.ID).Collisions)
			if action == "assign" {
				require.Equal(t, person.SubjUID, target)
				require.NotEmpty(t, FindMarker(a.MarkerUID).FaceID)
			} else {
				require.Empty(t, target)
				require.True(t, FindMarker(a.MarkerUID).RejectedMatch())
			}
		})
	}
	t.Run("RepeatedCropUndo", func(t *testing.T) {
		f := group(t, 91216, "")
		// Keep a third member unselected so the first two seed an example.
		marker(t, f, 42)
		for _, reverse := range []bool{false, true} {
			a, b := marker(t, f, 31), marker(t, f, 31)
			changes := []*FaceReviewChange{edit(t, a, "assign"), edit(t, b, "assign")}
			_, err := PrepareFaceReview(changes)
			require.NoError(t, err)
			id := changes[0].After.FaceID
			require.NotEmpty(t, id)
			require.Equal(t, id, changes[1].After.FaceID)
			if reverse {
				changes[0], changes[1] = changes[1], changes[0]
			}
			require.NoError(t, changes[0].Undo())
			require.NotNil(t, FindFace(id))
			require.NoError(t, changes[1].Undo())
			require.Nil(t, FindFace(id))
		}
	})

	t.Run("EffectiveCollisionWinsInEitherOrder", func(t *testing.T) {
		for i, reverse := range []bool{false, true} {
			f := group(t, 91221+uint64(i), rnd.GenerateUID('j'))
			a, b := marker(t, f, 11), marker(t, f, 12)
			d := (face.CollisionDist + f.AcceptDist()) / 2
			b.SetEmbeddings(face.Embeddings{face.FixtureEmbeddingAt(f.Embedding(), d, 12)}, face.EmbeddingModelName(), "")
			require.NoError(t, Db().Model(b).UpdateColumn("embeddings_json", b.EmbeddingsJSON).Error)
			changes := []*FaceReviewChange{edit(t, a, "reject"), edit(t, b, "reject")}
			if reverse {
				changes[0], changes[1] = changes[1], changes[0]
			}
			_, err := PrepareFaceReview(changes)
			require.NoError(t, err)
			stored := FindFace(f.ID)
			require.Equal(t, 1, stored.Collisions)
			require.InDelta(t, d-face.Epsilon, stored.CollisionRadius, 1e-6)
		}
	})
	t.Run("NarrowWithoutClearingSibling", func(t *testing.T) {
		f := group(t, 91215, rnd.GenerateUID('j'))
		a, b := marker(t, f, 9), marker(t, f, 10)
		d := (face.CollisionDist + face.AcceptDist(f.SampleRadius)) / 2
		a.SetEmbeddings(face.Embeddings{face.FixtureEmbeddingAt(f.Embedding(), d, 9)}, face.EmbeddingModelName(), "")
		b.SetEmbeddings(face.Embeddings{face.FixtureEmbeddingAt(f.Embedding(), d+0.01, 10)}, face.EmbeddingModelName(), "")
		require.NoError(t, Db().Model(a).UpdateColumn("embeddings_json", a.EmbeddingsJSON).Error)
		require.NoError(t, Db().Model(b).UpdateColumn("embeddings_json", b.EmbeddingsJSON).Error)
		saved := FaceReviewSnapshot(FindMarker(b.MarkerUID))
		c := edit(t, a, "reject")
		_, err := PrepareFaceReview([]*FaceReviewChange{c})
		require.NoError(t, err)
		require.Greater(t, FindFace(f.ID).CollisionRadius, face.CollisionDist)
		require.Equal(t, saved, FaceReviewSnapshot(FindMarker(b.MarkerUID)))
	})
	t.Run("ChangedAfterCommit", func(t *testing.T) {
		f := group(t, 91214, rnd.GenerateUID('j'))
		a := marker(t, f, 7)
		c := edit(t, a, "assign")
		require.NoError(t, Db().Model(a).UpdateColumn("marker_invalid", true).Error)
		target, err := PrepareFaceReview([]*FaceReviewChange{c})
		require.NoError(t, err)
		require.Empty(t, target)
		require.Zero(t, FindFace(f.ID).Collisions)
		require.Empty(t, FindMarker(a.MarkerUID).FaceID)
	})
}
