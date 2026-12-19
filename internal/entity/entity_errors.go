package entity

import "fmt"

var (
	// ErrInvalidName is returned when a name fails validation.
	ErrInvalidName = fmt.Errorf("invalid name")

	// ErrInvalidValue marks a submitted value that failed validation, so a handler can answer with a
	// client error rather than reporting a server fault. Wrap it, keeping the message that names the
	// value: fmt.Errorf("%w: birthday must not be in the future", ErrInvalidValue).
	ErrInvalidValue = fmt.Errorf("invalid value")

	// ErrInvalidUserUID is returned when settings or details are written without a valid user UID.
	ErrInvalidUserUID = fmt.Errorf("invalid user uid")

	// ErrLabelExists is returned when a label cannot be renamed because another label has the same name.
	ErrLabelExists = fmt.Errorf("label already exists")

	// ErrInUse is returned when a record cannot be deleted because other records still reference it.
	ErrInUse = fmt.Errorf("in use")

	// ErrSessionNotFound is returned when a session does not exist in the database.
	ErrSessionNotFound = fmt.Errorf("session not found")

	// ErrSessionIdInvalid is returned when a session id has an invalid format.
	ErrSessionIdInvalid = fmt.Errorf("invalid session id")

	// ErrSessionExpired is returned when a session has expired.
	ErrSessionExpired = fmt.Errorf("session expired")
)
