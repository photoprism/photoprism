package api

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// srcTestMarker stores a face marker with the given subject source and name on a fixture file.
func srcTestMarker(t *testing.T, subjSrc, name string) *entity.Marker {
	t.Helper()

	m := entity.Marker{
		MarkerUID:  rnd.GenerateUID('m'),
		FileUID:    entity.FileFixtures.Get("exampleDNGFile.dng").FileUID,
		MarkerType: entity.MarkerFace,
		MarkerSrc:  entity.SrcImage,
		SubjSrc:    subjSrc,
		MarkerName: name,
		W:          0.1,
		H:          0.1,
	}

	require.NoError(t, entity.UnscopedDb().Create(&m).Error)
	t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Marker{}, "marker_uid = ?", m.MarkerUID) })

	return &m
}

// srcTestCleanup removes the people a test may have created by name.
func srcTestCleanup(t *testing.T, names ...string) {
	t.Cleanup(func() {
		for _, name := range names {
			entity.UnscopedDb().Delete(&entity.Subject{}, "subj_name = ?", name)
		}
	})
}

// cleanupKnownSubjects repairs the Subjects that are always modified.
func cleanupKnownSubjects(t *testing.T) {
	t.Cleanup(func() {
		sl := []string{"joe-biden", "jane-doe", "actress-1", "actor-1"}
		for _, sn := range sl {
			s := entity.SubjectFixtures.Get(sn)
			require.NoError(t, entity.UnscopedDb().Model(&entity.Subject{}).Where("subj_uid = ?", s.SubjUID).UpdateColumns(entity.Values{"file_count": s.FileCount, "photo_count": s.PhotoCount, "thumb": s.Thumb}).Error)
		}
	})
}

// cleanupRefreshSubjects saves the listed Subject fixtures
func cleanupRefreshSubjects(t *testing.T, subjects ...string) {
	t.Cleanup(func() {
		for _, sf := range subjects {
			require.NoError(t, entity.UnscopedDb().Save(entity.SubjectFixtures.Pointer(sf)).Error)
		}
	})
}

// TestUpdateMarker_SubjectSrc pins which subject sources a request may name a face with.
func TestUpdateMarker_SubjectSrc(t *testing.T) {
	app, router, _ := NewApiTest()
	UpdateMarker(router)

	const name = "Marker Src Gate Person"
	srcTestCleanup(t, name)
	cleanupKnownSubjects(t)

	t.Run("WebUI", func(t *testing.T) {
		m := srcTestMarker(t, entity.SrcAuto, "")
		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/markers/"+m.MarkerUID, `{"SubjSrc":"manual","Name":"`+name+`"}`)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, entity.SrcManual, gjson.Get(r.Body.String(), "SubjSrc").String())
		assert.Equal(t, entity.SrcManual, entity.FindMarker(m.MarkerUID).SubjSrc)
		assert.Equal(t, name, entity.FindMarker(m.MarkerUID).MarkerName)
	})
	t.Run("Batch", func(t *testing.T) {
		m := srcTestMarker(t, entity.SrcAuto, "")
		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/markers/"+m.MarkerUID, `{"SubjSrc":"batch","Name":"`+name+`"}`)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, entity.SrcBatch, entity.FindMarker(m.MarkerUID).SubjSrc)
	})
	t.Run("Rejected", func(t *testing.T) {
		for _, src := range []string{entity.SrcAdmin, entity.SrcVision, entity.SrcXmp, entity.SrcMeta, entity.SrcImage, entity.SrcMarker, "zzz"} {
			m := srcTestMarker(t, entity.SrcAuto, "")
			r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/markers/"+m.MarkerUID, `{"SubjSrc":"`+src+`","Name":"`+name+`"}`)
			assert.Equal(t, http.StatusBadRequest, r.Code, src)

			stored := entity.FindMarker(m.MarkerUID)
			require.NotNil(t, stored, src)
			assert.Equal(t, entity.SrcAuto, stored.SubjSrc, src)
			assert.Empty(t, stored.MarkerName, src)
			assert.Empty(t, stored.SubjUID, src)
		}
	})
	t.Run("RejectedShapes", func(t *testing.T) {
		for _, body := range []string{
			`{"SubjSrc":"Manual","Name":"` + name + `"}`,
			`{"SubjSrc":" manual","Name":"` + name + `"}`,
			`{"SubjSrc":"manual","SubjSrc":"admin","Name":"` + name + `"}`,
			`{"subjsrc":"admin","Name":"` + name + `"}`,
		} {
			m := srcTestMarker(t, entity.SrcAuto, "")
			r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/markers/"+m.MarkerUID, body)
			assert.Equal(t, http.StatusBadRequest, r.Code, body)
			assert.Empty(t, entity.FindMarker(m.MarkerUID).MarkerName, body)
		}
	})
	t.Run("RejectedSourceChange", func(t *testing.T) {
		m := srcTestMarker(t, entity.SrcManual, name)
		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/markers/"+m.MarkerUID, `{"SubjSrc":"admin","Name":"`+name+`"}`)
		assert.Equal(t, http.StatusBadRequest, r.Code)
		assert.Equal(t, entity.SrcManual, entity.FindMarker(m.MarkerUID).SubjSrc)
	})
	t.Run("RejectedNameChange", func(t *testing.T) {
		m := srcTestMarker(t, entity.SrcXmp, "Marker Src Xmp Person")
		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/markers/"+m.MarkerUID, `{"Name":"`+name+`"}`)
		assert.Equal(t, http.StatusBadRequest, r.Code, "the stored source is not one a person may name with")
		assert.Equal(t, "Marker Src Xmp Person", entity.FindMarker(m.MarkerUID).MarkerName)
	})
	t.Run("AutoSrc", func(t *testing.T) {
		m := srcTestMarker(t, entity.SrcAuto, "")
		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/markers/"+m.MarkerUID, `{"SubjSrc":"","Name":"`+name+`"}`)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		stored := entity.FindMarker(m.MarkerUID)
		require.NotNil(t, stored)
		assert.Equal(t, entity.SrcAuto, stored.SubjSrc)
		assert.Empty(t, stored.MarkerName, "the name is not applied")
	})
	t.Run("AutoSrcOnXmp", func(t *testing.T) {
		m := srcTestMarker(t, entity.SrcXmp, "Marker Src Xmp Person")
		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/markers/"+m.MarkerUID, `{"SubjSrc":"","Name":"`+name+`"}`)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.Equal(t, "Marker Src Xmp Person", entity.FindMarker(m.MarkerUID).MarkerName, "the name is not applied")
		assert.Equal(t, entity.SrcXmp, entity.FindMarker(m.MarkerUID).SubjSrc)
	})
	t.Run("BlankNameOnXmpReject", func(t *testing.T) {
		m := srcTestMarker(t, entity.SrcXmp, "Marker Src Xmp Person")
		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/markers/"+m.MarkerUID, `{"Invalid":true,"Name":""}`)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.True(t, entity.FindMarker(m.MarkerUID).MarkerInvalid)
		assert.Equal(t, "Marker Src Xmp Person", entity.FindMarker(m.MarkerUID).MarkerName)
	})
	t.Run("SpacedNameOnXmp", func(t *testing.T) {
		m := srcTestMarker(t, entity.SrcXmp, "Marker Src Xmp Person")
		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/markers/"+m.MarkerUID, `{"Invalid":true,"Name":" Marker Src Xmp Person "}`)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.True(t, entity.FindMarker(m.MarkerUID).MarkerInvalid)
	})
	t.Run("InvalidAuto", func(t *testing.T) {
		m := srcTestMarker(t, entity.SrcAuto, "")
		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/markers/"+m.MarkerUID, `{"Invalid":true}`)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		stored := entity.FindMarker(m.MarkerUID)
		require.NotNil(t, stored)
		assert.True(t, stored.MarkerInvalid)
		assert.Equal(t, entity.SrcAuto, stored.SubjSrc)
	})
	t.Run("InvalidXmp", func(t *testing.T) {
		m := srcTestMarker(t, entity.SrcXmp, "Marker Src Xmp Person")
		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/markers/"+m.MarkerUID, `{"Invalid":true}`)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())

		stored := entity.FindMarker(m.MarkerUID)
		require.NotNil(t, stored)
		assert.True(t, stored.MarkerInvalid)
		assert.Equal(t, entity.SrcXmp, stored.SubjSrc, "source unchanged")
	})
}

// TestCreateMarker_SubjectSrc pins that a new marker is named only with a source a person may set.
func TestCreateMarker_SubjectSrc(t *testing.T) {
	app, router, _ := NewApiTest()
	CreateMarker(router)

	const name = "Marker Src Create Person"
	srcTestCleanup(t, name)
	cleanupKnownSubjects(t)

	fileUID := entity.FileFixtures.Get("exampleDNGFile.dng").FileUID
	body := func(subjSrc, name string) string {
		return `{"FileUID":"` + fileUID + `","Type":"face","Src":"manual","X":0.1,"Y":0.1,"W":0.2,"H":0.2,"SubjSrc":"` + subjSrc + `","Name":"` + name + `"}`
	}
	cleanup := func(r string) {
		if uid := gjson.Get(r, "UID").String(); uid != "" {
			t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Marker{}, "marker_uid = ?", uid) })
		}
	}

	t.Run("WebUI", func(t *testing.T) {
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/markers", body("", ""))
		cleanup(r.Body.String())
		assert.Equal(t, http.StatusCreated, r.Code, r.Body.String())
	})
	t.Run("Manual", func(t *testing.T) {
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/markers", body(entity.SrcManual, name))
		cleanup(r.Body.String())
		assert.Equal(t, http.StatusCreated, r.Code, r.Body.String())
		assert.Equal(t, name, gjson.Get(r.Body.String(), "Name").String())
	})
	t.Run("BlankNameAdmin", func(t *testing.T) {
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/markers", body(entity.SrcAdmin, ""))
		cleanup(r.Body.String())
		require.Equal(t, http.StatusCreated, r.Code, r.Body.String())
		stored := entity.FindMarker(gjson.Get(r.Body.String(), "UID").String())
		require.NotNil(t, stored)
		assert.Equal(t, entity.SrcAuto, stored.SubjSrc, "a blank name stores no source")
	})
	t.Run("Admin", func(t *testing.T) {
		var before int64
		require.NoError(t, entity.UnscopedDb().Model(&entity.Marker{}).Where("file_uid = ?", fileUID).Count(&before).Error)

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/markers", body(entity.SrcAdmin, name))
		cleanup(r.Body.String())
		assert.Equal(t, http.StatusBadRequest, r.Code, r.Body.String())

		var after int64
		require.NoError(t, entity.UnscopedDb().Model(&entity.Marker{}).Where("file_uid = ?", fileUID).Count(&after).Error)
		assert.EqualValues(t, before, after, "nothing stored")
	})
}

// TestMarkerSubjectSrcAccepted pins the naming gate for each subject source.
func TestMarkerSubjectSrcAccepted(t *testing.T) {
	t.Run("Unchanged", func(t *testing.T) {
		assert.True(t, markerSubjectSrcAccepted("Jane", entity.SrcXmp, form.Marker{MarkerName: "Jane", SubjSrc: entity.SrcXmp}))
	})
	t.Run("Auto", func(t *testing.T) {
		assert.True(t, markerSubjectSrcAccepted("", entity.SrcAuto, form.Marker{MarkerName: "Jane", SubjSrc: entity.SrcAuto}))
	})
	t.Run("Accepted", func(t *testing.T) {
		for _, src := range []string{entity.SrcBatch, entity.SrcManual} {
			assert.True(t, markerSubjectSrcAccepted("", entity.SrcAuto, form.Marker{MarkerName: "Jane", SubjSrc: src}), src)
		}
	})
	t.Run("Rejected", func(t *testing.T) {
		for _, src := range []string{entity.SrcAdmin, entity.SrcVision, entity.SrcXmp, entity.SrcMeta, entity.SrcMarker, entity.SrcImage, entity.SrcDefault, "zzz"} {
			assert.False(t, markerSubjectSrcAccepted("", entity.SrcAuto, form.Marker{MarkerName: "Jane", SubjSrc: src}), src)
		}
	})
	t.Run("SourceChange", func(t *testing.T) {
		assert.False(t, markerSubjectSrcAccepted("Jane", entity.SrcManual, form.Marker{MarkerName: "Jane", SubjSrc: entity.SrcAdmin}))
	})
	t.Run("BlankName", func(t *testing.T) {
		assert.True(t, markerSubjectSrcAccepted("Jane", entity.SrcXmp, form.Marker{MarkerName: " ", SubjSrc: entity.SrcAdmin}))
	})
	t.Run("NameChange", func(t *testing.T) {
		assert.False(t, markerSubjectSrcAccepted("Jane", entity.SrcXmp, form.Marker{MarkerName: "Joan", SubjSrc: entity.SrcXmp}))
	})
}

// TestUpdateMarker_OptimizeNamingSources merges clusters after a person's marker update.
func TestUpdateMarker_OptimizeNamingSources(t *testing.T) {
	app, router, _ := NewApiTest()
	UpdateMarker(router)
	for _, tc := range []struct {
		name, src string
		merge     bool
	}{
		{"Manual", entity.SrcManual, true}, {"Batch", entity.SrcBatch, true},
		{"Auto", entity.SrcAuto, false}, {"Xmp", entity.SrcXmp, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			subject := entity.NewSubject("Optimize Naming "+tc.name, entity.SubjPerson, entity.SrcManual)
			require.NoError(t, subject.Create())
			t.Cleanup(func() {
				entity.UnscopedDb().Delete(&entity.Marker{}, "subj_uid = ?", subject.SubjUID)
				entity.UnscopedDb().Delete(&entity.Face{}, "subj_uid = ?", subject.SubjUID)
				entity.UnscopedDb().Delete(subject)
				entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", 1000001).UpdateColumn("checked_at", entity.PhotoFixtures.Get("Photo01").CheckedAt)
			})
			cleanupKnownSubjects(t)
			base := face.FixtureEmbedding(9531)
			var first *entity.Face
			for i := 0; i < face.ManualClusterCore; i++ {
				embedding := face.FixtureEmbeddingAt(base, face.ClusterDist*0.5, uint64(9532+i))
				f := entity.NewFace(subject.SubjUID, entity.SrcManual, face.Embeddings{embedding}, face.EmbeddingModelName())
				require.NoError(t, f.Create())
				if first == nil {
					first = f
				}
			}
			require.NotNil(t, first)
			m := entity.Marker{MarkerUID: rnd.GenerateUID('m'), FileUID: entity.FileFixtures.Get("exampleDNGFile.dng").FileUID,
				MarkerType: entity.MarkerFace, MarkerSrc: entity.SrcImage, SubjUID: subject.SubjUID, SubjSrc: tc.src,
				MarkerName: subject.SubjName, FaceID: first.ID, FaceDist: 0, MarkerReview: true, W: 0.1, H: 0.1}
			m.SetEmbeddings(face.Embeddings{first.Embedding()}, first.EmbedModel, face.DetectorYuNet)
			require.NoError(t, entity.UnscopedDb().Create(&m).Error)
			before, err := query.ManuallyAddedFaces(false, false, subject.SubjUID)
			require.NoError(t, err)
			require.Len(t, before, face.ManualClusterCore)
			body := fmt.Sprintf(`{"Name":%q,"SubjSrc":%q,"Review":false}`, subject.SubjName, tc.src)
			r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/markers/"+m.MarkerUID, body)
			require.Equal(t, http.StatusOK, r.Code, r.Body.String())
			after, err := query.ManuallyAddedFaces(false, false, subject.SubjUID)
			require.NoError(t, err)
			stored := entity.FindMarker(m.MarkerUID)
			require.NotNil(t, stored)
			assert.Equal(t, tc.src, stored.SubjSrc)
			assert.False(t, stored.MarkerReview)
			if tc.merge {
				require.Len(t, after, 1)
				assert.Equal(t, after[0].ID, stored.FaceID)
			} else {
				assert.Len(t, after, len(before))
			}
		})
	}
}
