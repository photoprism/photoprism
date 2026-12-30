package photoprism

import (
	"path"
	"slices"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// readFileNames adds the names of the files that the targets are about to the list: those that are targets themselves, and
// the primary files of pictures to which none of these belongs. It returns the first file, if any was found, and the
// number of files and pictures. Files whose names cannot be read are counted as omitted.
func readFileNames(targets []activity.Target, list *activity.FileList, item func(name string) any) (first query.FileName, count int) {
	var fileUIDs, photoUIDs []string

	seen := make(map[string]bool, len(targets))

	for _, target := range targets {
		if seen[target.UID] {
			continue
		} else if seen[target.UID] = true; rnd.IsUID(target.UID, entity.FileUID) {
			fileUIDs = append(fileUIDs, target.UID)
		} else if rnd.IsUID(target.UID, entity.PhotoUID) {
			photoUIDs = append(photoUIDs, target.UID)
		}
	}

	// add adds the files with the UIDs in their order.
	add := func(uids []string, files map[string]query.FileName) {
		for _, uid := range uids {
			if file, found := files[uid]; found {
				if first.FileUID == "" {
					first = file
				}

				list.Add(item(path.Join(file.FileRoot, file.FileName)))
			}
		}
	}

	files, err := query.FileNames(fileUIDs)

	if add(fileUIDs, files); err != nil {
		event.SystemError([]string{"audit", "read names of files", status.Error(err)})
		list.Omit(max(len(fileUIDs), len(photoUIDs)) - len(files))
		return first, max(len(fileUIDs), len(photoUIDs))
	}

	named := make(map[string]bool, len(files))

	for _, file := range files {
		named[file.PhotoUID] = true
	}

	photoUIDs = slices.DeleteFunc(photoUIDs, func(uid string) bool { return named[uid] })
	count = len(fileUIDs) + len(photoUIDs)

	for uids := range slices.Chunk(photoUIDs, query.BatchSize()) {
		// Once the list is full or the database has failed, further names are not read.
		if list.Omitted() > 0 {
			list.Omit(len(uids))
			continue
		}

		files, err = query.PrimaryFileNames(uids)

		if add(uids, files); err != nil {
			event.SystemError([]string{"audit", "read names of files", status.Error(err)})
			list.Omit(len(uids) - len(files))
		}
	}

	return first, count
}

// setFilePath sets the path of an entry about a single file.
func setFilePath(e *activity.Entry, file query.FileName) {
	if e.Path = file.FileName; file.FileRoot != entity.RootOriginals {
		e.Data["root"] = file.FileRoot
	}
}

// AddFileNames adds the names of the files that an entry about pictures refers to, so that it stays readable without the
// library. A single name is the path of the entry, unless this is about an album or link.
func AddFileNames(e activity.Entry) activity.Entry {
	if !activity.Enabled() {
		return e
	}

	if e.Data == nil {
		e.Data = make(map[string]any)
	}

	var list activity.FileList

	first, count := readFileNames(e.Targets, &list, func(name string) any { return name })

	if count == 1 && first.FileUID != "" && e.Path == "" && e.Channel != activity.ChannelAlbum && e.Channel != activity.ChannelLink {
		setFilePath(&e, first)
	} else {
		list.AddTo(e.Data)
	}

	return e
}
