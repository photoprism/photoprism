package photoprism

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestPurge_Start checks that a purge visits every row when purged rows leave the result set between pages.
func TestPurge_Start(t *testing.T) {
	// The missing photos step covers the whole library, so the test runs against a database of its own.
	cfg := config.NewMinimalTestConfigWithDb("purge-start", t.TempDir())
	t.Cleanup(func() {
		_ = cfg.CloseDb()
		Config().RegisterDb()
	})
	dir := "purge-" + rnd.Base36(8)

	// Purge returns early if the originals folder of its config is empty.
	root := filepath.Join(cfg.OriginalsPath(), dir)
	require.NoError(t, os.MkdirAll(root, fs.ModeDir))
	require.NoError(t, os.WriteFile(filepath.Join(root, "keep.txt"), []byte("keep"), fs.ModeFile))

	orig := purgeBatchSize
	purgeBatchSize = 1
	t.Cleanup(func() { purgeBatchSize = orig })

	const n = 3
	photoUIDs := make([]string, n)

	for i := 0; i < n; i++ {
		name := fmt.Sprintf("%s/missing-%d.jpg", dir, i)
		photo := entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoTitle: "Purge Test", PhotoQuality: 3}
		require.NoError(t, photo.Create())
		photoUIDs[i] = photo.PhotoUID

		file := entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileName: name, FileRoot: entity.RootOriginals, FileHash: rnd.GenerateUID('h'), FileType: "jpg", FilePrimary: true}
		require.NoError(t, file.Create())

		require.NoError(t, entity.AddDuplicate(fmt.Sprintf("%s/duplicate-%d.jpg", dir, i), entity.RootOriginals, rnd.GenerateUID('d'), 100, 1))
	}

	// The fixture database has photos without files present too, which the missing photos step also deletes.
	before, err := query.MissingPhotos(1000, 0)
	require.NoError(t, err)

	purgedFiles, purgedPhotos, _, err := NewPurge(cfg, NewFiles()).Start(PurgeOptions{Path: dir})
	require.NoError(t, err)
	assert.Len(t, purgedPhotos, n+len(before))

	var missing, duplicates int64
	require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("file_root = ? AND file_name LIKE ? AND file_missing = TRUE AND deleted_at IS NOT NULL", entity.RootOriginals, dir+"/%").Count(&missing).Error)
	require.NoError(t, entity.UnscopedDb().Model(&entity.Duplicate{}).Where("file_root = ? AND file_name LIKE ?", entity.RootOriginals, dir+"/%").Count(&duplicates).Error)
	assert.Equal(t, int64(n), missing, "files flagged as missing")
	assert.Zero(t, duplicates, "duplicates left")
	assert.Len(t, purgedFiles, 2*n)

	for _, uid := range photoUIDs {
		assert.True(t, purgedPhotos[uid], uid)

		var photo entity.Photo
		require.NoError(t, entity.UnscopedDb().Where("photo_uid = ?", uid).First(&photo).Error)
		assert.True(t, photo.DeletedAt.Valid, uid)
	}
}
