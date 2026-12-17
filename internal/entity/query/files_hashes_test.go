package query

import (
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestCountFileHashes(t *testing.T) {
	count := CountFileHashes()

	t.Logf("FILE HASH COUNT: %d", count)

	assert.LessOrEqual(t, 30, count)
}

func TestFileHashMap(t *testing.T) {
	result, err := FileHashMap()

	if err != nil {
		t.Fatal(err)
	}

	t.Logf("%d FILE HASHES: %#v", len(result), result)

	if len(result) < 3 {
		t.Fatalf("at least 3 file hashes expected")
	}
}

func TestThumbHashMap(t *testing.T) {
	result, err := ThumbHashMap()

	if err != nil {
		t.Fatal(err)
	}

	t.Logf("THUMB HASHES: %#v", result)

	if len(result) < 1 {
		t.Fatalf("at least one thumb hashe expected")
	}
}

func TestFileHashInUse(t *testing.T) {
	// newHash returns a random SHA-1 hex hash that no fixture uses.
	newHash := func() string {
		b := make([]byte, 20)
		_, _ = rand.Read(b)
		return hex.EncodeToString(b)
	}
	// newFile creates a file row with the hash for a new photo and removes both when the test ends.
	newFile := func(t *testing.T, hash string) *entity.File {
		photo := entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID)}
		require.NoError(t, photo.Create())
		file := entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileName: "hash-in-use/" + rnd.Base36(8) + ".jpg", FileRoot: entity.RootSidecar, FileHash: hash}
		require.NoError(t, file.Create())
		t.Cleanup(func() { _, _ = photo.DeletePermanently() })
		return &file
	}
	// newLabel creates a label whose thumb column holds thumb and removes it when the test ends.
	newLabel := func(t *testing.T, thumb string) {
		label := entity.NewLabel("Hash In Use "+rnd.Base36(8), 0)
		require.NoError(t, label.Create())
		t.Cleanup(func() { _ = UnscopedDb().Delete(label).Error })
		require.NoError(t, UnscopedDb().Model(label).UpdateColumn("thumb", thumb).Error)
	}

	t.Run("Unused", func(t *testing.T) {
		assert.False(t, FileHashInUse(newHash()))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.False(t, FileHashInUse(""))
	})
	t.Run("FileRow", func(t *testing.T) {
		hash := newHash()
		newFile(t, hash)
		assert.True(t, FileHashInUse(hash))
	})
	t.Run("DeletedFileRow", func(t *testing.T) {
		hash := newHash()
		file := newFile(t, hash)
		require.NoError(t, UnscopedDb().Model(file).UpdateColumn("deleted_at", time.Now().UTC()).Error)
		assert.False(t, FileHashInUse(hash))
	})
	t.Run("Thumb", func(t *testing.T) {
		// A thumb column keeps thumbnails, not the cache files of a file, such as its ExifTool export.
		hash := newHash()
		newLabel(t, hash)
		assert.False(t, FileHashInUse(hash))
	})
}
