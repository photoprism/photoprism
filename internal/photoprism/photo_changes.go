package photoprism

import (
	"github.com/photoprism/photoprism/internal/auth/activity"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// PhotoChange names a changed picture, or one of its files, and what changed.
type PhotoChange struct {
	PhotoUID, FileUID string
	Changes           changes.Changes
}

// TracksPhotoChanges reports whether picture changes are used, so that callers can skip the comparison.
func TracksPhotoChanges() bool {
	return activity.Enabled()
}

// RecordPhotoChanges records the changes that one action of the actor made to pictures, which is activity.ActionPhoto,
// ActionFile, or ActionBatch. Items without changes are left out.
func RecordPhotoChanges(actor activity.Actor, action activity.Action, items []PhotoChange) {
	if !TracksPhotoChanges() {
		return
	}

	targets := make([]activity.Target, 0, len(items))

	for _, item := range items {
		switch {
		case len(item.Changes) == 0:
		case item.FileUID != "":
			targets = append(targets, activity.Target{UID: item.FileUID, Changes: item.Changes}, activity.Target{UID: item.PhotoUID})
		default:
			targets = append(targets, activity.Target{UID: item.PhotoUID, Changes: item.Changes})
		}
	}

	if len(targets) == 0 {
		return
	}

	e := activity.Entry{Actor: actor, OwnerUID: actor.UserUID, Channel: activity.ChannelUpdate, Action: action, Outcome: status.Succeeded, Targets: targets}

	if action == activity.ActionBatch {
		e.Data = map[string]any{"count": len(targets)}
	}

	activity.Record(e)
}
