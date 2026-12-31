package workers

import (
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// seedFolderLists caches the recursive folder lists of the originals, with and without private content.
func seedFolderLists(t *testing.T) []string {
	t.Helper()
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
	return keys
}

// cached reports whether any of the keys is in the folder cache.
func cached(keys []string) bool {
	for _, key := range keys {
		if _, found := get.FolderCache().Get(key); found {
			return true
		}
	}
	return false
}

// TestSync_downloadFolderLists checks that the cached folder lists of the originals are removed once the files a
// download run queued for indexing have been processed.
func TestSync_downloadFolderLists(t *testing.T) {
	conf := config.TestConfig()
	options := *conf.Options()
	t.Cleanup(func() { *conf.Options() = options })
	conf.Options().OriginalsPath = t.TempDir()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = jpeg.Encode(w, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil)
	}))
	t.Cleanup(server.Close)

	prevIndex, prevImport := syncIndexWorker, syncImportWorker
	t.Cleanup(func() { syncIndexWorker, syncImportWorker = prevIndex, prevImport })
	// The index worker caches the folder lists again while it processes a job, as a request during the run would.
	var indexed atomic.Int32
	syncIndexWorker = func(jobs <-chan photoprism.IndexJob) {
		for job := range jobs {
			indexed.Add(1)
			assert.Equal(t, activity.Actor{Source: activity.SourceWorker}, job.IndexOpt.Actor)
			assert.False(t, job.IndexOpt.Started.IsZero())
			for _, key := range []string{get.FolderCacheKey(entity.RootOriginals, "", true, false, false), get.FolderCacheKey(entity.RootOriginals, "", true, false, true)} {
				get.FolderCache().SetDefault(key, true)
			}
		}
	}
	syncImportWorker = func(jobs <-chan photoprism.ImportJob) {
		for range jobs {
		}
	}

	a := entity.Service{AccName: "Sync Folders " + rnd.Base36(8), AccURL: server.URL + "/", AccType: "webdav", AccSync: true,
		SyncDownload: true, SyncFilenames: true, SyncRaw: true, SyncPath: "/", AccTimeout: "low", RetryLimit: 3}
	require.NoError(t, entity.Db().Create(&a).Error)
	t.Cleanup(func() {
		assert.NoError(t, entity.UnscopedDb().Unscoped().Delete(&entity.FileSync{}, "service_id = ?", a.ID).Error)
		assert.NoError(t, entity.UnscopedDb().Unscoped().Delete(&entity.Service{}, a.ID).Error)
	})
	f := entity.NewFileSync(a.ID, "/2026/12/new.jpg")
	f.Status = entity.FileSyncNew
	require.NoError(t, f.Create())

	keys := seedFolderLists(t)
	_, err := NewSync(conf).download(a)
	require.NoError(t, err)
	assert.Eventually(t, func() bool { return !cached(keys) }, 5*time.Second, 10*time.Millisecond)
	assert.EqualValues(t, 1, indexed.Load())
}

func TestFlushSyncFolderLists(t *testing.T) {
	t.Run("Queued", func(t *testing.T) {
		keys := seedFolderLists(t)
		var queued atomic.Bool
		queued.Store(true)
		flushSyncFolderLists(&queued)
		assert.False(t, cached(keys))
	})
	t.Run("NothingQueued", func(t *testing.T) {
		keys := seedFolderLists(t)
		var queued atomic.Bool
		flushSyncFolderLists(&queued)
		assert.True(t, cached(keys))
	})
}
