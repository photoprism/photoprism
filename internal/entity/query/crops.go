package query

import (
	"github.com/photoprism/photoprism/internal/entity"
)

// ThumbSource is an entity whose indexed thumb column holds a thumbnail file hash or a crop name.
type ThumbSource interface {
	TableName() string
}

// ThumbSources lists the entities with a thumb column: cache cleanup keeps the thumbnails of the hashes they hold,
// and the thumbnail API renders only the crops they name, so a new source is added here for both.
var ThumbSources = []ThumbSource{
	entity.Marker{},
	entity.Subject{},
	entity.Album{},
	entity.Label{},
	entity.User{},
}

// CropThumbExists reports whether any thumb source holds the exact crop name, including soft-deleted rows.
func CropThumbExists(name string) bool {
	if name == "" {
		return false
	}

	for _, src := range ThumbSources {
		var found []string

		if err := UnscopedDb().Table(src.TableName()).Where("thumb = ?", name).Limit(1).Pluck("thumb", &found).Error; err != nil {
			log.Errorf("crop: %s (find name in %s)", err, src.TableName())
		} else if len(found) > 0 {
			return true
		}
	}

	return false
}
