package entity

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/dustin/go-humanize/english"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/meta"
	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/internal/thumb/crop"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// Marker types, naming what a marker points at.
const (
	MarkerUnknown = ""
	MarkerFace    = "face"  // MarkerType for faces (implemented).
	MarkerLabel   = "label" // MarkerType for labels (todo).
)

// Marker represents an image marker point.
type Marker struct {
	MarkerUID      string          `gorm:"type:bytes;size:42;primaryKey;autoIncrement:false;" json:"UID" yaml:"UID"`
	FileUID        string          `gorm:"type:bytes;size:42;index;default:'';" json:"FileUID" yaml:"FileUID"`
	MarkerType     string          `gorm:"type:bytes;size:8;default:'';" json:"Type" yaml:"Type"`
	MarkerSrc      string          `gorm:"type:bytes;size:8;default:'';" json:"Src" yaml:"Src,omitempty"`
	MarkerName     string          `gorm:"size:160;" json:"Name" yaml:"Name,omitempty"`
	MarkerReview   bool            `json:"Review" yaml:"Review,omitempty"`
	MarkerInvalid  bool            `json:"Invalid" yaml:"Invalid,omitempty"`
	SubjUID        string          `gorm:"type:bytes;size:42;index:idx_markers_subj_uid_src;" json:"SubjUID" yaml:"SubjUID,omitempty"`
	SubjSrc        string          `gorm:"type:bytes;size:8;index:idx_markers_subj_uid_src;default:'';" json:"SubjSrc" yaml:"SubjSrc,omitempty"`
	subject        *Subject        `gorm:"foreignKey:SubjUID;references:SubjUID"`
	FaceID         string          `gorm:"type:bytes;size:64;index;" json:"FaceID" yaml:"FaceID,omitempty"`
	FaceDist       float64         `gorm:"default:-1;" json:"FaceDist" yaml:"FaceDist,omitempty"`
	face           *Face           `gorm:"foreignKey:FaceID;references:ID"`
	EmbedModel     string          `gorm:"column:embed_model;type:bytes;size:32;index;default:'';" json:"-" yaml:"EmbedModel,omitempty"`
	DetectModel    string          `gorm:"column:detect_model;type:bytes;size:32;index;default:'';" json:"-" yaml:"DetectModel,omitempty"`
	EmbeddingsJSON json.RawMessage `gorm:"type:bytes;size:16777215;" json:"-" yaml:"EmbeddingsJSON,omitempty"`
	embeddings     face.Embeddings `gorm:"-" yaml:"-"`
	LandmarksJSON  json.RawMessage `gorm:"type:bytes;size:16777215;" json:"-" yaml:"LandmarksJSON,omitempty"`
	X              float32         `json:"X" yaml:"X,omitempty"`
	Y              float32         `json:"Y" yaml:"Y,omitempty"`
	W              float32         `json:"W" yaml:"W,omitempty"`
	H              float32         `json:"H" yaml:"H,omitempty"`
	Size           int             `gorm:"default:-1;size:32;" json:"Size" yaml:"Size,omitempty"`
	ThumbSize      int             `gorm:"column:thumb_size;default:-1;size:32;" json:"ThumbSize" yaml:"ThumbSize,omitempty"`
	// EmbedDetail is the percentage of the crop its source supplied, 100 where it supplied all
	// of it, EmbedDetailUnknown where a migration sampled the marker without measuring one, and
	// -1 where nothing has. It describes the embedding, which is why it sits beside embed_model
	// rather than under the thumb_ prefix its partner thumb_size carries, and it is written under
	// the same condition as that partner so the two cannot disagree about what was sampled.
	EmbedDetail int        `gorm:"column:embed_detail;type:int;size:16;default:-1;" json:"-" yaml:"EmbedDetail,omitempty"`
	Score       int        `gorm:"type:int;size:16;" json:"Score" yaml:"Score,omitempty"`
	Thumb       string     `gorm:"type:bytes;size:128;index;default:'';" json:"Thumb" yaml:"Thumb,omitempty"`
	MatchedAt   *time.Time `gorm:"index" json:"MatchedAt" yaml:"MatchedAt,omitempty"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// TableName returns the entity table name.
func (Marker) TableName() string {
	return "markers"
}

// BeforeCreate creates a random UID if needed before inserting a new row to the database.
func (m *Marker) BeforeCreate(tx *gorm.DB) error {
	if rnd.IsUnique(m.MarkerUID, 'm') {
		return nil
	}

	tx.Statement.SetColumn("MarkerUID", rnd.GenerateUID('m'))

	return nil
}

// NewMarker creates a new entity.
func NewMarker(file File, area crop.Area, subjUID, markerSrc, markerType string, size, score int) *Marker {
	if file.FileHash == "" {
		log.Errorf("markers: file hash is empty - you may have found a bug")
		return nil
	}

	m := &Marker{
		FileUID:       file.FileUID,
		MarkerSrc:     markerSrc,
		MarkerType:    markerType,
		MarkerReview:  score < face.ClusterScoreThresholdDefault,
		MarkerInvalid: false,
		SubjUID:       subjUID,
		FaceDist:      -1,
		X:             area.X,
		Y:             area.Y,
		W:             area.W,
		H:             area.H,
		Size:          size,
		ThumbSize:     -1,
		EmbedDetail:   -1,
		Score:         score,
		Thumb:         area.Thumb(file.FileHash),
		MatchedAt:     nil,
	}

	return m
}

// MarkerSize returns the size an area covers in pixels of the thumbnail faces are detected in,
// which is the unit markers record. Never returns zero: GORM omits it on insert, so the row would
// read back as the -1 this also returns for a file of unknown dimensions.
func MarkerSize(area crop.Area, file File) int {
	w, h := thumb.Sizes[thumb.Fit720].Fitted(file.FileWidth, file.FileHeight)

	if w <= 0 || h <= 0 {
		return -1
	}

	return max(1, int(math.Max(float64(area.W)*float64(w), float64(area.H)*float64(h))))
}

// NewFaceMarker creates a new entity.
func NewFaceMarker(f face.Face, file File, subjUid string) *Marker {
	m := NewMarker(file, f.CropArea(), subjUid, SrcImage, MarkerFace, f.Size(), f.Score)

	// Failed creating new marker?
	if m == nil {
		return nil
	}

	m.SetEmbeddings(f.Embeddings, f.EmbedModel, f.DetectModel)
	m.LandmarksJSON = f.RelativeLandmarksJSON()

	// Only when an embedding was actually sampled: a zero would read as a measurement of nothing,
	// where -1 says the marker never had a crop taken. The pair is written under one condition,
	// or a marker whose vector came from an endpoint records a crop on one column and none on the
	// other - a migration settles both together and has to find them in the same state.
	if f.ThumbSize > 0 {
		m.ThumbSize = f.ThumbSize

		if f.EmbedDetail > 0 {
			m.EmbedDetail = f.EmbedDetail
		}
	}

	return m
}

// SetEmbeddings assigns new face embeddings to the marker, recorded under the models that
// produced them rather than the ones that happen to be configured now.
//
// The detector is recorded beside the embedding model because it decides the landmarks and so the
// aligned crop: two detectors yield different vectors, which nothing else distinguishes.
func (m *Marker) SetEmbeddings(e face.Embeddings, embedModel, detectModel face.ModelName) {
	m.embeddings = e
	m.EmbeddingsJSON = e.JSON()

	if e.Empty() {
		m.EmbedModel = ""
		m.DetectModel = ""
	} else {
		m.EmbedModel = embedModel
		m.DetectModel = detectModel
	}
}

// SameEmbeddingModel reports whether the marker embedding belongs to the configured model.
func (m *Marker) SameEmbeddingModel() bool {
	return face.ModelsComparable(m.EmbedModel, face.EmbeddingModelName())
}

// CropArea returns the normalized crop geometry stored on the marker.
func (m *Marker) CropArea() crop.Area {
	return crop.Area{Name: "face", X: m.X, Y: m.Y, W: m.W, H: m.H}
}

// UpdateFile sets the file uid and thumb and updates the index if the marker already exists.
func (m *Marker) UpdateFile(file *File) (updated bool) {
	if file.FileUID != "" && m.FileUID != file.FileUID {
		m.FileUID = file.FileUID
		updated = true
	}

	if file.FileHash != "" && !strings.HasPrefix(m.Thumb, file.FileHash) {
		m.Thumb = crop.NewArea("crop", m.X, m.Y, m.W, m.H).Thumb(file.FileHash)
		updated = true
	}

	if !updated || m.MarkerUID == "" {
		return false
	} else if err := UnscopedDb().Model(m).UpdateColumns(Values{"file_uid": m.FileUID, "thumb": m.Thumb}).Error; err != nil {
		log.Errorf("faces: failed assigning marker %s to file %s (%s)", m.MarkerUID, m.FileUID, err)
		return false
	} else {
		UpdateFaces.Store(true)
		return true
	}
}

// Updates multiple columns in the database.
func (m *Marker) Updates(values any) error {
	UpdateFaces.Store(true)
	return UnscopedDb().Model(m).Updates(values).Error
}

// Update updates a column in the database.
func (m *Marker) Update(attr string, value any) error {
	UpdateFaces.Store(true)
	return UnscopedDb().Model(m).Update(attr, value).Error
}

// SetName changes the marker name.
func (m *Marker) SetName(name, src string) (changed bool, err error) {
	if src == SrcAuto || SrcPriority[src] < SrcPriority[m.SubjSrc] {
		return false, nil
	}

	name = clean.Name(name)

	if name == "" {
		return false, nil
	}

	// An unchanged name needs no update, unless a source that may name a person confirms it for a
	// valid marker that is not linked yet.
	if m.MarkerName == name && (m.SubjUID != "" || !subjSrcSharesFace(src) || m.MarkerInvalid) {
		return false, nil
	}

	m.SubjSrc = src
	m.MarkerName = name

	if err = m.SyncSubject(true); err != nil {
		return true, err
	}

	// A marker left without a cluster is matched again under its new name once the caller saves it.
	if m.FaceID == "" {
		m.MatchedAt = nil
	}

	return true, nil
}

// SaveForm updates the entity using form data and stores it in the database.
func (m *Marker) SaveForm(frm form.Marker) (changed bool, err error) {
	if m.MarkerInvalid != frm.MarkerInvalid {
		m.MarkerInvalid = frm.MarkerInvalid
		changed = true
	}

	if m.MarkerReview != frm.MarkerReview {
		m.MarkerReview = frm.MarkerReview
		changed = true
	}

	if nameChanged, err := m.SetName(frm.MarkerName, frm.SubjSrc); err != nil {
		return changed, err
	} else if nameChanged {
		changed = true
	}

	if changed {
		return true, m.Save()
	}

	return false, nil
}

// HasFace tests if the marker already has the best matching face.
func (m *Marker) HasFace(f *Face, dist float64) bool {
	if m.FaceID == "" {
		return false
	} else if f == nil {
		return m.FaceID != ""
	} else if m.FaceID == f.ID {
		return m.FaceID != ""
	} else if m.FaceDist < 0 {
		return false
	} else if dist < 0 {
		return true
	}

	return m.FaceDist <= dist
}

// subjSrcSharesFace reports whether a subject source may propagate its name onto
// the shared Face and its related markers. One SrcAuto or SrcXmp name never does, so
// an imported XMP name labels only its own marker; names that agree may still name a
// cluster through consensus naming.
func subjSrcSharesFace(src string) bool {
	return src != SrcAuto && src != SrcXmp
}

// NamesFace reports whether assigning this marker to an anonymous cluster would name that cluster
// after its subject. SetFace does exactly that, and Face.ClaimSubject then spreads the name across
// the cluster, so a caller choosing between clusters needs to know.
func (m *Marker) NamesFace() bool {
	return m != nil && m.SubjUID != "" && m.SourceNamesFace()
}

// SourceNamesFace reports whether the source of the marker's name may create or rename its person
// and name its cluster, which an automatic or XMP name may not.
func (m *Marker) SourceNamesFace() bool {
	return m != nil && subjSrcSharesFace(m.SubjSrc)
}

// RejectedMatch reports whether a person removed the name of this face marker, which leaves it with a
// manual source, no subject and no name. Unlike MarkerInvalid, it rejects the match, not the face.
func (m *Marker) RejectedMatch() bool {
	return m != nil && m.MarkerType == MarkerFace && m.SubjSrc == SrcManual && m.SubjUID == "" && m.MarkerName == ""
}

// RejectedMatchCond returns the SQL condition selecting the markers RejectedMatch reports, reading a
// missing subject or name as empty as the struct does.
func RejectedMatchCond() (string, []any) {
	return "marker_type = ? AND subj_src = ? AND COALESCE(subj_uid, '') = '' AND COALESCE(marker_name, '') = ''", []any{MarkerFace, SrcManual}
}

// SetSubjectLink links the marker to an already-resolved subject without renaming it, so
// reassigning a marker never renames the person globally. Passing nil detaches the cached subject
// and clears SubjUID, so a later SyncSubject resolves or creates a fresh one.
func (m *Marker) SetSubjectLink(subj *Subject) {
	m.subject = subj
	if subj != nil {
		m.SubjUID = subj.SubjUID
	} else {
		m.SubjUID = ""
	}
}

// SetFace sets a new face for this marker.
func (m *Marker) SetFace(f *Face, dist float64) (updated bool, err error) {
	if f == nil {
		return false, fmt.Errorf("face is nil")
	}

	if m.MarkerType != MarkerFace {
		return false, fmt.Errorf("not a face marker")
	}

	// A cluster from another embedding space cannot describe this marker. Refusing is a
	// normal condition during a migration, not an error: MatchMarkers returns on an error
	// and would abandon every remaining marker of the cluster.
	if !face.SameEmbeddingSpace(m.EmbedModel, f.EmbedModel) {
		log.Debugf("faces: marker %s and face %s use different embedding models", clean.Log(m.MarkerUID), clean.Log(f.ID))
		return false, nil
	}

	// Any reason we don't want to set a new face for this marker?
	if !subjSrcSharesFace(m.SubjSrc) || f.SubjUID == "" || m.SubjUID == "" || f.SubjUID == m.SubjUID {
		// Don't skip if subject wasn't set manually, or subjects match.
	} else if reported, err := f.ResolveCollision(m.Embeddings(), m.EmbedModel); err != nil {
		return false, err
	} else if reported {
		log.Warnf("faces: marker %s face %s has ambiguous subjects %s <> %s, subject source %s", clean.Log(m.MarkerUID), clean.Log(f.ID), clean.Log(m.SubjUID), clean.Log(f.SubjUID), SrcString(m.SubjSrc))
		return false, nil
	} else if f.refreshCollision(); m.joins(f) {
		// The stored cluster is unnamed or carries the marker's person by now, so the marker is assigned below.
	} else if f.CollisionNoted(dist) {
		// The cluster keeps refusing this marker without anything left to record, so it is not
		// matched against it again until a forced run or the cluster is reopened.
		return false, m.Matched()
	} else {
		return false, nil
	}

	previous := *m

	// Name an unnamed cluster after the marker's person, unless someone named it since it was loaded.
	if !subjSrcSharesFace(m.SubjSrc) || m.SubjUID == "" || f.SubjUID != "" {
		// Don't update if face has a known subject, or marker subject is unknown.
	} else if carries, claimErr := f.ClaimSubject(m.SubjUID); claimErr != nil {
		return false, claimErr
	} else if !carries {
		return false, nil
	}

	// Set face.
	m.face = f

	// Skip update if the same face is already set.
	if m.SubjUID == f.SubjUID && m.FaceID == f.ID {
		// Update matching timestamp.
		m.MatchedAt = TimeStamp()
		applied, updateErr := m.updateFaceMatch(f, m.FaceDist, Values{"matched_at": m.MatchedAt})
		if !applied {
			*m = previous
		}
		return false, updateErr
	}

	// Remember current values for comparison.
	faceID := m.FaceID
	faceDist := m.FaceDist
	subjUID := m.SubjUID
	subjSrc := m.SubjSrc
	markerName := m.MarkerName

	m.FaceID = f.ID
	m.FaceDist = dist

	if m.FaceDist < 0 {
		m.FaceDist = m.Embeddings().Dist(f.Embedding())
	}

	// A rejected match may belong to the cluster, but never takes its subject.
	if f.SubjUID != "" && !m.RejectedMatch() {
		m.SubjUID = f.SubjUID
	}

	if m.SubjSrc != SrcAuto && !m.RejectedMatch() {
		if err = m.SyncSubject(false); err != nil {
			return false, err
		}
	}

	// Update face subject? A cluster that carries another person keeps it, and the marker is not
	// matched against it again until a forced run or the cluster is reopened.
	if !subjSrcSharesFace(m.SubjSrc) || m.SubjUID == "" || f.SubjUID == m.SubjUID {
		// Not needed.
	} else if carries, claimErr := f.ClaimSubject(m.SubjUID); claimErr != nil {
		return false, claimErr
	} else if !carries {
		m.face, m.FaceID, m.FaceDist = nil, faceID, faceDist
		m.subject, m.SubjUID, m.MarkerName = nil, subjUID, markerName
		return false, m.Matched()
	}

	updated = m.FaceID != faceID || m.SubjUID != subjUID || m.SubjSrc != subjSrc

	// Update matching timestamp.
	m.MatchedAt = TimeStamp()

	applied, err := m.updateFaceMatch(f, m.FaceDist, Values{"face_id": m.FaceID, "face_dist": m.FaceDist, "subj_uid": m.SubjUID,
		"subj_src": m.SubjSrc, "marker_review": false, "matched_at": m.MatchedAt})
	if !applied {
		*m = previous
		return false, err
	} else if !updated {
		return false, nil
	}

	return true, m.RefreshPhotos()
}

// updateFaceMatch writes marker values only while the stored cluster accepts the assignment.
func (m *Marker) updateFaceMatch(f *Face, dist float64, values Values) (bool, error) {
	res := UnscopedDb().Model(m).Where("marker_uid = ?", m.MarkerUID).
		Where(fmt.Sprintf("EXISTS (SELECT 1 FROM %s f WHERE f.id = ? AND COALESCE(f.subj_uid, '') = ? AND (COALESCE(f.collision_radius, 0) <= ? OR f.collision_radius >= ?))", Face{}.TableName()),
			f.ID, f.SubjUID, face.CollisionDist, dist).Updates(values)

	if res.Error != nil {
		return false, res.Error
	} else if res.RowsAffected > 0 {
		UpdateFaces.Store(true)
		return true, nil
	}

	if stored := FindFace(f.ID); stored != nil {
		f.SubjUID = stored.SubjUID
		f.Collisions = stored.Collisions
		f.CollisionRadius = stored.CollisionRadius
		f.FaceKind = stored.FaceKind
	} else {
		// A missing cluster is no longer a candidate in this run's index.
		f.FaceKind = int(face.AmbiguousFace)
	}

	return false, nil
}

// joins reports whether cluster f is unnamed or carries this marker's person, and still accepts it.
func (m *Marker) joins(f *Face) bool {
	if f == nil || f.SubjUID != "" && f.SubjUID != m.SubjUID || f.SkipMatching() {
		return false
	}

	ok, _ := f.Match(m.Embeddings(), m.EmbedModel)

	return ok
}

// SyncSubject maintains the marker subject relationship.
func (m *Marker) SyncSubject(updateRelated bool) (err error) {
	// Face marker? If not, return.
	if m.MarkerType != MarkerFace {
		return nil
	}

	subj := m.Subject()

	// Auto- and XMP-sourced names label only their own marker: return after
	// resolving the subject so neither renames the Person via UpdateName nor
	// propagates onto the shared face and related markers below.
	if subj == nil || !subjSrcSharesFace(m.SubjSrc) {
		return nil
	}

	// Update subject with marker name?
	if m.MarkerName == "" || subj.SubjName == m.MarkerName {
		// Do nothing.
	} else if other := ReassignSubject(subj, m.MarkerName); other != nil {
		// The name belongs to someone else, so link this marker to them. Renaming
		// the linked person is reserved for names nobody owns; combining two
		// people is an explicit action on the people page.
		subj = other
		m.subject = other
		m.SubjUID = other.SubjUID
		m.MarkerName = other.SubjName
	} else if subj, err = subj.UpdateName(m.MarkerName); err != nil {
		return err
	} else if subj != nil {
		// Update subject fields in case it was merged.
		m.subject = subj
		m.SubjUID = subj.SubjUID
		m.MarkerName = subj.SubjName
	}

	f := m.face

	if f != nil && f.ID != m.FaceID {
		f = nil
	}

	// A marker without a cluster gets one of its own person, as far as it can seed one.
	if m.FaceID == "" {
		if f = m.Face(); f == nil {
			return nil
		}

		m.FaceID = f.ID
	}

	if m.SubjUID == "" {
		return nil
	}

	// Name an unnamed cluster after this marker's person. Any other cluster is loaded only when the
	// related markers may follow, so matching adds no query here.
	if f == nil || f.SubjUID == "" {
		if res := Db().Model(&Face{}).Where("id = ? AND COALESCE(subj_uid, '') = ''", m.FaceID).UpdateColumn("subj_uid", m.SubjUID); res.Error != nil {
			return fmt.Errorf("%s (update known face)", res.Error)
		} else if res.RowsAffected > 0 {
			// A local copy, so a face the caller holds still shows the cluster as it was loaded.
			f = &Face{ID: m.FaceID, SubjUID: m.SubjUID}
		} else if !updateRelated {
			return nil
		} else if f = FindFace(m.FaceID); f == nil {
			return nil
		}
	}

	if !updateRelated {
		return nil
	}

	// A cluster named after another person keeps its markers, and this one is reported to it.
	if f.SubjUID != m.SubjUID {
		if err = m.resolveSubjectCollision(f); err != nil || m.FaceID != f.ID {
			return err
		}

		// The stored cluster is unnamed or carries this marker's person, so an unnamed one is named.
		if err = Db().Model(&Face{}).Where("id = ? AND COALESCE(subj_uid, '') = ''", m.FaceID).UpdateColumn("subj_uid", m.SubjUID).Error; err != nil {
			return fmt.Errorf("%s (update known face)", err)
		}
	}

	// The cluster carries this marker's person, so its automatic markers follow, as long as the stored
	// cluster still does.
	if res := Db().Model(&Marker{}).
		Where("marker_uid <> ?", m.MarkerUID).
		Where("face_id = ?", m.FaceID).
		Where("subj_src = ?", SrcAuto).
		Where("subj_uid <> ?", m.SubjUID).
		Where(fmt.Sprintf("EXISTS (SELECT 1 FROM %s f WHERE f.id = ? AND f.subj_uid = ?)", Face{}.TableName()), m.FaceID, m.SubjUID).
		UpdateColumns(Values{"subj_uid": m.SubjUID, "subj_src": SrcAuto, "marker_review": false}); res.Error != nil {
		return fmt.Errorf("%s (update related markers)", res.Error)
	} else if res.RowsAffected > 0 {
		log.Debugf("markers: matched %s with %s", subj, m.FaceID)
		return f.RefreshPhotos()
	}

	return nil
}

// resolveSubjectCollision reports the marker to its cluster f as a collision when the stored cluster is
// named after another person, and moves the marker to a face of its own person, or leaves it for
// matching. A cluster that no longer carries another person keeps the marker. Reporting is best
// effort: the name is kept either way.
func (m *Marker) resolveSubjectCollision(f *Face) error {
	if f == nil || f.SubjUID == "" || f.SubjUID == m.SubjUID {
		return nil
	} else if stored := FindFace(f.ID); stored != nil && (stored.SubjUID == "" || stored.SubjUID == m.SubjUID) {
		return nil
	} else if stored != nil {
		f = stored
	}

	if m.MarkerInvalid {
		// A region flagged as not a face is no evidence against the cluster.
	} else if resolved, err := f.ResolveCollision(m.Embeddings(), m.EmbedModel); err != nil {
		log.Warnf("faces: %s (report collision of marker %s with face %s)", err, clean.Log(m.MarkerUID), clean.Log(f.ID))
	} else if resolved {
		log.Debugf("faces: marker %s resolved ambiguous subjects for face %s", clean.Log(m.MarkerUID), clean.Log(f.ID))
	}

	m.face = nil
	m.FaceID = ""
	m.FaceDist = -1.0
	m.MatchedAt = nil

	if m.MarkerUID == "" {
		return nil
	}

	// Anchor the marker to a face of its own person, as naming a marker without a cluster does. A face
	// with the same embedding may still belong to someone else, so that one is left for matching.
	if m.MarkerInvalid {
		// No face for a region that is not a face.
	} else if own := m.Face(); own != nil && own.SubjUID == m.SubjUID && !own.SkipMatching() {
		m.MatchedAt = TimeStamp()
	} else {
		m.face = nil
		m.FaceID = ""
		m.FaceDist = -1.0
	}

	return m.Updates(Values{"face_id": m.FaceID, "face_dist": m.FaceDist, "matched_at": m.MatchedAt})
}

// InvalidArea tests if the marker area is invalid or out of range.
func (m *Marker) InvalidArea() error {
	if m.MarkerType != MarkerFace {
		return nil
	}

	// Ok?
	if !(m.X > 1 || m.Y > 1 || m.X < 0 || m.Y < 0 || m.W <= 0 || m.H <= 0 || m.W > 1 || m.H > 1) {
		return nil
	}

	return fmt.Errorf("invalid %s crop area x=%d%% y=%d%% w=%d%% h=%d%%", TypeString(m.MarkerType), int(m.X*100), int(m.Y*100), int(m.W*100), int(m.H*100))
}

// Save updates the record in the database or inserts a new record if it does not already exist.
func (m *Marker) Save() error {
	if err := m.InvalidArea(); err != nil {
		return err
	}

	UpdateFaces.Store(true)

	return Db().Save(m).Error
}

// Create inserts a new row to the database.
func (m *Marker) Create() error {
	if err := m.InvalidArea(); err != nil {
		return err
	}

	UpdateFaces.Store(true)

	return Db().Create(m).Error
}

// Delete removes the marker from the database.
func (m *Marker) Delete() error {
	if m.MarkerUID == "" {
		return fmt.Errorf("empty marker uid")
	}

	UpdateFaces.Store(true)

	return Db().Delete(m).Error
}

// Embeddings returns parsed marker embeddings.
func (m *Marker) Embeddings() face.Embeddings {
	if len(m.EmbeddingsJSON) == 0 {
		return face.Embeddings{}
	} else if len(m.embeddings) > 0 {
		return m.embeddings
	} else if err := json.Unmarshal(m.EmbeddingsJSON, &m.embeddings); err != nil {
		log.Errorf("markers: %s while parsing embeddings json", err)
	} else {
		// Scaled to unit length on read, like the query path does, since every distance these
		// are compared with is stated for unit vectors and a stored one need not have that shape.
		m.embeddings.Normalize()
	}

	return m.embeddings
}

// SubjectName returns the matching subject's name.
func (m *Marker) SubjectName() string {
	if m.MarkerName != "" {
		return m.MarkerName
	} else if s := m.Subject(); s != nil {
		return s.SubjName
	}

	return ""
}

// Subject returns the matching subject or nil.
func (m *Marker) Subject() (subj *Subject) {
	if m.subject != nil {
		if m.SubjUID == m.subject.SubjUID {
			return m.subject
		}
	}

	// Create subject?
	if m.SubjSrc != SrcAuto && m.MarkerName != "" && m.SubjUID == "" {
		if subj = NewSubject(m.MarkerName, SubjPerson, m.SubjSrc); subj == nil {
			log.Errorf("faces: marker %s has invalid subject %s", clean.Log(m.MarkerUID), clean.Log(m.MarkerName))
			return nil
		} else if subj = FirstOrCreateSubject(subj); subj == nil {
			log.Debugf("faces: marker %s has invalid subject %s", clean.Log(m.MarkerUID), clean.Log(m.MarkerName))
			return nil
		} else {
			m.subject = subj
			m.SubjUID = subj.SubjUID
		}

		return m.subject
	}

	m.subject = FindSubject(m.SubjUID)

	return m.subject
}

// WithheldFromSession reports whether the marker names a person this session may not see, so a
// handler can refuse the marker rather than answer with its identity. Classified on the name as
// well as the link, the way MarshalJSON resolves one.
func (m *Marker) WithheldFromSession(sess *Session) bool {
	if m.SubjUID == "" && m.MarkerName == "" {
		return false
	} else if sess.SeesPrivatePeople() {
		return false
	}

	withheld, err := FindWithheldPeople()

	if err != nil {
		log.Warnf("markers: %s while resolving people visibility", err)
		return true
	}

	return withheld.Withholds(m.SubjUID, m.MarkerName)
}

// RedactForSession clears the identity of a marker the session may not see, so a write answers
// with no more than a read of the same marker would. The write itself is left alone: the session
// supplied the name, and only the resolved link would be news to it.
func (m *Marker) RedactForSession(sess *Session) *Marker {
	if m == nil || !m.WithheldFromSession(sess) {
		return m
	}

	m.MarkerName = ""
	m.SubjUID = ""
	m.SubjSrc = ""

	return m
}

// ClearSubject removes an existing subject association, and reports a collision.
func (m *Marker) ClearSubject(src string) error {
	// Find the matching face.
	if m.face == nil {
		m.face = FindFace(m.FaceID)
	}

	defer func() {
		// Find and (soft) delete unused subjects.
		start := time.Now()
		if count, err := DeleteOrphanPeople(); err != nil {
			log.Errorf("faces: %s while clearing subject of marker %s [%s]", err, clean.Log(m.MarkerUID), time.Since(start))
		} else if count > 0 {
			log.Debugf("faces: %s flagged as missing while clearing subject of marker %s [%s]", english.Plural(count, "person", "people"), clean.Log(m.MarkerUID), time.Since(start))
		}
	}()

	// Update index & resolve collisions.
	if err := m.Updates(Values{"marker_name": "", "face_id": "", "face_dist": -1.0, "subj_uid": "", "subj_src": src}); err != nil {
		return err
	} else if m.face == nil {
		m.subject = nil
		return nil
	} else if resolved, colErr := m.face.ResolveCollision(m.Embeddings(), m.EmbedModel); colErr != nil {
		return colErr
	} else if resolved {
		log.Debugf("faces: marker %s resolved ambiguous subjects for face %s", clean.Log(m.MarkerUID), clean.Log(m.face.ID))
	}

	// Clear references.
	m.MarkerName = ""
	m.face = nil
	m.FaceID = ""
	m.FaceDist = -1.0
	m.subject = nil
	m.SubjUID = ""
	m.SubjSrc = src

	return nil
}

// Face returns a matching face entity if possible.
func (m *Marker) Face() (f *Face) {
	if m.MarkerUID == "" {
		log.Debugf("markers: cannot find face when uid is empty")
		return nil
	}

	if m.face != nil {
		if m.FaceID == m.face.ID {
			return m.face
		}
	}

	// Add a shared face for this marker's subject when eligible. Auto- and
	// XMP-sourced markers are excluded: auto clustering is managed elsewhere,
	// and XMP names must not seed the shared face (no XMP clustering in v1).
	if subjSrcSharesFace(m.SubjSrc) && m.FaceID == "" {
		if !m.Clusterable() {
			log.Debugf("faces: marker %s skipped adding face due to low-quality (size %d, score %d)", clean.Log(m.MarkerUID), m.ClusterSizeOf(), m.Score)
			return nil
		}

		if emb := m.Embeddings(); emb.Empty() {
			log.Warnf("faces: marker %s has no face embeddings", clean.Log(m.MarkerUID))
			return nil
		} else if f = NewFace(m.SubjUID, m.SubjSrc, emb, m.EmbedModel); f == nil {
			log.Warnf("faces: failed assigning face to marker %s", clean.Log(m.MarkerUID))
			return nil
		} else if f.SkipMatching() {
			log.Infof("faces: skipped matching marker %s, the face kind of %s is excluded from matching", clean.Log(m.MarkerUID), f.ID)
		} else if f = FirstOrCreateFace(f); f == nil {
			log.Warnf("faces: failed matching marker %s with subject %s", clean.Log(m.MarkerUID), SubjNames.Log(m.SubjUID))
			return nil
		} else if err := f.MatchMarkers(Faceless); err != nil {
			log.Errorf("faces: failed matching marker %s with subject %s (%s)", clean.Log(m.MarkerUID), SubjNames.Log(m.SubjUID), err)
		}

		m.face = f
		m.FaceID = f.ID
		m.FaceDist = 0
	} else {
		m.face = FindFace(m.FaceID)
	}

	return m.face
}

// ClearFace removes an existing face association.
func (m *Marker) ClearFace() (updated bool, err error) {
	if m.FaceID == "" {
		return false, m.Matched()
	}

	UpdateFaces.Store(true)
	updated = true

	// Remove face references.
	m.face = nil
	m.FaceID = ""
	m.FaceDist = -1.0
	m.MatchedAt = TimeStamp()

	// Remove subject if set automatically.
	if m.SubjSrc == SrcAuto {
		m.SubjUID = ""
		if err = m.Updates(Values{"face_id": m.FaceID, "face_dist": m.FaceDist, "subj_uid": m.SubjUID, "matched_at": m.MatchedAt}); err != nil {
			return updated, err
		}
	} else {
		if err = m.Updates(Values{"face_id": m.FaceID, "face_dist": -1.0, "matched_at": m.MatchedAt}); err != nil {
			return updated, err
		}
	}

	return updated, m.RefreshPhotos()
}

// RefreshPhotos flags related photos for metadata maintenance.
func (m *Marker) RefreshPhotos() error {
	if m.MarkerUID == "" {
		return fmt.Errorf("empty marker uid")
	}

	return refreshMarkerPhotos([]string{m.MarkerUID})
}

// refreshMarkerPhotos flags the photos of the specified markers for metadata maintenance.
func refreshMarkerPhotos(uids []string) error {
	if len(uids) == 0 {
		return nil
	}

	switch DbDialect() {
	case dsn.DialectMySQL:
		return UnscopedDb().Exec(`UPDATE photos p JOIN files f ON f.photo_id = p.id
			JOIN ? m ON m.file_uid = f.file_uid SET p.checked_at = NULL
			WHERE m.marker_uid IN (?)`,
			gorm.Expr(Marker{}.TableName()), uids).Error
	default:
		return UnscopedDb().Exec(`UPDATE photos SET checked_at = NULL WHERE id IN
			(SELECT f.photo_id FROM files f JOIN ? m ON m.file_uid = f.file_uid
			WHERE m.marker_uid IN (?) GROUP BY f.photo_id)`,
			gorm.Expr(Marker{}.TableName()), uids).Error
	}
}

// Matched updates the match timestamp.
func (m *Marker) Matched() error {
	m.MatchedAt = TimeStamp()
	return UnscopedDb().Model(m).UpdateColumns(Values{"matched_at": m.MatchedAt}).Error
}

// Unmatched clears the match timestamp, so the next run compares this marker against every cluster.
func (m *Marker) Unmatched() error {
	m.MatchedAt = nil
	return UnscopedDb().Model(m).UpdateColumns(Values{"matched_at": nil}).Error
}

// Top returns the top Y coordinate as float64.
func (m *Marker) Top() float64 {
	return float64(m.Y)
}

// Left returns the left X coordinate as float64.
func (m *Marker) Left() float64 {
	return float64(m.X)
}

// Right returns the right X coordinate as float64.
func (m *Marker) Right() float64 {
	return float64(m.X + m.W)
}

// Bottom returns the bottom Y coordinate as float64.
func (m *Marker) Bottom() float64 {
	return float64(m.Y + m.H)
}

// Surface returns the surface area.
func (m *Marker) Surface() float64 {
	return float64(m.W * m.H)
}

// SurfaceRatio returns the surface ratio.
func (m *Marker) SurfaceRatio(area float64) float64 {
	if area <= 0 {
		return 0
	}

	if s := m.Surface(); s <= 0 {
		return 0
	} else if area > s {
		return s / area
	} else {
		return area / s
	}
}

// Overlap calculates the overlap of two markers.
func (m *Marker) Overlap(marker Marker) (x, y float64) {
	x = math.Max(0, math.Min(m.Right(), marker.Right())-math.Max(m.Left(), marker.Left()))
	y = math.Max(0, math.Min(m.Bottom(), marker.Bottom())-math.Max(m.Top(), marker.Top()))

	return x, y
}

// OverlapArea calculates the overlap area of two markers.
func (m *Marker) OverlapArea(marker Marker) (area float64) {
	x, y := m.Overlap(marker)

	return x * y
}

// OverlapPercent calculates the overlap ratio of two markers in percent.
func (m *Marker) OverlapPercent(marker Marker) int {
	return int(math.Round(marker.SurfaceRatio(m.OverlapArea(marker)) * 100))
}

// Unsaved tests if the marker hasn't been saved yet.
func (m *Marker) Unsaved() bool {
	return m.MarkerUID == "" || m.CreatedAt.IsZero()
}

// ValidFace tests if the marker is a valid face.
func (m *Marker) ValidFace() bool {
	return m.MarkerType == MarkerFace && !m.MarkerInvalid
}

// XmpFrame reports whether the marker was imported from an unnamed XMP region that covers the
// whole image, as some writers store besides the face regions.
func (m *Marker) XmpFrame() bool {
	return m != nil && m.MarkerSrc == SrcXmp && m.MarkerName == "" && m.SubjUID == "" && meta.Face{W: m.W, H: m.H}.CoversImage()
}

// IgnoresOverlap reports whether overlap checks skip the marker for other: an XMP frame marker
// overlaps every face, so it only matches a box that covers the whole image as well.
func (m *Marker) IgnoresOverlap(other Marker) bool {
	return m.IgnoresArea(other.CropArea())
}

// IgnoresArea reports whether overlap checks skip the marker for the area, like IgnoresOverlap.
func (m *Marker) IgnoresArea(area crop.Area) bool {
	return m.XmpFrame() && !meta.Face{W: area.W, H: area.H}.CoversImage()
}

// DetectedFace tests if the marker is an automatically detected face.
func (m *Marker) DetectedFace() bool {
	return m.MarkerType == MarkerFace && SrcGenerated[m.MarkerSrc] > 0
}

// Clusterable reports whether this marker clears both bars a face has to clear to seed or join
// an automatic cluster. The score bar comes from the detector that scored it, because a library
// holds markers from more than one and nothing recomputes a score.
func (m *Marker) Clusterable() bool {
	return m != nil && m.ClusterSizeOf() >= face.ClusterSizeThreshold && m.Score >= face.ClusterScore(m.DetectModel)
}

// Uncertainty returns the detection uncertainty based on the score in percent. The scale is
// shared with the detector, so a marker and the detection it came from cannot disagree.
func (m *Marker) Uncertainty() int {
	return face.ScoreUncertainty(m.Score)
}

// String returns the id or name as string.
func (m *Marker) String() string {
	if m == nil {
		return "Marker<nil>"
	}

	if m.MarkerName != "" {
		return m.MarkerName
	} else if m.MarkerUID != "" {
		return m.MarkerUID
	}

	return "*Marker"
}

// FindMarker returns an existing row if exists.
func FindMarker(markerUid string) *Marker {
	if markerUid == "" {
		return nil
	}

	var result Marker

	if err := Db().Where("marker_uid = ?", markerUid).First(&result).Error; err != nil {
		return nil
	}

	return &result
}

// CreateMarkerIfNotExists updates a marker in the database or creates a new one if needed.
func CreateMarkerIfNotExists(m *Marker) (*Marker, error) {
	result := Marker{}

	if m.MarkerUID != "" {
		return m, nil
	} else if Db().Where("file_uid = ? AND marker_type = ? AND thumb = ?", m.FileUID, m.MarkerType, m.Thumb).
		First(&result).Error == nil {
		return &result, nil
	} else if err := m.Create(); err != nil {
		return m, err
	} else {
		log.Debugf("markers: added %s %s for file %s", TypeString(m.MarkerType), clean.Log(m.MarkerUID), clean.Log(m.FileUID))
	}

	return m, nil
}
