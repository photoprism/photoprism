package query

import (
	"database/sql"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/schema"

	"github.com/photoprism/photoprism/internal/entity"
)

// setCropThumb sets the thumb column of the row with the UID and restores the previous value when the test ends.
func setCropThumb(t *testing.T, model any, uidColumn, uid, thumb string) {
	t.Helper()

	var prev sql.NullString
	require.NoError(t, UnscopedDb().Model(model).Where(uidColumn+" = ?", uid).Select("thumb").Row().Scan(&prev))
	require.NoError(t, UnscopedDb().Model(model).Where(uidColumn+" = ?", uid).UpdateColumn("thumb", thumb).Error)
	t.Cleanup(func() {
		_ = UnscopedDb().Model(model).Where(uidColumn+" = ?", uid).UpdateColumn("thumb", prev).Error
	})
}

func TestCropThumbExists(t *testing.T) {
	const (
		markerCrop  = "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818-016014058037"
		subjectCrop = "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818-0c80c8190190"
	)

	setCropThumb(t, &entity.Marker{}, "marker_uid", entity.MarkerFixtures.Get("1000003-1").MarkerUID, markerCrop)
	setCropThumb(t, &entity.Subject{}, "subj_uid", entity.SubjectFixtures.Get("john-doe").SubjUID, subjectCrop)

	t.Run("Marker", func(t *testing.T) {
		assert.True(t, CropThumbExists(markerCrop))
	})
	t.Run("Subject", func(t *testing.T) {
		assert.True(t, CropThumbExists(subjectCrop))
	})
	t.Run("Album", func(t *testing.T) {
		const albumCrop = "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818-0640640c80c8"
		assert.False(t, CropThumbExists(albumCrop))
		setCropThumb(t, &entity.Album{}, "album_uid", entity.AlbumFixtures.Get("christmas2030").AlbumUID, albumCrop)
		assert.True(t, CropThumbExists(albumCrop))
	})
	t.Run("Unknown", func(t *testing.T) {
		assert.False(t, CropThumbExists("2cad9168fa6acc5c5c2965ddf6ec465ca42fd818-016014058038"))
		assert.False(t, CropThumbExists("fffe9168fa6acc5c5c2965ddf6ec465ca42fd818-016014058037"))
		assert.False(t, CropThumbExists(""))
	})
	t.Run("Variants", func(t *testing.T) {
		assert.False(t, CropThumbExists(strings.ToUpper(markerCrop)))
		assert.False(t, CropThumbExists("2cad9168fa6acc5c5c2965ddf6ec465ca42fd818-016014058-37"))
		assert.False(t, CropThumbExists("2cad9168fa6acc5c5c2965ddf6ec465ca42fd818-016014058037-"))
	})
}

func TestThumbSources(t *testing.T) {
	tables := make([]string, len(ThumbSources))
	for i, src := range ThumbSources {
		tables[i] = src.TableName()
	}

	// Cache cleanup keeps the thumbnails of every listed table, so removing one is a behavior change.
	assert.Equal(t, []string{"markers", "subjects", "albums", "labels", "auth_users"}, tables)

	// Every source is looked up on each crop cache miss, so its thumb column must be indexed in the test database.
	for _, src := range ThumbSources {
		s, err := schema.Parse(src, &sync.Map{}, schema.NamingStrategy{})
		require.NoError(t, err)
		require.Equal(t, src.TableName(), s.Table)
		require.NotNil(t, s.LookUpField("thumb"), "%s.thumb", s.Table)

		var indexed string
		for _, idx := range s.ParseIndexes() {
			if len(idx.Fields) > 0 && idx.Fields[0].DBName == "thumb" {
				indexed = idx.Name
				break
			}
		}

		require.NotEmpty(t, indexed, "%s.thumb has no index", s.Table)
		assert.True(t, UnscopedDb().Migrator().HasIndex(src, indexed), "%s.%s", s.Table, indexed)
	}
}
