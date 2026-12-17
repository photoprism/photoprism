package form

import (
	"errors"
	"strings"
)

// Picture states a permanent delete can be limited to.
const (
	StateArchived = "archived"
	StateHidden   = "hidden"
	StateAny      = "any"
)

// DeleteSelection represents pictures selected for permanent deletion and the state they must be in.
type DeleteSelection struct {
	Selection
	State string `json:"state,omitempty" enums:"archived,hidden,any" example:"archived"` // Optional: "archived" (default if missing or empty), "hidden", or "any".
}

// DeleteState returns the state the selected pictures must be in, StateArchived by default, StateHidden or
// StateAny; it returns an error for an unknown state.
func (f DeleteSelection) DeleteState() (string, error) {
	switch s := strings.ToLower(strings.TrimSpace(f.State)); s {
	case "", StateArchived:
		return StateArchived, nil
	case StateHidden, StateAny:
		return s, nil
	default:
		return "", errors.New("unknown picture state")
	}
}
