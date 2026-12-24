package api

import (
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/photoprism/get"
)

const faceReviewSessionLimit = 20

// Only this view is returned to clients. The queue retains no bearer tokens,
// embeddings or landmarks. Completed jobs and undo data expire together.
type faceReviewStatus struct {
	ID         string
	Action     string
	SubjUID    string
	Name       string
	State      string
	Total      int
	Processed  int
	Changed    int
	Skipped    int
	Failed     int
	CanUndo    bool
	UndoOf     string
	Error      string
	CreatedAt  time.Time
	MarkerUIDs []string `json:",omitempty"`
}

type faceReviewItem struct {
	faceReviewSelection
	photoUID string
	fileHash string
}

type faceReviewChange struct {
	item   faceReviewItem
	before entity.FaceReviewState
	after  entity.FaceReviewState
}

type faceReviewJob struct {
	faceReviewStatus
	owner    string
	items    []faceReviewItem
	changes  []faceReviewChange
	finished time.Time
}

type faceReviewQueue struct {
	mu      sync.Mutex
	jobs    []*faceReviewJob
	running bool
}

// prune is called under the queue lock. Only completed jobs can be evicted.
func (q *faceReviewQueue) prune() {
	cutoff := time.Now().Add(-time.Hour)
	q.jobs = slices.DeleteFunc(q.jobs, func(job *faceReviewJob) bool {
		return !job.finished.IsZero() && job.finished.Before(cutoff)
	})
}

func (q *faceReviewQueue) statuses(owner string) []faceReviewStatus {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.prune()

	result := make([]faceReviewStatus, 0)
	for i := len(q.jobs) - 1; i >= 0; i-- {
		if job := q.jobs[i]; job.owner == owner {
			result = append(result, job.faceReviewStatus)
		}
	}
	return result
}

// excludedMarkers takes a snapshot under the queue lock before the preview
// query runs. Pending jobs always hide their selection. For completed batches
// the review can also hide the successful edits still available for undo.
// An undo moves those changes to the pending job until it finishes.
func (q *faceReviewQueue) excludedMarkers(owner string, exclude []string) []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.prune()

	var ids []string
	for _, job := range q.jobs {
		if job.owner != owner {
			continue
		}
		if job.finished.IsZero() {
			ids = append(ids, job.MarkerUIDs...)
		} else if job.CanUndo && slices.Contains(exclude, job.ID) {
			for i := range job.changes {
				ids = append(ids, job.changes[i].item.UID)
			}
		}
	}
	return ids
}

// enqueue never waits for the global people lock. The single worker starts
// on demand, drains in submission order, then exits when no jobs remain.
func (q *faceReviewQueue) enqueue(job *faceReviewJob) (faceReviewStatus, int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.prune()

	var original *faceReviewJob
	owned := 0
	pending := make(map[string]bool)
	for _, j := range q.jobs {
		if j.owner != job.owner {
			continue
		}
		owned++
		if j.ID == job.UndoOf {
			original = j
		}
		for _, uid := range j.MarkerUIDs {
			pending[uid] = true
		}
	}

	if job.Action == "undo" {
		if original == nil {
			return faceReviewStatus{}, http.StatusNotFound
		}
		if !original.CanUndo {
			return faceReviewStatus{}, http.StatusConflict
		}
		job.changes = original.changes
		job.Total = len(job.changes)
		for _, change := range job.changes {
			job.items = append(job.items, change.item)
			job.MarkerUIDs = append(job.MarkerUIDs, change.item.UID)
		}
	}
	for _, uid := range job.MarkerUIDs {
		if pending[uid] {
			return faceReviewStatus{}, http.StatusConflict
		}
	}
	if owned >= faceReviewSessionLimit || len(q.jobs) >= 64 {
		idx := slices.IndexFunc(q.jobs, func(j *faceReviewJob) bool {
			return !j.finished.IsZero() && (owned < faceReviewSessionLimit || j.owner == job.owner)
		})
		if idx < 0 {
			return faceReviewStatus{}, http.StatusTooManyRequests
		}
		q.jobs = slices.Delete(q.jobs, idx, idx+1)
	}
	if original != nil {
		original.CanUndo = false
		original.changes = nil
	}
	q.jobs = append(q.jobs, job)
	if !q.running {
		q.running = true
		go q.drain()
	}
	return job.faceReviewStatus, http.StatusAccepted
}

func (q *faceReviewQueue) drain() {
	for {
		q.mu.Lock()
		idx := slices.IndexFunc(q.jobs, func(j *faceReviewJob) bool { return j.State == "queued" })
		if idx < 0 {
			q.running = false
			q.mu.Unlock()
			return
		}
		job := q.jobs[idx]
		q.mu.Unlock()

		reason := q.execute(job)
		q.mu.Lock()
		job.State = "done"
		if reason != "" {
			job.State, job.Error = "failed", reason
			job.Failed += job.Total - job.Processed
			job.Processed = job.Total
		} else if job.Failed > 0 {
			job.State, job.Error = "failed", "failed"
		}
		if job.Action == "undo" {
			// A temporary failure before the first write must not consume undo.
			if job.Changed == 0 && job.Failed > 0 {
				for _, original := range q.jobs {
					if original.owner == job.owner && original.ID == job.UndoOf {
						original.changes, original.CanUndo = job.changes, true
						break
					}
				}
			}
			job.changes = nil
		}
		job.CanUndo = len(job.changes) > 0
		job.items, job.MarkerUIDs = nil, nil
		job.finished = time.Now()
		q.mu.Unlock()
	}
}

// Recheck the persisted session and ACL when the worker actually runs. A
// revoked login cannot authorize work left waiting behind another edit.
func faceReviewSession(owner string) *entity.Session {
	conf := get.Config()
	if !conf.Settings().Features.People || !conf.Unsafe() && conf.WakeupInterval() > time.Hour {
		return nil
	}
	s := &entity.Session{}
	if conf.Public() {
		s = get.Session().Public()
		if s.ID != owner {
			return nil
		}
	} else if err := entity.Db().Where("id = ?", owner).First(s).Error; err != nil || s.HasAudience() || s.Expired() || s.TimedOut() {
		return nil
	}
	if !faceReviewAllowed(s) || authorizeSession(s.IP(), s, acl.ResourceFiles, acl.Permissions{acl.ActionUpdate}).Invalid() {
		return nil
	}
	return s
}

func (q *faceReviewQueue) execute(job *faceReviewJob) (reason string) {
	defer func() {
		if recover() != nil {
			log.Errorf("faces: review job %s failed unexpectedly", job.ID)
			reason = "failed"
		}
	}()
	deadline := time.Now().Add(5 * time.Minute)
	delay := 100 * time.Millisecond
	for mutex.UpdatePeople.Start() != nil {
		if time.Now().After(deadline) {
			return "busy"
		}
		time.Sleep(delay)
		delay = min(delay*2, 2*time.Second)
	}
	defer mutex.UpdatePeople.Stop()
	q.mu.Lock()
	job.State = "running"
	q.mu.Unlock()

	primary := make([]string, 0)
	photos := make([]string, 0)
	seen := make(map[string]bool)
	const chunk = 100
	for start := 0; start < job.Total; start += chunk {
		if mutex.UpdatePeople.Canceled() || get.Config().FacesLocked() != "" {
			reason = "busy"
			break
		}
		s := faceReviewSession(job.owner)
		if s == nil {
			reason = "access"
			break
		}
		if job.Action == "assign" {
			target := FindSubjectForSession(job.SubjUID, s)
			if target == nil || !target.IsPerson() || target.SubjName != job.Name {
				reason = "stale"
				break
			}
		}
		end := min(start+chunk, job.Total)
		rows, err := faceReviewRows(s, job.MarkerUIDs[start:end], job.Action == "undo")
		if err != nil {
			reason = "failed"
			break
		}
		for i := start; i < end; i++ {
			item := job.items[i]
			row := rows[item.UID]
			change, applyErr := job.apply(s, i, row)
			q.mu.Lock()
			job.Processed++
			switch {
			case errors.Is(applyErr, entity.ErrFaceReviewStale), errors.Is(applyErr, entity.ErrFaceReviewUnchanged):
				job.Skipped++
			case applyErr != nil:
				job.Failed++
			default:
				job.Changed++
				if job.Action != "undo" {
					job.changes = append(job.changes, change)
				}
				if !seen[row.PhotoUID] {
					photos = append(photos, row.PhotoUID)
					seen[row.PhotoUID] = true
				}
				if row.FilePrimary {
					primary = append(primary, row.PhotoUID)
				}
			}
			q.mu.Unlock()
		}
	}
	if len(photos) > 0 {
		err := query.FinalizeFaceReview(primary)
		event.PublishEntities("photos", StatusUpdated.String(), photos)
		if err != nil {
			log.Errorf("faces: metadata refresh failed for review job %s", job.ID)
			return "finalize"
		}
	}
	return reason
}

func (job *faceReviewJob) apply(s *entity.Session, i int, row *faceReviewRow) (faceReviewChange, error) {
	item := job.items[i]
	if row == nil || row.PhotoUID != item.photoUID || row.FileHash != item.fileHash {
		return faceReviewChange{}, entity.ErrFaceReviewStale
	}
	if job.Action == "undo" {
		change := job.changes[i]
		old := entity.Marker{SubjUID: change.before.SubjUID, MarkerName: change.before.MarkerName}
		if old.WithheldFromSession(s) {
			return faceReviewChange{}, entity.ErrFaceReviewStale
		}
		return faceReviewChange{}, entity.UndoFaceReview(change.after, change.before)
	}
	if faceReviewRevision(&row.Marker) != item.Revision {
		return faceReviewChange{}, entity.ErrFaceReviewStale
	}
	before := entity.FaceReviewSnapshot(&row.Marker)
	after, err := entity.ApplyFaceReview(before, job.Action, job.SubjUID)
	return faceReviewChange{item, before, after}, err
}
