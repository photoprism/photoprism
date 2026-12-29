package audit

import (
	"encoding/json"
	"time"

	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
)

// item is an entry in the form in which it is stored.
type item struct {
	event   entity.AuditEvent
	targets []entity.AuditEventTarget
	fields  [][]string // Names of the changed fields of each target.
	size    int
	stored  bool // The entry was written, which only commitBatch reads and sets.

	obsolete func(tx *gorm.DB) bool // Reports in the transaction that the entry must not be written, if set.
}

// newItem converts an entry about the log itself, which is not passed on to anyone else.
func newItem(e activity.Entry) *item {
	return eventItem(activity.NewEvent(e))
}

// eventItem converts an event. Its targets are copied, so that omitValues does not change those of the event.
func eventItem(e activity.Event) *item {
	it := &item{size: e.Size, event: entity.AuditEvent{
		EventTime:    e.Time.Truncate(time.Second),
		UserUID:      e.UserUID,
		OwnerUID:     e.OwnerUID,
		UserName:     e.UserName,
		UserRole:     e.UserRole,
		ClientUID:    e.ClientUID,
		ClientName:   e.ClientName,
		AuthProvider: e.AuthProvider,
		AuthMethod:   e.AuthMethod,
		SessionRef:   e.SessionRef,
		Source:       e.Source,
		Endpoint:     e.Endpoint,
		ClientIP:     e.ClientIP,
		RemoteAddr:   e.RemoteAddr,
		ForwardedFor: e.ForwardedFor,
		UserAgent:    e.UserAgent,
		Channel:      string(e.Channel),
		Action:       string(e.Action),
		Outcome:      e.Outcome,
		Status:       e.Status,
		Severity:     e.Severity,
		Path:         e.Path,
		Message:      e.Message,
		Data:         rawJSON(e.Data),
	}}

	if n := len(e.Targets); n > 0 {
		it.targets, it.fields = make([]entity.AuditEventTarget, n), make([][]string, n)
	}

	for i, t := range e.Targets {
		it.targets[i] = entity.AuditEventTarget{TargetUID: t.UID, Changes: rawJSON(t.Changes)}
		it.fields[i] = t.Fields
	}

	return it
}

// omitValues keeps only the names of the changed fields where this saves memory.
func (it *item) omitValues() {
	for i, t := range it.targets {
		if omitted := activity.OmittedChanges(it.fields[i]); len(omitted) < len(t.Changes) {
			it.targets[i].Changes = rawJSON(omitted)
			it.size -= len(t.Changes) - len(omitted)
		}
	}
}

// rawJSON returns the data of an entry or the changes of a target as they are stored, which is NULL if there are none.
func rawJSON(s string) json.RawMessage {
	if s == "" {
		return nil
	}

	return json.RawMessage(s)
}
