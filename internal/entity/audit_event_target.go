package entity

import "encoding/json"

// AuditEventTarget represents an item affected by an AuditEvent, with its changed fields as JSON.
// The changes are bytes, as a native JSON type may store them in another form than they were signed in.
type AuditEventTarget struct {
	EventID   uint            `gorm:"primaryKey;autoIncrement:false;size:32;" json:"EventID" yaml:"EventID"`                        // ID of the AuditEvent.
	TargetUID string          `gorm:"type:bytes;size:42;primaryKey;autoIncrement:false;index;" json:"TargetUID" yaml:"TargetUID"`   // UID of the item, or its type and ID if it has none, e.g. camera/12.
	Changes   json.RawMessage `gorm:"type:bytes;size:16777215;serializer:bytes;" json:"Changes,omitempty" yaml:"Changes,omitempty"` // Changed fields with old and new values, or only a note for secrets and omitted values. Empty if none are recorded.
}

// AuditEventTargets represents the items affected by recorded actions.
type AuditEventTargets []AuditEventTarget

// TableName returns the entity table name.
func (AuditEventTarget) TableName() string {
	return "audit_events_targets"
}
