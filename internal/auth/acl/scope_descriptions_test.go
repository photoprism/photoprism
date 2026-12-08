package acl

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestScopeDescriptions(t *testing.T) {
	t.Run("WebInterfaceSections", func(t *testing.T) {
		assert.Equal(t, "Show the Media section in the web interface.", ScopeDescriptions[ResourceVideos.String()])
		assert.Equal(t, "Show the Favorites section and the controls to mark pictures as favorites.", ScopeDescriptions[ResourceFavorites.String()])
	})
	t.Run("Photos", func(t *testing.T) {
		assert.Equal(t, "Operate on pictures and videos, their metadata, and the favorite flag.", ScopeDescriptions[ResourcePhotos.String()])
	})
	t.Run("Places", func(t *testing.T) {
		assert.Equal(t, "Access the map and place search.", ScopeDescriptions[ResourcePlaces.String()])
	})
}
