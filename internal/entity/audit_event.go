package entity

import (
	"time"

	"github.com/photoprism/photoprism/pkg/log/level"
)

// AuditEvent represents a recorded action, such as an upload, a download, a change, or a sign-in.
// The ID is assigned from AuditEventHead, and the names are those at the time of the event.
type AuditEvent struct {
	ID           uint           `gorm:"primaryKey;autoIncrement:false;size:32;" json:"ID" yaml:"ID"`
	EventTime    time.Time      `gorm:"index;index:idx_audit_events_user_time,priority:2;index:idx_audit_events_client_time,priority:2;" json:"Time" yaml:"Time"`
	UserUID      string         `gorm:"type:bytes;size:42;index:idx_audit_events_user_time,priority:1;" json:"UserUID,omitempty" yaml:"UserUID,omitempty"`
	OwnerUID     string         `gorm:"type:bytes;size:42;index;" json:"OwnerUID,omitempty" yaml:"OwnerUID,omitempty"`
	UserName     string         `gorm:"size:200;" json:"UserName,omitempty" yaml:"UserName,omitempty"`
	UserRole     string         `gorm:"size:64;" json:"UserRole,omitempty" yaml:"UserRole,omitempty"`
	ClientUID    string         `gorm:"type:bytes;size:42;index:idx_audit_events_client_time,priority:1;" json:"ClientUID,omitempty" yaml:"ClientUID,omitempty"`
	ClientName   string         `gorm:"size:200;" json:"ClientName,omitempty" yaml:"ClientName,omitempty"`
	AuthProvider string         `gorm:"type:bytes;size:128;" json:"AuthProvider,omitempty" yaml:"AuthProvider,omitempty"`
	AuthMethod   string         `gorm:"type:bytes;size:128;" json:"AuthMethod,omitempty" yaml:"AuthMethod,omitempty"`
	SessionRef   string         `gorm:"type:bytes;size:16;" json:"SessionRef,omitempty" yaml:"SessionRef,omitempty"`
	Source       string         `gorm:"type:bytes;size:16;" json:"Source,omitempty" yaml:"Source,omitempty"`
	Endpoint     string         `gorm:"type:bytes;size:255;" json:"Endpoint,omitempty" yaml:"Endpoint,omitempty"`
	ClientIP     string         `gorm:"column:client_ip;size:64;index;" json:"ClientIP,omitempty" yaml:"ClientIP,omitempty"`
	RemoteAddr   string         `gorm:"size:64;" json:"RemoteAddr,omitempty" yaml:"RemoteAddr,omitempty"`
	ForwardedFor string         `gorm:"size:255;" json:"ForwardedFor,omitempty" yaml:"ForwardedFor,omitempty"`
	UserAgent    string         `gorm:"size:512;" json:"UserAgent,omitempty" yaml:"UserAgent,omitempty"`
	Channel      string         `gorm:"type:bytes;size:32;index;" json:"Channel" yaml:"Channel"`
	Action       string         `gorm:"type:bytes;size:32;" json:"Action" yaml:"Action"`
	Outcome      string         `gorm:"type:bytes;size:32;" json:"Outcome,omitempty" yaml:"Outcome,omitempty"`
	Status       int            `gorm:"type:int;size:16;" json:"Status,omitempty" yaml:"Status,omitempty"`
	Severity     level.Severity `json:"Severity" yaml:"Severity"`
	Path         string         `gorm:"type:bytes;size:1024;" json:"Path,omitempty" yaml:"Path,omitempty"`
	Message      string         `gorm:"type:bytes;size:2048;" json:"Message,omitempty" yaml:"Message,omitempty"`
	Data         string         `gorm:"type:bytes;size:4096;" json:"-" yaml:"-"`
	PrevHash     string         `gorm:"type:bytes;size:64;" json:"-" yaml:"-"`
	RowHash      string         `gorm:"type:bytes;size:64;" json:"-" yaml:"-"`
	KeyID        string         `gorm:"type:bytes;size:16;" json:"-" yaml:"-"`
}

// AuditEvents represents a list of recorded actions.
type AuditEvents []AuditEvent

// TableName returns the entity table name.
func (AuditEvent) TableName() string {
	return "audit_events"
}
