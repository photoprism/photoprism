package workers

import (
	"crypto/sha1"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	xwebdav "golang.org/x/net/webdav"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/query"
	"github.com/photoprism/photoprism/internal/service/webdav"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// newLoopTestConfig returns the test config with an isolated originals folder.
func newLoopTestConfig(t *testing.T) (*config.Config, string) {
	t.Helper()

	conf := config.TestConfig()
	options := *conf.Options()
	t.Cleanup(func() { *conf.Options() = options })

	originals := t.TempDir()
	conf.Options().OriginalsPath = originals

	return conf, originals
}

// newLoopServer returns a WebDAV server for dir and counters of PUT and GET requests.
func newLoopServer(t *testing.T, dir string) (*httptest.Server, *atomic.Int64, *atomic.Int64) {
	t.Helper()

	puts, gets := new(atomic.Int64), new(atomic.Int64)
	handler := &xwebdav.Handler{FileSystem: xwebdav.Dir(dir), LockSystem: xwebdav.NewMemLS()}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			puts.Add(1)
		case http.MethodGet:
			gets.Add(1)
		}

		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	return server, puts, gets
}

// newLoopAccount creates a sync account on server and removes it with its sync records when the test ends.
func newLoopAccount(t *testing.T, server *httptest.Server, download, upload bool, syncPath string) entity.Service {
	t.Helper()

	a := entity.Service{AccName: "Sync Loop " + rnd.Base36(8), AccURL: server.URL + "/", AccType: "webdav", AccSync: true,
		SyncDownload: download, SyncUpload: upload, SyncFilenames: true, SyncPath: syncPath, AccTimeout: "low", RetryLimit: 3}
	require.NoError(t, entity.Db().Create(&a).Error)

	t.Cleanup(func() {
		assert.NoError(t, entity.UnscopedDb().Unscoped().Delete(&entity.FileSync{}, "service_id = ?", a.ID).Error)
		entity.UnscopedDb().Unscoped().Delete(&entity.Service{}, a.ID)
	})

	return a
}

// newLoopPhoto creates a photo with original files below originals and removes them when the test ends.
func newLoopPhoto(t *testing.T, originals string, names ...string) []*entity.File {
	t.Helper()

	photo := entity.NewPhoto(false)
	require.NoError(t, photo.Save())

	t.Cleanup(func() {
		entity.UnscopedDb().Unscoped().Delete(&entity.File{}, "photo_id = ?", photo.ID)
		entity.UnscopedDb().Unscoped().Delete(&entity.Details{}, "photo_id = ?", photo.ID)
		entity.UnscopedDb().Unscoped().Delete(&photo)
	})

	base := time.Now().Add(-time.Hour).Truncate(time.Second)

	files := make([]*entity.File, 0, len(names))

	for i, name := range names {
		content := []byte("content-" + name)
		fileName := filepath.Join(originals, filepath.FromSlash(name))
		require.NoError(t, fs.MkdirAll(filepath.Dir(fileName)))
		require.NoError(t, os.WriteFile(fileName, content, fs.ModeFile))

		modTime := base.Add(time.Duration(i) * time.Second)
		require.NoError(t, os.Chtimes(fileName, modTime, modTime))

		sum := sha1.Sum(content)
		file := &entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileRoot: entity.RootOriginals, FileName: name,
			FileType: fs.ImageJpeg.String(), MediaType: media.Image.String(), FileHash: hex.EncodeToString(sum[:]), FileSize: int64(len(content))}
		require.NoError(t, file.Create())

		files = append(files, file)
	}

	return files
}

// TestSyncLoopFile checks the comparison of local file information with remote size and modification time.
func TestSyncLoopFile(t *testing.T) {
	fileName := filepath.Join(t.TempDir(), "photo.jpg")
	require.NoError(t, os.WriteFile(fileName, []byte("photo"), fs.ModeFile))

	modTime := time.Date(2024, 1, 2, 3, 4, 5, 600_000_000, time.UTC)
	require.NoError(t, os.Chtimes(fileName, modTime, modTime))

	info, err := os.Stat(fileName)
	require.NoError(t, err)

	dirInfo, err := os.Stat(filepath.Dir(fileName))
	require.NoError(t, err)

	t.Run("SameSizeAndSecond", func(t *testing.T) {
		assert.True(t, syncLoopFile(info, 5, time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)))
	})
	t.Run("SizeMismatch", func(t *testing.T) {
		assert.False(t, syncLoopFile(info, 4, modTime))
	})
	t.Run("DateMismatch", func(t *testing.T) {
		assert.False(t, syncLoopFile(info, 5, modTime.Add(time.Second)))
	})
	t.Run("ZeroRemoteDate", func(t *testing.T) {
		assert.False(t, syncLoopFile(info, 5, time.Time{}))
	})
	t.Run("Directory", func(t *testing.T) {
		assert.False(t, syncLoopFile(dirInfo, 0, dirInfo.ModTime()))
	})
	t.Run("NilInfo", func(t *testing.T) {
		assert.False(t, syncLoopFile(nil, 5, modTime))
	})
}

// TestSyncLoopOriginalsPath checks that remote paths are joined below originals without escaping it.
func TestSyncLoopOriginalsPath(t *testing.T) {
	originals := t.TempDir()

	t.Run("Success", func(t *testing.T) {
		localName, ok := syncLoopOriginalsPath(originals, "/sub/photo.jpg")
		assert.True(t, ok)
		assert.Equal(t, filepath.Join(originals, "sub", "photo.jpg"), localName)
	})
	t.Run("Backslash", func(t *testing.T) {
		localName, ok := syncLoopOriginalsPath(originals, `\sub\photo.jpg`)
		assert.True(t, ok)
		assert.Equal(t, filepath.Join(originals, "sub", "photo.jpg"), localName)
	})
	t.Run("EmptyOriginals", func(t *testing.T) {
		_, ok := syncLoopOriginalsPath("", "/sub/photo.jpg")
		assert.False(t, ok)
	})
	t.Run("EmptyName", func(t *testing.T) {
		_, ok := syncLoopOriginalsPath(originals, "/")
		assert.False(t, ok)
	})
	t.Run("ParentSegment", func(t *testing.T) {
		_, ok := syncLoopOriginalsPath(originals, "/../outside.jpg")
		assert.False(t, ok)
	})
}

// TestSyncOriginalsMatch checks matching remote files against originals by path and suffix.
func TestSyncOriginalsMatch(t *testing.T) {
	originals := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(originals, "sub"), fs.ModeDir))

	fileName := filepath.Join(originals, "sub", "photo.jpg")
	require.NoError(t, os.WriteFile(fileName, []byte("photo"), fs.ModeFile))

	modTime := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	require.NoError(t, os.Chtimes(fileName, modTime, modTime))

	t.Run("Exact", func(t *testing.T) {
		localName, ok := syncOriginalsMatch(originals, "/sub/photo.jpg", 5, modTime)
		assert.True(t, ok)
		assert.Equal(t, fileName, localName)
	})
	t.Run("Suffix", func(t *testing.T) {
		localName, ok := syncOriginalsMatch(originals, "/Pictures/sub/photo.jpg", 5, modTime)
		assert.True(t, ok)
		assert.Equal(t, fileName, localName)
	})
	t.Run("SizeMismatch", func(t *testing.T) {
		_, ok := syncOriginalsMatch(originals, "/sub/photo.jpg", 4, modTime)
		assert.False(t, ok)
	})
	t.Run("DateMismatch", func(t *testing.T) {
		_, ok := syncOriginalsMatch(originals, "/sub/photo.jpg", 5, modTime.Add(time.Second))
		assert.False(t, ok)
	})
	t.Run("ZeroDate", func(t *testing.T) {
		_, ok := syncOriginalsMatch(originals, "/sub/photo.jpg", 5, time.Time{})
		assert.False(t, ok)
	})
	t.Run("Missing", func(t *testing.T) {
		_, ok := syncOriginalsMatch(originals, "/Pictures/missing.jpg", 5, modTime)
		assert.False(t, ok)
	})
	t.Run("EmptyOriginals", func(t *testing.T) {
		_, ok := syncOriginalsMatch("", "/sub/photo.jpg", 5, modTime)
		assert.False(t, ok)
	})
}

// TestSyncOriginalsFolder checks detection of a remote folder whose files are all present in originals.
func TestSyncOriginalsFolder(t *testing.T) {
	originals := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(originals, "sub"), fs.ModeDir))

	fileName := filepath.Join(originals, "sub", "photo.jpg")
	require.NoError(t, os.WriteFile(fileName, []byte("photo"), fs.ModeFile))

	modTime := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	require.NoError(t, os.Chtimes(fileName, modTime, modTime))

	matching := fs.FileInfo{Abs: "/Pictures/sub/photo.jpg", Name: "photo.jpg", Size: 5, Date: modTime}

	t.Run("AllMatch", func(t *testing.T) {
		localName, same := syncOriginalsFolder(originals, fs.FileInfos{matching})
		assert.True(t, same)
		assert.Equal(t, fileName, localName)
	})
	t.Run("OneDiffers", func(t *testing.T) {
		other := fs.FileInfo{Abs: "/Pictures/new.jpg", Name: "new.jpg", Size: 3, Date: modTime}
		_, same := syncOriginalsFolder(originals, fs.FileInfos{matching, other})
		assert.False(t, same)
	})
	t.Run("OnlyDirectories", func(t *testing.T) {
		dir := fs.FileInfo{Abs: "/Pictures/sub", Name: "sub", Dir: true, Date: modTime}
		_, same := syncOriginalsFolder(originals, fs.FileInfos{dir})
		assert.False(t, same)
	})
	t.Run("Empty", func(t *testing.T) {
		_, same := syncOriginalsFolder(originals, fs.FileInfos{})
		assert.False(t, same)
	})
	t.Run("EmptyOriginals", func(t *testing.T) {
		_, same := syncOriginalsFolder("", fs.FileInfos{matching})
		assert.False(t, same)
	})
}

// TestSyncParentPrefixes checks the remote parent folders above a sync path.
func TestSyncParentPrefixes(t *testing.T) {
	for _, c := range []struct {
		name     string
		syncPath string
		expected []string
	}{
		{"Root", "/", nil},
		{"Empty", "", nil},
		{"OneLevel", "/sub", []string{""}},
		{"TrailingSlash", "sub/", []string{""}},
		{"TwoLevels", "/a/b", []string{"/a", ""}},
		{"ThreeLevels", "a/b/c", []string{"/a/b", "/a", ""}},
		{"Backslash", `\a\b`, []string{"/a", ""}},
	} {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.expected, syncParentPrefixes(c.syncPath))
		})
	}
}

// TestSyncParentLoop checks detection of a remote parent folder that holds the local originals folder.
func TestSyncParentLoop(t *testing.T) {
	originals := t.TempDir()
	newLoopPhoto(t, originals, "sub/photo.jpg")
	server, _, _ := newLoopServer(t, originals)

	client, err := webdav.NewClient(server.URL+"/", "", "", webdav.TimeoutLow, "")
	require.NoError(t, err)

	files := entity.Files{{FileName: "sub/photo.jpg", FileRoot: entity.RootOriginals}}

	t.Run("NestedSubpath", func(t *testing.T) {
		remoteName, loop := syncParentLoop(client, originals, "/sub", files)
		assert.True(t, loop)
		assert.Equal(t, "/sub/photo.jpg", remoteName)
	})
	t.Run("RootSyncPath", func(t *testing.T) {
		_, loop := syncParentLoop(client, originals, "/", files)
		assert.False(t, loop)
	})
	t.Run("SidecarRoot", func(t *testing.T) {
		_, loop := syncParentLoop(client, originals, "/sub", entity.Files{{FileName: "sub/photo.jpg", FileRoot: entity.RootSidecar}})
		assert.False(t, loop)
	})
	t.Run("MissingLocalFile", func(t *testing.T) {
		_, loop := syncParentLoop(client, originals, "/sub", entity.Files{{FileName: "missing.jpg", FileRoot: entity.RootOriginals}})
		assert.False(t, loop)
	})
	t.Run("SeparateRemote", func(t *testing.T) {
		remoteServer, _, _ := newLoopServer(t, t.TempDir())
		remoteClient, clientErr := webdav.NewClient(remoteServer.URL+"/", "", "", webdav.TimeoutLow, "")
		require.NoError(t, clientErr)
		_, loop := syncParentLoop(remoteClient, originals, "/sub", files)
		assert.False(t, loop)
	})
	t.Run("MountedOriginalsPrefix", func(t *testing.T) {
		parent := t.TempDir()
		mounted := filepath.Join(parent, "Pictures")
		nestedFile := filepath.Join(mounted, "sub", "photo.jpg")
		require.NoError(t, os.MkdirAll(filepath.Dir(nestedFile), fs.ModeDir))
		require.NoError(t, os.WriteFile(nestedFile, []byte("content-sub/photo.jpg"), fs.ModeFile))
		parentServer, _, _ := newLoopServer(t, parent)
		parentClient, clientErr := webdav.NewClient(parentServer.URL+"/", "", "", webdav.TimeoutLow, "")
		require.NoError(t, clientErr)
		remoteName, loop := syncParentLoop(parentClient, mounted, "/Pictures/sub", files)
		assert.True(t, loop)
		assert.Equal(t, "/Pictures/sub/photo.jpg", remoteName)
	})
}

// TestSync_uploadSameFolder checks that uploads to the originals folder are skipped without overwriting files.
func TestSync_uploadSameFolder(t *testing.T) {
	isolateSyncAccounts(t)
	conf, originals := newLoopTestConfig(t)
	server, puts, _ := newLoopServer(t, originals)
	a := newLoopAccount(t, server, false, true, "/")
	ignoreFixtureFiles(t, a.ID)

	fileName := filepath.Join(originals, "photo.jpg")
	newLoopPhoto(t, originals, "photo.jpg")

	worker := NewSync(conf)
	hook := captureSyncLog(t)

	complete, err := worker.upload(a)
	assert.True(t, complete)
	assert.Equal(t, syncNotice(syncLoopNotice), err)
	assert.Zero(t, puts.Load())
	assert.Equal(t, 1, countLogged(hook, logrus.WarnLevel, "same size and modification time"))

	data, readErr := os.ReadFile(fileName) //nolint:gosec // Test reads the file it created.
	require.NoError(t, readErr)
	assert.Equal(t, "content-photo.jpg", string(data))

	pending, pendingErr := query.AccountUploads(a, 10)
	require.NoError(t, pendingErr)
	assert.Len(t, pending, 1)

	// The worker stores the notice without counting it or turning sync off.
	require.NoError(t, entity.Db().Model(&entity.Service{}).Where("id = ?", a.ID).
		UpdateColumn("sync_status", entity.SyncStatusRefresh).Error)
	stored := syncCycle(t, worker, a.ID)

	assert.Equal(t, syncLoopNotice, stored.AccError)
	assert.Zero(t, stored.AccErrors)
	assert.True(t, stored.AccSync)
	assert.Zero(t, puts.Load())

	data, readErr = os.ReadFile(fileName) //nolint:gosec // Test reads the file it created.
	require.NoError(t, readErr)
	assert.Equal(t, "content-photo.jpg", string(data))
}

// TestSync_uploadSameFolderSyncPath checks the reported layout where the sync path names the originals folder.
func TestSync_uploadSameFolderSyncPath(t *testing.T) {
	conf, _ := newLoopTestConfig(t)

	parent := t.TempDir()
	mounted := filepath.Join(parent, "Pictures")
	require.NoError(t, os.MkdirAll(mounted, fs.ModeDir))
	conf.Options().OriginalsPath = mounted

	server, puts, _ := newLoopServer(t, parent)
	a := newLoopAccount(t, server, false, true, "/Pictures")
	ignoreFixtureFiles(t, a.ID)

	newLoopPhoto(t, mounted, "Amis/photo.jpg")

	complete, err := NewSync(conf).upload(a)
	assert.True(t, complete)
	assert.Equal(t, syncNotice(syncLoopNotice), err)
	assert.Zero(t, puts.Load())

	data, readErr := os.ReadFile(filepath.Join(mounted, "Amis", "photo.jpg")) //nolint:gosec // Test reads the file it created.
	require.NoError(t, readErr)
	assert.Equal(t, "content-Amis/photo.jpg", string(data))
}

// TestSync_uploadNestedSubpath checks that uploads into a nested folder of the originals folder are refused.
func TestSync_uploadNestedSubpath(t *testing.T) {
	conf, originals := newLoopTestConfig(t)
	server, puts, _ := newLoopServer(t, originals)
	a := newLoopAccount(t, server, false, true, "/sub")
	ignoreFixtureFiles(t, a.ID)

	newLoopPhoto(t, originals, "sub/photo.jpg")

	hook := captureSyncLog(t)

	complete, err := NewSync(conf).upload(a)
	assert.True(t, complete)
	assert.Equal(t, syncNotice(syncLoopNotice), err)
	assert.Zero(t, puts.Load())
	assert.NoDirExists(t, filepath.Join(originals, "sub", "sub"))
	assert.Equal(t, 1, countLogged(hook, logrus.WarnLevel, "contains the originals folder"))
}

// TestSync_uploadIdenticalContinues checks that identical files are skipped while other files are still uploaded.
func TestSync_uploadIdenticalContinues(t *testing.T) {
	conf, originals := newLoopTestConfig(t)
	remote := t.TempDir()
	server, puts, _ := newLoopServer(t, remote)
	a := newLoopAccount(t, server, false, true, "/")
	ignoreFixtureFiles(t, a.ID)

	files := newLoopPhoto(t, originals, "a.jpg", "b.jpg")
	require.NoError(t, os.WriteFile(filepath.Join(remote, "a.jpg"), []byte("content-a.jpg"), fs.ModeFile))
	info, statErr := os.Stat(filepath.Join(originals, "a.jpg"))
	require.NoError(t, statErr)
	require.NoError(t, os.Chtimes(filepath.Join(remote, "a.jpg"), info.ModTime(), info.ModTime()))

	worker := NewSync(conf)
	hook := captureSyncLog(t)

	complete, err := worker.upload(a)
	require.NoError(t, err)
	assert.False(t, complete)
	assert.Equal(t, int64(1), puts.Load())
	assert.Equal(t, 1, countLogged(hook, logrus.WarnLevel, "same size and modification time"))

	assert.FileExists(t, filepath.Join(remote, "b.jpg"))

	var record entity.FileSync
	require.NoError(t, entity.Db().Where("service_id = ? AND file_id = ?", a.ID, files[0].ID).First(&record).Error)
	assert.Equal(t, entity.FileSyncUploaded, record.Status)
	assert.Equal(t, "/a.jpg", record.RemoteName)

	pending, pendingErr := query.AccountUploads(a, 10)
	require.NoError(t, pendingErr)
	assert.Empty(t, pending)

	complete, err = worker.upload(a)
	require.NoError(t, err)
	assert.True(t, complete)
	assert.Equal(t, int64(1), puts.Load())
}

// TestSync_refreshSameFolder checks that refresh refuses a download folder that is the originals folder.
func TestSync_refreshSameFolder(t *testing.T) {
	isolateSyncAccounts(t)
	conf, _ := newLoopTestConfig(t)

	parent := t.TempDir()
	mounted := filepath.Join(parent, "Pictures")
	require.NoError(t, os.MkdirAll(mounted, fs.ModeDir))
	conf.Options().OriginalsPath = mounted
	newLoopPhoto(t, mounted, "Amis/photo.jpg")

	server, _, gets := newLoopServer(t, parent)
	a := newLoopAccount(t, server, true, false, "/Pictures")

	worker := NewSync(conf)
	hook := captureSyncLog(t)

	complete, err := worker.refresh(a)
	assert.False(t, complete)
	assert.Equal(t, syncNotice(syncLoopNotice), err)
	assert.Equal(t, 1, countLogged(hook, logrus.WarnLevel, "same as the originals folder"))
	assert.Zero(t, gets.Load())

	var rows int64
	require.NoError(t, entity.Db().Model(&entity.FileSync{}).Where("service_id = ?", a.ID).Count(&rows).Error)
	assert.Zero(t, rows)

	// The worker stores the notice without counting it and keeps the account in the refresh stage.
	require.NoError(t, entity.Db().Model(&entity.Service{}).Where("id = ?", a.ID).
		UpdateColumn("sync_status", entity.SyncStatusRefresh).Error)
	require.NoError(t, worker.Start())

	stored := storedSyncAccount(t, a.ID)
	assert.Equal(t, syncLoopNotice, stored.AccError)
	assert.Zero(t, stored.AccErrors)
	assert.True(t, stored.AccSync)
	assert.Equal(t, entity.SyncStatusRefresh, stored.SyncStatus)
	assert.Zero(t, gets.Load())

	// A separate remote folder clears the notice and downloads normally.
	remote := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(remote, "newphoto.jpg"), []byte("new"), fs.ModeFile))
	otherServer, _, otherGets := newLoopServer(t, remote)
	require.NoError(t, entity.Db().Model(&entity.Service{}).Where("id = ?", a.ID).
		UpdateColumns(entity.Values{"acc_url": otherServer.URL + "/", "sync_path": "/"}).Error)

	stored = syncCycle(t, worker, a.ID)
	assert.Empty(t, stored.AccError)
	assert.Zero(t, stored.AccErrors)
	assert.Equal(t, entity.SyncStatusSynced, stored.SyncStatus)
	assert.Equal(t, int64(1), otherGets.Load())
	assert.FileExists(t, filepath.Join(mounted, "newphoto.jpg"))
}

// TestSync_refreshMixedNotSameFolder checks that a remote folder with new files is not treated as originals.
func TestSync_refreshMixedNotSameFolder(t *testing.T) {
	conf, originals := newLoopTestConfig(t)
	newLoopPhoto(t, originals, "Amis/photo.jpg")

	info, statErr := os.Stat(filepath.Join(originals, "Amis", "photo.jpg"))
	require.NoError(t, statErr)

	remote := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(remote, "Pictures", "Amis"), fs.ModeDir))
	require.NoError(t, os.WriteFile(filepath.Join(remote, "Pictures", "Amis", "photo.jpg"), []byte("content-Amis/photo.jpg"), fs.ModeFile))
	require.NoError(t, os.Chtimes(filepath.Join(remote, "Pictures", "Amis", "photo.jpg"), info.ModTime(), info.ModTime()))
	require.NoError(t, os.WriteFile(filepath.Join(remote, "Pictures", "new.jpg"), []byte("new"), fs.ModeFile))

	server, _, _ := newLoopServer(t, remote)
	a := newLoopAccount(t, server, true, false, "/Pictures")

	complete, err := NewSync(conf).refresh(a)
	require.NoError(t, err)
	assert.True(t, complete)

	var rows int64
	require.NoError(t, entity.Db().Model(&entity.FileSync{}).Where("service_id = ? AND status = ?", a.ID, entity.FileSyncNew).Count(&rows).Error)
	assert.EqualValues(t, 2, rows)
}

// TestSync_downloadSameFileGuard checks that queued downloads of files already in originals are skipped.
func TestSync_downloadSameFileGuard(t *testing.T) {
	conf, originals := newLoopTestConfig(t)
	newLoopPhoto(t, originals, "Amis/photo.jpg")

	info, statErr := os.Stat(filepath.Join(originals, "Amis", "photo.jpg"))
	require.NoError(t, statErr)

	remote := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(remote, "Pictures", "Amis"), fs.ModeDir))
	require.NoError(t, os.WriteFile(filepath.Join(remote, "Pictures", "Amis", "photo.jpg"), []byte("content-Amis/photo.jpg"), fs.ModeFile))
	require.NoError(t, os.Chtimes(filepath.Join(remote, "Pictures", "Amis", "photo.jpg"), info.ModTime(), info.ModTime()))

	server, _, gets := newLoopServer(t, remote)
	a := newLoopAccount(t, server, true, false, "/Pictures")

	remoteName := "/Pictures/Amis/photo.jpg"
	f := entity.NewFileSync(a.ID, remoteName)
	f.Status, f.RemoteDate, f.RemoteSize = entity.FileSyncNew, info.ModTime(), info.Size()
	require.NoError(t, f.Create())

	hook := captureSyncLog(t)

	complete, err := NewSync(conf).download(a)
	require.NoError(t, err)
	assert.True(t, complete)
	assert.Zero(t, gets.Load())
	assert.Equal(t, 1, countLogged(hook, logrus.WarnLevel, "originals already contains the same file"))

	var stored entity.FileSync
	require.NoError(t, entity.Db().Where("service_id = ? AND remote_name = ?", a.ID, remoteName).First(&stored).Error)
	assert.Equal(t, entity.FileSyncExists, stored.Status)

	// The download must not create a nested copy of the originals folder.
	assert.NoDirExists(t, filepath.Join(originals, "Pictures"))
}
