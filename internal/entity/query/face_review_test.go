package query

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestFaceReviewFinalize(t *testing.T) {
	person := func(private bool) *entity.Subject {
		t.Helper()
		s := entity.NewSubject("Reviewer "+rnd.GenerateUID('j'), entity.SubjPerson, entity.SrcManual)
		s.SubjPrivate = private
		require.NoError(t, s.Create())
		t.Cleanup(func() { _ = UnscopedDb().Delete(s).Error })
		return s
	}
	visible, withheld := person(false), person(true)
	p := &entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoQuality: 3, PhotoFavorite: true}
	require.NoError(t, Db().Create(p).Error)
	t.Cleanup(func() {
		_ = UnscopedDb().Where("photo_id = ?", p.ID).Delete(&entity.PhotoKeyword{}).Error
		_ = UnscopedDb().Delete(p).Error
	})
	f := &entity.File{
		PhotoUID: p.PhotoUID, PhotoID: p.ID, FileName: p.PhotoUID + ".jpg", FilePrimary: true,
		FileUID: rnd.GenerateUID(entity.FileUID),
	}
	require.NoError(t, Db().Create(f).Error)
	t.Cleanup(func() { _ = UnscopedDb().Delete(f).Error })
	marker := func(subject *entity.Subject, x float32) *entity.Marker {
		t.Helper()
		m := &entity.Marker{
			FileUID: f.FileUID, MarkerType: entity.MarkerFace, MarkerSrc: entity.SrcImage,
			X: x, Y: 0.1, W: 0.2, H: 0.2, Thumb: rnd.GenerateUID('m'),
			SubjUID: subject.SubjUID, SubjSrc: entity.SrcAuto,
		}
		require.NoError(t, m.Create())
		t.Cleanup(func() { _ = UnscopedDb().Delete(m).Error })
		return m
	}
	selected := marker(visible, 0.1)
	marker(withheld, 0.5)
	require.NoError(t, FinalizeFaceReview([]string{"", p.PhotoUID, p.PhotoUID}))
	photo, err := PhotoByUID(p.PhotoUID)
	require.NoError(t, err)
	require.Equal(t, 2, photo.PhotoFaces)
	require.Contains(t, photo.PhotoTitle, visible.SubjName)
	require.NotContains(t, photo.PhotoTitle, withheld.SubjName)
	s := entity.FindSubject(visible.SubjUID)
	require.Equal(t, 1, s.PhotoCount)
	require.Equal(t, selected.Thumb, s.Thumb)
	var kw entity.Keyword
	require.NoError(t, Db().Where("keyword = ?", "reviewer").Take(&kw).Error)
	_, err = entity.FindPhotoKeyword(p.ID, kw.ID, true)
	require.NoError(t, err)

	before := entity.FaceReviewSnapshot(entity.FindMarker(selected.MarkerUID))
	after, err := entity.ApplyFaceReview(before, "invalid", "")
	require.NoError(t, err)
	require.NoError(t, FinalizeFaceReview([]string{p.PhotoUID}))
	photo, err = PhotoByUID(p.PhotoUID)
	require.NoError(t, err)
	require.Equal(t, 1, photo.PhotoFaces)
	require.NotContains(t, photo.PhotoTitle, visible.SubjName)
	s = entity.FindSubject(visible.SubjUID)
	require.False(t, s.Deleted())
	require.Zero(t, s.PhotoCount)
	require.Empty(t, s.Thumb)
	_, err = entity.FindPhotoKeyword(p.ID, kw.ID, true)
	require.Error(t, err)

	require.NoError(t, photo.Updates(entity.Values{"title_src": entity.SrcManual, "photo_title": "My title"}))
	require.NoError(t, (&entity.FaceReviewChange{Before: before, After: after}).Undo())
	require.NoError(t, FinalizeFaceReview([]string{p.PhotoUID}))
	photo, err = PhotoByUID(p.PhotoUID)
	require.NoError(t, err)
	require.Equal(t, 2, photo.PhotoFaces)
	require.Equal(t, "My title", photo.PhotoTitle)
	require.True(t, photo.PhotoFavorite)
	require.Equal(t, 1, entity.FindSubject(visible.SubjUID).PhotoCount)
	_, err = entity.FindPhotoKeyword(p.ID, kw.ID, false)
	require.NoError(t, err)
}
