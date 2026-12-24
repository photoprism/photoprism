package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestFaceReviewPreview(t *testing.T) {
	app, router, _ := NewApiTest()
	FaceReview(router)
	token := AuthenticateAdmin(app, router)
	require.NotEmpty(t, token)
	const path = "/api/v1/face-review/preview"
	id := rnd.GenerateUID('b')
	for _, suffix := range []string{"?count=1001", "?offset=-1", "?count=0", "?subject=bad", "?exclude=bad", "?exclude=" + strings.Repeat(id+",", faceReviewSessionLimit) + id} {
		r := AuthenticatedRequest(app, http.MethodGet, path+suffix, token)
		require.Equal(t, http.StatusBadRequest, r.Code, r.Body.String())
	}
	for _, body := range []string{`{}`, `{"Photos":[]}`, `{"Photos":["invalid"]}`} {
		r := AuthenticatedRequestWithBody(app, http.MethodPost, path, body, token)
		require.Equal(t, http.StatusBadRequest, r.Code, r.Body.String())
	}
	person := entity.NewSubject("Preview Test Person", entity.SubjPerson, entity.SrcManual)
	require.NoError(t, person.Create())
	t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Subject{}, "subj_uid = ?", person.SubjUID) })
	var file entity.File
	require.NoError(t, entity.Db().Where("photo_uid = ? AND file_primary = TRUE", "ps6sg6be2lvl0y11").First(&file).Error)
	for i := 0; i < 3; i++ {
		m := &entity.Marker{FileUID: file.FileUID, MarkerType: entity.MarkerFace, MarkerInvalid: i == 2, SubjUID: person.SubjUID, X: 0.25, W: 0.1, H: 0.1}
		require.NoError(t, entity.Db().Create(m).Error)
		t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Marker{}, "marker_uid = ?", m.MarkerUID) })
	}
	read := func(offset string) faceReviewPage {
		r := AuthenticatedRequest(app, http.MethodGet, path+"?count=1&subject="+person.SubjUID+"&offset="+offset, token)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		var page faceReviewPage
		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &page))
		require.EqualValues(t, 2, page.Total)
		require.NotContains(t, r.Body.String(), "Embeddings")
		return page
	}
	first, second := read("0"), read("1")
	require.Len(t, first.Markers, 1)
	require.Len(t, second.Markers, 1)
	require.Empty(t, read("2").Markers)
	item := first.Markers[0]
	require.NotEqual(t, item.UID, second.Markers[0].UID)
	require.Equal(t, person.SubjName, item.Name)
	require.Equal(t, file.PhotoUID, item.PhotoUID)
	require.Equal(t, file.FileHash, item.FileHash)
	require.Equal(t, faceReviewRevision(entity.FindMarker(item.UID)), item.Revision)
	body, err := json.Marshal(faceReviewFilter{Photos: []string{file.PhotoUID}, Subject: person.SubjUID, Count: 20})
	require.NoError(t, err)
	r := AuthenticatedRequestWithBody(app, http.MethodPost, path, string(body), token)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	var selected faceReviewPage
	require.NoError(t, json.Unmarshal(r.Body.Bytes(), &selected))
	require.Equal(t, append(first.Markers, second.Markers...), selected.Markers)
}
