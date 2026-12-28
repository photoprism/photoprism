package query

import (
	"slices"

	"github.com/photoprism/photoprism/internal/entity"
)

// States of a face marker, as recorded with changes to pictures.
const (
	FaceValid    = "valid"
	FaceReview   = "review"
	FaceRejected = "rejected"
)

// PhotoLabelState tells how a label was assigned to a picture, where an uncertainty of 100 means that it is rejected.
type PhotoLabelState struct {
	Src         string `json:"src"`
	Uncertainty int    `json:"uncertainty"`
}

// PhotoFaceState tells whether a face marker is valid, who the person is, and who or what has named the face, which decides
// whether the person can be replaced automatically.
type PhotoFaceState struct {
	State   string `json:"state"`
	SubjUID string `json:"person,omitempty"`
	Src     string `json:"src,omitempty"`
}

// PhotoLabelStates returns the labels of each of the pictures by label UID, without deleted labels.
func PhotoLabelStates(photoUIDs []string) (result map[string]map[string]PhotoLabelState, err error) {
	result = make(map[string]map[string]PhotoLabelState, len(photoUIDs))

	for chunk := range slices.Chunk(photoUIDs, BatchSize()) {
		var rows []struct {
			PhotoUID, LabelUID, LabelSrc string
			Uncertainty                  int
		}

		if err = UnscopedDb().Table(entity.PhotoLabel{}.TableName()+" pl").
			Select("p.photo_uid AS photo_uid, l.label_uid AS label_uid, pl.label_src AS label_src, pl.uncertainty AS uncertainty").
			Joins("JOIN "+entity.Photo{}.TableName()+" p ON p.id = pl.photo_id").
			Joins("JOIN "+entity.Label{}.TableName()+" l ON l.id = pl.label_id AND l.deleted_at IS NULL").
			Where("p.photo_uid IN (?)", chunk).
			Scan(&rows).Error; err != nil {
			return result, err
		}

		for _, row := range rows {
			if result[row.PhotoUID] == nil {
				result[row.PhotoUID] = make(map[string]PhotoLabelState)
			}

			result[row.PhotoUID][row.LabelUID] = PhotoLabelState{Src: row.LabelSrc, Uncertainty: row.Uncertainty}
		}
	}

	return result, nil
}

// PhotoFaces returns the sorted UIDs of the people in each of the pictures, and the state of each face by marker UID.
func PhotoFaces(photoUIDs []string) (people map[string][]string, faces map[string]map[string]PhotoFaceState, err error) {
	people, faces = make(map[string][]string), make(map[string]map[string]PhotoFaceState)

	for chunk := range slices.Chunk(photoUIDs, BatchSize()) {
		var rows []struct {
			PhotoUID, MarkerUID, SubjUID, SubjSrc string
			MarkerInvalid, MarkerReview           bool
		}

		if err = UnscopedDb().Table(entity.Marker{}.TableName()+" m").
			Select("f.photo_uid AS photo_uid, m.marker_uid AS marker_uid, m.subj_uid AS subj_uid, m.subj_src AS subj_src, m.marker_invalid AS marker_invalid, "+
				"m.marker_review AS marker_review").
			Joins("JOIN "+entity.File{}.TableName()+" f ON f.file_uid = m.file_uid AND f.deleted_at IS NULL").
			Where("f.photo_uid IN (?) AND m.marker_type = ?", chunk, entity.MarkerFace).
			Scan(&rows).Error; err != nil {
			return people, faces, err
		}

		for _, row := range rows {
			if faces[row.PhotoUID] == nil {
				faces[row.PhotoUID] = make(map[string]PhotoFaceState)
			}

			state := FaceValid

			if row.MarkerInvalid {
				state = FaceRejected
			} else if row.MarkerReview {
				state = FaceReview
			}

			faces[row.PhotoUID][row.MarkerUID] = PhotoFaceState{State: state, SubjUID: row.SubjUID, Src: row.SubjSrc}

			if row.SubjUID != "" && !row.MarkerInvalid && !slices.Contains(people[row.PhotoUID], row.SubjUID) {
				people[row.PhotoUID] = append(people[row.PhotoUID], row.SubjUID)
			}
		}
	}

	for uid := range people {
		slices.Sort(people[uid])
	}

	return people, faces, nil
}

// FacePhotoUIDs returns the sorted UIDs of the pictures with a marker of the face cluster, without markers that name the
// specified person, if any.
func FacePhotoUIDs(faceID, exceptSubjUID string) (uids []string, err error) {
	if faceID == "" {
		return uids, nil
	}

	stmt := UnscopedDb().Table(entity.Marker{}.TableName()+" m").
		Joins("JOIN "+entity.File{}.TableName()+" f ON f.file_uid = m.file_uid AND f.deleted_at IS NULL").
		Where("m.face_id = ?", faceID)

	if exceptSubjUID != "" {
		stmt = stmt.Where("m.subj_uid <> ?", exceptSubjUID)
	}

	err = stmt.Distinct().Pluck("f.photo_uid", &uids).Error

	slices.Sort(uids)

	return uids, err
}

// ExistingLinkUIDs returns the UIDs of the share links that still exist.
func ExistingLinkUIDs(links entity.Links) (uids []string, err error) {
	for chunk := range slices.Chunk(links, BatchSize()) {
		var found, linkUIDs []string

		for i := range chunk {
			linkUIDs = append(linkUIDs, chunk[i].LinkUID)
		}

		if err = UnscopedDb().Model(&entity.Link{}).Where("link_uid IN (?)", linkUIDs).Pluck("link_uid", &found).Error; err != nil {
			return uids, err
		}

		uids = append(uids, found...)
	}

	return uids, nil
}

// ActivePeopleUIDs returns the UIDs of all people that are not deleted.
func ActivePeopleUIDs() (uids []string, err error) {
	err = UnscopedDb().Model(&entity.Subject{}).Where("subj_type = ? AND deleted_at IS NULL", entity.SubjPerson).Pluck("subj_uid", &uids).Error

	return uids, err
}
