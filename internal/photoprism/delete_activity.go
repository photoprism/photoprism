package photoprism

import (
	"errors"
	"maps"
	"os"
	"path"
	"slices"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// maxDeletedTitleBytes is the size of the title that fits into the data of an entry with the file list and other values.
const maxDeletedTitleBytes = 256

// deletedFile describes a file in the record of a deletion.
type deletedFile struct {
	Name string `json:"name"`
	Hash string `json:"hash,omitempty"`
	Size int64  `json:"size,omitempty"`
	Kept bool   `json:"kept,omitempty"` // The file is still in the storage, or that is not known.
	uid  string
}

// DeletePhotoRecorded is DeletePhoto for a user or command, and records the names and hashes of the files that the photo
// had, and the albums that contained it. The entry names the actor and the status of the response.
func DeletePhotoRecorded(p *entity.Photo, mediaFiles, originals bool, e activity.Entry) (numFiles int, err error) {
	if !activity.Enabled() || p == nil || !p.HasID() {
		return DeletePhoto(p, mediaFiles, originals)
	}

	files := p.AllFiles()
	albums, _ := photoAlbums(p)

	numFiles, err = DeletePhoto(p, mediaFiles, originals)

	e.Data = maps.Clone(e.Data)

	if e.Data == nil {
		e.Data = make(map[string]any)
	}

	e.Data["title"], e.Data["removed"] = clean.ClipMiddle(clean.Display(p.PhotoTitle), maxDeletedTitleBytes), numFiles
	e.Path = path.Join(p.PhotoPath, p.PhotoName)

	if len(albums) > 0 {
		var left []string
		var leftErr error

		// A deletion can fail before or after the album entries were removed.
		if err != nil {
			left, leftErr = photoAlbums(p)
		}

		if leftErr == nil {
			target := []activity.Target{{UID: p.PhotoUID, Changes: AlbumChanges(albums, left)}}
			AddItemNames(target)
			e.Targets = append(slices.Clip(e.Targets), target...)
		}
	}

	RecordDeletedFiles(e, p.PhotoUID, files, err)

	return numFiles, err
}

// photoAlbums returns the albums of a photo that is deleted, which an archived one has left before, and logs an error.
func photoAlbums(p *entity.Photo) ([]string, error) {
	if p.IsArchived() {
		return nil, nil
	}

	albums, err := query.PhotoAlbumEntryUIDs([]string{p.PhotoUID})

	if err != nil {
		event.SystemError([]string{"audit", "read albums of pictures", status.Error(err)})
	}

	return albums[p.PhotoUID], err
}

// RecordDeletedFiles records that a photo, or some of its files, were permanently deleted, and which of the files are
// still in the storage. If the list does not fit into one entry, several are recorded.
func RecordDeletedFiles(e activity.Entry, photoUID string, files entity.Files, err error) {
	if !activity.Enabled() {
		return
	}

	e.Channel, e.Action, e.Outcome = activity.ChannelDelete, activity.ActionDelete, status.Succeeded

	if err != nil {
		e.Outcome, e.Severity = status.Failed, level.Error
	}

	parts := deletedFileParts(files)
	data, targets := e.Data, e.Targets

	for i, part := range parts {
		if e.Data = maps.Clone(data); e.Data == nil {
			e.Data = make(map[string]any)
		}

		e.Data["count"], e.Data["files"] = len(files), part
		e.Targets = append(targets[:len(targets):len(targets)], activity.Target{UID: photoUID})

		for _, file := range part {
			e.Targets = append(e.Targets, activity.Target{UID: file.uid})
		}

		if len(parts) > 1 {
			e.Data["part"], e.Data["parts"] = i+1, len(parts)
		}

		activity.Record(e)
	}
}

// fileGone reports whether there is no file with the name. If that cannot be determined, it may still exist.
func fileGone(fileName string) bool {
	_, err := os.Lstat(fileName)

	return errors.Is(err, os.ErrNotExist)
}

// deletedFileParts returns the files in lists that each fit into an entry. There is at least one, which can be empty.
func deletedFileParts(files entity.Files) (parts [][]deletedFile) {
	part, size := []deletedFile{}, 0

	for i := range files {
		// The name is measured as it is stored, since characters that are not visible are replaced by longer markers.
		file := deletedFile{Name: clean.Display(path.Join(files[i].FileRoot, files[i].FileName)), Hash: files[i].FileHash, Size: files[i].FileSize, uid: files[i].FileUID}
		file.Kept = files[i].FileName != "" && !fileGone(FileName(files[i].FileRoot, files[i].FileName))

		n := 0

		if b, err := activity.EncodeJSON(file); err == nil {
			n = len(b) + 1
		}

		if len(part) > 0 && size+n > activity.MaxFilesBytes {
			parts = append(parts, part)
			part, size = nil, 0
		}

		part = append(part, file)
		size += n
	}

	return append(parts, part)
}
