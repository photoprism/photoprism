package auto

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/fs"
)

// TestImport_FolderLists checks that an automatic import that imported files removes the cached folder lists
// of the originals, so they show the folders the files were imported to.
func TestImport_FolderLists(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	conf := config.TestConfig()
	get.SetConfig(conf)
	options := *conf.Options()
	t.Cleanup(func() { *conf.Options() = options })
	conf.Options().ImportPath = t.TempDir()
	conf.Options().OriginalsPath = t.TempDir()
	conf.Options().SidecarPath = t.TempDir()

	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 97, 61))
	img.Pix[0] = 211
	require.NoError(t, jpeg.Encode(&buf, img, nil))
	filename := filepath.Join(conf.ImportPath(), "auto.jpg")
	require.NoError(t, os.WriteFile(filename, buf.Bytes(), fs.ModeFile))
	hash := fs.Hash(filename)
	t.Cleanup(func() {
		file, err := entity.FirstFileByHash(hash)
		if err != nil {
			return
		}
		entity.UnscopedDb().Unscoped().Delete(&entity.File{}, "photo_id = ?", file.PhotoID)
		entity.UnscopedDb().Unscoped().Delete(&entity.Details{}, "photo_id = ?", file.PhotoID)
		entity.UnscopedDb().Unscoped().Delete(&entity.Photo{}, "id = ?", file.PhotoID)
	})

	cache := get.FolderCache()
	keys := []string{
		get.FolderCacheKey(entity.RootOriginals, "", true, false, false),
		get.FolderCacheKey(entity.RootOriginals, "", true, false, true),
	}
	for _, key := range keys {
		cache.SetDefault(key, true)
	}
	t.Cleanup(func() {
		for _, key := range keys {
			cache.Delete(key)
		}
	})

	log := activitytest.Start(t)
	require.NoError(t, Import())

	imported, err := entity.FirstFileByHash(hash)
	require.NoError(t, err)
	e := log.One(activity.ChannelUpload, activity.ActionImport)
	assert.Equal(t, []any{"worker", 1.0}, []any{e.Source, e.Values["count"]})
	assert.Contains(t, e.Targets, imported.PhotoUID)

	for _, key := range keys {
		_, found := cache.Get(key)
		assert.False(t, found, key)
	}
}

func TestImportOptions(t *testing.T) {
	t.Run("Copy", func(t *testing.T) {
		want := photoprism.ImportOptionsCopy("/import", "dest")
		want.Action = photoprism.ActionAutoImport
		assert.Equal(t, want, importOptions("/import", "dest", false))
	})
	t.Run("Move", func(t *testing.T) {
		want := photoprism.ImportOptionsMove("/import", "dest")
		want.Action = photoprism.ActionAutoImport
		assert.Equal(t, want, importOptions("/import", "dest", true))
	})
}
