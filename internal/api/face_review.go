package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// FaceReview registers the review and background editing endpoints.
func FaceReview(router *gin.RouterGroup) {
	group := router.Group("/face-review")
	q := &faceReviewQueue{}
	group.GET("/preview", q.preview)
	group.POST("/preview", q.previewSelection)
	group.GET("/jobs", q.list)
	group.POST("/jobs", q.submit)
	group.POST("/jobs/:id/undo", q.undoJob)
}

func faceReviewAuth(c *gin.Context) *entity.Session {
	s := Auth(c, acl.ResourceFiles, acl.ActionUpdate)
	if s.Abort(c) {
		return nil
	}
	if !faceReviewAllowed(s) {
		AbortForbidden(c)
		return nil
	}
	if !get.Config().Settings().Features.People {
		AbortFeatureDisabled(c)
		return nil
	}
	return s
}

func faceReviewAllowed(s *entity.Session) bool {
	return s != nil && rnd.IsSessionID(s.ID) && s.Grants(acl.ResourcePeople, acl.ActionManage) &&
		s.SeesAnyDetail(acl.ResourcePeople) && s.SeesAnyDetail(acl.ResourcePhotos) && s.SeesAnyDetail(acl.ResourceFiles) &&
		(s.NoScope() || s.ValidateScope(acl.ResourcePeople, acl.Permissions{acl.ActionManage}))
}

// Revisions bind the selection to what the user saw. The worker checks the
// marker again after waiting and the entity layer checks it inside its write.
func faceReviewRevision(m *entity.Marker) string {
	b, err := json.Marshal(entity.FaceReviewSnapshot(m).RevisionState())
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(b)
	return hex.EncodeToString(digest[:])
}

type faceReviewSelection struct {
	UID      string
	Revision string
}

type faceReviewRequest struct {
	Action  string
	SubjUID string
	Markers []faceReviewSelection
}

func (r faceReviewRequest) valid() bool {
	if len(r.Markers) == 0 || len(r.Markers) > 1000 {
		return false
	}
	switch r.Action {
	case "assign":
		if !rnd.IsUnique(r.SubjUID, 'j') {
			return false
		}
	case "reject", "invalid":
		if r.SubjUID != "" {
			return false
		}
	default:
		return false
	}
	seen := make(map[string]bool, len(r.Markers))
	for _, item := range r.Markers {
		if !rnd.IsUnique(item.UID, 'm') || seen[item.UID] || len(item.Revision) != 64 {
			return false
		}
		if _, err := hex.DecodeString(item.Revision); err != nil {
			return false
		}
		seen[item.UID] = true
	}
	return true
}

type faceReviewRow struct {
	entity.Marker
	PhotoUID    string
	FilePrimary bool
	FileHash    string
}

// Fetch only the marker fields used by the snapshot. Never load embeddings
// for a selection, and scope files to the photos visible to this session.
func faceReviewRows(s *entity.Session, ids []string, undo bool) (map[string]*faceReviewRow, error) {
	stmt := entity.Db().Table("markers").
		Select(faceReviewMarkerColumns+", files.photo_uid, files.file_primary, files.file_hash").
		Joins("JOIN files ON files.file_uid = markers.file_uid").
		Joins("JOIN photos ON photos.id = files.photo_id AND photos.photo_uid = files.photo_uid").
		Where("markers.marker_uid IN ? AND markers.marker_type = ?", ids, entity.MarkerFace).
		Where("files.file_missing = FALSE AND files.deleted_at IS NULL AND photos.deleted_at IS NULL AND photos.photo_quality >= 0")
	if !undo {
		stmt = stmt.Where("markers.marker_invalid = FALSE")
	}
	if !s.SeesPrivatePeople() {
		joins, cond := entity.VisiblePeopleFilter("markers", true)
		for _, join := range joins {
			stmt = stmt.Joins(join)
		}
		stmt = stmt.Where(cond)
	}
	var rows []faceReviewRow
	if err := search.ScopeVisiblePhotos(stmt, s).Scan(&rows).Error; err != nil {
		return nil, err
	}
	found := make(map[string]*faceReviewRow, len(rows))
	for i := range rows {
		row := &rows[i]
		found[row.MarkerUID] = row
	}
	return found, nil
}

// list returns active jobs and the most recent completed edits for this session.
//
//	@Summary	Shows the current session's face review queue and recent edits
//	@Id			FaceReviewJobs
//	@Tags		People
//	@Produce	json
//	@Success	200		{array}		faceReviewStatus
//	@Failure	401,403	{object}	i18n.Response
//	@Router		/api/v1/face-review/jobs [get]
func (q *faceReviewQueue) list(c *gin.Context) {
	if s := faceReviewAuth(c); s != nil {
		jobs := q.statuses(s.ID)
		// Resolve all current names in one read per poll. Never return the
		// previous name of a person who has since been hidden or renamed.
		var ids []string
		for i := range jobs {
			if jobs[i].SubjUID != "" {
				ids = append(ids, jobs[i].SubjUID)
			}
		}
		if len(ids) > 0 {
			var people []entity.Subject
			db := entity.Db().WithContext(c.Request.Context()).Select("subj_uid", "subj_name").Where("subj_uid IN ?", ids)
			if !s.SeesPrivatePeople() {
				db = db.Where("subj_private = FALSE AND subj_hidden = FALSE")
			}
			if err := db.Find(&people).Error; err != nil {
				AbortUnexpectedError(c)
				return
			}
			names := make(map[string]string, len(people))
			for _, person := range people {
				names[person.SubjUID] = person.SubjName
			}
			for i := range jobs {
				jobs[i].Name = names[jobs[i].SubjUID]
				if jobs[i].Name == "" {
					jobs[i].SubjUID = ""
				}
			}
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, jobs)
	}
}

// submit validates the selection without holding the people update lock.
//
//	@Summary	Queues assign, reject or invalid for 1 to 1000 selected face markers
//	@Id			SubmitFaceReview
//	@Tags		People
//	@Accept		json
//	@Produce	json
//	@Param		review							body		faceReviewRequest	true	"Marker UIDs and revisions from preview, action, and target SubjUID for assign"
//	@Success	202								{object}	faceReviewStatus
//	@Failure	400,401,403,404,409,413,429,500	{object}	i18n.Response
//	@Router		/api/v1/face-review/jobs [post]
func (q *faceReviewQueue) submit(c *gin.Context) {
	s := faceReviewAuth(c)
	if s == nil || wakeupIntervalTooHigh(c) || faceMigrationRunning(c) {
		return
	}
	body, ok := readRequestBody(c, MaxMutationRequestBytes)
	if !ok {
		return
	}
	var req faceReviewRequest
	if json.Unmarshal(body, &req) != nil || !req.valid() {
		AbortBadRequest(c)
		return
	}
	job := newFaceReviewJob(s.ID, req.Action, len(req.Markers))
	if req.Action == "assign" {
		subject := FindSubjectForSession(req.SubjUID, s)
		if subject == nil || !subject.IsPerson() || subject.SubjName == "" {
			AbortEntityNotFound(c)
			return
		}
		job.SubjUID, job.Name = subject.SubjUID, subject.SubjName
	}
	ids := make([]string, len(req.Markers))
	for i, selected := range req.Markers {
		ids[i] = selected.UID
	}
	rows, err := faceReviewRows(s, ids, false)
	if err != nil {
		AbortUnexpectedError(c)
		return
	}
	// Deleted and inaccessible markers are indistinguishable to the client.
	// Only a marker the session can still see can be offered for review.
	for _, selected := range req.Markers {
		row := rows[selected.UID]
		if row == nil || faceReviewRevision(&row.Marker) != selected.Revision ||
			(req.Action == "reject" && row.SubjUID == "" && row.MarkerName == "") {
			job.skip(row)
			continue
		}
		job.MarkerUIDs = append(job.MarkerUIDs, selected.UID)
		job.items = append(job.items, faceReviewItem{selected, row.PhotoUID, row.FileHash})
	}
	q.accept(c, job)
}

// undoJob queues a conditional restore of the markers actually changed.
//
//	@Summary	Undo a recent face review owned by the current session
//	@Id			UndoFaceReview
//	@Tags		People
//	@Produce	json
//	@Param		id					path		string	true	"Completed job ID"
//	@Success	202					{object}	faceReviewStatus
//	@Failure	401,403,404,409,429	{object}	i18n.Response
//	@Router		/api/v1/face-review/jobs/{id}/undo [post]
func (q *faceReviewQueue) undoJob(c *gin.Context) {
	s := faceReviewAuth(c)
	if s == nil || wakeupIntervalTooHigh(c) || faceMigrationRunning(c) {
		return
	}
	job := newFaceReviewJob(s.ID, "undo", 0)
	job.UndoOf = c.Param("id")
	q.accept(c, job)
}

func (q *faceReviewQueue) accept(c *gin.Context, job *faceReviewJob) {
	status, code := q.enqueue(job)
	switch code {
	case http.StatusAccepted:
		c.Header("Cache-Control", "no-store")
		c.JSON(code, status)
	case http.StatusNotFound:
		AbortEntityNotFound(c)
	case http.StatusConflict:
		Abort(c, code, i18n.ErrBusy)
	default:
		AbortBusy(c)
	}
}

func newFaceReviewJob(owner, action string, total int) *faceReviewJob {
	return &faceReviewJob{
		faceReviewStatus: faceReviewStatus{
			ID: rnd.GenerateUID('b'), Action: action, State: "queued", Total: total,
			CreatedAt: time.Now().UTC(), MarkerUIDs: make([]string, 0, total),
		},
		owner: owner, items: make([]faceReviewItem, 0, total),
	}
}
