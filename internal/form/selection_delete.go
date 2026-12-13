package form

import (
	"errors"
	"strings"
)

// Picture states a permanent delete can be limited to.
const (
	StateArchived = "archived"
	StateHidden   = "hidden"
)

// DeleteSelection represents pictures selected for permanent deletion and the state they must be in.
type DeleteSelection struct {
	Selection
	State string `json:"state,omitempty" enums:"archived,hidden" example:"archived"` // Optional: "archived" (default if missing or empty) or "hidden".
}

// Hidden reports whether the selection is limited to hidden pictures rather than archived ones, which is the
// default; it returns an error for an unknown state.
func (f DeleteSelection) Hidden() (bool, error) {
	switch strings.ToLower(strings.TrimSpace(f.State)) {
	case "", StateArchived:
		return false, nil
	case StateHidden:
		return true, nil
	default:
		return false, errors.New("unknown picture state")
	}
}
