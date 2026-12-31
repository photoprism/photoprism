package photoprism

import (
	"errors"
	"maps"
	"path"
	"slices"
	"sync"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// ImportedItems collects the files and pictures that an import run adds to the library, or adds to an album. The workers
// share it, and all methods accept nil, which is used while recording is off.
type ImportedItems struct {
	mu     sync.Mutex
	files  int
	bytes  int64
	first  string // Name of the first file.
	names  activity.FileList
	photos map[string]*importedPhoto
}

// importedPhoto tells whether files were added to a picture, and which albums contained it before.
type importedPhoto struct {
	added   bool
	before  []string
	unknown bool // The albums could not be read.
}

// addFile adds a file that was placed in originals, with its name there and the one it had before.
func (m *ImportedItems) addFile(fileName, relName, originalName string) {
	if m == nil {
		return
	}

	size := max(fs.FileSize(fileName), 0)
	file := activity.NamedFile{Name: path.Join(entity.RootOriginals, relName)}

	if path.Base(originalName) != path.Base(relName) {
		file.Original = originalName
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.files++; m.files == 1 {
		m.first = relName
	}

	m.bytes += size
	m.names.Add(file)
}

// addPhoto remembers a picture before it is added to the selected albums, if any. It is only recorded if files were added
// to it or its albums have changed, since an import also finds pictures that are already in the library.
func (m *ImportedItems) addPhoto(photoUID string, albums []string, added bool) {
	if m == nil || photoUID == "" {
		return
	}

	m.mu.Lock()
	photo := m.photos[photoUID]

	if photo != nil {
		photo.added = photo.added || added
	}

	m.mu.Unlock()

	if photo != nil {
		return
	}

	photo = &importedPhoto{added: added}

	if len(albums) > 0 {
		if result, err := query.PhotoAlbumUIDs([]string{photoUID}); err != nil {
			event.SystemError([]string{"audit", "read albums of picture %s", status.Error(err)}, clean.Log(photoUID))
			photo.unknown = true
		} else {
			photo.before = append([]string{}, result[photoUID]...)
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if found := m.photos[photoUID]; found != nil {
		found.added = found.added || added
	} else {
		m.photos[photoUID] = photo
	}
}

// targets returns the pictures with the albums they were added to.
func (m *ImportedItems) targets(albums []string) []activity.Target {
	m.mu.Lock()
	defer m.mu.Unlock()

	after := make(map[string][]string)
	compare := len(albums) > 0
	uids := slices.Sorted(maps.Keys(m.photos))

	if compare {
		var err error

		if after, err = query.PhotoAlbumUIDs(uids); err != nil {
			event.SystemError([]string{"audit", "read albums of imported pictures", status.Error(err)})
			compare = false
		}
	}

	targets := make([]activity.Target, 0, len(uids))

	for _, uid := range uids {
		photo, target := m.photos[uid], activity.Target{UID: uid}

		if compare && !photo.unknown && !slices.Equal(photo.before, after[uid]) {
			target.Changes = changes.Changes{"Albums": {Old: photo.before, New: after[uid]}}
		}

		if photo.added || len(target.Changes) > 0 {
			targets = append(targets, target)
		}
	}

	AddItemNames(targets)

	return targets
}

// existing returns the targets that are pictures to which no files were added.
func (m *ImportedItems) existing(targets []activity.Target) (result []activity.Target) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, target := range targets {
		if photo := m.photos[target.UID]; photo != nil && !photo.added {
			result = append(result, target)
		}
	}

	return result
}

// RunRecorded runs an import and records it as the entry, which names the actor, the action, and the status of the response
// if it succeeds. An import that adds nothing is not recorded.
func (imp *Import) RunRecorded(opt ImportOptions, e activity.Entry) (done fs.Done, err error) {
	if !activity.Enabled() {
		return imp.Run(opt)
	}

	items := &ImportedItems{photos: make(map[string]*importedPhoto)}
	opt.Imported, opt.Actor = items, e.Actor

	var created *itemSnapshot

	if len(opt.Albums) > 0 {
		var snapshotErr error

		if created, snapshotErr = newItemSnapshot(PhotoAlbums); snapshotErr != nil {
			logItemError("import", snapshotErr)
		}
	}

	done, err = imp.Run(opt)

	targets := items.targets(opt.Albums)

	e = importEntry(e, err)

	// A title can name an album that does not exist yet.
	created.recordTargets(e.Actor, e.Status, targets)

	if items.files == 0 && len(targets) == 0 {
		return done, err
	}

	if e.Data == nil {
		e.Data = make(map[string]any)
	}

	e.Channel, e.OwnerUID = activity.ChannelUpload, e.UserUID
	e.Data["count"], e.Data["size"], e.Data["pictures"], e.Data["move"] = items.files, items.bytes, len(targets), opt.Move
	e.Data["folder"] = opt.DestFolder
	e.Targets = append(e.Targets, targets...)

	// Pictures that are already in the library can have been added to an album.
	first, count := readFileNames(items.existing(targets), &items.names, func(name string) any { return activity.NamedFile{Name: name} })

	if items.files == 1 && count == 0 {
		first = query.FileName{FileRoot: entity.RootOriginals, FileName: items.first}
	}

	if items.names.AddTo(e.Data); items.files+count == 1 && first.FileName != "" {
		setFilePath(&e, first)
	}

	activity.Record(e)

	return done, err
}

// importEntry returns the entry with the outcome of an import. The response to one that has failed is not known yet.
func importEntry(e activity.Entry, err error) activity.Entry {
	switch {
	case err == nil:
		e.Outcome = status.Succeeded
	case errors.Is(err, status.ErrCanceled):
		e.Outcome, e.Severity, e.Status = status.Canceled, level.Warning, 0
	default:
		e.Outcome, e.Severity, e.Status = status.Failed, level.Error, 0
	}

	return e
}
