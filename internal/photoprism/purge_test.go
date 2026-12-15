package photoprism

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

// testHash returns a random SHA-1 hex hash that no fixture uses.
func testHash() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// purgeTestPhoto holds a photo with a missing RAW original and the files it has outside the originals folder.
type purgeTestPhoto struct {
	photo                         *entity.Photo
	original, preview, yaml, json string
	thumb                         string
}

// newPurgeTestPhoto creates a photo whose RAW original is missing, with a JPEG preview in the sidecar folder,
// a YAML backup, the ExifTool cache JSON of the RAW file and a thumbnail of the preview.
func newPurgeTestPhoto(t *testing.T) purgeTestPhoto {
	t.Helper()
	c := Config()
	dir := "purge-" + rnd.Base36(8)
	rawHash, jpegHash := testHash(), testHash()

	photo := &entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoTitle: "Purge Photo Test", PhotoPath: dir, PhotoName: "raw", PhotoQuality: 3}
	require.NoError(t, photo.Create())
	t.Cleanup(func() { _, _ = photo.DeletePermanently() })
	raw := entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileName: dir + "/raw.cr2", FileRoot: entity.RootOriginals, FileHash: rawHash, FileType: "raw", FileMissing: true}
	require.NoError(t, raw.Create())
	jpeg := entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileName: dir + "/raw.cr2.jpg", FileRoot: entity.RootSidecar, FileHash: jpegHash, FileType: "jpg", FilePrimary: true}
	require.NoError(t, jpeg.Create())

	jsonName, err := ExifToolCacheName(rawHash)
	require.NoError(t, err)
	result := purgeTestPhoto{
		photo:    photo,
		original: filepath.Join(c.OriginalsPath(), dir, "raw.cr2"),
		preview:  filepath.Join(c.SidecarPath(), dir, "raw.cr2.jpg"),
		yaml:     filepath.Join(c.SidecarPath(), dir, "raw.yml"),
		json:     jsonName,
		thumb:    filepath.Join(c.ThumbCachePath(), jpegHash[:1], jpegHash[1:2], jpegHash[2:3], jpegHash+"_720x720_fit.jpg"),
	}
	for _, fileName := range []string{result.preview, result.yaml, result.json, result.thumb} {
		require.NoError(t, os.MkdirAll(filepath.Dir(fileName), fs.ModeDir))
		require.NoError(t, os.WriteFile(fileName, []byte("test"), fs.ModeFile))
		t.Cleanup(func() { _ = os.Remove(fileName) })
	}
	t.Cleanup(func() {
		_ = os.RemoveAll(filepath.Join(c.SidecarPath(), dir))
		_ = os.RemoveAll(filepath.Join(c.OriginalsPath(), dir))
	})
	return result
}

// remaining reports which of the files of a test photo exist, in the order preview, YAML, JSON, thumbnail.
func (p purgeTestPhoto) remaining() []bool {
	return []bool{fs.FileExists(p.preview), fs.FileExists(p.yaml), fs.FileExists(p.json), fs.FileExists(p.thumb)}
}

func TestPurge_purgePhoto(t *testing.T) {
	w := NewPurge(Config(), NewFiles())

	t.Run("Hard", func(t *testing.T) {
		p := newPurgeTestPhoto(t)
		files, err := w.purgePhoto(p.photo, true)
		require.NoError(t, err)
		assert.Len(t, files, 2)
		// The preview, the YAML backup and the ExifTool cache go; thumbnails stay for the cache cleanup.
		assert.Equal(t, []bool{false, false, false, true}, p.remaining())
		var count int64
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", p.photo.PhotoUID).Count(&count).Error)
		assert.Zero(t, count)
	})
	t.Run("SameAsCleanup", func(t *testing.T) {
		hard, soft := newPurgeTestPhoto(t), newPurgeTestPhoto(t)
		_, err := w.purgePhoto(hard.photo, true)
		require.NoError(t, err)
		_, err = w.purgePhoto(soft.photo, false)
		require.NoError(t, err)
		assert.Equal(t, []bool{true, true, true, true}, soft.remaining())
		// The cleanup step that removes photos without files, see CleanUp.Start.
		_, err = DeletePhoto(soft.photo, true, false)
		require.NoError(t, err)
		assert.Equal(t, soft.remaining(), hard.remaining())
	})
	t.Run("Cover", func(t *testing.T) {
		// A picture that is a manual label cover loses its ExifTool export; its thumbnails stay.
		p := newPurgeTestPhoto(t)
		hash := strings.TrimSuffix(filepath.Base(p.json), "_exiftool.json")
		label := entity.NewLabel("Purge Cover "+rnd.Base36(8), 0)
		require.NoError(t, label.Create())
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(label).Error })
		require.NoError(t, entity.UnscopedDb().Model(label).UpdateColumns(entity.Values{"thumb": hash, "thumb_src": entity.SrcManual}).Error)
		_, err := w.purgePhoto(p.photo, true)
		require.NoError(t, err)
		assert.Equal(t, []bool{false, false, false, true}, p.remaining())
	})
	t.Run("SharedExifToolCache", func(t *testing.T) {
		// The ExifTool export of a hash another file still has stays.
		p := newPurgeTestPhoto(t)
		hash := strings.TrimSuffix(filepath.Base(p.json), "_exiftool.json")
		other := entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID)}
		require.NoError(t, other.Create())
		t.Cleanup(func() { _, _ = other.DeletePermanently() })
		copyFile := entity.File{PhotoID: other.ID, PhotoUID: other.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileName: "purge-" + rnd.Base36(8) + "/copy.cr2", FileRoot: entity.RootOriginals, FileHash: hash, FileType: "raw"}
		require.NoError(t, copyFile.Create())
		_, err := w.purgePhoto(p.photo, true)
		require.NoError(t, err)
		assert.Equal(t, []bool{false, false, true, true}, p.remaining())
	})
	t.Run("OriginalExists", func(t *testing.T) {
		p := newPurgeTestPhoto(t)
		require.NoError(t, os.MkdirAll(filepath.Dir(p.original), fs.ModeDir))
		require.NoError(t, os.WriteFile(p.original, []byte("raw"), fs.ModeFile))
		_, err := w.purgePhoto(p.photo, true)
		require.NoError(t, err)
		assert.Equal(t, []bool{true, true, true, true}, p.remaining())
		assert.FileExists(t, p.original)
		var count int64
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", p.photo.PhotoUID).Count(&count).Error)
		assert.Zero(t, count)
	})
	t.Run("InvalidPhoto", func(t *testing.T) {
		files, err := w.purgePhoto(&entity.Photo{}, true)
		assert.Error(t, err)
		assert.Empty(t, files)
	})
}
