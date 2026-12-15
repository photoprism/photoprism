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

func TestPurge_purgePhoto(t *testing.T) {
	cfg := config.NewMinimalTestConfig(t.TempDir())
	w := NewPurge(cfg, NewFiles())

	// purge creates a photo with a missing RAW file and its JPEG preview in the sidecar folder.
	purge := func(t *testing.T, hard bool) string {
		dir := "purge-" + rnd.Base36(8)
		preview := filepath.Join(cfg.SidecarPath(), dir, "raw.cr2.jpg")
		require.NoError(t, os.MkdirAll(filepath.Dir(preview), fs.ModeDir))
		require.NoError(t, os.WriteFile(preview, []byte("preview"), fs.ModeFile))

		photo := entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoTitle: "Purge Photo Test", PhotoQuality: 3}
		require.NoError(t, photo.Create())
		raw := entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileName: dir + "/raw.cr2", FileRoot: entity.RootOriginals, FileHash: rnd.GenerateUID('h'), FileType: "raw", FileMissing: true}
		require.NoError(t, raw.Create())
		jpeg := entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileName: dir + "/raw.cr2.jpg", FileRoot: entity.RootSidecar, FileHash: rnd.GenerateUID('h'), FileType: "jpg", FilePrimary: true}
		require.NoError(t, jpeg.Create())
		t.Cleanup(func() { _, _ = photo.DeletePermanently() })

		files, err := w.purgePhoto(&photo, hard)
		require.NoError(t, err)
		assert.Len(t, files, 2)
		return preview
	}

	t.Run("Hard", func(t *testing.T) {
		assert.NoFileExists(t, purge(t, true))
	})
	t.Run("Soft", func(t *testing.T) {
		assert.FileExists(t, purge(t, false))
	})
	t.Run("InvalidPhoto", func(t *testing.T) {
		files, err := w.purgePhoto(&entity.Photo{}, true)
		assert.Error(t, err)
		assert.Empty(t, files)
	})
}

func TestPurge_purgeSidecarFiles(t *testing.T) {
	cfg := config.NewMinimalTestConfig(t.TempDir())
	w := NewPurge(cfg, NewFiles())
	dir := "purge-" + rnd.Base36(8)
	sidecarDir := filepath.Join(cfg.SidecarPath(), dir)
	require.NoError(t, os.MkdirAll(sidecarDir, fs.ModeDir))

	write := func(name string) string {
		fileName := filepath.Join(sidecarDir, name)
		require.NoError(t, os.WriteFile(fileName, []byte(name), fs.ModeFile))
		return fileName
	}
	sidecar := func(name string) entity.File {
		return entity.File{FileName: dir + "/" + name, FileRoot: entity.RootSidecar}
	}

	t.Run("Success", func(t *testing.T) {
		preview, other := write("a.cr2.jpg"), write("a.heic.jpg")
		files := entity.Files{{FileName: dir + "/a.cr2", FileRoot: entity.RootOriginals}, sidecar("a.cr2.jpg")}
		assert.Equal(t, 1, w.purgeSidecarFiles(files))
		assert.NoFileExists(t, preview)
		assert.FileExists(t, other)
	})
	t.Run("OriginalExists", func(t *testing.T) {
		preview := write("b.cr2.jpg")
		originalDir := filepath.Join(cfg.OriginalsPath(), dir)
		require.NoError(t, os.MkdirAll(originalDir, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(originalDir, "b.cr2"), []byte("raw"), fs.ModeFile))
		files := entity.Files{{FileName: dir + "/b.cr2", FileRoot: entity.RootOriginals}, sidecar("b.cr2.jpg")}
		assert.Zero(t, w.purgeSidecarFiles(files))
		assert.FileExists(t, preview)
	})
	t.Run("OutsideSidecarFolder", func(t *testing.T) {
		outside := filepath.Join(filepath.Dir(cfg.SidecarPath()), dir+".jpg")
		require.NoError(t, os.WriteFile(outside, []byte("outside"), fs.ModeFile))
		files := entity.Files{{FileName: "../" + dir + ".jpg", FileRoot: entity.RootSidecar}, {FileName: "", FileRoot: entity.RootSidecar}}
		assert.Zero(t, w.purgeSidecarFiles(files))
		assert.FileExists(t, outside)
	})
	t.Run("Symlink", func(t *testing.T) {
		target := write("c.target.jpg")
		require.NoError(t, os.Symlink(target, filepath.Join(sidecarDir, "c.cr2.jpg")))
		assert.Zero(t, w.purgeSidecarFiles(entity.Files{sidecar("c.cr2.jpg")}))
		assert.FileExists(t, target)
	})
	t.Run("SidecarPathIsOriginals", func(t *testing.T) {
		shared := config.NewMinimalTestConfig(t.TempDir())
		shared.Options().SidecarPath = shared.OriginalsPath()
		original := filepath.Join(shared.OriginalsPath(), "d.cr2.jpg")
		require.NoError(t, os.MkdirAll(shared.OriginalsPath(), fs.ModeDir))
		require.NoError(t, os.WriteFile(original, []byte("original"), fs.ModeFile))
		files := entity.Files{{FileName: "d.cr2.jpg", FileRoot: entity.RootSidecar}}
		assert.Zero(t, NewPurge(shared, NewFiles()).purgeSidecarFiles(files))
		assert.FileExists(t, original)
	})
}
