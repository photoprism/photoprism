package activity

import (
	"encoding/json"

	"github.com/photoprism/photoprism/pkg/clean"
)

// MaxFilesBytes is the size of the file names that fit into the data of an entry with other values.
const MaxFilesBytes = 3000

// maxFileNameBytes is the size to which a name in a list is shortened, so that it leaves room for others.
const maxFileNameBytes = 512

// FileList collects the files that an entry names, as many as fit into its data.
type FileList struct {
	files   []json.RawMessage
	size    int
	omitted int
}

// NamedFile is a file in a FileList that had another name before, e.g. when it was uploaded.
type NamedFile struct {
	Name     string `json:"name"`
	Original string `json:"original,omitempty"`
}

// Add adds a file, which is a name or an object with further values. One that does not fit is only counted.
func (l *FileList) Add(file any) {
	// Measured as it is stored, since characters that are not visible are replaced by longer markers.
	b := encodeValue(file, func(s string) string { return clean.ClipMiddle(clean.Display(s), maxFileNameBytes) })

	if l.size += len(b) + 1; l.size > MaxFilesBytes {
		l.size -= len(b) + 1
		l.omitted++
		return
	}

	l.files = append(l.files, b)
}

// Omit counts files that are not named.
func (l *FileList) Omit(count int) {
	l.omitted += count
}

// Omitted returns the number of files that are not named.
func (l *FileList) Omitted() int {
	return l.omitted
}

// AddTo adds the files to the data of an entry, and the number of those that are not named, if any.
func (l *FileList) AddTo(data map[string]any) {
	if len(l.files) > 0 {
		data["files"] = l.files
	}

	if l.omitted > 0 {
		data["filesOmitted"] = l.omitted
	}
}
