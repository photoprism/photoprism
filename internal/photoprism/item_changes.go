package photoprism

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// itemState holds the values of an album, label, person, camera, or lens that are compared.
type itemState struct {
	form            any
	fields          changes.FieldMap
	name            string
	pictures        int
	exists, deleted bool
}

// active reports whether the item exists and is not deleted.
func (s itemState) active() bool {
	return s.exists && !s.deleted
}

// CameraTarget returns the target of a camera, which has no UID.
func CameraTarget(id uint) string {
	return "camera/" + strconv.FormatUint(uint64(id), 10)
}

// LensTarget returns the target of a lens, which has no UID.
func LensTarget(id uint) string {
	return "lens/" + strconv.FormatUint(uint64(id), 10)
}

// FaceTarget returns the target of a face cluster, if any, which is recorded in the channel for people.
func FaceTarget(id string) string {
	if id == "" {
		return ""
	}

	return faceTargetPrefix + id
}

// faceTargetPrefix distinguishes the target of a face cluster from that of a person.
const faceTargetPrefix = "face/"

// readItem reads an item from the database.
func readItem(channel activity.Channel, uid string) (state itemState, err error) {
	// find reads the row with the value, and reports whether there is one.
	find := func(row any, cond string, value any) bool {
		stmt := entity.UnscopedDb().Where(cond, value).Limit(1).Find(row)
		err = stmt.Error

		return err == nil && stmt.RowsAffected > 0
	}

	_, id, _ := strings.Cut(uid, "/")

	switch {
	case channel == activity.ChannelAlbum:
		var row entity.Album

		state.fields = form.AlbumFields

		if state.exists = find(&row, "album_uid = ?", uid); state.exists {
			state.name, state.deleted = row.AlbumTitle, row.Deleted()
			state.form, err = form.NewAlbum(row)
		}
	case channel == activity.ChannelLabel:
		var row entity.Label

		state.fields = form.LabelFields

		if state.exists = find(&row, "label_uid = ?", uid); state.exists {
			state.name, state.pictures, state.deleted = row.LabelName, row.PhotoCount, row.Deleted()
			state.form, err = form.NewLabel(row)
		}
	case channel == activity.ChannelSubject && strings.HasPrefix(uid, faceTargetPrefix):
		var row entity.Face

		state.fields = form.FaceFields

		if state.exists = find(&row, "id = ?", id); state.exists {
			state.form, err = form.NewFace(row)
		}
	case channel == activity.ChannelSubject:
		var row entity.Subject

		state.fields = form.SubjectFields

		if state.exists = find(&row, "subj_uid = ?", uid); state.exists {
			state.name, state.pictures, state.deleted = row.SubjName, row.PhotoCount, row.Deleted()
			state.form, err = form.NewSubject(row)
		}
	case channel == activity.ChannelCamera:
		var row entity.Camera

		state.fields = form.CameraFields

		if state.exists = find(&row, "id = ?", id); state.exists {
			state.name = row.CameraName
			state.form, err = form.NewCamera(row)
		}
	case channel == activity.ChannelLens:
		var row entity.Lens

		state.fields = form.LensFields

		if state.exists = find(&row, "id = ?", id); state.exists {
			state.name = row.LensName
			state.form, err = form.NewLens(row)
		}
	}

	return state, err
}

// ItemTracker compares albums, labels, people, cameras, or lenses before and after an action, so that what was saved is
// recorded even if the action fails. It is nil while recording is off.
type ItemTracker struct {
	actor   activity.Actor
	channel activity.Channel
	uids    []string
	state   map[string]itemState
	failed  map[string]bool
	merged  string
	cover   bool
	updates bool
}

// newItemTracker returns a tracker without items.
func newItemTracker(actor activity.Actor, channel activity.Channel) *ItemTracker {
	return &ItemTracker{actor: actor, channel: channel, state: make(map[string]itemState), failed: make(map[string]bool)}
}

// TrackItems remembers the state of the items, which belong to one channel. Items that do not exist are allowed.
func TrackItems(actor activity.Actor, channel activity.Channel, uids ...string) *ItemTracker {
	if !activity.Enabled() {
		return nil
	}

	t := newItemTracker(actor, channel)

	for _, uid := range uids {
		if uid == "" || slices.Contains(t.uids, uid) {
			continue
		}

		t.uids = append(t.uids, uid)
		t.state[uid], t.failed[uid] = t.read(uid)
	}

	return t
}

// read returns the state of an item, and whether it could not be read.
func (t *ItemTracker) read(uid string) (itemState, bool) {
	state, err := readItem(t.channel, uid)

	if err != nil {
		logItemError(uid, err)
	}

	return state, err != nil
}

// MergedInto tells that an item which is gone afterwards was merged into another one.
func (t *ItemTracker) MergedInto(uid string) {
	if t != nil {
		t.merged = uid
	}
}

// CoverSet tells that the action itself sets a cover, which is not recorded without a source otherwise.
func (t *ItemTracker) CoverSet() {
	if t != nil {
		t.cover = true
	}
}

// Record records what was created, changed, deleted, or merged since TrackItems or the previous call, with the HTTP status
// of the response, if any.
func (t *ItemTracker) Record(code int) {
	if t == nil {
		return
	}

	for _, uid := range t.uids {
		before, failed := t.state[uid], t.failed[uid]
		t.state[uid], t.failed[uid] = t.read(uid)

		if failed || t.failed[uid] {
			activity.Record(activity.Undetermined(t.entry(activity.ActionUpdate, uid, before.name, code)))
			continue
		}

		t.compare(uid, before, t.state[uid], code)
	}
}

// RecordUpdates is Record without items that were created or deleted, which are recorded with the pictures.
func (t *ItemTracker) RecordUpdates(code int) {
	if t != nil {
		t.updates = true
		t.Record(code)
	}
}

// compare records the difference between two states of an item.
func (t *ItemTracker) compare(uid string, before, after itemState, code int) {
	switch {
	case t.updates && before.active() != after.active():
		// Recorded with the pictures.
	case before.active() && !after.active():
		e := t.entry(activity.ActionDelete, uid, before.name, code)

		if before.pictures > 0 {
			e.Data["pictures"] = before.pictures
		}

		if t.merged != "" && t.merged != uid {
			into, _ := t.read(t.merged)
			e.Action, e.Data["into"] = activity.ActionMerge, into.name
			e.Targets = append(e.Targets, activity.Target{UID: t.merged})
		} else if !after.exists {
			e.Data["permanent"] = true
		}

		activity.Record(e)
	case !before.active() && after.active():
		e := t.entry(activity.ActionCreate, uid, after.name, code)

		if before.exists {
			e.Data["restored"] = true
		}

		activity.Record(e)
	case after.active():
		diff, err := changes.Compare(before.form, after.form, after.fields)

		if err != nil {
			logItemError(uid, err)
		}

		// Covers are also selected automatically.
		if thumb, ok := diff["Thumb"]; ok && !t.cover && thumb.OldSrc == "" && thumb.NewSrc == "" {
			delete(diff, "Thumb")
		}

		if len(diff) > 0 {
			e := t.entry(activity.ActionUpdate, uid, after.name, code)
			e.Targets[0].Changes = diff
			activity.Record(e)
		}
	}
}

// entry returns an entry about the item.
func (t *ItemTracker) entry(action activity.Action, uid, name string, code int) activity.Entry {
	data := make(map[string]any)

	if name != "" {
		data["name"] = name
	}

	return activity.Entry{
		Actor: t.actor, OwnerUID: t.actor.UserUID, Channel: t.channel, Action: action, Outcome: status.Succeeded, Status: code,
		Data: data, Targets: []activity.Target{{UID: uid}},
	}
}

// RecordNewItem records that an item was created.
func RecordNewItem(actor activity.Actor, channel activity.Channel, uid string, code int) {
	if !activity.Enabled() || uid == "" {
		return
	}

	t := newItemTracker(actor, channel)
	t.uids = []string{uid}
	t.Record(code)
}

// itemSnapshot remembers which albums, labels, and people exist, so that those which are created, restored, or deleted
// together with a change to pictures are found.
type itemSnapshot struct {
	parts            PhotoPart
	albumID, labelID uint
	deleted          map[string]bool // Deleted albums and labels.
	people           map[string]bool // All people, with true for those that are not deleted.
}

// newItemSnapshot reads the current state of the items that belong to the parts.
func newItemSnapshot(parts PhotoPart) (s *itemSnapshot, err error) {
	s = &itemSnapshot{parts: parts, deleted: make(map[string]bool), people: make(map[string]bool)}

	for _, item := range []struct {
		part  PhotoPart
		model any
		col   string
		maxID *uint
	}{
		{PhotoAlbums, &entity.Album{}, "album_uid", &s.albumID},
		{PhotoLabels, &entity.Label{}, "label_uid", &s.labelID},
	} {
		if parts&item.part == 0 {
			continue
		}

		var uids []string

		if err = entity.UnscopedDb().Model(item.model).Select("COALESCE(MAX(id), 0)").Scan(item.maxID).Error; err != nil {
			return nil, err
		} else if err = entity.UnscopedDb().Model(item.model).Where("deleted_at IS NOT NULL").Pluck(item.col, &uids).Error; err != nil {
			return nil, err
		}

		for _, uid := range uids {
			s.deleted[uid] = true
		}
	}

	if parts&(PhotoPeople|PhotoOrphans) == 0 {
		return s, nil
	}

	var all, active []string

	if err = entity.UnscopedDb().Model(&entity.Subject{}).Pluck("subj_uid", &all).Error; err != nil {
		return nil, err
	} else if active, err = query.ActivePeopleUIDs(); err != nil {
		return nil, err
	}

	for _, uid := range all {
		s.people[uid] = false
	}

	for _, uid := range active {
		s.people[uid] = true
	}

	return s, nil
}

// before returns whether an item existed before the action, and whether it was deleted.
func (s *itemSnapshot) before(channel activity.Channel, uid string) (state itemState, err error) {
	// find reports whether the item with the UID has an ID up to the highest one before.
	find := func(model any, col string, maxID uint) bool {
		var id uint
		err = entity.UnscopedDb().Model(model).Select("id").Where(col+" = ?", uid).Limit(1).Scan(&id).Error

		return id <= maxID
	}

	switch channel {
	case activity.ChannelAlbum:
		state.exists, state.deleted = find(&entity.Album{}, "album_uid", s.albumID), s.deleted[uid]
	case activity.ChannelLabel:
		state.exists, state.deleted = find(&entity.Label{}, "label_uid", s.labelID), s.deleted[uid]
	default:
		active, exists := s.people[uid]
		state.exists, state.deleted = exists, !active
	}

	return state, err
}

// record records the items that were created, restored, or deleted while the pictures were changed. It accepts nil.
func (s *itemSnapshot) record(actor activity.Actor, code int, items []PhotoChange) {
	if s == nil {
		return
	}

	uids := changedItems(items)

	// Not limited to the people in the changed pictures.
	if s.parts&PhotoOrphans != 0 {
		if active, err := query.ActivePeopleUIDs(); err != nil {
			logItemError("people", err)
		} else {
			for uid, existed := range s.people {
				if existed {
					uids[uid] = activity.ChannelSubject
				}
			}

			for _, uid := range active {
				if s.people[uid] {
					delete(uids, uid)
				}
			}
		}
	}

	for _, uid := range slices.Sorted(maps.Keys(uids)) {
		before, err := s.before(uids[uid], uid)

		if err != nil {
			logItemError(uid, err)
			continue
		}

		t := newItemTracker(actor, uids[uid])
		after, failed := t.read(uid)
		before.form, before.name, before.fields = after.form, after.name, after.fields

		if failed {
			continue
		} else if before.active() != after.active() {
			t.compare(uid, before, after, code)
		}

		if t.channel == activity.ChannelSubject {
			s.people[uid] = after.active()
		} else {
			s.deleted[uid] = after.exists && after.deleted
		}
	}
}

// recordTargets is record for the targets of an entry.
func (s *itemSnapshot) recordTargets(actor activity.Actor, code int, targets []activity.Target) {
	items := make([]PhotoChange, len(targets))

	for i, target := range targets {
		items[i] = PhotoChange{PhotoUID: target.UID, Changes: target.Changes}
	}

	s.record(actor, code, items)
}

// changedItems returns the albums, labels, and people that were added to pictures or removed from them, with their channel.
func changedItems(items []PhotoChange) map[string]activity.Channel {
	uids := make(map[string]activity.Channel)

	add := func(channel activity.Channel, uid string) {
		if rnd.IsAlnum(uid) {
			uids[uid] = channel
		}
	}

	for _, item := range items {
		for name, channel := range map[string]activity.Channel{"Albums": activity.ChannelAlbum, "People": activity.ChannelSubject} {
			before, _ := item.Changes[name].Old.([]string)
			after, _ := item.Changes[name].New.([]string)

			for _, uid := range slices.Concat(before, after) {
				if !slices.Contains(before, uid) || !slices.Contains(after, uid) {
					add(channel, uid)
				}
			}
		}

		for _, value := range []any{item.Changes["Labels"].Old, item.Changes["Labels"].New, item.Changes["Faces"].Old, item.Changes["Faces"].New} {
			switch entries := value.(type) {
			case map[string]query.PhotoLabelState:
				for uid := range entries {
					add(activity.ChannelLabel, uid)
				}
			case map[string]query.PhotoFaceState:
				for _, face := range entries {
					add(activity.ChannelSubject, face.SubjUID)
				}
			}
		}
	}

	return uids
}
