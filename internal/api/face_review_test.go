package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestFaceReviewQueue(t *testing.T) {
	app, router, conf := NewApiTest()
	conf.SetAuthMode(config.AuthModePasswd)
	defer conf.SetAuthMode(config.AuthModePublic)
	FaceReview(router)
	token := AuthenticateAdmin(app, router)
	require.NotEmpty(t, token)
	const path = "/api/v1/face-review/jobs"
	require.Equal(t, http.StatusUnauthorized, PerformRequest(app, http.MethodGet, path).Code)

	a := srcTestMarker(t, entity.SrcAuto, "Example One")
	b := srcTestMarker(t, entity.SrcAuto, "Example Two")
	load := func(uid string) *entity.Marker {
		m, err := query.MarkerByUID(uid)
		require.NoError(t, err)
		return m
	}
	selection := func(m *entity.Marker) faceReviewSelection {
		return faceReviewSelection{m.MarkerUID, faceReviewRevision(load(m.MarkerUID))}
	}
	submit := func(r faceReviewRequest, want int) faceReviewStatus {
		body, err := json.Marshal(r)
		require.NoError(t, err)
		res := AuthenticatedRequestWithBody(app, http.MethodPost, path, string(body), token)
		require.Equal(t, want, res.Code, res.Body.String())
		var job faceReviewStatus
		if want == http.StatusAccepted {
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), &job))
			require.Equal(t, "queued", job.State)
			require.NotEmpty(t, job.MarkerUIDs)
		}
		return job
	}
	wait := func(id string) faceReviewStatus {
		var result faceReviewStatus
		require.Eventually(t, func() bool {
			res := AuthenticatedRequest(app, http.MethodGet, path, token)
			var jobs []faceReviewStatus
			if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &jobs) != nil {
				return false
			}
			for _, j := range jobs {
				if j.ID == id && (j.State == "done" || j.State == "failed") {
					result = j
					return true
				}
			}
			return false
		}, 15*time.Second, 50*time.Millisecond)
		require.Equal(t, "done", result.State, result.Error)
		require.Equal(t, result.Total, result.Processed)
		require.Empty(t, result.MarkerUIDs)
		return result
	}

	first := faceReviewRequest{Action: "reject", Markers: []faceReviewSelection{selection(a)}}
	second := faceReviewRequest{Action: "invalid", Markers: []faceReviewSelection{selection(b)}}
	submit(faceReviewRequest{Action: "invalid", Markers: []faceReviewSelection{selection(a), selection(a)}}, http.StatusBadRequest)
	submit(faceReviewRequest{Action: "assign", Markers: first.Markers}, http.StatusBadRequest)

	// An unrelated edit holds the people lock. Both submissions must still
	// succeed and the worker must not edit either face until it is released.
	require.NoError(t, mutex.UpdatePeople.Start())
	var rejected, invalid faceReviewStatus
	func() {
		defer mutex.UpdatePeople.Stop()
		rejected = submit(first, http.StatusAccepted)
		invalid = submit(second, http.StatusAccepted)
		submit(first, http.StatusConflict)
		require.Equal(t, a.MarkerName, load(a.MarkerUID).MarkerName)
		require.False(t, load(b.MarkerUID).MarkerInvalid)
	}()
	require.True(t, wait(rejected.ID).CanUndo)
	require.Equal(t, 1, wait(invalid.ID).Changed)
	require.True(t, load(a.MarkerUID).RejectedMatch())
	require.True(t, load(b.MarkerUID).MarkerInvalid)
	submit(first, http.StatusConflict)

	undo := func(id string) faceReviewStatus {
		res := AuthenticatedRequest(app, http.MethodPost, path+"/"+id+"/undo", token)
		require.Equal(t, http.StatusAccepted, res.Code, res.Body.String())
		var j faceReviewStatus
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &j))
		require.Equal(t, id, j.UndoOf)
		return wait(j.ID)
	}
	require.Equal(t, 1, undo(invalid.ID).Changed)
	require.False(t, load(b.MarkerUID).MarkerInvalid)
	require.True(t, load(a.MarkerUID).RejectedMatch())
	require.Equal(t, 1, undo(rejected.ID).Changed)
	require.Equal(t, a.MarkerName, load(a.MarkerUID).MarkerName)
	require.Equal(t, http.StatusConflict, AuthenticatedRequest(app, http.MethodPost, path+"/"+rejected.ID+"/undo", token).Code)

	person := entity.NewSubject("Face Review Test Person", entity.SubjPerson, entity.SrcManual)
	require.NoError(t, person.Create())
	t.Cleanup(func() { entity.UnscopedDb().Delete(person) })
	assign := faceReviewRequest{Action: "assign", SubjUID: person.SubjUID, Markers: []faceReviewSelection{selection(a), selection(b)}}
	submit(assign, http.StatusBadRequest)
	assign.Markers = assign.Markers[:1]
	assigned := submit(assign, http.StatusAccepted)
	require.Equal(t, 1, wait(assigned.ID).Changed)
	require.Equal(t, person.SubjUID, load(a.MarkerUID).SubjUID)
	require.Equal(t, b.MarkerName, load(b.MarkerUID).MarkerName)
	require.NoError(t, entity.Db().Model(&entity.Marker{}).Where("marker_uid = ?", a.MarkerUID).Update("marker_name", "Later edit").Error)
	require.Equal(t, 1, undo(assigned.ID).Skipped)
	require.Equal(t, "Later edit", load(a.MarkerUID).MarkerName)

	// A marker edited while waiting is skipped, without touching its sibling.
	current := faceReviewRequest{Action: "invalid", Markers: []faceReviewSelection{selection(a), selection(b)}}
	require.NoError(t, mutex.UpdatePeople.Start())
	var pending faceReviewStatus
	func() {
		defer mutex.UpdatePeople.Stop()
		pending = submit(current, http.StatusAccepted)
		require.NoError(t, entity.Db().Model(&entity.Marker{}).Where("marker_uid = ?", a.MarkerUID).Update("marker_name", "More recent").Error)
	}()
	finished := wait(pending.ID)
	require.Equal(t, 1, finished.Skipped)
	require.Equal(t, 1, finished.Changed)
	require.False(t, load(a.MarkerUID).MarkerInvalid)
	require.True(t, load(b.MarkerUID).MarkerInvalid)
	require.Equal(t, 1, undo(pending.ID).Changed)
	require.Equal(t, "More recent", load(a.MarkerUID).MarkerName)
	require.False(t, load(b.MarkerUID).MarkerInvalid)
}

func TestFaceReviewQueueOwnershipAndLimits(t *testing.T) {
	// A paused worker makes ownership and bounds deterministic.
	q := &faceReviewQueue{running: true}
	job := newFaceReviewJob("owner", "invalid", 1)
	job.State, job.CanUndo, job.finished = "done", true, time.Now()
	job.MarkerUIDs = nil
	q.jobs = append(q.jobs, job)
	require.Empty(t, q.statuses("other"))
	undo := newFaceReviewJob("other", "undo", 0)
	undo.UndoOf = job.ID
	_, code := q.enqueue(undo)
	require.Equal(t, http.StatusNotFound, code)
	require.True(t, job.CanUndo)
	job.finished = time.Now().Add(-2 * time.Hour)
	require.Empty(t, q.statuses("owner"))
	for range 20 {
		next := newFaceReviewJob("owner", "invalid", 1)
		next.MarkerUIDs[0] = rnd.GenerateUID('m')
		_, code = q.enqueue(next)
		require.Equal(t, http.StatusAccepted, code)
	}
	_, code = q.enqueue(newFaceReviewJob("owner", "invalid", 1))
	require.Equal(t, http.StatusTooManyRequests, code)
	require.Len(t, q.statuses("owner"), 20)
}
