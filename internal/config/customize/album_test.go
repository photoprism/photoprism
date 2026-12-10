package customize

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewAlbumSettings(t *testing.T) {
	s := NewAlbumSettings()
	assert.Equal(t, AlbumsOrder{Album: "newest-desc", Folder: "added", Moment: "newest-desc", State: "newest", Month: "newest-desc"}, s.Order)
}

func TestSettings_PropagateAlbumsOrder(t *testing.T) {
	s := NewDefaultSettings()
	s.Albums.Order.Album = "oldest"
	s.Albums.Order.State = "newest-asc"
	s.Propagate()
	assert.Equal(t, "oldest", s.Albums.Order.Album)
	assert.Equal(t, "newest-asc", s.Albums.Order.State)
}
