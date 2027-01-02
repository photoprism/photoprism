package form

import "time"

// Share represents an album share form.
type Share struct {
	UserUID   string     `json:"UserUID"`
	Perm      *uint      `json:"Perm,omitempty"`
	ExpiresAt *time.Time `json:"ExpiresAt,omitempty"`
}
