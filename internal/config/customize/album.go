package customize

import (
	"github.com/photoprism/photoprism/internal/entity/sortby"
)

// AlbumsSettings represents album defaults and preferences.
type AlbumsSettings struct {
	Download DownloadSettings `json:"download" yaml:"Download"`
	Order    AlbumsOrder      `json:"order" yaml:"Order"`
}

// AlbumsOrder represents default album sort orders.
type AlbumsOrder struct {
	Album  string `json:"album" yaml:"Album,omitempty"`
	Folder string `json:"folder" yaml:"Folder,omitempty"`
	Moment string `json:"moment" yaml:"Moment,omitempty"`
	State  string `json:"state" yaml:"State,omitempty"`
	Month  string `json:"month" yaml:"Month,omitempty"`
}

// NewAlbumSettings creates album settings with defaults.
func NewAlbumSettings() AlbumsSettings {
	return AlbumsSettings{
		Order: AlbumsOrder{
			Album:  sortby.NewestAsc,
			Folder: sortby.Added,
			Moment: sortby.NewestAsc,
			State:  sortby.Newest,
			Month:  sortby.NewestAsc,
		},
		Download: DownloadSettings{
			Name:         DownloadNameShare,
			Disabled:     false,
			Originals:    true,
			MediaRaw:     false,
			MediaSidecar: false,
		},
	}
}
