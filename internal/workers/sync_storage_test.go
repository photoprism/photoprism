package workers

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestSync_downloadStorageFolder checks that a remote file whose synced name lies in a storage folder
// inside the originals folder is skipped without being requested, while other files are downloaded.
func TestSync_downloadStorageFolder(t *testing.T) {
	conf := config.TestConfig()
	options := *conf.Options()
	t.Cleanup(func() { *conf.Options() = options })
	conf.Options().OriginalsPath = t.TempDir()
	storage := filepath.Join(conf.OriginalsPath(), "nested", "storage")
	require.NoError(t, fs.MkdirAll(storage))
	require.NoError(t, os.WriteFile(filepath.Join(storage, fs.PPStorageFilename), []byte("1"), fs.ModeFile))

	var mu sync.Mutex
	requested := make(map[string]int)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			mu.Lock()
			requested[r.URL.Path]++
			mu.Unlock()
			_, _ = w.Write([]byte("remote-control"))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)

	a := entity.Service{AccName: "Sync Storage " + rnd.Base36(8), AccURL: server.URL + "/", AccType: "webdav", AccSync: true,
		SyncDownload: true, SyncFilenames: true, SyncRaw: true, SyncPath: "/", AccTimeout: "low", RetryLimit: 3}
	require.NoError(t, entity.Db().Create(&a).Error)
	t.Cleanup(func() {
		assert.NoError(t, entity.UnscopedDb().Unscoped().Delete(&entity.FileSync{}, "service_id = ?", a.ID).Error)
		assert.NoError(t, entity.UnscopedDb().Unscoped().Delete(&entity.Service{}, a.ID).Error)
	})

	for _, name := range []string{"/nested/storage/new.jpg", "/nested/storage/config/new.yml", "/nested/visible.jpg"} {
		f := entity.NewFileSync(a.ID, name)
		f.Status = entity.FileSyncNew
		require.NoError(t, f.Create())
	}

	_, err := NewSync(conf).download(a)
	require.NoError(t, err)

	mu.Lock()
	defer mu.Unlock()
	for name := range requested {
		assert.False(t, strings.HasPrefix(name, "/nested/storage"), name)
	}
	assert.Equal(t, 1, requested["/nested/visible.jpg"])
	assert.NoFileExists(t, filepath.Join(storage, "new.jpg"))
	assert.NoDirExists(t, filepath.Join(storage, "config"))

	for _, name := range []string{"/nested/storage/new.jpg", "/nested/storage/config/new.yml"} {
		var f entity.FileSync
		require.NoError(t, entity.Db().Where("service_id = ? AND remote_name = ?", a.ID, name).First(&f).Error)
		assert.Equal(t, entity.FileSyncIgnore, f.Status, name)
	}
}
