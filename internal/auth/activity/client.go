package activity

import (
	"maps"

	"github.com/photoprism/photoprism/pkg/log/status"
)

// NewClientEntry returns an entry about an app password, connected app, or client that was created, updated, or deleted,
// which the operation tells. The account it belongs to and the UIDs that are not empty become its targets.
func NewClientEntry(actor Actor, op Action, userUID string, data map[string]any, uids ...string) Entry {
	e := Entry{Actor: actor, OwnerUID: userUID, Channel: ChannelAccount, Action: ActionClient, Outcome: status.Succeeded, Data: map[string]any{"op": string(op)}}

	maps.Copy(e.Data, data)

	for _, uid := range append([]string{userUID}, uids...) {
		if uid != "" {
			e.Targets = append(e.Targets, Target{UID: uid})
		}
	}

	return e
}
