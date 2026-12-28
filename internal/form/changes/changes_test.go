package changes

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestChanges_Fields(t *testing.T) {
	t.Run("Sorted", func(t *testing.T) {
		c := Changes{"Title": {Old: "a", New: "b"}, "Lat": {Old: 0.0, New: 53.5}, "Password": {Secret: true}}

		assert.Equal(t, []string{"Lat", "Password", "Title"}, c.Fields())
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Empty(t, Changes(nil).Fields())
	})
}
