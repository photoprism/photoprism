package api

import (
	"bytes"
	"crypto/sha1" //nolint:gosec // matches the file hash of the index
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/nsfw"
	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// uploadLifecycleHook checks request coordination at an observed filesystem outcome.
type uploadLifecycleHook struct {
	prefix     string
	seen       bool
	panicAfter bool
	t          *testing.T
}

// Levels observes upload filesystem outcome logs.
func (h *uploadLifecycleHook) Levels() []logrus.Level { return logrus.AllLevels }

// Fire checks that the request holds a shared lifecycle lock through its filesystem work.
func (h *uploadLifecycleHook) Fire(entry *logrus.Entry) error {
	if h.seen || !strings.Contains(entry.Message, h.prefix) {
		return nil
	}
	h.seen = true
	exclusive := mutex.UploadBatches.TryLock()
	if exclusive {
		mutex.UploadBatches.Unlock()
	}
	assert.False(h.t, exclusive, "request must exclude expiry")
	shared := mutex.UploadBatches.TryRLock()
	if shared {
		mutex.UploadBatches.RUnlock()
	}
	assert.True(h.t, shared, "requests must admit other requests")
	if h.panicAfter {
		panic("upload lifecycle test")
	}
	return nil
}

// TestUploadRequestLifecycle checks shared holds and release on success, failure, and panic.
func TestUploadRequestLifecycle(t *testing.T) {
	testentity.CleanupTestResetThumbnails(t)
	for _, tc := range []struct {
		name, method, marker    string
		folderError, panicAfter bool
	}{
		{"Upload", http.MethodPost, "library: uploaded", false, false},
		{"Process", http.MethodPut, "deleted empty folder", false, false},
		{"UploadFolderError", http.MethodPost, "failed to create storage folder", true, false},
		{"ProcessFolderError", http.MethodPut, "failed to access storage folder", true, false},
		{"UploadPanic", http.MethodPost, "upload: saved", false, true},
		{"ProcessPanic", http.MethodPut, "deleted empty folder", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, router, conf := NewApiTest()
			options := *conf.Options()
			savedLog, savedSystem, flag := log, event.SystemLog, mutex.UserUploads.Load()
			t.Cleanup(func() {
				*conf.Options() = options
				log = savedLog
				event.SystemLog = savedSystem
				mutex.UserUploads.Store(flag)
			})
			conf.Options().ReadOnly = false
			conf.Options().UploadNSFW = true
			SetTestUploadAllow(t, "jpg")
			UploadUserFiles(router)
			ProcessUserUpload(router)
			token := AuthenticateAdmin(t, app, router)
			name := "lifecycle" + strings.ToLower(tc.name)
			if tc.folderError {
				name = strings.Repeat("t", 300)
			}
			defer removeUploadDirsForToken(t, filepath.Join(conf.UserStoragePath(entity.Admin.UserUID), fs.UploadDir), name)
			body := bytes.NewBufferString(`{"albums":[]}`)
			contentType := "application/json"
			// An upload request without files stages the empty batch that the processing request expects.
			if tc.method == http.MethodPut && !tc.folderError {
				staging, stagingType, err := buildMultipart(map[string][]byte{})
				require.NoError(t, err)
				req := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+entity.Admin.UserUID+"/upload/"+name, staging)
				req.Header.Set("Content-Type", stagingType)
				header.SetAuthorization(req, token)
				response := httptest.NewRecorder()
				app.ServeHTTP(response, req)
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			}
			if tc.method == http.MethodPost {
				var err error
				body, contentType, err = buildMultipart(map[string][]byte{"photo.jpg": NewTestJpeg(t, 160, 160)})
				require.NoError(t, err)
			}
			hook := &uploadLifecycleHook{prefix: tc.marker, panicAfter: tc.panicAfter, t: t}
			logger := logrus.New()
			logger.SetLevel(logrus.DebugLevel)
			logger.SetOutput(io.Discard)
			logger.AddHook(hook)
			log, event.SystemLog = logger, logger
			require.NoError(t, mutex.IndexWorker.Start())
			t.Cleanup(mutex.IndexWorker.Stop)
			req := httptest.NewRequest(tc.method, "/api/v1/users/"+entity.Admin.UserUID+"/upload/"+name, body)
			req.Header.Set("Content-Type", contentType)
			header.SetAuthorization(req, token)
			response := httptest.NewRecorder()
			uploadBase := filepath.Join(conf.UserStoragePath(entity.Admin.UserUID), fs.UploadDir)
			batch := uploadBatchDirName(uploadBase, name)
			records := mutex.LoadUploadRecords()
			if tc.panicAfter {
				assert.Panics(t, func() { app.ServeHTTP(response, req) })
			} else {
				app.ServeHTTP(response, req)
				expected := http.StatusOK
				if tc.folderError {
					expected = http.StatusBadRequest
				}
				assert.Equal(t, expected, response.Code, response.Body.String())
			}
			assert.True(t, hook.seen, "filesystem outcome hook must run")
			assert.Equal(t, []uint64{2}, uploadRecordChanges(&records), "the request must be recorded for one batch when it begins and ends")
			if batch == "" {
				batch = uploadBatchDirName(uploadBase, name)
			}
			if !tc.folderError {
				require.NotEmpty(t, batch)
				assert.Equal(t, records.Get(batch)+2, mutex.UploadRecord(batch), "the request must be recorded for its batch folder")
			}
			assert.True(t, mutex.IndexWorker.Running())
			available := mutex.UploadBatches.TryLock()
			if available {
				mutex.UploadBatches.Unlock()
			}
			assert.True(t, available, "handler must release lifecycle lock")
		})
	}
}

// uploadBatchDirName returns the name of the batch folder in base whose name ends with the token.
func uploadBatchDirName(base, token string) string {
	entries, _ := os.ReadDir(base)
	for _, entry := range entries {
		if entry.IsDir() && strings.HasSuffix(entry.Name(), token) {
			return entry.Name()
		}
	}
	return ""
}

// uploadRecordChanges returns by how much each request record changed since the snapshot.
func uploadRecordChanges(records *mutex.UploadRecords) (changes []uint64) {
	current := mutex.LoadUploadRecords()
	for i := range current {
		if current[i] != records[i] {
			changes = append(changes, current[i]-records[i])
		}
	}
	return changes
}

// uploadWaitsForLifecycleLock reports whether an upload request is blocked on a shared lock it takes in
// BeginUploadRequest, which is the lifecycle lock while no batch lock is held.
func uploadWaitsForLifecycleLock() bool {
	buf := make([]byte, 8<<20)
	stacks := string(buf[:runtime.Stack(buf, true)])
	for _, stack := range strings.Split(stacks, "\n\n") {
		if !strings.Contains(stack, "[sync.RWMutex.RLock") {
			continue
		}
		lines := strings.Split(stack, "\n")
		for i, line := range lines {
			if strings.HasPrefix(line, "sync.(*RWMutex).RLock(") && i+4 < len(lines) {
				if strings.Contains(lines[i+2], "mutex.BeginUploadRequest(") && strings.Contains(lines[i+4], "api.UploadUserFiles.func1(") {
					return true
				}
				break
			}
		}
	}
	return false
}

// TestUploadUserFilesBatchUnderLock checks that a request creates its batch folder only while holding the lifecycle lock.
func TestUploadUserFilesBatchUnderLock(t *testing.T) {
	app, router, conf := NewApiTest()
	options, flag := *conf.Options(), mutex.UserUploads.Load()
	name := "lifecyclebatchlock"
	base := filepath.Join(conf.UserStoragePath(entity.Admin.UserUID), fs.UploadDir)
	t.Cleanup(func() {
		*conf.Options() = options
		mutex.UserUploads.Store(flag)
		removeUploadDirsForToken(t, base, name)
	})
	conf.Options().ReadOnly = false
	conf.Options().UploadNSFW = true
	SetTestUploadAllow(t, "jpg")
	UploadUserFiles(router)
	token := AuthenticateAdmin(t, app, router)
	batchExists := func() bool {
		matches, err := filepath.Glob(filepath.Join(base, "*"+name))
		require.NoError(t, err)
		return len(matches) > 0
	}
	require.False(t, batchExists())
	body, contentType, err := buildMultipart(map[string][]byte{"photo.jpg": NewTestJpeg(t, 160, 160)})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+entity.Admin.UserUID+"/upload/"+name, body)
	req.Header.Set("Content-Type", contentType)
	header.SetAuthorization(req, token)
	done := make(chan *httptest.ResponseRecorder, 1)
	mutex.UploadBatches.Lock()
	locked := true
	unlock := func() {
		if locked {
			locked = false
			mutex.UploadBatches.Unlock()
		}
	}
	// Runs before the cleanup above, so the request finishes before options and folders are restored.
	t.Cleanup(func() {
		unlock()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Error("upload request did not finish")
		}
	})
	var finished atomic.Bool
	go func() {
		response := httptest.NewRecorder()
		app.ServeHTTP(response, req)
		finished.Store(true)
		done <- response
	}()
	require.Eventually(t, func() bool { return finished.Load() || uploadWaitsForLifecycleLock() }, 10*time.Second, time.Millisecond)
	if finished.Load() {
		early := <-done
		done <- early
		require.Fail(t, "request finished while the lifecycle lock was held", early.Body.String())
	}
	assert.False(t, batchExists(), "batch folder must not exist before the request holds the lifecycle lock")
	unlock()
	var response *httptest.ResponseRecorder
	select {
	case response = <-done:
		done <- response
	case <-time.After(30 * time.Second):
		require.Fail(t, "upload request did not finish")
	}
	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, batchExists())
}

// TestUploadProcessingDuringIndexing imports a staged image while an unrelated worker is active.
func TestUploadProcessingDuringIndexing(t *testing.T) {
	testentity.CleanupTestResetPhotoThumbCounts(t)
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}
	app, router, conf := NewApiTest()
	options, mode, flag := *conf.Options(), conf.AuthMode(), mutex.UserUploads.Load()
	t.Cleanup(func() { *conf.Options() = options; conf.SetAuthMode(mode); mutex.UserUploads.Store(flag) })
	conf.SetAuthMode(config.AuthModePasswd)
	conf.Options().StoragePath = t.TempDir()
	conf.Options().OriginalsPath = t.TempDir()
	conf.Options().SidecarPath = t.TempDir()
	conf.Options().ImportAllow = ""
	conf.Options().UploadNSFW = true
	SetTestUploadAllow(t, "jpg")
	UploadUserFiles(router)
	ProcessUserUpload(router)
	user := entity.UserFixtures.Pointer("alice")
	session := clientCredentialSession(t, conf, "client", "*", user)
	token := rnd.Base36(10)
	path := "/api/v1/users/" + user.UserUID + "/upload/" + token
	body, contentType, err := buildMultipart(map[string][]byte{"upload.jpg": NewTestJpeg(t, 197, 131)})
	require.NoError(t, err)
	require.NoError(t, mutex.IndexWorker.Start())
	t.Cleanup(mutex.IndexWorker.Stop)
	req := httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", contentType)
	header.SetAuthorization(req, session.AuthToken())
	response := httptest.NewRecorder()
	app.ServeHTTP(response, req)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	filename := filepath.Join(conf.UsersStoragePath(), user.UserUID, fs.UploadDir, uploadBatchName(session, token), "upload.jpg")
	require.FileExists(t, filename)
	hash := fs.Hash(filename)
	testentity.CleanupTestRemoveKeywords(t, "purple")
	testentity.CleanupTestSaveSubjects(t, "dangling", "jane-doe")
	t.Cleanup(func() {
		file, err := entity.FirstFileByHash(hash)
		if err != nil {
			return
		}
		require.NoError(t, entity.UnscopedDb().Unscoped().Delete(&entity.PhotoAlbum{}, "photo_uid = ?", file.PhotoUID).Error)
		now := time.Now()
		albumSlug := fmt.Sprintf("%4d-%2d", now.Year(), now.Month())
		folderPath := fmt.Sprintf("%4d/%2d", now.Year(), now.Month())
		require.NoError(t, entity.UnscopedDb().Unscoped().Delete(&entity.Album{}, "album_slug = ?", albumSlug).Error)
		require.NoError(t, entity.UnscopedDb().Unscoped().Delete(&entity.Folder{}, "path = ? and root = ?", folderPath, "/").Error)
		require.NoError(t, entity.UnscopedDb().Unscoped().Delete(&entity.File{}, "photo_id = ?", file.PhotoID).Error)
		require.NoError(t, entity.UnscopedDb().Unscoped().Delete(&entity.Details{}, "photo_id = ?", file.PhotoID).Error)
		require.NoError(t, entity.UnscopedDb().Unscoped().Delete(&entity.Photo{}, "id = ?", file.PhotoID).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Face{}, "id is not null").Error)
		for _, f := range entity.FaceFixtures {
			require.NoError(t, entity.UnscopedDb().Create(&f).Error)
		}
		for _, m := range entity.MarkerFixtures {
			require.NoError(t, entity.UnscopedDb().Save(&m).Error)
		}
	})
	logger, ok := event.Log.(*logrus.Logger)
	require.True(t, ok)
	savedHooks := logger.ReplaceHooks(make(logrus.LevelHooks))
	t.Cleanup(func() { logger.ReplaceHooks(savedHooks) })
	hook := &uploadLifecycleHook{prefix: "import: moving main", t: t}
	logger.AddHook(hook)
	result := AuthenticatedRequestWithBody(app, http.MethodPut, path, `{}`, session.AuthToken())
	require.Equal(t, http.StatusOK, result.Code, result.Body.String())
	require.True(t, hook.seen, "nonempty import must run while holding lifecycle lock")
	file, err := entity.FirstFileByHash(hash)
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(conf.OriginalsPath(), file.FileName))
	_, err = os.Stat(filename)
	assert.True(t, os.IsNotExist(err))
	assert.True(t, mutex.IndexWorker.Running())
}

// uploadProcessingWaits reports whether a processing request is blocked on the lock of its batch.
func uploadProcessingWaits() bool {
	buf := make([]byte, 8<<20)
	stacks := string(buf[:runtime.Stack(buf, true)])
	for _, stack := range strings.Split(stacks, "\n\n") {
		if strings.Contains(stack, "sync.(*RWMutex).Lock(") && strings.Contains(stack, "mutex.BeginUploadProcessing(") && strings.Contains(stack, "api.ProcessUserUpload.func1(") {
			return true
		}
	}
	return false
}

// sha1Hex returns the SHA1 hash of the data as the index stores it for files.
func sha1Hex(data []byte) string {
	sum := sha1.Sum(data) //nolint:gosec // matches the file hash of the index
	return hex.EncodeToString(sum[:])
}

// deleteImportedHash removes the photo whose file has the hash, if one was imported.
func deleteImportedHash(hash string) {
	file, err := entity.FirstFileByHash(hash)
	if err != nil {
		return
	}
	entity.UnscopedDb().Unscoped().Delete(&entity.PhotoAlbum{}, "photo_uid = ?", file.PhotoUID)
	entity.UnscopedDb().Unscoped().Delete(&entity.File{}, "photo_id = ?", file.PhotoID)
	entity.UnscopedDb().Unscoped().Delete(&entity.Details{}, "photo_id = ?", file.PhotoID)
	entity.UnscopedDb().Unscoped().Delete(&entity.Photo{}, "id = ?", file.PhotoID)
}

// TestProcessUserUploadWaitsForUploads checks that processing waits for the running upload requests of its
// batch and imports only the files they accepted, while upload requests of one batch still run in parallel.
func TestProcessUserUploadWaitsForUploads(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}
	testentity.CleanupTestResetPhotoThumbCounts(t)
	testentity.CleanupTestSaveAlbums(t, "california-usa", "california-duplicate-1", "california-duplicate-2")
	testentity.CleanupTestSaveFaces(t, "actress-1", "actor-1", "john-doe", "fa-gr", "joe-biden", "jane-doe")
	testentity.CleanupTestSaveFolders(t, "2007/12", "1990/04")
	testentity.CleanupTestSaveMarkers(t, "ms6sg6b14ahkyd24", "actress-a-2", "actress-a-3", "actor-a-1", "actor-a-2", "actor-a-3", "actor-a-4", "1000003-4", "1000003-5", "1000003-2", "1000003-6", "ma-ba-1", "fa-gr-1", "fa-gr-2", "fa-gr-3", "actress-a-1")
	testentity.CleanupTestSaveSubjects(t, "dangling")
	app, router, conf := NewApiTest()
	options, mode, flag := *conf.Options(), conf.AuthMode(), mutex.UserUploads.Load()
	t.Cleanup(func() { *conf.Options() = options; conf.SetAuthMode(mode); mutex.UserUploads.Store(flag) })
	conf.SetAuthMode(config.AuthModePasswd)
	conf.Options().StoragePath = t.TempDir()
	conf.Options().OriginalsPath = t.TempDir()
	conf.Options().SidecarPath = t.TempDir()
	conf.Options().ImportAllow = ""
	conf.Options().UploadNSFW = false
	conf.Options().UploadAllow = "jpg"
	UploadUserFiles(router)
	ProcessUserUpload(router)
	user := entity.UserFixtures.Pointer("alice")
	session := clientCredentialSession(t, conf, "client", "*", user)
	token := rnd.Base36(10)
	path := "/api/v1/users/" + user.UserUID + "/upload/" + token
	rejected, accepted := NewTestJpeg(t, 211, 137), NewTestJpeg(t, 173, 149)
	rejectedHash, acceptedHash := sha1Hex(rejected), sha1Hex(accepted)
	require.NotEqual(t, rejectedHash, acceptedHash)
	t.Cleanup(func() { deleteImportedHash(rejectedHash); deleteImportedHash(acceptedHash) })

	// Screening of the rejected file blocks until released and then rejects it.
	screening, release := make(chan struct{}), make(chan struct{})
	var released atomic.Bool
	releaseScreening := func() {
		if released.CompareAndSwap(false, true) {
			close(release)
		}
	}
	t.Cleanup(releaseScreening)
	stubNSFW(t, nil, nil)
	vision.SetNSFWUploadFunc(func(files vision.Files, _ media.Src) ([]nsfw.Result, error) {
		if len(files) == 1 && filepath.Base(files[0]) == "rejected.jpg" {
			close(screening)
			<-release
			return []nsfw.Result{nsfw.NewResult(0.99, nsfw.DefaultThreshold)}, nil
		}
		return []nsfw.Result{nsfw.NewResult(0.01, nsfw.DefaultThreshold)}, nil
	})
	post := func(name string, data []byte) *httptest.ResponseRecorder {
		body, contentType, err := buildMultipart(map[string][]byte{name: data})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, path, body)
		req.Header.Set("Content-Type", contentType)
		header.SetAuthorization(req, session.AuthToken())
		response := httptest.NewRecorder()
		app.ServeHTTP(response, req)
		return response
	}

	rejectedDone := make(chan *httptest.ResponseRecorder, 1)
	go func() { rejectedDone <- post("rejected.jpg", rejected) }()
	select {
	case <-screening:
	case <-time.After(30 * time.Second):
		require.FailNow(t, "screening did not start")
	}
	stagedName := filepath.Join(conf.UsersStoragePath(), user.UserUID, fs.UploadDir, uploadBatchName(session, token), "rejected.jpg")
	require.FileExists(t, stagedName, "the file must be staged while it is screened")

	// Another upload request of the batch completes while the first one is still running.
	acceptedDone := make(chan *httptest.ResponseRecorder, 1)
	go func() { acceptedDone <- post("accepted.jpg", accepted) }()
	var response *httptest.ResponseRecorder
	select {
	case response = <-acceptedDone:
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	case <-time.After(30 * time.Second):
		releaseScreening()
		require.FailNow(t, "upload requests of one batch must run in parallel")
	}

	processDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		processDone <- AuthenticatedRequestWithBody(app, http.MethodPut, path, `{}`, session.AuthToken())
	}()
	require.Eventually(t, func() bool { return len(processDone) > 0 || uploadProcessingWaits() }, 10*time.Second, time.Millisecond)
	assert.Empty(t, processDone, "processing must wait for the running upload request")
	assert.Zero(t, mutex.UploadWorkersBusy(conf.UploadWorkers()), "processing must not hold an upload slot while it waits for the batch lock")

	releaseScreening()
	select {
	case response = <-rejectedDone:
		assert.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
	case <-time.After(30 * time.Second):
		require.FailNow(t, "upload request did not finish")
	}
	select {
	case response = <-processDone:
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	case <-time.After(60 * time.Second):
		require.FailNow(t, "processing request did not finish")
	}
	_, err := entity.FirstFileByHash(acceptedHash)
	assert.NoError(t, err, "the accepted file must be imported")
	_, err = entity.FirstFileByHash(rejectedHash)
	assert.Error(t, err, "the rejected file must never be imported")
	assert.NoFileExists(t, stagedName)
}

// TestDiscardUnscreenedUploads checks that the files are removed and missing files are ignored.
func TestDiscardUnscreenedUploads(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		hook := captureLog(t)
		dir := t.TempDir()
		saved := filepath.Join(dir, "saved.jpg")
		require.NoError(t, os.WriteFile(saved, []byte("saved"), fs.ModeFile))
		discardUnscreenedUploads([]string{saved, filepath.Join(dir, "missing.jpg")})
		assert.NoFileExists(t, saved)
		assert.Empty(t, hook.AllEntries())
	})
	t.Run("ExtractedFolder", func(t *testing.T) {
		hook := captureLog(t)
		dir := filepath.Join(t.TempDir(), "nested")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		file := filepath.Join(dir, "photo.jpg")
		require.NoError(t, os.WriteFile(file, []byte("photo"), fs.ModeFile))
		discardUnscreenedUploads([]string{dir, file})
		assert.NoDirExists(t, dir)
		assert.Empty(t, hook.AllEntries())
	})
	t.Run("NameTooLong", func(t *testing.T) {
		hook := captureLog(t)
		discardUnscreenedUploads([]string{filepath.Join(t.TempDir(), strings.Repeat("a", 300)+".jpg")})
		assert.Empty(t, hook.AllEntries())
	})
	t.Run("RemoveError", func(t *testing.T) {
		hook := captureLog(t)
		dir := filepath.Join(t.TempDir(), "folder.jpg")
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "child"), fs.ModeDir))
		discardUnscreenedUploads([]string{dir})
		assert.DirExists(t, dir)
		require.Len(t, hook.AllEntries(), 1)
		assert.Equal(t, "upload: failed to remove unscreened file folder.jpg", hook.LastEntry().Message)
	})
}

// TestUploadUserFilesDiscardsUnscreenedFiles checks that a request ending before its files were screened
// leaves none of them staged.
func TestUploadUserFilesDiscardsUnscreenedFiles(t *testing.T) {
	for _, tc := range []struct {
		name           string
		panic, archive bool
	}{
		{"SaveError", false, false},
		{"Panic", true, false},
		{"Archive", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, router, conf := NewApiTest()
			options, flag := *conf.Options(), mutex.UserUploads.Load()
			t.Cleanup(func() { *conf.Options() = options; mutex.UserUploads.Store(flag) })
			conf.Options().ReadOnly = false
			conf.Options().UploadNSFW = false
			conf.Options().UploadAllow = "jpg,zip"
			conf.Options().UploadArchives = true
			UploadUserFiles(router)
			authToken := AuthenticateAdmin(t, app, router)
			stubNSFW(t, []nsfw.Result{nsfw.NewResult(0.99, nsfw.DefaultThreshold)}, nil)
			token := "unscreened" + strings.ToLower(tc.name)
			base := filepath.Join(conf.UserStoragePath(entity.Admin.UserUID), fs.UploadDir)
			t.Cleanup(func() { removeUploadDirsForToken(t, base, token) })
			second := strings.Repeat("a", 300) + ".jpg"
			var logHook *logtest.Hook
			if !tc.panic {
				logHook = captureLog(t)
			}
			if tc.panic {
				second = "second.jpg"
				hook := &uploadLifecycleHook{prefix: "upload: saved second.jpg", panicAfter: true, t: t}
				logger := logrus.New()
				logger.SetLevel(logrus.DebugLevel)
				logger.SetOutput(io.Discard)
				logger.AddHook(hook)
				savedLog := log
				log = logger
				t.Cleanup(func() { log = savedLog })
			}
			firstName, first := "first.jpg", NewTestJpeg(t, 160, 160)
			if tc.archive {
				firstName, first = "first.zip", buildZipWithDirsAndFiles([]string{"nested"}, map[string][]byte{"nested/first.jpg": first})
			}
			body, contentType, err := buildMultipartTwo(firstName, first, second, NewTestJpeg(t, 120, 120))
			require.NoError(t, err)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/users/"+entity.Admin.UserUID+"/upload/"+token, body)
			req.Header.Set("Content-Type", contentType)
			header.SetAuthorization(req, authToken)
			response := httptest.NewRecorder()
			if tc.panic {
				assert.Panics(t, func() { app.ServeHTTP(response, req) })
			} else {
				app.ServeHTTP(response, req)
				assert.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
			}
			require.NotEmpty(t, uploadBatchDirName(base, token), "the batch folder must have been created")
			assert.Empty(t, findUploadedFilesForToken(t, base, token), "files that were not screened must not stay staged")
			if logHook != nil {
				for _, entry := range logHook.AllEntries() {
					assert.NotContains(t, entry.Message, "failed to remove unscreened file")
				}
			}
		})
	}
}
