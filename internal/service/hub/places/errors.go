package places

import (
	"errors"
)

// ErrMissingQuery indicates that a place search query was empty.
var ErrMissingQuery = errors.New("missing query")

// ErrMissingCoordinates indicates that the latitude or longitude is missing or zero.
var ErrMissingCoordinates = errors.New("missing coordinates")

// ErrInvalidCoordinates indicates that the latitude or longitude is out of range.
var ErrInvalidCoordinates = errors.New("invalid coordinates")
