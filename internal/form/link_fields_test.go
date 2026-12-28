package form

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/internal/form/changes"
)

func TestLinkFields(t *testing.T) {
	c, err := changes.Compare(Link{ShareSlug: "a", LinkToken: "old-token"}, Link{ShareSlug: "a", LinkToken: "new-token", LinkExpires: 3600}, LinkFields)

	// Fails for a field that is not in the map.
	assert.NoError(t, err)
	assert.Equal(t, changes.Changes{"Token": {Secret: true}, "Expires": {Old: 0, New: 3600}}, c)
}
