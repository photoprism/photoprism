package photoprism

import (
	"errors"
	"maps"
	"slices"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// PhotoChange names a changed picture, or one of its files, and what changed.
type PhotoChange struct {
	PhotoUID, FileUID string
	Changes           changes.Changes
}

// AlbumChanges returns the change of the albums that contain a picture, or nil if they are the same.
func AlbumChanges(before, after []string) changes.Changes {
	if slices.Equal(before, after) {
		return nil
	}

	return changes.Changes{"Albums": {Old: append([]string{}, before...), New: append([]string{}, after...)}}
}

// TracksPhotoChanges reports whether picture changes are used, so that callers can skip the comparison.
func TracksPhotoChanges() bool {
	return activity.Enabled()
}

// RecordPhotoChanges records the changes that one action of the actor made to pictures, which is activity.ActionPhoto,
// ActionFile, or ActionBatch, with the HTTP status of the response, if any. All places that change the metadata of pictures
// call it. Items without changes are left out, and a change to several pictures is always a batch.
func RecordPhotoChanges(actor activity.Actor, action activity.Action, code int, items []PhotoChange) {
	if !TracksPhotoChanges() {
		return
	}

	targets := make([]activity.Target, 0, len(items))
	pictures := make(map[string]bool, len(items))

	for _, item := range items {
		if len(item.Changes) == 0 {
			continue
		}

		pictures[item.PhotoUID] = true

		if item.FileUID != "" {
			targets = append(targets, activity.Target{UID: item.FileUID, Changes: item.Changes}, activity.Target{UID: item.PhotoUID})
		} else {
			targets = append(targets, activity.Target{UID: item.PhotoUID, Changes: item.Changes})
		}
	}

	if len(targets) == 0 {
		return
	}

	if action == activity.ActionPhoto && len(pictures) > 1 {
		action = activity.ActionBatch
	}

	e := photoEntry(actor, action, code)
	e.Targets = targets

	if action == activity.ActionBatch {
		e.Data = map[string]any{"count": len(pictures)}
	}

	activity.Record(AddFileNames(e))
}

// RecordPhotoReset records that a command has removed generated data from pictures, with their number instead of the values,
// or that it may have done so if there was an error counting them.
func RecordPhotoReset(actor activity.Actor, data map[string]any, countErr error) {
	e := photoEntry(actor, activity.ActionBatch, 0)
	e.Data = maps.Clone(data)
	e.Data["op"] = string(activity.ActionReset)

	if countErr != nil {
		e = activity.Undetermined(e)
	}

	activity.Record(e)
}

// photoEntry returns an entry about picture changes.
func photoEntry(actor activity.Actor, action activity.Action, code int) activity.Entry {
	return activity.Entry{Actor: actor, OwnerUID: actor.UserUID, Channel: activity.ChannelUpdate, Action: action, Outcome: status.Succeeded, Status: code}
}

// photoSet holds the state of pictures, limited to the parts that are compared.
type photoSet struct {
	uids  []string
	parts PhotoPart
	state photoStates
}

// PhotoTracker compares pictures before and after an action, so that what was saved is recorded even if the action fails.
// It is nil while recording is off.
type PhotoTracker struct {
	actor activity.Actor
	sets  []photoSet
	items *itemSnapshot
	names itemNames
	err   error
}

// TrackPhotos remembers the state of the pictures, limited to the parts that an action can change.
func TrackPhotos(actor activity.Actor, parts PhotoPart, uids ...string) *PhotoTracker {
	if len(uids) == 0 {
		return nil
	}

	return TrackFoundPhotos(actor, parts, func() ([]string, error) { return uids, nil })
}

// TrackFoundPhotos is TrackPhotos for the pictures that a function finds. If it fails, Record tells that the changes are
// unknown.
func TrackFoundPhotos(actor activity.Actor, parts PhotoPart, find func() ([]string, error)) *PhotoTracker {
	if !TracksPhotoChanges() {
		return nil
	}

	t := &PhotoTracker{actor: actor, names: make(itemNames)}

	if parts&PhotoItems != 0 {
		t.items, t.err = newItemSnapshot(parts)
	}

	t.Add(parts, find)

	return t
}

// Add remembers the state of further pictures that the action can change, which may be limited to other parts.
func (t *PhotoTracker) Add(parts PhotoPart, find func() ([]string, error)) {
	if t == nil {
		return
	}

	uids, err := find()
	set := photoSet{parts: parts, uids: slices.DeleteFunc(slices.Clone(uids), func(uid string) bool {
		return slices.ContainsFunc(t.sets, func(s photoSet) bool { return slices.Contains(s.uids, uid) })
	})}

	if err == nil {
		set.state, err = readPhotoStates(set.uids, parts)
	}

	// Before the action, as it can delete items such as a camera.
	t.names.readStates(set.state, parts)

	t.sets, t.err = append(t.sets, set), errors.Join(t.err, err)
}

// Discard tells that the action was refused, so that Record has nothing to compare.
func (t *PhotoTracker) Discard() {
	if t != nil {
		*t = PhotoTracker{actor: t.actor, names: t.names}
	}
}

// Record records what has changed since TrackPhotos or the previous call, with the HTTP status of the response, if any. If
// the pictures cannot be read, an entry with the outcome failed tells that the changes are unknown.
func (t *PhotoTracker) Record(action activity.Action, code int) {
	if t == nil {
		return
	}

	items, ok := t.compare(action, code)

	if !ok {
		return
	}

	t.items.record(t.actor, code, items)
	RecordPhotoChanges(t.actor, action, code, items)
}

// compare returns what has changed since TrackPhotos or the previous call. If the pictures cannot be read, it records an
// entry with the outcome failed and returns false.
func (t *PhotoTracker) compare(action activity.Action, code int) (items []PhotoChange, ok bool) {
	for i := range t.sets {
		if t.err != nil {
			break
		}

		before := t.sets[i].state

		if t.sets[i].state, t.err = readPhotoStates(t.sets[i].uids, t.sets[i].parts); t.err == nil {
			t.names.readStates(t.sets[i].state, t.sets[i].parts)

			for _, item := range t.sets[i].state.compare(before) {
				item.Changes = t.names.add(item.Changes)
				items = append(items, item)
			}
		}
	}

	if t.err == nil {
		return items, true
	}

	event.SystemError([]string{"audit", "read changed pictures", status.Error(t.err)})

	e := photoEntry(t.actor, action, code)

	for _, set := range t.sets {
		for _, uid := range set.uids {
			e.Targets = append(e.Targets, activity.Target{UID: uid})
		}
	}

	activity.Record(AddFileNames(activity.Undetermined(e)))

	return nil, false
}

// fileUIDs returns the sorted UIDs of the files that exist in one of the states.
func fileUIDs(states ...photoStates) []string {
	uids := make(map[string]bool)

	for _, s := range states {
		for uid := range s.files {
			uids[uid] = true
		}
	}

	return slices.Sorted(maps.Keys(uids))
}
