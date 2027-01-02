package form

import "time"

// Invite represents an album invite form.
type Invite struct {
	Email     string     `json:"Email"`
	ExpiresAt *time.Time `json:"ExpiresAt,omitempty"`
}
