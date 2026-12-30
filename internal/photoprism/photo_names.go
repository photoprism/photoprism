package photoprism

import (
	"fmt"
	"slices"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// itemRef describes a field of a picture that refers to other items by their ID, and where their names are stored.
type itemRef struct {
	field    string // Name of the field in photoState.
	recorded string // Name under which a change is recorded.
	model    any
	id, name string // Columns of the table.
	value    func(s photoState) any
}

// photoRefs lists the fields whose changes are recorded with the names of the items.
var photoRefs = []itemRef{
	{"CameraID", "Camera", &entity.Camera{}, "id", "camera_name", func(s photoState) any { return s.CameraID }},
	{"LensID", "Lens", &entity.Lens{}, "id", "lens_name", func(s photoState) any { return s.LensID }},
}

// itemNames holds the names of items by the column of the name and the ID, so that each is read once. A name is empty if there is none.
type itemNames map[string]map[string]string

// refIDs returns the IDs in the value of a field.
func refIDs(value any) []string {
	switch v := value.(type) {
	case nil:
		return nil
	case []string:
		return v
	default:
		return []string{fmt.Sprint(v)}
	}
}

// readStates reads the names of all items to which the pictures refer, except for those that are known.
func (n itemNames) readStates(s photoStates, parts PhotoPart) {
	if parts&PhotoDetails == 0 {
		return
	}

	for _, ref := range photoRefs {
		var ids []string

		for _, state := range s.photos {
			ids = append(ids, refIDs(ref.value(state))...)
		}

		n.read(ref, ids)
	}
}

// read reads the names of the items, except for those that are known. Without a name, a change has the ID only.
func (n itemNames) read(ref itemRef, ids []string) {
	known := n[ref.name]

	if known == nil {
		known = make(map[string]string)
		n[ref.name] = known
	}

	slices.Sort(ids)
	ids = slices.DeleteFunc(slices.Compact(ids), func(id string) bool {
		_, ok := known[id]
		return ok || id == ""
	})

	for chunk := range slices.Chunk(ids, query.BatchSize()) {
		var rows []struct{ ID, Name string }

		if err := entity.UnscopedDb().Model(ref.model).Select(ref.id+" AS id", ref.name+" AS name").Where(ref.id+" IN (?)", chunk).Scan(&rows).Error; err != nil {
			event.SystemError([]string{"audit", "read names for %s", status.Error(err)}, ref.recorded)
			return
		}

		for _, id := range chunk {
			known[id] = ""
		}

		for _, row := range rows {
			known[row.ID] = row.Name
		}
	}
}

// add returns the changes with the names of the items to which the previous and new values refer.
func (n itemNames) add(c changes.Changes) changes.Changes {
	for _, ref := range photoRefs {
		change, ok := c[ref.field]

		if !ok {
			continue
		}

		for _, id := range slices.Concat(refIDs(change.Old), refIDs(change.New)) {
			if name := n[ref.name][id]; name != "" {
				if change.Names == nil {
					change.Names = make(map[string]string)
				}

				change.Names[id] = name
			}
		}

		delete(c, ref.field)
		c[ref.recorded] = change
	}

	return c
}
