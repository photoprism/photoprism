package customize

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNewAlbumSettings(t *testing.T) {
	s := NewAlbumSettings()
	assert.Equal(t, AlbumsOrder{Album: "newest-asc", Folder: "added-desc", Moment: "newest-asc", State: "newest-desc", Month: "newest-asc"}, s.Order)
}

func TestAlbumsOrder_Canonicalize(t *testing.T) {
	o := AlbumsOrder{Album: "oldest", Folder: "name", Moment: "", State: "newest-asc", Month: "Added"}
	o.Canonicalize()
	assert.Equal(t, AlbumsOrder{Album: "newest-asc", Folder: "name-asc", Moment: "", State: "newest-asc", Month: "added-desc"}, o)
	t.Run("TooLong", func(t *testing.T) {
		long := AlbumsOrder{Album: "abcdefghijklmnopqrstuvwxyz012345"}
		long.Canonicalize()
		assert.Equal(t, "abcdefghijklmnopqrstuvwxyz012345", long.Album)
	})
}

func TestSettings_PropagateAlbumsOrder(t *testing.T) {
	s := NewDefaultSettings()
	s.Albums.Order.Album = "oldest"
	s.Propagate()
	assert.Equal(t, "newest-asc", s.Albums.Order.Album)
}
