package fs

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInStorageFolder(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "a", "storage", "cache", "thumbnails"), ModeDir))
	require.NoError(t, os.WriteFile(filepath.Join(root, "a", "storage", PPStorageFilename), []byte("1"), ModeFile))
	require.NoError(t, os.MkdirAll(filepath.Join(root, PPHiddenPathname, "storage", "cache"), ModeDir))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "2024", "photos"), ModeDir))
	require.NoError(t, os.WriteFile(filepath.Join(root, "2024", "photos", "IMG_1.jpg"), []byte("x"), ModeFile))
	require.NoError(t, os.Symlink(filepath.Join(root, "a", "storage"), filepath.Join(root, "link")))

	t.Run("Folder", func(t *testing.T) {
		assert.True(t, InStorageFolder(root, "a/storage"))
	})
	t.Run("Below", func(t *testing.T) {
		assert.True(t, InStorageFolder(root, "a/storage/cache/thumbnails"))
		assert.True(t, InStorageFolder(root, "/a/storage/cache/"))
		assert.True(t, InStorageFolder(root, "a/storage/index.db"))
		assert.True(t, InStorageFolder(root, "a/storage/missing/file.jpg"))
	})
	t.Run("Fallback", func(t *testing.T) {
		assert.True(t, InStorageFolder(root, ".photoprism"))
		assert.True(t, InStorageFolder(root, ".photoprism/storage/cache"))
		assert.True(t, InStorageFolder(root, "2024/.PhotoPrism/IMG_1.json"))
	})
	t.Run("Symlink", func(t *testing.T) {
		assert.True(t, InStorageFolder(root, "link/cache"))
	})
	t.Run("Outside", func(t *testing.T) {
		assert.False(t, InStorageFolder(root, "a"))
		assert.False(t, InStorageFolder(root, "2024/photos"))
		assert.False(t, InStorageFolder(root, "2024/photos/IMG_1.jpg"))
		assert.False(t, InStorageFolder(root, "2024/.hidden/x.jpg"))
		assert.False(t, InStorageFolder(root, "missing/folder"))
	})
	t.Run("Root", func(t *testing.T) {
		assert.False(t, InStorageFolder(root, ""))
		assert.False(t, InStorageFolder(root, "."))
		assert.False(t, InStorageFolder(root, "/"))
		assert.False(t, InStorageFolder(filepath.Join(root, "a", "storage"), "cache"))
	})
}

func TestIsStorageFolder(t *testing.T) {
	dir := t.TempDir()
	assert.False(t, IsStorageFolder(dir))
	require.NoError(t, os.WriteFile(filepath.Join(dir, PPStorageFilename), []byte("1"), ModeFile))
	assert.True(t, IsStorageFolder(dir))
	assert.False(t, IsStorageFolder(filepath.Join(dir, PPStorageFilename)))
	assert.False(t, IsStorageFolder(""))
}

func TestStorageFolders(t *testing.T) {
	t.Run("Remembers", func(t *testing.T) {
		root := t.TempDir()
		storage := filepath.Join(root, "storage")
		require.NoError(t, os.MkdirAll(filepath.Join(storage, "cache"), ModeDir))
		folders := &StorageFolders{}
		assert.False(t, folders.In(root, "storage/cache"))
		// The result for each folder is kept for the lifetime of the memo.
		require.NoError(t, os.WriteFile(filepath.Join(storage, PPStorageFilename), []byte("1"), ModeFile))
		assert.False(t, folders.Holds(storage))
		assert.False(t, folders.In(root, "storage/cache"))
		assert.True(t, (&StorageFolders{}).In(root, "storage/cache"))
		assert.True(t, InStorageFolder(root, "storage/cache"))
	})
	t.Run("Limit", func(t *testing.T) {
		// The names kept, folders and files together, are bounded by their total length.
		folders := &StorageFolders{}
		long := strings.Repeat("x", 4000)
		for i := 0; i < 600; i++ {
			folders.File(filepath.Join("/", long, "f"+strconv.Itoa(i)))
		}
		assert.Less(t, len(folders.files), 600)
		assert.LessOrEqual(t, folders.size, storageFoldersLimit)
		kept := len(folders.files)
		folders.File(filepath.Join("/", long, "f0"))
		assert.Len(t, folders.files, kept)
		root := t.TempDir()
		folders.Holds(filepath.Join(root, long, long[:200]))
		assert.Empty(t, folders.dirs)
		small := &StorageFolders{}
		for i := 0; i < 100; i++ {
			small.Holds(filepath.Join(root, strconv.Itoa(i)))
			small.File(filepath.Join(root, "f"+strconv.Itoa(i)))
		}
		assert.Len(t, small.dirs, 100)
		assert.Len(t, small.files, 100)
	})
	t.Run("File", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, "f"), ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(root, "f", PPStorageFilename), []byte("1"), ModeFile))
		folders := &StorageFolders{}
		// A name recorded as a regular file is not checked again.
		folders.File(filepath.Join(root, "f"))
		assert.False(t, folders.In(root, "f"))
		assert.True(t, InStorageFolder(root, "f"))
		(*StorageFolders)(nil).File(filepath.Join(root, "f"))
	})
	t.Run("Nil", func(t *testing.T) {
		var folders *StorageFolders
		assert.False(t, folders.Holds(t.TempDir()))
		assert.False(t, folders.In(t.TempDir(), "a/b"))
	})
}
