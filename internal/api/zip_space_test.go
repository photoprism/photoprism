package api

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/pkg/fs"
)

// archiveSpaceTotal is the filesystem size the tests report, large enough for the full floor to apply.
const archiveSpaceTotal = 100 * ArchiveSpaceFloor

// setArchiveFree makes archiveFree report the given free bytes or error until the test ends.
func setArchiveFree(t *testing.T, free uint64, err error) {
	t.Helper()
	orig := archiveFree
	t.Cleanup(func() { archiveFree = orig })
	archiveFree = func(string) (uint64, uint64, error) { return free, archiveSpaceTotal, err }
}

// reservedArchiveSpace returns the bytes reserved for archives that are being built.
func reservedArchiveSpace() uint64 {
	archiveSpace.Lock()
	defer archiveSpace.Unlock()
	return archiveSpace.reserved
}

// TestArchiveSpaceFloor checks that the floor is at most a tenth of the filesystem.
func TestArchiveSpaceFloor(t *testing.T) {
	assert.Equal(t, uint64(ArchiveSpaceFloor), archiveSpaceFloor(archiveSpaceTotal))
	assert.Equal(t, uint64(400*fs.MB), archiveSpaceFloor(4000*fs.MB))
	assert.Zero(t, archiveSpaceFloor(0))
}

// TestArchiveFree checks the free space reported for a real folder.
func TestArchiveFree(t *testing.T) {
	free, total, err := archiveFree(t.TempDir())
	require.NoError(t, err)
	assert.Positive(t, total)
	assert.LessOrEqual(t, free, total)
	_, _, err = archiveFree(filepath.Join(t.TempDir(), "missing"))
	assert.Error(t, err)
}

// TestReserveArchiveSpace checks the free space check and the reservations of archives being built.
func TestReserveArchiveSpace(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		setArchiveFree(t, ArchiveSpaceFloor+100, nil)
		release, ok := reserveArchiveSpace("/tmp", 100)
		assert.True(t, ok)
		assert.Equal(t, uint64(100), reservedArchiveSpace())
		release()
		release()
		assert.Zero(t, reservedArchiveSpace())
	})
	t.Run("BelowFloor", func(t *testing.T) {
		setArchiveFree(t, ArchiveSpaceFloor+99, nil)
		_, ok := reserveArchiveSpace("/tmp", 100)
		assert.False(t, ok)
		assert.Zero(t, reservedArchiveSpace())
	})
	t.Run("SmallFilesystem", func(t *testing.T) {
		// On a filesystem of 1 GB, a tenth of it must remain free.
		orig := archiveFree
		t.Cleanup(func() { archiveFree = orig })
		archiveFree = func(string) (uint64, uint64, error) { return 200 * fs.MB, 1000 * fs.MB, nil }
		release, ok := reserveArchiveSpace("/tmp", 100*fs.MB)
		assert.True(t, ok)
		release()
		_, ok = reserveArchiveSpace("/tmp", 101*fs.MB)
		assert.False(t, ok)
	})
	t.Run("Reserved", func(t *testing.T) {
		// Archives being built count against the free space until they are released.
		setArchiveFree(t, ArchiveSpaceFloor+100, nil)
		release, ok := reserveArchiveSpace("/tmp", 60)
		require.True(t, ok)
		_, ok = reserveArchiveSpace("/tmp", 60)
		assert.False(t, ok)
		release()
		release2, ok := reserveArchiveSpace("/tmp", 60)
		assert.True(t, ok)
		release2()
		assert.Zero(t, reservedArchiveSpace())
	})
	t.Run("Unknown", func(t *testing.T) {
		setArchiveFree(t, 0, errors.New("statfs failed"))
		release, ok := reserveArchiveSpace("/tmp", 1<<40)
		assert.True(t, ok)
		assert.Equal(t, uint64(1<<40), reservedArchiveSpace())
		release()
	})
	t.Run("ZeroTotal", func(t *testing.T) {
		orig := archiveFree
		t.Cleanup(func() { archiveFree = orig })
		archiveFree = func(string) (uint64, uint64, error) { return 0, 0, nil }
		release, ok := reserveArchiveSpace("/tmp", 100)
		assert.True(t, ok)
		assert.Equal(t, uint64(100), reservedArchiveSpace())
		release()
	})
	t.Run("NegativeSize", func(t *testing.T) {
		setArchiveFree(t, ArchiveSpaceFloor+10, nil)
		release, ok := reserveArchiveSpace("/tmp", -1)
		assert.True(t, ok)
		assert.Zero(t, reservedArchiveSpace())
		release()
	})
}

// TestZipCreate_FreeSpace checks that a selection archive is refused if it would leave too little free space.
func TestZipCreate_FreeSpace(t *testing.T) {
	app, router, conf := NewApiTest()
	ZipCreate(router)

	const photoUid = "ps6sg6be2lvl0yh7"
	f, err := query.FileByPhotoUID(photoUid)
	require.NoError(t, err)
	CreateTestOriginal(t, f)
	require.Positive(t, f.FileSize)
	body := `{"photos": ["` + photoUid + `"]}`
	zipPath := filepath.Join(conf.TempPath(), fs.ZipDir)

	t.Run("Insufficient", func(t *testing.T) {
		setArchiveFree(t, ArchiveSpaceFloor, nil)
		// An expired archive, as other tests may leave one, is swept before the check.
		require.NoError(t, os.MkdirAll(zipPath, fs.ModeDir))
		expired := filepath.Join(zipPath, "photoprism-download-20000101-000000-expired1.zip")
		require.NoError(t, os.WriteFile(expired, []byte("zip"), fs.ModeFile))
		t.Cleanup(func() { _ = os.Remove(expired) })
		old := time.Now().Add(-time.Hour)
		require.NoError(t, os.Chtimes(expired, old, old))
		mutex.TempArchives.Store(true)

		before := make(map[string]bool)
		if entries, readErr := os.ReadDir(zipPath); readErr == nil {
			for _, e := range entries {
				before[e.Name()] = true
			}
		}
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/zip", body)
		assert.Equal(t, http.StatusInsufficientStorage, r.Code)

		// No archive is written; the sweep before the check may remove archives other tests left.
		after, _ := os.ReadDir(zipPath)
		for _, e := range after {
			assert.Truef(t, before[e.Name()], "unexpected archive %s", e.Name())
		}
		assert.Zero(t, reservedArchiveSpace())
	})
	t.Run("Sufficient", func(t *testing.T) {
		setArchiveFree(t, ArchiveSpaceFloor+uint64(f.FileSize), nil)
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/zip", body)
		require.Equal(t, http.StatusOK, r.Code)
		assert.Zero(t, reservedArchiveSpace())
		_ = os.Remove(filepath.Join(zipPath, gjson.Get(r.Body.String(), "filename").String()))
	})
	t.Run("ExpiredArchivesBeforeQuota", func(t *testing.T) {
		// Expired archives are removed even when the storage check refuses the new archive.
		require.NoError(t, os.MkdirAll(zipPath, fs.ModeDir))
		expired := filepath.Join(zipPath, "photoprism-download-20000101-000000-expired1.zip")
		require.NoError(t, os.WriteFile(expired, []byte("expired"), fs.ModeFile))
		old := time.Now().Add(-2 * time.Hour)
		require.NoError(t, os.Chtimes(expired, old, old))
		t.Cleanup(func() { _ = os.Remove(expired) })
		mutex.TempArchives.Store(true)
		quota := conf.Options().FilesQuota
		t.Cleanup(func() { conf.Options().FilesQuota = quota; config.FlushUsageCache() })
		conf.Options().FilesQuota = 1
		config.FlushUsageCache()
		require.True(t, conf.InsufficientStorage())
		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/zip", body)
		assert.Equal(t, http.StatusInsufficientStorage, r.Code)
		assert.NoFileExists(t, expired)
	})
	t.Run("ExpiredArchivesFirst", func(t *testing.T) {
		// Expired archives are removed before the check, so the space they held counts as free.
		require.NoError(t, os.MkdirAll(zipPath, fs.ModeDir))
		expired := filepath.Join(zipPath, "photoprism-download-20000101-000000-expired0.zip")
		require.NoError(t, os.WriteFile(expired, []byte("expired"), fs.ModeFile))
		old := time.Now().Add(-2 * time.Hour)
		require.NoError(t, os.Chtimes(expired, old, old))
		t.Cleanup(func() { _ = os.Remove(expired) })
		mutex.TempArchives.Store(true)

		orig := archiveFree
		t.Cleanup(func() { archiveFree = orig })
		archiveFree = func(string) (uint64, uint64, error) {
			if fs.FileExists(expired) {
				return ArchiveSpaceFloor, archiveSpaceTotal, nil
			}
			return ArchiveSpaceFloor + uint64(f.FileSize), archiveSpaceTotal, nil
		}

		r := PerformRequestWithBody(app, http.MethodPost, "/api/v1/zip", body)
		require.Equal(t, http.StatusOK, r.Code)
		assert.NoFileExists(t, expired)
		_ = os.Remove(filepath.Join(zipPath, gjson.Get(r.Body.String(), "filename").String()))
	})
}
