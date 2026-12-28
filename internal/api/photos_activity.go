package api

import (
	"slices"

	"github.com/gin-gonic/gin"

	"github.com/photoprism/photoprism/internal/auth/activity"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// archiveChanges remembers which of the selected pictures are archived, so that those which an action archives or
// restores can be recorded. It is nil while recording is off.
type archiveChanges struct {
	uids   []string
	before []string
	err    error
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
		activity.Record(archiveEntry(c, s, activity.ActionArchive, uids))
	}

	if uids := changed(after, a.before); len(uids) > 0 {
		activity.Record(archiveEntry(c, s, activity.ActionRestore, uids))
	}
}

// archiveEntry returns the entry about pictures that were archived or restored.
func archiveEntry(c *gin.Context, s *entity.Session, action activity.Action, uids []string) activity.Entry {
	e := NewActivity(c, s, activity.ChannelDelete, action)
	e.Outcome, e.Status, e.Data["count"] = status.Succeeded, c.Writer.Status(), len(uids)

	for _, uid := range uids {
		e.Targets = append(e.Targets, activity.Target{UID: uid})
	}

	return e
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
