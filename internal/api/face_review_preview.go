package api

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// Keep preview and mutation snapshots identical without loading biometric data.
const faceReviewMarkerColumns = "markers.marker_uid, markers.file_uid, markers.marker_type, markers.marker_src, markers.marker_name, " +
	"markers.marker_review, markers.marker_invalid, markers.subj_uid, markers.subj_src, markers.face_id, markers.face_dist, " +
	"markers.embed_model, markers.detect_model, markers.x, markers.y, markers.w, markers.h, markers.size, markers.thumb_size, " +
	"markers.embed_detail, markers.score, markers.thumb, markers.matched_at, markers.created_at, markers.updated_at"

// Keep crops from one file together in photo-based orders and use a unique
// final key so equal positions, dates and scores paginate deterministically.
const faceReviewPosition = ", markers.file_uid ASC, markers.y ASC, markers.x ASC, markers.marker_uid ASC"

// Face.SetEmbeddings stores the cluster ID as 32 Base32 characters.
var faceReviewClusterID = regexp.MustCompile(`^[A-Z2-7]{32}$`)

var faceReviewOrders = map[string]string{
	"":      "markers.marker_uid DESC",
	"taken": "photos.taken_at DESC" + faceReviewPosition,
	"name":  "files.file_name ASC" + faceReviewPosition,
	"size":  "files.file_size DESC" + faceReviewPosition,
	"score": "markers.score DESC, markers.marker_uid DESC",
	"face":  "markers.size DESC, markers.marker_uid DESC",
}

type faceReviewFilter struct {
	Photos   []string `form:"-" json:"Photos"`
	Subject  string   `form:"subject"`
	Cluster  string   `form:"cluster" json:",omitempty"`
	Q        string   `form:"q"`
	Year     int      `form:"year"`
	Type     string   `form:"type"`
	Favorite bool     `form:"favorite"`
	Multiple bool     `form:"multiple"`
	Order    string   `form:"order"`
	Reverse  bool     `form:"reverse"`
	Exclude  string   `form:"exclude"`
	Skipped  string   `form:"skipped" json:",omitempty"`
	Count    int      `form:"count"`
	Offset   int      `form:"offset"`
}

type faceReviewPreviewRow struct {
	Marker                                 entity.Marker `gorm:"embedded"`
	FileHash, PhotoUID, SubjName, FileName string
}

type faceReviewPreviewItem struct {
	UID, PhotoUID, FileUID, FileHash, Thumb string
	Name, SubjUID, SubjSrc, Src, Revision   string
	FileName                                string `json:",omitempty"`
	X, Y, W, H                              float32
	Score, Size                             int
	Review                                  bool
}

type faceReviewPage struct {
	Total   int64
	Markers []faceReviewPreviewItem
}

// preview lists individual faces in the visible library.
//
//	@Summary	Finds faces for review
//	@Id			FaceReviewPreview
//	@Tags		People
//	@Produce	json
//	@Param		subject				query		string	false	"Person UID or unknown"
//	@Param		cluster				query		string	false	"Unnamed face group ID"
//	@Param		q					query		string	false	"Title or filename"
//	@Param		year				query		int		false	"Year taken"
//	@Param		type				query		string	false	"Media type"	Enums(photo,video)
//	@Param		favorite			query		bool	false	"Only favorites"
//	@Param		multiple			query		bool	false	"Only files with multiple visible faces"
//	@Param		order				query		string	false	"Sort order"	Enums(taken,name,size,score,face)
//	@Param		reverse				query		bool	false	"Reverse the sort order"
//	@Param		exclude				query		string	false	"Comma-separated job IDs to hide completed changes"
//	@Param		skipped				query		string	false	"Review visible faces skipped by this job"
//	@Param		count				query		int		false	"Page size"		default(100)	minimum(1)	maximum(1000)
//	@Param		offset				query		int		false	"Page offset"	default(0)		minimum(0)
//	@Success	200					{object}	faceReviewPage
//	@Failure	400,401,403,404,500	{object}	i18n.Response
//	@Router		/api/v1/face-review/preview [get]
func (q *faceReviewQueue) preview(c *gin.Context) {
	s := faceReviewAuth(c)
	if s == nil {
		return
	}

	f := faceReviewFilter{Count: 100}
	if c.ShouldBindQuery(&f) != nil {
		AbortBadRequest(c)
		return
	}
	q.showPreview(c, s, f)
}

// previewSelection requires a non-empty clipboard to avoid widening its scope.
//
//	@Summary	Finds faces in selected photos
//	@Id			FaceReviewSelection
//	@Tags		People
//	@Accept		json
//	@Produce	json
//	@Param		filter				body		faceReviewFilter	true	"Photos (1 to 1000 UIDs) and optional review filters"
//	@Success	200					{object}	faceReviewPage
//	@Failure	400,401,403,404,500	{object}	i18n.Response
//	@Router		/api/v1/face-review/preview [post]
func (q *faceReviewQueue) previewSelection(c *gin.Context) {
	s := faceReviewAuth(c)
	if s == nil {
		return
	}

	f := faceReviewFilter{Count: 100}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10)
	if c.ShouldBindJSON(&f) != nil || len(f.Photos) == 0 || len(f.Photos) > 1000 {
		AbortBadRequest(c)
		return
	}
	for _, id := range f.Photos {
		if !rnd.IsUnique(id, entity.PhotoUID) {
			AbortBadRequest(c)
			return
		}
	}
	q.showPreview(c, s, f)
}

func (q *faceReviewQueue) showPreview(c *gin.Context, s *entity.Session, f faceReviewFilter) {
	for _, key := range []string{"cluster", "skipped"} {
		if ids, present := c.GetQueryArray(key); present && (len(ids) != 1 || ids[0] == "" || c.Request.Method == http.MethodPost) {
			AbortBadRequest(c)
			return
		}
	}
	if f.Cluster != "" && !faceReviewClusterID.MatchString(f.Cluster) {
		AbortBadRequest(c)
		return
	}

	if f.Count < 1 || f.Count > 1000 || f.Offset < 0 || (f.Subject != "" && f.Subject != "unknown" && !rnd.IsUnique(f.Subject, 'j')) {
		AbortBadRequest(c)
		return
	}

	f.Q = strings.TrimSpace(f.Q)
	if len(f.Q) > 1024 || strings.IndexByte(f.Q, 0) >= 0 || f.Year < 0 || f.Year > 9999 ||
		(f.Type != "" && f.Type != "photo" && f.Type != "video") || faceReviewOrders[f.Order] == "" {
		AbortBadRequest(c)
		return
	}

	var exclude []string
	if f.Exclude != "" {
		for id := range strings.SplitSeq(f.Exclude, ",") {
			if len(exclude) >= faceReviewSessionLimit || !rnd.IsUID(id, 'b') {
				AbortBadRequest(c)
				return
			}
			exclude = append(exclude, id)
		}
	}

	db := entity.Db().WithContext(c.Request.Context())
	if f.Skipped != "" {
		if !rnd.IsUID(f.Skipped, 'b') {
			AbortBadRequest(c)
			return
		}
		ids, ok := q.skippedMarkers(s.ID, f.Skipped)
		if !ok {
			AbortEntityNotFound(c)
			return
		}
		db = db.Where("markers.marker_uid IN ?", ids)
	}
	hidden := q.excludedMarkers(s.ID, exclude)
	page, err := listReviewFaces(db, s, f, hidden)
	if err != nil {
		if c.Request.Context().Err() == nil {
			log.Errorf("face review: %s (list markers)", err)
			AbortUnexpectedError(c)
		}
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, page)
}

// listReviewFaces applies the same visibility and review scope to the count and page.
func listReviewFaces(db *gorm.DB, s *entity.Session, f faceReviewFilter, hidden []string) (faceReviewPage, error) {
	page := faceReviewPage{Markers: make([]faceReviewPreviewItem, 0, f.Count)}
	q := db.Table("markers").
		Joins("JOIN files ON files.file_uid = markers.file_uid AND files.deleted_at IS NULL AND files.file_missing = FALSE").
		Joins("JOIN photos ON photos.id = files.photo_id AND photos.photo_uid = files.photo_uid AND photos.deleted_at IS NULL AND photos.photo_quality >= 0").
		Where("markers.marker_type = ? AND markers.marker_invalid = FALSE", entity.MarkerFace)
	if len(hidden) > 0 {
		q = q.Where("markers.marker_uid NOT IN ?", hidden)
	}
	if len(f.Photos) != 0 {
		q = search.ScopeVisibleSelection(q.Where("photos.photo_uid IN ?", f.Photos), s, f.Photos)
	} else {
		q = search.ScopeVisiblePhotos(q, s)
	}

	// Apply identity visibility before counting and paging, including names
	// carried by an unlinked marker, as in Marker.WithheldFromSession.
	if !s.SeesPrivatePeople() {
		joins, cond := entity.VisiblePeopleFilter("markers", true)
		for _, join := range joins {
			q = q.Joins(join)
		}
		q = q.Where(cond)
	}

	// The other face can have a different name or already be under review.
	// Only count detections that the session can see, on this exact file.
	if f.Multiple {
		other := db.Session(&gorm.Session{NewDB: true}).Table("markers AS sibling").Select("1").
			Where("sibling.file_uid = markers.file_uid AND sibling.marker_uid <> markers.marker_uid").
			Where("sibling.marker_type = ? AND sibling.marker_invalid = FALSE", entity.MarkerFace)
		if !s.SeesPrivatePeople() {
			joins, cond := entity.VisiblePeopleFilter("sibling", true)
			for _, join := range joins {
				other = other.Joins(join)
			}
			other = other.Where(cond)
		}
		q = q.Where("EXISTS (?)", other)
	}

	if f.Year != 0 {
		q = q.Where("photos.photo_year = ?", f.Year)
	}
	if f.Favorite {
		q = q.Where("photos.photo_favorite = TRUE")
	}
	switch f.Type {
	case "photo":
		q = q.Where("photos.photo_type IN ?", []string{entity.MediaImage, entity.MediaRaw, entity.MediaLive})
	case "video":
		q = q.Where("photos.photo_type = ?", entity.MediaVideo)
	}

	// Do not disclose paths in a reduced projection, including indirectly
	// through text matches, result counts or sort order.
	full := s.SeesFullDetail(acl.ResourcePhotos) && s.SeesFullDetail(acl.ResourceFiles)
	columns := faceReviewMarkerColumns + ", files.file_hash, photos.photo_uid, subjects.subj_name"
	if full {
		columns += ", files.file_name"
	} else if f.Order == "name" || f.Order == "size" {
		f.Order = ""
	}
	if f.Q != "" {
		dialect := entity.DbDialect()
		value := "%" + clean.SqlLike(f.Q) + "%"
		cond := clean.SqlLikeCond(dialect, false, "photos.photo_title")
		if full {
			cond += " OR " + search.PathLike(dialect, "files.file_name") + " OR " + search.PathLike(dialect, "files.original_name") +
				" OR " + search.PathLike(dialect, "photos.original_name")
			q = q.Where("("+cond+")", value, value, value, value)
		} else {
			q = q.Where(cond, value)
		}
	}

	// A group in People > New may have been named since the user opened it.
	// A marker can also have been identified independently of its cluster.
	if f.Cluster != "" {
		q = q.Joins("JOIN faces ON faces.id = markers.face_id").
			Where("markers.face_id = ? AND COALESCE(faces.subj_uid, '') = ''", f.Cluster)
	}
	if f.Cluster != "" || f.Subject == "unknown" {
		q = q.Where("(markers.subj_uid IS NULL OR markers.subj_uid = '') AND COALESCE(markers.marker_name, '') = ''")
	}
	if f.Subject != "" && f.Subject != "unknown" {
		q = q.Where("markers.subj_uid = ?", f.Subject)
	}

	if err := q.Session(&gorm.Session{}).Count(&page.Total).Error; err != nil || page.Total <= int64(f.Offset) {
		return page, err
	}

	var rows []faceReviewPreviewRow
	err := q.Select(columns).
		Joins("LEFT JOIN subjects ON subjects.subj_uid = markers.subj_uid AND subjects.deleted_at IS NULL").
		Order(search.OrderExprNulls(faceReviewOrders[f.Order], f.Reverse)).Offset(f.Offset).Limit(f.Count).Scan(&rows).Error
	if err != nil {
		return page, err
	}

	for i := range rows {
		row := &rows[i]
		m := &row.Marker
		name := row.SubjName
		if name == "" {
			name = m.MarkerName
		}
		page.Markers = append(page.Markers, faceReviewPreviewItem{
			UID: m.MarkerUID, FileUID: m.FileUID, PhotoUID: row.PhotoUID, FileHash: row.FileHash,
			Thumb: m.Thumb, Name: name, SubjUID: m.SubjUID, SubjSrc: m.SubjSrc, Src: m.MarkerSrc,
			X: m.X, Y: m.Y, W: m.W, H: m.H, Score: m.Score, Size: m.Size, Review: m.MarkerReview, FileName: row.FileName,
			Revision: faceReviewRevision(m),
		})
	}
	return page, nil
}
