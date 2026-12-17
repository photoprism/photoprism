package search

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/internal/form"
)

func TestRequestErrorMessage(t *testing.T) {
	t.Run("FilterError", func(t *testing.T) {
		msg, ok := RequestErrorMessage(fmt.Errorf("labels: %w", form.ParseQueryString(&form.SearchLabels{Query: "unknown:x"})))
		assert.True(t, ok)
		assert.Equal(t, "unknown filter: unknown", msg)
	})
	t.Run("SearchErrors", func(t *testing.T) {
		for _, known := range requestErrors {
			msg, ok := RequestErrorMessage(known)
			assert.True(t, ok, known.Error())
			assert.Equal(t, known.Error(), msg)
			msg, ok = RequestErrorMessage(fmt.Errorf("database is locked: %w", known))
			assert.True(t, ok, known.Error())
			assert.Equal(t, known.Error(), msg)
		}
	})
	t.Run("Other", func(t *testing.T) {
		for _, err := range []error{nil, errors.New("database is locked"), form.ErrNoMatch} {
			msg, ok := RequestErrorMessage(err)
			assert.False(t, ok)
			assert.Empty(t, msg)
		}
	})
}
