package api

import (
	"errors"
	"maps"
	"slices"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// archiveChanges remembers which of the selected pictures are archived, so that those which an action archives or
// restores can be recorded. It is nil while recording is off.
type archiveChanges struct {
	uids      []string
	before    []string
	err       error
	albums    map[string][]string // Albums of the pictures before they are archived, or nil if only their state is compared.
	albumsErr error
}

// trackArchived returns the state of the pictures before an action.
func trackArchived(uids []string) *archiveChanges {
	if !activity.Enabled() || len(uids) == 0 {
		return nil
	}

	a := &archiveChanges{uids: slices.Clone(uids)}
	a.before, a.err = query.ArchivedPhotoUIDs(a.uids)

	return a
}

// trackArchiving is trackArchived for an action that archives pictures, which also takes them out of their albums.
func trackArchiving(uids []string) *archiveChanges {
	a := trackArchived(uids)

	if a != nil {
		a.albums = make(map[string][]string)
		a.addAlbums(a.uids)
	}

	return a
}

// addAlbums remembers the albums of the pictures, if they are compared.
func (a *archiveChanges) addAlbums(uids []string) {
	if a.albums == nil || len(uids) == 0 {
		return
	}

	albums, err := query.PhotoAlbumEntryUIDs(uids)

	maps.Copy(a.albums, albums)
	a.albumsErr = errors.Join(a.albumsErr, err)
}

// Add remembers the state of further pictures, since a selection can also name them by their albums or labels.
func (a *archiveChanges) Add(uids []string) {
	if a == nil {
		return
	}

	uids = slices.DeleteFunc(slices.Clone(uids), func(uid string) bool { return slices.Contains(a.uids, uid) })
	before, err := query.ArchivedPhotoUIDs(uids)

	if a.uids, a.before = append(a.uids, uids...), append(a.before, before...); err != nil {
		a.err = err
	}

	slices.Sort(a.before)
	a.addAlbums(uids)
}

// record records the pictures that were archived or restored since then. If their state is not known, it records the action
// for all of them.
func (a *archiveChanges) record(c *gin.Context, s *entity.Session, action activity.Action) {
	if a == nil {
		return
	}

	after, err := query.ArchivedPhotoUIDs(a.uids)

	if a.err != nil {
		err = a.err
	}

	if err != nil {
		event.SystemError([]string{"audit", "read archived pictures", status.Error(err)})
		activity.Record(activity.Undetermined(archiveEntry(c, s, action, a.uids)))
		return
	}

	// The results are sorted.
	changed := func(from, to []string) []string {
		return slices.DeleteFunc(slices.Clone(to), func(uid string) bool { _, found := slices.BinarySearch(from, uid); return found })
	}

	if uids := changed(a.before, after); len(uids) > 0 {
		e := archiveEntry(c, s, activity.ActionArchive, uids)

		if err = a.compareAlbums(e.Targets); err != nil {
			event.SystemError([]string{"audit", "read albums of pictures", status.Error(err)})
			e = activity.Undetermined(e)
		}

		activity.Record(e)
	}

	if uids := changed(after, a.before); len(uids) > 0 {
		activity.Record(archiveEntry(c, s, activity.ActionRestore, uids))
	}
}

// compareAlbums adds the albums that the pictures have left to the targets, with their names.
func (a *archiveChanges) compareAlbums(targets []activity.Target) error {
	if a.albumsErr != nil || len(a.albums) == 0 {
		return a.albumsErr
	}

	uids := make([]string, len(targets))

	for i := range targets {
		uids[i] = targets[i].UID
	}

	after, err := query.PhotoAlbumEntryUIDs(uids)

	if err != nil {
		return err
	}

	for i, uid := range uids {
		targets[i].Changes = photoprism.AlbumChanges(a.albums[uid], after[uid])
	}

	photoprism.AddItemNames(targets)

	return nil
}

// archiveEntry returns the entry about pictures that were archived or restored.
func archiveEntry(c *gin.Context, s *entity.Session, action activity.Action, uids []string) activity.Entry {
	e := NewActivity(c, s, activity.ChannelDelete, action)
	e.Outcome, e.Status, e.Data["count"] = status.Succeeded, c.Writer.Status(), len(uids)

	for _, uid := range uids {
		e.Targets = append(e.Targets, activity.Target{UID: uid})
	}

	return photoprism.AddFileNames(e)
}

// recordEmptyArchive records that a user has deleted all archived pictures, which have an entry each.
func recordEmptyArchive(c *gin.Context, s *entity.Session, found, deleted, files int) {
	if !activity.Enabled() {
		return
	}

	e := NewActivity(c, s, activity.ChannelDelete, activity.ActionEmptyArchive)
	e.Outcome, e.Status = status.Succeeded, c.Writer.Status()
	e.Data["found"], e.Data["count"], e.Data["files"] = found, deleted, files

	if deleted < found {
		e.Outcome = status.Failed
	}

	activity.Record(e)
}

// trackPhotos remembers the state of pictures before a request changes them, to record what has changed.
func trackPhotos(c *gin.Context, s *entity.Session, parts photoprism.PhotoPart, uids ...string) *photoprism.PhotoTracker {
	return photoprism.TrackPhotos(ActivityActor(c, s), parts, uids...)
}

// trackItems remembers the state of albums, labels, people, cameras, or lenses before a request changes them.
func trackItems(c *gin.Context, s *entity.Session, channel activity.Channel, uids ...string) *photoprism.ItemTracker {
	return photoprism.TrackItems(ActivityActor(c, s), channel, uids...)
}

// facePhotos finds the pictures with a marker of the face cluster that does not name the person, if one is specified.
func facePhotos(faceID, exceptSubjUID string) func() ([]string, error) {
	return func() ([]string, error) { return query.FacePhotoUIDs(faceID, exceptSubjUID) }
}

// unapproved returns the UIDs of the pictures that are in review, which are the only ones that approving changes.
func unapproved(photos entity.Photos) (uids []string) {
	for _, p := range photos {
		if p.PhotoQuality < 3 {
			uids = append(uids, p.PhotoUID)
		}
	}

	return uids
}

// recordPhotos returns a function that records the changes to pictures with the status of the response the first time it is
// called, which can be right after they were saved, so that later changes are not attributed to the request.
func recordPhotos(c *gin.Context, changed *photoprism.PhotoTracker, action activity.Action) func() {
	return sync.OnceFunc(func() { changed.Record(action, c.Writer.Status()) })
}

// recordItems records the changes to albums, labels, people, cameras, or lenses with the status of the response.
func recordItems(c *gin.Context, changed *photoprism.ItemTracker) {
	changed.Record(c.Writer.Status())
}

// albumEntries compares which pictures are in an album before and after a request. It is nil while recording is off.
type albumEntries struct {
	album  entity.Album
	before map[string][]string
	err    error
}

// trackAlbum starts the comparison for an album.
func trackAlbum(album entity.Album) *albumEntries {
	if !activity.Enabled() {
		return nil
	}

	return &albumEntries{album: album, before: make(map[string][]string)}
}

// Add remembers the albums of pictures before they are added or removed.
func (a *albumEntries) Add(photoUIDs []string) {
	if a == nil {
		return
	}

	photoUIDs = slices.DeleteFunc(slices.Clone(photoUIDs), func(uid string) bool { _, found := a.before[uid]; return found })
	albums, err := a.read(photoUIDs)
	a.err = errors.Join(a.err, err)

	maps.Copy(a.before, albums)
}

// read returns the albums of each picture. An album with a filter has entries only for the pictures that were removed.
func (a *albumEntries) read(photoUIDs []string) (map[string][]string, error) {
	albums, err := query.PhotoAlbumUIDs(photoUIDs)

	if err != nil {
		return nil, err
	}

	var hidden map[string][]string

	if a.album.AlbumFilter != "" {
		if hidden, err = query.PhotoHiddenAlbumUIDs(photoUIDs); err != nil {
			return nil, err
		}
	}

	result := make(map[string][]string, len(photoUIDs))

	for _, uid := range photoUIDs {
		result[uid] = append([]string{}, albums[uid]...)

		if a.album.AlbumFilter == "" {
			continue
		}

		result[uid] = slices.DeleteFunc(result[uid], func(albumUID string) bool { return albumUID == a.album.AlbumUID })

		if !slices.Contains(hidden[uid], a.album.AlbumUID) {
			result[uid] = append(result[uid], a.album.AlbumUID)
			slices.Sort(result[uid])
		}
	}

	return result, nil
}

// record records the pictures that were added or removed.
func (a *albumEntries) record(c *gin.Context, s *entity.Session, entries []entity.PhotoAlbum) {
	if a == nil || len(entries) == 0 {
		return
	}

	uids := make([]string, 0, len(entries))

	for i := range entries {
		uids = append(uids, entries[i].PhotoUID)
	}

	slices.Sort(uids)
	uids = slices.Compact(uids)

	after, err := a.read(uids)

	if err = errors.Join(a.err, err); err != nil {
		event.SystemError([]string{"audit", "read albums of pictures", status.Error(err)})
	}

	var targets []activity.Target

	for _, uid := range uids {
		if err != nil {
			targets = append(targets, activity.Target{UID: uid})
		} else if changed := photoprism.AlbumChanges(a.before[uid], after[uid]); changed != nil {
			targets = append(targets, activity.Target{UID: uid, Changes: changed})
		}
	}

	if len(targets) == 0 {
		return
	}

	e := NewActivity(c, s, activity.ChannelAlbum, activity.ActionUpdate)
	e.Outcome, e.Status = status.Succeeded, c.Writer.Status()
	e.Data["name"], e.Data["count"] = a.album.AlbumTitle, len(targets)
	photoprism.AddItemNames(targets)
	e.Targets = append(append(e.Targets, activity.Target{UID: a.album.AlbumUID}), targets...)

	if err != nil {
		e = activity.Undetermined(e)
	}

	activity.Record(photoprism.AddFileNames(e))
}

// albumLinks holds the share links of albums that may be deleted together with them. It is nil while recording is off.
type albumLinks struct {
	links entity.Links
}

// trackLinks returns the share links of the albums before a request deletes them.
func trackLinks(albumUIDs ...string) *albumLinks {
	if !activity.Enabled() {
		return nil
	}

	l := &albumLinks{}

	for _, uid := range albumUIDs {
		l.links = append(l.links, entity.FindLinks("", uid)...)
	}

	return l
}

// record records the links that do not exist anymore.
func (l *albumLinks) record(c *gin.Context, s *entity.Session) {
	if l == nil {
		return
	}

	kept, err := query.ExistingLinkUIDs(l.links)

	if err != nil {
		event.SystemError([]string{"audit", "read links of albums", status.Error(err)})
		return
	}

	for i := range l.links {
		if !slices.Contains(kept, l.links[i].LinkUID) {
			recordLink(c, s, activity.ActionDelete, &l.links[i], form.Link{})
		}
	}
}
