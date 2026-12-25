package photoprism

import (
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestFaceReviewOptimizesOnceAcrossPages(t *testing.T) {
	w := NewFaces(config.TestConfig())
	uid := rnd.GenerateUID('j')
	db := entity.Db()
	t.Cleanup(func() {
		entity.UnscopedDb().Where("subj_uid = ?", uid).Delete(&entity.Marker{})
		entity.UnscopedDb().Where("subj_uid = ?", uid).Delete(&entity.Face{})
	})
	// Two distinct clusters exercise the optimizer without triggering a merge.
	var groups []string
	for _, seed := range []uint64{91301, 91302} {
		cluster := entity.NewFace(uid, entity.SrcManual, face.Embeddings{face.FixtureEmbedding(seed)}, face.EmbeddingModelName())
		require.NoError(t, cluster.Create())
		groups = append(groups, cluster.ID)
	}
	markers := make(entity.Markers, 101)
	for i := range markers {
		markers[i] = entity.Marker{FileUID: rnd.GenerateUID(entity.FileUID), MarkerSrc: entity.SrcImage, MarkerType: entity.MarkerFace,
			SubjUID: uid, SubjSrc: entity.SrcManual, FaceID: groups[i%len(groups)], Thumb: rnd.GenerateUID('m')}
	}
	require.NoError(t, db.CreateInBatches(&markers, 20).Error)
	var stored entity.Markers
	require.NoError(t, db.Where("subj_uid = ?", uid).Find(&stored).Error)
	require.Len(t, stored, len(markers))
	changes := make([]*entity.FaceReviewChange, len(stored))
	for i := range stored {
		changes[i] = &entity.FaceReviewChange{After: entity.FaceReviewSnapshot(&stored[i])}
	}

	level := log.GetLevel()
	log.SetLevel(logrus.DebugLevel)
	t.Cleanup(func() { log.SetLevel(level) })
	hook := captureLog(t)
	require.NoError(t, w.RecognizeFaceReview(changes))
	messages := strings.Join(loggedMessages(hook, logrus.DebugLevel), "\n")
	require.Equal(t, 1, strings.Count(messages, "faces: optimize pass 1 over 2 manual clusters"))
}

func TestFaceReviewMergeLeavesUnselectedFacesAlone(t *testing.T) {
	w := NewFaces(config.TestConfig())
	uid := rnd.GenerateUID('j')
	file := rnd.GenerateUID(entity.FileUID)
	t.Cleanup(func() {
		entity.UnscopedDb().Where("file_uid = ?", file).Delete(&entity.Marker{})
		entity.UnscopedDb().Where("subj_uid = ?", uid).Delete(&entity.Face{})
	})
	center := face.FixtureEmbedding(91311)
	var changes []*entity.FaceReviewChange
	var sibling entity.FaceReviewState
	for i := range 4 {
		emb := face.Embeddings{face.FixtureEmbeddingAt(center, 0.05, uint64(i+1))}
		m := &entity.Marker{FileUID: file, MarkerSrc: entity.SrcImage, MarkerType: entity.MarkerFace, Size: 500, Score: 100, SubjSrc: entity.SrcAuto, Thumb: rnd.GenerateUID('m')}
		m.SetEmbeddings(emb, face.EmbeddingModelName(), "")
		if i < 3 {
			cluster := entity.NewFace(uid, entity.SrcManual, emb, face.EmbeddingModelName())
			require.NoError(t, cluster.Create())
			m.SubjUID, m.SubjSrc, m.FaceID = uid, entity.SrcManual, cluster.ID
		}
		require.NoError(t, entity.Db().Create(m).Error)
		state := entity.FaceReviewSnapshot(entity.FindMarker(m.MarkerUID))
		if i == 3 {
			sibling = state
		} else {
			before := state
			before.SubjUID, before.SubjSrc, before.FaceID, before.FaceDist = "", entity.SrcAuto, "", -1
			changes = append(changes, &entity.FaceReviewChange{Before: before, After: state})
		}
	}
	require.NoError(t, w.RecognizeFaceReview(changes))
	first := entity.FindMarker(changes[0].After.MarkerUID)
	require.NotEmpty(t, first.FaceID)
	for _, c := range changes {
		require.Equal(t, first.FaceID, entity.FindMarker(c.After.MarkerUID).FaceID)
	}
	require.Equal(t, sibling, entity.FaceReviewSnapshot(entity.FindMarker(sibling.MarkerUID)))
	for i, c := range changes {
		require.NoError(t, c.Undo())
		if i < len(changes)-1 {
			require.NotNil(t, entity.FindFace(first.FaceID))
		}
	}
	require.Nil(t, entity.FindFace(first.FaceID), "unused centroid must not name the faces again")
}
