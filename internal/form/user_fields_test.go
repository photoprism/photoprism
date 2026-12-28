package form

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/internal/form/changes"
)

func TestUserFields(t *testing.T) {
	c, err := changes.Compare(User{}, User{UserRole: "admin", Password: "secret", UserDetails: &UserDetails{UserPhone: "123"}}, UserFields)

	// Fails for a field that is not in the map.
	assert.NoError(t, err)
	assert.Equal(t, changes.Changes{"Role": {Old: "", New: "admin"}, "Details": {Secret: true}}, c)
}
