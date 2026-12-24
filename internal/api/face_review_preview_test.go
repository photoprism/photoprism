package api

import (
	"encoding/base32"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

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
	for _, suffix := range []string{
		"?count=1001", "?offset=-1", "?count=0", "?subject=bad", "?exclude=bad", "?exclude=" + strings.Repeat(id+",", faceReviewSessionLimit) + id,
		"?skipped=", "?skipped=bad", "?skipped=" + id + "&skipped=" + id,
		"?cluster=", "?cluster=unknown", "?cluster=" + strings.Repeat("0", 32), "?cluster=" + entity.FaceFixtures.Get("unknown").ID + "&cluster=",
		"?q=" + strings.Repeat("q", 1025), "?year=-1", "?year=10000", "?type=other", "?order=name%20DESC", "?reverse=maybe",
	} {
		r := AuthenticatedRequest(app, http.MethodGet, path+suffix, token)
		require.Equal(t, http.StatusBadRequest, r.Code, r.Body.String())
	}
	for _, body := range []string{
		`{}`, `{"Photos":[]}`, `{"Photos":["invalid"]}`, `{"Photos":["ps6sg6be2lvl0y11"],"Order":"other"}`,
		`{"Photos":["ps6sg6be2lvl0y11"],"Cluster":"bad"}`,
	} {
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

func TestFaceReviewPreviewCluster(t *testing.T) {
	app, router, _ := NewApiTest()
	FaceReview(router)
	token := AuthenticateAdmin(app, router)
	const path = "/api/v1/face-review/preview"

	raw, err := rnd.RandomBytes(20)
	require.NoError(t, err)
	cluster := entity.Face{ID: base32.StdEncoding.EncodeToString(raw), FaceSrc: entity.SrcAuto}
	require.NoError(t, entity.Db().Create(&cluster).Error)
	t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Face{}, "id = ?", cluster.ID) })
	other := entity.FaceFixtures.Get("unknown").ID
	person := entity.SubjectFixtures.Get("john-doe").SubjUID
	file := entity.FileFixtures.Get("bridge.jpg")
	private := entity.FileFixtures.Get("Photo06.png")
	markers := []entity.Marker{
		{FileUID: file.FileUID, FaceID: cluster.ID, Score: 95},
		{FileUID: private.FileUID, FaceID: cluster.ID, Score: 75},
		{FileUID: file.FileUID, FaceID: other},
		{FileUID: file.FileUID, FaceID: cluster.ID, MarkerInvalid: true},
		{FileUID: file.FileUID, FaceID: cluster.ID, SubjUID: person},
		{FileUID: file.FileUID, FaceID: cluster.ID, MarkerName: "Already Identified"},
	}
	for i := range markers {
		m := &markers[i]
		m.MarkerType, m.X, m.W, m.H = entity.MarkerFace, float32(i+1)/10, 0.1, 0.1
		require.NoError(t, entity.Db().Create(m).Error)
		t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Marker{}, "marker_uid = ?", m.MarkerUID) })
	}

	read := func(query string) faceReviewPage {
		t.Helper()
		r := AuthenticatedRequest(app, http.MethodGet, path+"?cluster="+cluster.ID+query, token)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		var page faceReviewPage
		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &page))
		return page
	}
	first := read("&count=1&order=score")
	require.EqualValues(t, 2, first.Total)
	require.Len(t, first.Markers, 1)
	require.Equal(t, markers[0].MarkerUID, first.Markers[0].UID)
	second := read("&count=1&offset=1&order=score&subject=unknown")
	require.Len(t, second.Markers, 1)
	require.Equal(t, markers[1].MarkerUID, second.Markers[0].UID)
	require.Zero(t, read("&subject="+person).Total)
	require.EqualValues(t, 1, read("&q=bridge.jpg").Total)

	filter := faceReviewFilter{Cluster: cluster.ID, Count: 10, Photos: []string{file.PhotoUID}}
	body, err := json.Marshal(filter)
	require.NoError(t, err)
	r := AuthenticatedRequestWithBody(app, http.MethodPost, path, string(body), token)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	var page faceReviewPage
	require.NoError(t, json.Unmarshal(r.Body.Bytes(), &page))
	require.EqualValues(t, 1, page.Total)
	require.Equal(t, first.Markers, page.Markers)

	guest := &entity.Session{}
	guest.SetUser(entity.UserFixtures.Pointer("guest"))
	filter.Photos = nil
	page, err = listReviewFaces(entity.Db(), guest, filter, []string{markers[0].MarkerUID})
	require.NoError(t, err)
	require.Zero(t, page.Total)

	// A regrouped detection must be reviewed again before it can be edited.
	require.NoError(t, entity.Db().Model(&markers[0]).UpdateColumn("face_id", other).Error)
	edit := faceReviewRequest{Action: "invalid", Markers: []faceReviewSelection{{markers[0].MarkerUID, first.Markers[0].Revision}}}
	body, err = json.Marshal(edit)
	require.NoError(t, err)
	r = AuthenticatedRequestWithBody(app, http.MethodPost, "/api/v1/face-review/jobs", string(body), token)
	require.Equal(t, http.StatusAccepted, r.Code, r.Body.String())
	var job faceReviewStatus
	require.NoError(t, json.Unmarshal(r.Body.Bytes(), &job))
	require.Equal(t, "done", job.State)
	require.Equal(t, 1, job.Skipped)
	require.Zero(t, job.Changed)
	require.False(t, entity.FindMarker(markers[0].MarkerUID).MarkerInvalid)
	require.EqualValues(t, 1, read("").Total)
	require.NoError(t, entity.Db().Model(&cluster).UpdateColumn("subj_uid", person).Error)
	require.Zero(t, read("").Total)
}

func TestFaceReviewPreviewFilters(t *testing.T) {
	app, router, _ := NewApiTest()
	FaceReview(router)
	token := AuthenticateAdmin(app, router)
	const path = "/api/v1/face-review/preview"
	person := entity.NewSubject("Face Review Search Test", entity.SubjPerson, entity.SrcManual)
	require.NoError(t, person.Create())
	t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Subject{}, "subj_uid = ?", person.SubjUID) })
	createFile := func(name, mediaType string, year int, size int64, favorite bool) entity.File {
		date := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
		p := entity.Photo{PhotoType: mediaType, PhotoYear: year, PhotoFavorite: favorite, TakenAt: date, TakenAtLocal: date,
			PhotoTitle: "Summer Trip", PublishedAt: entity.TimePointer(entity.Now().Add(time.Hour))}
		require.NoError(t, entity.Db().Create(&p).Error)
		t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Photo{}, p.ID) })
		file := entity.File{PhotoUID: p.PhotoUID, PhotoID: p.ID, FilePrimary: true, FileName: name, OriginalName: "CameraRoll/" + name, FileSize: size}
		require.NoError(t, entity.Db().Create(&file).Error)
		t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.File{}, file.ID) })
		return file
	}
	createMarker := func(file entity.File, x float32, size, score int, subject string, invalid bool) string {
		m := &entity.Marker{FileUID: file.FileUID, MarkerType: entity.MarkerFace, MarkerInvalid: invalid,
			SubjUID: subject, X: x, Y: 0.4, W: 0.1, H: 0.1, Score: score, Size: size}
		require.NoError(t, entity.Db().Create(m).Error)
		t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Marker{}, "marker_uid = ?", m.MarkerUID) })
		return m.MarkerUID
	}
	a := createFile("Screens/100%_A.JPG", entity.MediaImage, 2021, 200, true)
	b := createFile("Screens/100XXA.MP4", entity.MediaVideo, 2024, 100, false)
	right := createMarker(a, 0.8, 60, 90, person.SubjUID, false)
	left := createMarker(a, 0.2, 90, 70, person.SubjUID, false)
	single := createMarker(b, 0.4, 70, 80, person.SubjUID, false)
	createMarker(b, 0.7, 60, 90, "", true)

	read := func(query string) faceReviewPage {
		r := AuthenticatedRequest(app, http.MethodGet, path+"?subject="+person.SubjUID+"&"+query, token)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		var page faceReviewPage
		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &page))
		return page
	}
	for _, test := range []struct {
		query string
		want  []string
	}{
		{"order=name", []string{left, right, single}},
		{"order=taken", []string{single, left, right}},
		{"order=size", []string{left, right, single}},
		{"order=score", []string{right, single, left}},
		{"order=face", []string{left, single, right}},
		{"order=face&reverse=true", []string{right, single, left}},
		{"order=name&q=100%25_", []string{left, right}},
		{"order=name&q=cameraroll%2Fscreens%2F", []string{left, right, single}},
		{"order=taken&q=summer%20trip", []string{single, left, right}},
		{"order=name&multiple=true", []string{left, right}},
		{"year=2024&type=video", []string{single}},
		{"year=2024&favorite=true", []string{}},
		{"type=photo&year=2024", []string{}},
	} {
		t.Run(test.query, func(t *testing.T) {
			page := read(test.query)
			require.EqualValues(t, len(test.want), page.Total)
			require.Len(t, page.Markers, len(test.want))
			for i, uid := range test.want {
				require.Equal(t, uid, page.Markers[i].UID)
			}
		})
	}

	page := read("order=name&count=1&offset=1&multiple=true&favorite=true")
	require.EqualValues(t, 2, page.Total)
	require.Len(t, page.Markers, 1)
	require.Equal(t, right, page.Markers[0].UID)
	require.Equal(t, 60, page.Markers[0].Size)
	require.Equal(t, a.FileName, page.Markers[0].FileName)

	filter := faceReviewFilter{Photos: []string{a.PhotoUID}, Subject: person.SubjUID, Q: "screens/", Year: 2021,
		Favorite: true, Multiple: true, Type: "photo", Order: "name", Count: 1, Offset: 1}
	body, err := json.Marshal(filter)
	require.NoError(t, err)
	r := AuthenticatedRequestWithBody(app, http.MethodPost, path, string(body), token)
	require.Equal(t, http.StatusOK, r.Code, r.Body.String())
	var selected faceReviewPage
	require.NoError(t, json.Unmarshal(r.Body.Bytes(), &selected))
	require.Equal(t, page, selected)

	// An unidentified sibling still counts after filtering the view by a
	// specific person. A hidden identity must not reveal that second face.
	sibling := createMarker(b, 0.5, 60, 90, "", false)
	require.EqualValues(t, 1, read("type=video&multiple=true").Total)
	limited := entity.SessionFixtures.Pointer("visitor")
	filter = faceReviewFilter{Subject: person.SubjUID, Multiple: true, Type: "video", Count: 10}
	page, err = listReviewFaces(entity.Db(), limited, filter, nil)
	require.NoError(t, err)
	require.Len(t, page.Markers, 1)
	require.Empty(t, page.Markers[0].FileName)
	private := entity.NewSubject("Private Review Search Test", entity.SubjPerson, entity.SrcManual)
	private.SubjHidden = true
	require.NoError(t, private.Create())
	t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Subject{}, "subj_uid = ?", private.SubjUID) })
	require.NoError(t, entity.Db().Model(&entity.Marker{}).Where("marker_uid = ?", sibling).UpdateColumn("subj_uid", private.SubjUID).Error)
	page, err = listReviewFaces(entity.Db(), limited, filter, nil)
	require.NoError(t, err)
	require.Zero(t, page.Total)
	// A queued selection or retry must not expose an identity hidden later.
	for _, undo := range []bool{false, true} {
		rows, err := faceReviewRows(limited, []string{single, sibling}, undo)
		require.NoError(t, err)
		require.Contains(t, rows, single)
		require.NotContains(t, rows, sibling)
	}
	page, err = listReviewFaces(entity.Db().Where("markers.marker_uid IN ?", []string{sibling}), limited, faceReviewFilter{Count: 10}, nil)
	require.NoError(t, err)
	require.Zero(t, page.Total)

	// The marker is visible now, but undo would restore a hidden name.
	withheld, err := entity.FindWithheldPeople()
	require.NoError(t, err)
	row := &faceReviewRow{Marker: *entity.FindMarker(single), PhotoUID: b.PhotoUID, FileHash: b.FileHash}
	before := entity.FaceReviewSnapshot(&row.Marker)
	before.SubjUID, before.MarkerName = "", private.SubjName
	job := newFaceReviewJob("owner", "undo", 1)
	job.items = []faceReviewItem{{photoUID: b.PhotoUID, fileHash: b.FileHash}}
	job.changes = []faceReviewChange{{FaceReviewChange: entity.FaceReviewChange{Before: before, After: entity.FaceReviewSnapshot(&row.Marker)}}}
	_, err = job.apply(0, row, withheld)
	require.ErrorIs(t, err, entity.ErrFaceReviewStale)
	require.Equal(t, person.SubjUID, entity.FindMarker(single).SubjUID)
}
