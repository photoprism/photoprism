package crop

import (
	"path/filepath"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

// logName returns the base name of a thumbnail or crop file for log messages, with its file hash masked.
func logName(fileName string) string {
	return clean.Log(clean.MaskHashes(filepath.Base(fileName)))
}

// Name represents a crop size name.
type Name string

// Jpeg returns the crop name with a jpeg file extension suffix as string.
func (n Name) Jpeg() string {
	return string(n) + fs.ExtJpeg
}

// Names of standard crop sizes.
const (
	Tile50  Name = "tile_50"
	Tile100 Name = "tile_100"
	Tile160 Name = "tile_160"
	Tile224 Name = "tile_224"
	Tile320 Name = "tile_320"
	Tile500 Name = "tile_500"
)
