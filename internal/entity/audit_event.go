package entity

import (
	"encoding/json"
	"time"

	"github.com/photoprism/photoprism/pkg/log/level"
)

// AuditEvent represents a recorded action, such as an upload, a download, a change, or a sign-in.
// The ID is assigned from AuditEventHead, and the names are those at the time of the event.
// Data is bytes, as a native JSON type may store it in another form than it was signed in.
type AuditEvent struct {
	ID           uint            `gorm:"primaryKey;autoIncrement:false;size:32;" json:"ID" yaml:"ID"`                                                              // Has no gaps in a complete log.
	EventTime    time.Time       `gorm:"index;index:idx_audit_events_user_time,priority:2;index:idx_audit_events_client_time,priority:2;" json:"Time" yaml:"Time"` // UTC, in seconds.
	UserUID      string          `gorm:"type:bytes;size:42;index:idx_audit_events_user_time,priority:1;" json:"UserUID,omitempty" yaml:"UserUID,omitempty"`        // Account that acted, or whose sign-in was refused. Empty if there is none, e.g. for visitors and commands.
	OwnerUID     string          `gorm:"type:bytes;size:42;index;" json:"OwnerUID,omitempty" yaml:"OwnerUID,omitempty"`                                            // Owner of a share link, changed account, or otherwise the account that acted.
	UserName     string          `gorm:"size:200;" json:"UserName,omitempty" yaml:"UserName,omitempty"`                                                            // Username at the time of the event.
	UserRole     string          `gorm:"size:64;" json:"UserRole,omitempty" yaml:"UserRole,omitempty"`                                                             // Role at the time of the event.
	ClientUID    string          `gorm:"type:bytes;size:42;index:idx_audit_events_client_time,priority:1;" json:"ClientUID,omitempty" yaml:"ClientUID,omitempty"`  // OAuth client, if any. An app password has only a name.
	ClientName   string          `gorm:"size:200;index;" json:"ClientName,omitempty" yaml:"ClientName,omitempty"`                                                  // OAuth client or app password at the time of the event.
	AuthProvider string          `gorm:"type:bytes;size:128;" json:"AuthProvider,omitempty" yaml:"AuthProvider,omitempty"`                                         // E.g. local, oidc, or ldap.
	AuthMethod   string          `gorm:"type:bytes;size:128;" json:"AuthMethod,omitempty" yaml:"AuthMethod,omitempty"`                                             // E.g. 2fa.
	SessionRef   string          `gorm:"type:bytes;size:16;" json:"SessionRef,omitempty" yaml:"SessionRef,omitempty"`                                              // Reference ID of the session, never its ID or token.
	Source       string          `gorm:"type:bytes;size:16;" json:"Source,omitempty" yaml:"Source,omitempty"`                                                      // Kind of access, e.g. web, app, webdav, share, or cli.
	Endpoint     string          `gorm:"type:bytes;size:255;" json:"Endpoint,omitempty" yaml:"Endpoint,omitempty"`                                                 // HTTP method and route pattern, never the request URL.
	ClientIP     string          `gorm:"column:client_ip;size:64;index;" json:"ClientIP,omitempty" yaml:"ClientIP,omitempty"`                                      // Client address as determined with the trusted proxies.
	RemoteAddr   string          `gorm:"size:64;" json:"RemoteAddr,omitempty" yaml:"RemoteAddr,omitempty"`                                                         // Address of the direct peer, which is the proxy if there is one.
	ForwardedFor string          `gorm:"size:255;" json:"ForwardedFor,omitempty" yaml:"ForwardedFor,omitempty"`                                                    // X-Forwarded-For header of a peer that is not a trusted proxy, must not be relied on.
	UserAgent    string          `gorm:"size:512;" json:"UserAgent,omitempty" yaml:"UserAgent,omitempty"`                                                          // Browser or app.
	Channel      string          `gorm:"type:bytes;size:32;index:idx_audit_events_channel_action,priority:1;" json:"Channel" yaml:"Channel"`                       // Group of the action, e.g. download or account.
	Action       string          `gorm:"type:bytes;size:32;index:idx_audit_events_channel_action,priority:2;" json:"Action" yaml:"Action"`                         // What was done, e.g. original or role.
	Outcome      string          `gorm:"type:bytes;size:32;" json:"Outcome,omitempty" yaml:"Outcome,omitempty"`                                                    // Token such as succeeded, granted, denied, failed, or canceled.
	Status       int             `gorm:"type:int;size:16;" json:"Status,omitempty" yaml:"Status,omitempty"`                                                        // HTTP status of the response, 0 if there is none or it was not known.
	Severity     level.Severity  `json:"Severity" yaml:"Severity"`                                                                                                 // Info unless the event reports a problem.
	Path         string          `gorm:"type:bytes;size:1024;" json:"Path,omitempty" yaml:"Path,omitempty"`                                                        // File, folder, or deleted picture, relative to its root folder.
	Message      string          `gorm:"type:bytes;size:2048;" json:"Message,omitempty" yaml:"Message,omitempty"`                                                  // Reason or error for display, never parsed.
	Data         json.RawMessage `gorm:"type:bytes;size:4096;serializer:bytes;" json:"-" yaml:"-"`                                                                 // Further details as a JSON object, e.g. names, counts, and sizes.
	PrevHash     string          `gorm:"type:bytes;size:64;" json:"-" yaml:"-"`                                                                                    // RowHash of the event before.
	RowHash      string          `gorm:"type:bytes;size:64;" json:"-" yaml:"-"`                                                                                    // Signature of all other columns and the targets.
	KeyID        string          `gorm:"type:bytes;size:16;" json:"-" yaml:"-"`                                                                                    // Fingerprint of the signing key.
}

// AuditEvents represents a list of recorded actions.
type AuditEvents []AuditEvent

// TableName returns the entity table name.
func (AuditEvent) TableName() string {
	return "audit_events"
}
