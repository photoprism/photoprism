package photoprism

import (
	"errors"
	"slices"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// PhotoPart selects what is compared to find out how an action has changed pictures.
type PhotoPart uint8

// Parts of a picture. PhotoItems adds the albums, labels, and people that the action creates, restores, or deletes, and
// PhotoOrphans everyone who is deleted because no face is left. PhotoAll has the parts that a batch edit can change.
const (
	PhotoDetails PhotoPart = 1 << iota
	PhotoLabels
	PhotoAlbums
	PhotoPeople
	PhotoFiles
	PhotoItems
	PhotoOrphans
	PhotoAll = PhotoDetails | PhotoLabels | PhotoAlbums | PhotoItems
)

// photoState holds the values of a picture that are compared. Its fields are named as in the API.
type photoState struct {
	form.Photo
	form.Details
	Approved     bool                             `json:"Approved"`
	Labels       map[string]query.PhotoLabelState `json:"Labels"` // By label UID.
	Albums       []string                         `json:"Albums"`
	HiddenAlbums []string                         `json:"HiddenAlbums"` // Albums with a filter that do not show the picture.
	People       []string                         `json:"People"`
	Faces        map[string]query.PhotoFaceState  `json:"Faces"` // By marker UID.
}

// photoStateFields tells how the fields of photoState are compared.
var photoStateFields = mergeFields(form.PhotoFields, form.DetailsFields, changes.FieldMap{
	"Approved": {}, "Labels": {}, "Albums": {}, "HiddenAlbums": {}, "People": {}, "Faces": {},
})

// fileState holds the values of a file that are compared.
type fileState struct {
	PhotoUID    string
	Name        string
	Hash        string
	Primary     bool
	Orientation int
}

// fileStateFields tells how the fields of fileState are compared.
var fileStateFields = changes.FieldMap{"PhotoUID": {}, "Name": {}, "Hash": {}, "Primary": {}, "Orientation": {}}

// photoStates holds the state of pictures and files by UID.
type photoStates struct {
	uids   []string
	photos map[string]photoState
	files  map[string]fileState
}

// mergeFields returns the fields of all maps.
func mergeFields(list ...changes.FieldMap) changes.FieldMap {
	result := make(changes.FieldMap)

	for _, fields := range list {
		for name, field := range fields {
			result[name] = field
		}
	}

	return result
}

// readPhotoStates reads the parts of the pictures from the database.
func readPhotoStates(uids []string, parts PhotoPart) (result photoStates, err error) {
	result = photoStates{uids: uids, photos: make(map[string]photoState, len(uids)), files: make(map[string]fileState)}

	var albums, hidden, people map[string][]string
	var labels map[string]map[string]query.PhotoLabelState
	var faces map[string]map[string]query.PhotoFaceState

	if parts&PhotoLabels != 0 {
		if labels, err = query.PhotoLabelStates(uids); err != nil {
			return result, err
		}
	}

	if parts&PhotoAlbums != 0 {
		if albums, err = query.PhotoAlbumUIDs(uids); err != nil {
			return result, err
		} else if hidden, err = query.PhotoHiddenAlbumUIDs(uids); err != nil {
			return result, err
		}
	}

	if parts&PhotoPeople != 0 {
		if people, faces, err = query.PhotoFaces(uids); err != nil {
			return result, err
		}
	}

	for chunk := range slices.Chunk(uids, query.BatchSize()) {
		var photos entity.Photos

		if parts&PhotoDetails != 0 {
			if err = entity.UnscopedDb().Preload("Details").Where("photo_uid IN (?)", chunk).Find(&photos).Error; err != nil {
				return result, err
			}
		}

		for _, photo := range photos {
			state := photoState{Details: photo.Details.Form(), Approved: photo.PhotoQuality >= 3}

			if state.Photo, err = form.NewPhoto(photo); err != nil {
				return result, err
			}

			result.photos[photo.PhotoUID] = state
		}

		for _, uid := range chunk {
			state := result.photos[uid]

			// A list that was read is empty rather than unknown.
			state.Albums = append([]string{}, albums[uid]...)
			state.HiddenAlbums = append([]string{}, hidden[uid]...)
			state.People = append([]string{}, people[uid]...)
			state.Labels, state.Faces = labels[uid], faces[uid]
			result.photos[uid] = state
		}

		if parts&PhotoFiles != 0 {
			if err = result.readFiles("photo_uid IN (?)", chunk); err != nil {
				return result, err
			}
		}
	}

	return result, nil
}

// readFiles adds the files that match the condition.
func (s *photoStates) readFiles(cond string, uids []string) error {
	var files entity.Files

	if err := entity.UnscopedDb().Where(cond, uids).Where("deleted_at IS NULL").Find(&files).Error; err != nil {
		return err
	}

	for _, file := range files {
		s.files[file.FileUID] = fileState{PhotoUID: file.PhotoUID, Name: file.FileName, Hash: file.FileHash, Primary: file.FilePrimary, Orientation: file.FileOrientation}
	}

	return nil
}

// compare returns what has changed since the state before.
func (s *photoStates) compare(before photoStates) (items []PhotoChange) {
	var err error

	for _, uid := range s.uids {
		diff, diffErr := changes.Compare(before.photos[uid], s.photos[uid], photoStateFields)
		err = errors.Join(err, diffErr)

		if labels, ok := diff["Labels"]; ok {
			diff["Labels"] = changedEntries[query.PhotoLabelState](labels)
		}

		if faces, ok := diff["Faces"]; ok {
			diff["Faces"] = changedEntries[query.PhotoFaceState](faces)
		}

		if len(diff) > 0 {
			items = append(items, PhotoChange{PhotoUID: uid, Changes: diff})
		}
	}

	// A file can have been moved to another picture.
	var moved []string

	for uid := range before.files {
		if _, found := s.files[uid]; !found {
			moved = append(moved, uid)
		}
	}

	if len(moved) > 0 {
		err = errors.Join(err, s.readFiles("file_uid IN (?)", moved))
	}

	for _, uid := range fileUIDs(before, *s) {
		old, existed := before.files[uid]
		file, exists := s.files[uid]

		if !existed || !exists {
			continue
		}

		diff, diffErr := changes.Compare(old, file, fileStateFields)
		err = errors.Join(err, diffErr)

		if len(diff) == 0 {
			continue
		}

		items = append(items, PhotoChange{PhotoUID: old.PhotoUID, FileUID: uid, Changes: diff})

		if file.PhotoUID != old.PhotoUID {
			items = append(items, PhotoChange{PhotoUID: file.PhotoUID, FileUID: uid, Changes: diff})
		}
	}

	if err != nil {
		event.SystemError([]string{"audit", "compare pictures", status.Error(err)})
	}

	return items
}

// changedEntries limits the values of a change to the entries that differ.
func changedEntries[V comparable](c changes.Change) changes.Change {
	before, _ := c.Old.(map[string]V)
	after, _ := c.New.(map[string]V)

	// differing returns the entries that are not the same in the other map.
	differing := func(entries, other map[string]V) map[string]V {
		result := make(map[string]V)

		for uid, state := range entries {
			if found, ok := other[uid]; !ok || found != state {
				result[uid] = state
			}
		}

		return result
	}

	return changes.Change{Old: differing(before, after), New: differing(after, before)}
}

// logItemError reports that an item could not be read for the audit events.
func logItemError(uid string, err error) {
	event.SystemError([]string{"audit", "read changed item %s", status.Error(err)}, clean.Log(uid))
}
