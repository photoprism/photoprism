package customize

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewAlbumSettings(t *testing.T) {
	s := NewAlbumSettings()
	assert.Equal(t, AlbumsOrder{Album: "newest-asc", Folder: "added", Moment: "newest-asc", State: "newest", Month: "newest-asc"}, s.Order)
}

func TestSettings_PropagateAlbumsOrder(t *testing.T) {
	s := NewDefaultSettings()
	s.Albums.Order.Album = "oldest"
	s.Albums.Order.State = "newest-desc"
	s.Propagate()
	assert.Equal(t, "oldest", s.Albums.Order.Album)
	assert.Equal(t, "newest-desc", s.Albums.Order.State)
}
