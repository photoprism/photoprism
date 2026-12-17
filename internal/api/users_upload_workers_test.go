package api

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// uploadBusyHook records how many upload slots are in use whenever an import moves a main file.
type uploadBusyHook struct {
	mu    sync.Mutex
	limit int
	busy  []int
}

// Levels observes all log levels.
func (h *uploadBusyHook) Levels() []logrus.Level { return logrus.AllLevels }

// Fire records the slots in use when an import moves a main file.
func (h *uploadBusyHook) Fire(entry *logrus.Entry) error {
	if strings.Contains(entry.Message, "import: moving main") {
		h.mu.Lock()
		h.busy = append(h.busy, mutex.UploadWorkersBusy(h.limit))
		h.mu.Unlock()
	}
	return nil
}

// uploadProcessingWaitsForWorker returns how many processing requests are blocked waiting for a free slot or
// for the lock of their batch.
func uploadProcessingWaitsForWorker() (n int) {
	buf := make([]byte, 8<<20)
	stacks := string(buf[:runtime.Stack(buf, true)])
	for _, stack := range strings.Split(stacks, "\n\n") {
		if !strings.Contains(stack, "api.ProcessUserUpload.func1(") {
			continue
		}
		state, _, _ := strings.Cut(stack, "\n")
		if strings.Contains(state, "[select") && strings.Contains(stack, "mutex.AcquireUploadWorker(") ||
			strings.Contains(state, "[sync.RWMutex.Lock") && strings.Contains(stack, "mutex.BeginUploadProcessing(") {
			n++
		}
	}
	return n
}

// uploadWorkersTest stages one file per token and returns a function that sends the processing request
// for a token with the given context, and one that sends it over a connection to a test server.
func uploadWorkersTest(t *testing.T, workers int, tokens ...string) (process func(ctx context.Context, token string) *httptest.ResponseRecorder, staged map[string]string, dial func(token string) net.Conn) {
	t.Helper()
	app, router, conf := NewApiTest()
	options, mode, flag, mem := *conf.Options(), conf.AuthMode(), mutex.UserUploads.Load(), config.TotalMem
	t.Cleanup(func() {
		*conf.Options() = options
		conf.SetAuthMode(mode)
		mutex.UserUploads.Store(flag)
		config.TotalMem = mem
	})
	config.TotalMem = config.RecommendedMem
	conf.SetAuthMode(config.AuthModePasswd)
	conf.Options().StoragePath = t.TempDir()
	conf.Options().OriginalsPath = t.TempDir()
	conf.Options().SidecarPath = t.TempDir()
	conf.Options().ImportAllow = ""
	conf.Options().UploadNSFW = true
	conf.Options().UploadAllow = "jpg"
	conf.Options().UploadWorkers = workers
	UploadUserFiles(router)
	ProcessUserUpload(router)
	user := entity.UserFixtures.Pointer("alice")
	session := clientCredentialSession(t, conf, "client", "*", user)
	staged = make(map[string]string, len(tokens))
	for i, token := range tokens {
		data := NewTestJpeg(t, 151+i*7, 113+i*5)
		hash := sha1Hex(data)
		t.Cleanup(func() { deleteImportedHash(hash) })
		body, contentType, err := buildMultipart(map[string][]byte{"worker.jpg": data})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+user.UserUID+"/upload/"+token, body)
		req.Header.Set("Content-Type", contentType)
		header.SetAuthorization(req, session.AuthToken())
		response := httptest.NewRecorder()
		app.ServeHTTP(response, req)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		staged[token] = filepath.Join(conf.UsersStoragePath(), user.UserUID, fs.UploadDir, uploadBatchName(session, token), "worker.jpg")
		require.FileExists(t, staged[token])
	}
	process = func(ctx context.Context, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodPut, "/api/v1/users/"+user.UserUID+"/upload/"+token, strings.NewReader(`{}`))
		header.SetAuthorization(req, session.AuthToken())
		response := httptest.NewRecorder()
		app.ServeHTTP(response, req)
		return response
	}
	// The options are followed by more whitespace than the JSON decoder reads ahead, so binding them does
	// not read the body to the end.
	dial = func(token string) net.Conn {
		server := httptest.NewServer(app)
		t.Cleanup(server.Close)
		conn, err := net.Dial("tcp", server.Listener.Addr().String())
		require.NoError(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		body := "{}" + strings.Repeat(" ", 16*1024)
		_, err = fmt.Fprintf(conn, "PUT /api/v1/users/%s/upload/%s HTTP/1.1\r\nHost: localhost\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", user.UserUID, token, session.AuthToken(), len(body), body)
		require.NoError(t, err)
		return conn
	}
	return process, staged, dial
}

// TestProcessUserUploadWorkers checks that processing beyond the configured number of uploads waits for a
// free slot, that a canceled request stops waiting, and that -1 disables the limit.
func TestProcessUserUploadWorkers(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}
	testentity.CleanupTestResetPhotoThumbCounts(t)
	testentity.CleanupTestSaveAlbums(t, "california-usa", "california-duplicate-1", "california-duplicate-2")
	testentity.CleanupTestSaveFaces(t, "actress-1", "actor-1", "john-doe", "fa-gr", "joe-biden", "jane-doe")
	testentity.CleanupTestSaveFolders(t, "2007/12", "1990/04")
	testentity.CleanupTestSaveMarkers(t, "ms6sg6b14ahkyd24", "actress-a-2", "actress-a-3", "actor-a-1", "actor-a-2", "actor-a-3", "actor-a-4", "1000003-4", "1000003-5", "1000003-2", "1000003-6", "ma-ba-1", "fa-gr-1", "fa-gr-2", "fa-gr-3", "actress-a-1")
	testentity.CleanupTestSaveSubjects(t, "dangling")
	t.Run("Wait", func(t *testing.T) {
		tokens := []string{rnd.Base36(10), rnd.Base36(10)}
		process, staged, _ := uploadWorkersTest(t, 1, tokens...)
		// The test takes the only slot, so both processing requests have to wait for it.
		release, err := mutex.AcquireUploadWorker(context.Background(), 1)
		require.NoError(t, err)
		t.Cleanup(release)
		done := make(chan *httptest.ResponseRecorder, len(tokens))
		for _, token := range tokens {
			go func() { done <- process(context.Background(), token) }()
		}
		require.Eventually(t, func() bool { return len(done) > 0 || uploadProcessingWaitsForWorker() == len(tokens) }, 10*time.Second, time.Millisecond)
		require.Empty(t, done, "processing must wait for a free slot")
		for _, name := range staged {
			assert.FileExists(t, name, "waiting processing must not import")
		}
		logger, ok := event.Log.(*logrus.Logger)
		require.True(t, ok)
		hook := &uploadBusyHook{limit: 1}
		savedHooks := logger.ReplaceHooks(make(logrus.LevelHooks))
		t.Cleanup(func() { logger.ReplaceHooks(savedHooks) })
		logger.AddHook(hook)
		release()
		for range tokens {
			select {
			case response := <-done:
				assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
			case <-time.After(60 * time.Second):
				require.FailNow(t, "processing request did not finish")
			}
		}
		for _, name := range staged {
			assert.NoFileExists(t, name, "every waiting processing request must import its files")
		}
		assert.Zero(t, mutex.UploadWorkersBusy(1))
		hook.mu.Lock()
		defer hook.mu.Unlock()
		require.Len(t, hook.busy, len(tokens))
		for _, busy := range hook.busy {
			assert.Equal(t, 1, busy, "processing must hold its slot while it imports")
		}
	})
	t.Run("Canceled", func(t *testing.T) {
		token := rnd.Base36(10)
		process, staged, _ := uploadWorkersTest(t, 1, token)
		release, err := mutex.AcquireUploadWorker(context.Background(), 1)
		require.NoError(t, err)
		t.Cleanup(release)
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- process(ctx, token) }()
		require.Eventually(t, func() bool { return len(done) > 0 || uploadProcessingWaitsForWorker() == 1 }, 10*time.Second, time.Millisecond)
		cancel()
		select {
		case response := <-done:
			assert.Equal(t, http.StatusServiceUnavailable, response.Code, response.Body.String())
		case <-time.After(10 * time.Second):
			require.FailNow(t, "a canceled processing request must stop waiting")
		}
		assert.Equal(t, 1, mutex.UploadWorkersBusy(1), "a canceled request must not free a slot it did not take")
		assert.FileExists(t, staged[token], "the files stay staged for another request")
		release()
		assert.Zero(t, mutex.UploadWorkersBusy(1))
	})
	t.Run("Disconnect", func(t *testing.T) {
		token := rnd.Base36(10)
		_, staged, dial := uploadWorkersTest(t, 1, token)
		release, err := mutex.AcquireUploadWorker(context.Background(), 1)
		require.NoError(t, err)
		t.Cleanup(release)
		conn := dial(token)
		require.Eventually(t, func() bool { return uploadProcessingWaitsForWorker() == 1 }, 10*time.Second, time.Millisecond)
		require.NoError(t, conn.Close())
		require.Eventually(t, func() bool { return uploadProcessingWaitsForWorker() == 0 }, 10*time.Second, time.Millisecond, "a disconnect must end the wait for a slot")
		assert.Equal(t, 1, mutex.UploadWorkersBusy(1), "a request that stopped waiting must not free a slot it did not take")
		assert.FileExists(t, staged[token], "the files stay staged for another request")
	})
	t.Run("Disabled", func(t *testing.T) {
		token := rnd.Base36(10)
		process, staged, _ := uploadWorkersTest(t, -1, token)
		// All slots of a limit of 1 are taken, which a disabled limit does not wait for.
		release, err := mutex.AcquireUploadWorker(context.Background(), 1)
		require.NoError(t, err)
		t.Cleanup(release)
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() { done <- process(ctx, token) }()
		select {
		case response := <-done:
			assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
		case <-time.After(60 * time.Second):
			cancel()
			<-done
			require.FailNow(t, "processing must not wait for a slot when the limit is disabled")
		}
		_, err = os.Stat(staged[token])
		assert.True(t, os.IsNotExist(err))
	})
}
