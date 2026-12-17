package form

import (
	"errors"
	"strings"

	"github.com/photoprism/photoprism/pkg/txt"
)

// MaxSelectionItems is the number of different entries a selection may hold across all fields. It matches MaxItems
// in frontend/src/common/clipboard.js, so the web UI's requests stay within it; raising it much further needs batched
// queries, since the entries of all fields are bound in one SQL statement.
const MaxSelectionItems = 999

// ErrTooManyItems is returned for a selection with more than MaxSelectionItems different entries.
var ErrTooManyItems = errors.New("too many items selected")

// Selection represents items selected in the user interface.
type Selection struct {
	All      bool     `json:"all"`
	Files    []string `json:"files"`
	Photos   []string `json:"photos"`
	Albums   []string `json:"albums"`
	Labels   []string `json:"labels"`
	Places   []string `json:"places"`
	Subjects []string `json:"subjects"`
}

// Empty checks if any specific items were selected.
func (f Selection) Empty() bool {
	switch {
	case len(f.Files) > 0:
		return false
	case len(f.Photos) > 0:
		return false
	case len(f.Albums) > 0:
		return false
	case len(f.Labels) > 0:
		return false
	case len(f.Places) > 0:
		return false
	case len(f.Subjects) > 0:
		return false
	}

	return true
}

// PhotosOnly reports whether no field other than Photos holds entries, so every selected picture is named by its UID.
func (f Selection) PhotosOnly() bool {
	f.Photos = nil
	return f.Empty()
}

// Get returns a string slice with the selected item UIDs.
func (f Selection) Get() []string {
	var all []string

	copy(all, f.Files)

	all = append(all, f.Photos...)
	all = append(all, f.Albums...)
	all = append(all, f.Labels...)
	all = append(all, f.Places...)
	all = append(all, f.Subjects...)

	return all
}

// String returns a string containing all selected item UIDs.
func (f Selection) String() string {
	return strings.Join(f.Get(), ", ")
}

// Unique returns the selection with each entry of a field listed once, in the order of its first occurrence.
func (f Selection) Unique() Selection {
	f.Files = txt.UniqueNames(f.Files)
	f.Photos = txt.UniqueNames(f.Photos)
	f.Albums = txt.UniqueNames(f.Albums)
	f.Labels = txt.UniqueNames(f.Labels)
	f.Places = txt.UniqueNames(f.Places)
	f.Subjects = txt.UniqueNames(f.Subjects)

	return f
}

// Items returns the number of different entries of the selection, counted per field.
func (f Selection) Items() int {
	u := f.Unique()
	return len(u.Files) + len(u.Photos) + len(u.Albums) + len(u.Labels) + len(u.Places) + len(u.Subjects)
}
