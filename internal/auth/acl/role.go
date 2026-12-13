package acl

import (
	"strings"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/txt"
)

// Role represents a user role.
type Role string

// String returns the type as string.
func (r Role) String() string {
	return string(r)
}

// Pretty returns the type in an easy-to-read format.
func (r Role) Pretty() string {
	if r == RoleNone || r == RoleAliasNone {
		return "None"
	}

	return txt.UpperFirst(string(r))
}

// LogId returns an identifier string for use in log messages.
func (r Role) LogId() string {
	return "role " + r.String()
}

// Equal checks if the type matches.
func (r Role) Equal(s string) bool {
	return strings.EqualFold(s, r.String())
}

// NotEqual checks if the type is different.
func (r Role) NotEqual(s string) bool {
	return !r.Equal(s)
}

// RequiresBasePath checks if the role confines an account to its base folder.
func (r Role) RequiresBasePath() bool {
	return r == RoleContributor
}

// Valid checks if the role is valid.
func (r Role) Valid(s string) bool {
	return UserRoles[s] != ""
}

// Invalid checks if the role is invalid.
func (r Role) Invalid(s string) bool {
	return !r.Valid(s)
}

// ParseRole returns the account role matching the specified string.
func ParseRole(s string) Role {
	s = clean.Role(s)

	switch s {
	case "", "0", "false", "nil", "null", "nan":
		return RoleNone
	default:
		return UserRoles[s]
	}
}
