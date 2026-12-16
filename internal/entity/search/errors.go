package search

import (
	"errors"
	"fmt"

	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/i18n"
)

// Errors a search may return, translated where the message reaches a user.
var (
	ErrForbidden    = i18n.Error(i18n.ErrForbidden)
	ErrBadRequest   = i18n.Error(i18n.ErrBadRequest)
	ErrNotFound     = i18n.Error(i18n.ErrNotFound)
	ErrBadSortOrder = fmt.Errorf("invalid sort order")
	ErrBadFilter    = fmt.Errorf("invalid search filter")
	ErrInvalidId    = fmt.Errorf("invalid ID specified")
)

// requestErrors are the search errors that describe the request.
var requestErrors = []error{ErrForbidden, ErrBadRequest, ErrNotFound, ErrBadSortOrder, ErrBadFilter, ErrInvalidId}

// RequestErrorMessage returns the message of a search error that describes the request and may be shown to the caller:
// the filter parse error or the search error it wraps, without the rest of the error chain.
func RequestErrorMessage(err error) (message string, ok bool) {
	var filterErr *form.FilterError

	if err == nil {
		return "", false
	} else if errors.As(err, &filterErr) {
		return filterErr.Error(), true
	}

	for _, known := range requestErrors {
		if errors.Is(err, known) {
			return known.Error(), true
		}
	}

	return "", false
}
