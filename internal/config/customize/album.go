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
			Folder: sortby.AddedDesc,
			Moment: sortby.NewestAsc,
			State:  sortby.NewestDesc,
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

// Canonicalize writes each order that is set as a string with an explicit direction suffix,
// changing a value only if the canonical form differs and fits the album order column.
func (o *AlbumsOrder) Canonicalize() {
	for _, v := range []*string{&o.Album, &o.Folder, &o.Moment, &o.State, &o.Month} {
		if *v == "" {
			continue
		} else if order := sortby.Canonical(*v, false); order != *v && len(order) <= sortby.MaxLength {
			*v = order
		}
	}
}
