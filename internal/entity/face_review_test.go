package entity

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestFaceReview(t *testing.T) {
	person := func() *Subject {
		t.Helper()
		s := NewSubject("Reviewer "+rnd.GenerateUID('j'), SubjPerson, SrcManual)
		require.NoError(t, s.Create())
		t.Cleanup(func() { _ = UnscopedDb().Delete(s).Error })
		return s
	}
	first, second := person(), person()
	cluster := &Face{ID: rnd.GenerateUID('m'), SubjUID: first.SubjUID, FaceSrc: SrcAuto}
	require.NoError(t, Db().Create(cluster).Error)
	t.Cleanup(func() { _ = UnscopedDb().Delete(cluster).Error })

	fileUID := rnd.GenerateUID(FileUID)
	marker := func(x float32) *Marker {
		t.Helper()
		m := &Marker{
			FileUID: fileUID, MarkerType: MarkerFace, MarkerSrc: SrcImage, MarkerReview: true,
			X: x, Y: 0.1, W: 0.2, H: 0.2, Thumb: rnd.GenerateUID('m'),
			SubjUID: first.SubjUID, SubjSrc: SrcAuto, FaceID: cluster.ID, FaceDist: 0.25,
			EmbeddingsJSON: json.RawMessage("[[1,2,3]]"),
		}
		require.NoError(t, Db().Create(m).Error)
		t.Cleanup(func() { _ = UnscopedDb().Delete(m).Error })
		return FindMarker(m.MarkerUID)
	}
	sibling := marker(0.65)
	siblingBefore := FaceReviewSnapshot(sibling)

	for _, action := range []string{"assign", "reject", "invalid"} {
		t.Run(action, func(t *testing.T) {
			m := marker(0.1)
			before := FaceReviewSnapshot(m)
			var target string
			if action == "assign" {
				target = second.SubjUID
			}
			after, err := ApplyFaceReview(before, action, target)
			require.NoError(t, err)
			saved := FindMarker(m.MarkerUID)
			require.Equal(t, after, FaceReviewSnapshot(saved))
			require.Equal(t, m.EmbeddingsJSON, saved.EmbeddingsJSON)
			require.Empty(t, saved.FaceID)
			require.Equal(t, SrcManual, saved.SubjSrc)
			require.False(t, saved.MarkerReview)
			switch action {
			case "assign":
				require.Equal(t, second.SubjUID, saved.SubjUID)
				require.Equal(t, second.SubjName, saved.MarkerName)
				require.True(t, saved.ValidFace())
				_, err = ApplyFaceReview(after, action, target)
				require.ErrorIs(t, err, ErrFaceReviewUnchanged)
			case "reject":
				require.True(t, saved.RejectedMatch())
				require.True(t, saved.ValidFace())
			case "invalid":
				require.False(t, saved.ValidFace())
				require.Empty(t, saved.SubjUID)
			}
			require.Equal(t, siblingBefore, FaceReviewSnapshot(FindMarker(sibling.MarkerUID)))
			require.Equal(t, first.SubjName, FindSubject(first.SubjUID).SubjName)
			var storedCluster Face
			require.NoError(t, Db().Where("id = ?", cluster.ID).Take(&storedCluster).Error)
			require.Equal(t, first.SubjUID, storedCluster.SubjUID)

			_, err = ApplyFaceReview(before, "invalid", "")
			require.ErrorIs(t, err, ErrFaceReviewStale)
			data, err := json.Marshal(after)
			require.NoError(t, err)
			var reloaded FaceReviewState
			require.NoError(t, json.Unmarshal(data, &reloaded))
			require.NoError(t, (&FaceReviewChange{Before: before, After: reloaded}).Undo())
			restored := FaceReviewSnapshot(FindMarker(m.MarkerUID))
			before.UpdatedAt = restored.UpdatedAt
			require.Equal(t, before, restored)
		})
	}

	t.Run("ReassignmentAfterAnotherEdit", func(t *testing.T) {
		m := marker(0.1)
		before := FaceReviewSnapshot(m)
		after, err := ApplyFaceReview(before, "assign", second.SubjUID)
		require.NoError(t, err)
		last, err := ApplyFaceReview(after, "reject", second.SubjUID)
		require.NoError(t, err)
		require.ErrorIs(t, (&FaceReviewChange{Before: before, After: after}).Undo(), ErrFaceReviewStale)
		require.Equal(t, last, FaceReviewSnapshot(FindMarker(m.MarkerUID)))
	})

	t.Run("UndoAfterOrphanPurge", func(t *testing.T) {
		original := &Face{ID: rnd.GenerateUID('m'), SubjUID: first.SubjUID, FaceSrc: SrcAuto}
		require.NoError(t, Db().Create(original).Error)
		m := marker(0.1)
		require.NoError(t, Db().Model(m).UpdateColumn("face_id", original.ID).Error)
		before := FaceReviewSnapshot(FindMarker(m.MarkerUID))
		after, err := ApplyFaceReview(before, "assign", second.SubjUID)
		require.NoError(t, err)
		require.NoError(t, UnscopedDb().Delete(original).Error)
		require.NoError(t, (&FaceReviewChange{Before: before, After: after}).Undo())
		restored := FindMarker(m.MarkerUID)
		require.Equal(t, first.SubjUID, restored.SubjUID)
		require.Empty(t, restored.FaceID)
		require.Nil(t, restored.MatchedAt)
	})
	t.Run("UnlinkedName", func(t *testing.T) {
		m := marker(0.1)
		require.NoError(t, Db().Model(m).UpdateColumns(Values{
			"subj_uid": "", "marker_name": "Unlinked Person", "face_id": "", "subj_src": SrcXmp,
		}).Error)
		before := FaceReviewSnapshot(FindMarker(m.MarkerUID))
		after, err := ApplyFaceReview(before, "reject", "")
		require.NoError(t, err)
		require.True(t, FindMarker(m.MarkerUID).RejectedMatch())
		require.NoError(t, (&FaceReviewChange{Before: before, After: after}).Undo())
		require.Equal(t, "Unlinked Person", FindMarker(m.MarkerUID).MarkerName)
	})

	t.Run("InvalidTargetOrGeometry", func(t *testing.T) {
		m := marker(0.1)
		before := FaceReviewSnapshot(m)
		_, err := ApplyFaceReview(before, "assign", rnd.GenerateUID('j'))
		require.ErrorIs(t, err, ErrFaceReviewStale)
		_, err = ApplyFaceReview(before, "reject", second.SubjUID)
		require.ErrorIs(t, err, ErrFaceReviewStale)
		require.NoError(t, Db().Model(m).UpdateColumn("x", 0.3).Error)
		_, err = ApplyFaceReview(before, "invalid", "")
		require.ErrorIs(t, err, ErrFaceReviewStale)
		require.False(t, FindMarker(m.MarkerUID).MarkerInvalid)
	})
}
