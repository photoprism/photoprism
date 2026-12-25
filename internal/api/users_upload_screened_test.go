package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/nsfw"
	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/mutex"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/i18n"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// stubNSFWByName decides on uploads by their name and returns the names of the files screened so far.
func stubNSFWByName(t *testing.T) (screened func() []string) {
	t.Helper()
	stubNSFW(t, nil, nil)
	var names []string

	vision.SetNSFWUploadFunc(func(files vision.Files, _ media.Src) ([]nsfw.Result, error) {
		name := filepath.Base(files[0])
		names = append(names, name)

		switch {
		case strings.HasPrefix(name, "unsafe"):
			return []nsfw.Result{nsfw.NewResult(0.99, nsfw.DefaultThreshold)}, nil
		case strings.HasPrefix(name, "undecided"):
			return []nsfw.Result{nsfw.Unavailable("no decision")}, nil
		default:
			return []nsfw.Result{nsfw.NewResult(0.01, nsfw.DefaultThreshold)}, nil
		}
	})

	return func() []string { return names }
}

func TestStagedFileState(t *testing.T) {
	dir := t.TempDir()
	fileName := filepath.Join(dir, "a.jpg")
	require.NoError(t, os.WriteFile(fileName, []byte("data"), fs.ModeFile))
	require.NoError(t, os.Symlink(fileName, filepath.Join(dir, "link.jpg")))

	state, ok := stagedFileState(fileName)
	assert.True(t, ok)
	assert.Equal(t, int64(4), state.size)
	assert.False(t, state.modTime.IsZero())

	for _, name := range []string{"link.jpg", "missing.jpg", "."} {
		_, ok = stagedFileState(filepath.Join(dir, name))
		assert.False(t, ok, name)
	}
}

func TestRecordScreenedUploads(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	first, second := filepath.Join(dir, "a.jpg"), filepath.Join(dir, "sub", "b.jpg")
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), fs.ModeDir))
	t.Cleanup(func() { forgetScreenedUploads(dir) })

	// record writes the file and records it as screened.
	record := func(t *testing.T, fileName, data string) {
		t.Helper()
		require.NoError(t, os.WriteFile(fileName, []byte(data), fs.ModeFile))
		state, ok := stagedFileState(fileName)
		require.True(t, ok)
		recordScreenedUploads(dir, screenedFiles{fs.RelName(fileName, dir): state})
	}

	// unscreened returns the names of the staged files without a record.
	unscreened := func(t *testing.T) []string {
		t.Helper()
		files, err := unscreenedUploads(dir)
		require.NoError(t, err)
		return files
	}

	require.NoError(t, os.WriteFile(first, []byte("first"), fs.ModeFile))
	assert.Equal(t, []string{first}, unscreened(t))

	// The files of several requests are recorded together.
	record(t, first, "first")
	record(t, second, "second")
	assert.Empty(t, unscreened(t))

	// The record belongs to the batch folder.
	require.NoError(t, os.WriteFile(filepath.Join(other, "a.jpg"), []byte("first"), fs.ModeFile))
	files, err := unscreenedUploads(other)
	require.NoError(t, err)
	assert.Len(t, files, 1)

	// A file with another size or modification time has no record.
	info, err := os.Stat(first)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(first, []byte("other content"), fs.ModeFile))
	require.NoError(t, os.Chtimes(first, info.ModTime(), info.ModTime()))
	assert.Equal(t, []string{first}, unscreened(t))
	record(t, first, "first")
	later := time.Now().Add(time.Second)
	require.NoError(t, os.Chtimes(second, later, later))
	assert.Equal(t, []string{second}, unscreened(t))

	// Files that are gone or have changed are dropped from the record.
	assert.Len(t, findScreenedUploads(dir), 1)
	require.NoError(t, os.Remove(second))
	assert.Empty(t, unscreened(t))
	require.NoError(t, os.Remove(first))
	assert.Empty(t, unscreened(t))
	assert.Empty(t, findScreenedUploads(dir))

	record(t, first, "first")
	recordScreenedUploads(dir, nil)
	assert.Empty(t, unscreened(t))
	forgetScreenedUploads(dir)
	assert.Equal(t, []string{first}, unscreened(t))

	_, err = unscreenedUploads(filepath.Join(dir, "missing"))
	assert.Error(t, err)
}

func TestScreenUpload(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) string {
		fileName := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(fileName, []byte(data), fs.ModeFile))
		return fileName
	}

	t.Run("Decisions", func(t *testing.T) {
		stubNSFWByName(t)
		screened := screenedFiles{}
		assert.Equal(t, nsfw.StatusSafe, screenUpload(dir, write("safe.jpg", "a"), screened))
		assert.Equal(t, nsfw.StatusUnavailable, screenUpload(dir, write("undecided.jpg", "b"), screened))
		assert.Equal(t, nsfw.StatusUnsafe, screenUpload(dir, write("unsafe.jpg", "c"), screened))
		assert.Len(t, screened, 2)
		assert.NotContains(t, screened, "unsafe.jpg")
	})
	t.Run("ReplacedMeanwhile", func(t *testing.T) {
		stubNSFW(t, nil, nil)
		fileName := write("replaced.jpg", "a")
		vision.SetNSFWUploadFunc(func(vision.Files, media.Src) ([]nsfw.Result, error) {
			write("replaced.jpg", "other content")
			return []nsfw.Result{nsfw.NewResult(0.01, nsfw.DefaultThreshold)}, nil
		})
		screened := screenedFiles{}
		t.Cleanup(func() { forgetScreenedUploads(dir) })

		assert.Equal(t, nsfw.StatusSafe, screenUpload(dir, fileName, screened))
		recordScreenedUploads(dir, screened)
		files, err := unscreenedUploads(dir)
		require.NoError(t, err)
		assert.Contains(t, files, fileName)
	})
}

// uploadScreeningTest sends upload and processing requests for the batches of one session.
type uploadScreeningTest struct {
	request func(t *testing.T, method, token string, files map[string][]byte) *httptest.ResponseRecorder
	stage   func(t *testing.T, token, name string, data []byte) (fileName string)
	conf    *config.Config
}

// newUploadScreeningTest returns the requests for a new session with storage folders of its own.
func newUploadScreeningTest(t *testing.T) uploadScreeningTest {
	t.Helper()
	app, router, conf := NewApiTest()
	options, mode, flag := *conf.Options(), conf.AuthMode(), mutex.UserUploads.Load()
	t.Cleanup(func() { *conf.Options() = options; conf.SetAuthMode(mode); mutex.UserUploads.Store(flag) })
	conf.SetAuthMode(config.AuthModePasswd)
	conf.Options().StoragePath, conf.Options().OriginalsPath, conf.Options().SidecarPath = t.TempDir(), t.TempDir(), t.TempDir()
	conf.Options().ImportAllow, conf.Options().UploadAllow = "", "jpg, xmp, zip"
	conf.Options().UploadNSFW, conf.Options().UploadArchives = false, true
	UploadUserFiles(router)
	ProcessUserUpload(router)
	user := entity.UserFixtures.Pointer("alice")
	session := clientCredentialSession(t, conf, "client", "*", user)

	// request sends a request for the batch.
	request := func(t *testing.T, method, token string, files map[string][]byte) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/users/"+user.UserUID+"/upload/"+token, strings.NewReader(`{}`))

		if files != nil {
			body, contentType, err := buildMultipart(files)
			require.NoError(t, err)
			req = httptest.NewRequest(method, "/api/v1/users/"+user.UserUID+"/upload/"+token, body)
			req.Header.Set("Content-Type", contentType)
		}

		header.SetAuthorization(req, session.AuthToken())
		response := httptest.NewRecorder()
		app.ServeHTTP(response, req)
		return response
	}

	// stage returns the staged name of a file, and writes it if there is data.
	stage := func(t *testing.T, token, name string, data []byte) string {
		t.Helper()
		fileName := filepath.Join(conf.UsersStoragePath(), user.UserUID, fs.UploadDir, uploadBatchName(session, token), name)

		if data != nil {
			require.NoError(t, os.MkdirAll(filepath.Dir(fileName), fs.ModeDir))
			require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		}

		return fileName
	}

	return uploadScreeningTest{request: request, stage: stage, conf: conf}
}

// TestScreenStagedUploads checks how processing refuses staged files, and which files upload requests record.
func TestScreenStagedUploads(t *testing.T) {
	test := newUploadScreeningTest(t)
	picture := NewTestJpeg(t, 157, 101)

	t.Run("Refused", func(t *testing.T) {
		stubNSFWByName(t)
		token := rnd.Base36(10)
		kept := test.stage(t, token, "safe.jpg", picture)
		refused := test.stage(t, token, filepath.Join("sub", "unsafe.jpg"), picture)
		t.Cleanup(func() { forgetScreenedUploads(filepath.Dir(kept)) })

		response := test.request(t, http.MethodPut, token, nil)

		require.Equal(t, http.StatusForbidden, response.Code)
		assert.Contains(t, response.Body.String(), i18n.Msg(i18n.ErrOffensiveUpload))
		assert.NoFileExists(t, refused)
		assert.FileExists(t, kept)
		files, err := unscreenedUploads(filepath.Dir(kept))
		require.NoError(t, err)
		assert.Empty(t, files)
	})
	t.Run("Checked", func(t *testing.T) {
		// The checks of an upload request come first, so files that fail them are not screened.
		screened := stubNSFWByName(t)
		token := rnd.Base36(10)
		kept := test.stage(t, token, "unsafe.jpg", picture)
		test.stage(t, token, "excluded.png", picture)
		test.stage(t, token, "mismatch.jpg", []byte("This is a text file."))
		test.stage(t, token, "archive.zip", buildZipWithDirsAndFiles(nil, map[string][]byte{"a.jpg": picture}))
		test.stage(t, token, "unknown.xyz", []byte("data"))

		require.Equal(t, http.StatusForbidden, test.request(t, http.MethodPut, token, nil).Code)

		assert.Equal(t, []string{"unsafe.jpg"}, screened())
		entries, err := os.ReadDir(filepath.Dir(kept))
		require.NoError(t, err)
		assert.Empty(t, entries)
	})
	t.Run("NotDeletable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("file permissions do not apply to root")
		}

		stubNSFWByName(t)
		token := rnd.Base36(10)
		unsafe := test.stage(t, token, "unsafe.jpg", picture)
		fileName := test.stage(t, token, filepath.Join("z", "excluded.png"), picture)
		require.NoError(t, os.Chmod(filepath.Dir(fileName), 0o500))       //nolint:gosec // folder without write permission
		t.Cleanup(func() { _ = os.Chmod(filepath.Dir(fileName), 0o700) }) //nolint:gosec // restored for the cleanup

		require.Equal(t, http.StatusInternalServerError, test.request(t, http.MethodPut, token, nil).Code)

		assert.FileExists(t, fileName)
		assert.NoFileExists(t, unsafe)
	})
	t.Run("Recorded", func(t *testing.T) {
		// Archive entries in subfolders and sidecars are recorded like other files.
		stubNSFWByName(t)
		token := rnd.Base36(10)
		archive := buildZipWithDirsAndFiles([]string{"a/", "a/b/"}, map[string][]byte{"a/b/nested.jpg": picture, "a/b/nested.xmp": []byte("<x:xmpmeta xmlns:x=\"adobe:ns:meta/\"/>")})

		require.Equal(t, http.StatusOK, test.request(t, http.MethodPost, token, map[string][]byte{"files.zip": archive, "plain.jpg": picture}).Code)

		dir := filepath.Dir(test.stage(t, token, "plain.jpg", nil))
		t.Cleanup(func() { forgetScreenedUploads(dir) })
		files, err := unscreenedUploads(dir)
		require.NoError(t, err)
		assert.Empty(t, files)
		recorded := findScreenedUploads(dir)
		assert.Len(t, recorded, 3)
		assert.Contains(t, recorded, filepath.Join("a", "b", "nested.jpg"))
	})
	t.Run("NoRecordWhenOff", func(t *testing.T) {
		test.conf.Options().UploadNSFW = true
		t.Cleanup(func() { test.conf.Options().UploadNSFW = false })
		screened := stubNSFWByName(t)
		token := rnd.Base36(10)

		require.Equal(t, http.StatusOK, test.request(t, http.MethodPost, token, map[string][]byte{"plain.jpg": picture}).Code)

		assert.Empty(t, screened())
		assert.Empty(t, findScreenedUploads(filepath.Dir(test.stage(t, token, "plain.jpg", nil))))
	})
	t.Run("Discarded", func(t *testing.T) {
		stubNSFWByName(t)
		token := rnd.Base36(10)
		require.Equal(t, http.StatusOK, test.request(t, http.MethodPost, token, map[string][]byte{"plain.jpg": picture}).Code)
		fileName := test.stage(t, token, "plain.jpg", nil)
		require.Len(t, findScreenedUploads(filepath.Dir(fileName)), 1)

		// A staged symbolic link discards the batch.
		require.NoError(t, os.Symlink(fileName, filepath.Join(filepath.Dir(fileName), "link.jpg")))
		require.Equal(t, http.StatusBadRequest, test.request(t, http.MethodPut, token, nil).Code)

		assert.NoDirExists(t, filepath.Dir(fileName))
		assert.Empty(t, findScreenedUploads(filepath.Dir(fileName)))
	})
}

// TestProcessUserUploadScreening checks that processing screens the staged files no upload request has screened, and
// no other files.
func TestProcessUserUploadScreening(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	test := newUploadScreeningTest(t)
	conf, stage, size := test.conf, test.stage, 0

	// request sends a request for the batch and returns the status code.
	request := func(t *testing.T, method, token string, files map[string][]byte) int {
		t.Helper()
		return test.request(t, method, token, files).Code
	}

	// picture returns a new JPEG and a function that reports whether it was imported.
	picture := func(t *testing.T) (data []byte, imported func() bool) {
		t.Helper()
		size += 2
		data = NewTestJpeg(t, 301+size, 199)
		hash := sha1Hex(data)
		t.Cleanup(func() { deleteImportedHash(hash) })
		return data, func() bool { _, err := entity.FirstFileByHash(hash); return err == nil }
	}

	t.Run("ScreenedOnce", func(t *testing.T) {
		conf.Options().UploadNSFW = false
		screened := stubNSFWByName(t)
		token := rnd.Base36(10)
		first, firstImported := picture(t)
		second, secondImported := picture(t)

		require.Equal(t, http.StatusOK, request(t, http.MethodPost, token, map[string][]byte{"first.jpg": first}))
		require.Equal(t, http.StatusOK, request(t, http.MethodPost, token, map[string][]byte{"undecided.jpg": second}))
		require.Equal(t, http.StatusOK, request(t, http.MethodPut, token, nil))

		assert.Equal(t, []string{"first.jpg", "undecided.jpg"}, screened())
		assert.True(t, firstImported())
		assert.True(t, secondImported())
		assert.NoDirExists(t, filepath.Dir(stage(t, token, "first.jpg", nil)))
		assert.Empty(t, findScreenedUploads(filepath.Dir(stage(t, token, "first.jpg", nil))))
	})
	t.Run("Unscreened", func(t *testing.T) {
		conf.Options().UploadNSFW = false
		screened := stubNSFWByName(t)
		token := rnd.Base36(10)
		first, firstImported := picture(t)
		second, secondImported := picture(t)
		third, thirdImported := picture(t)
		require.Equal(t, http.StatusOK, request(t, http.MethodPost, token, map[string][]byte{"first.jpg": first}))
		stage(t, token, "second.jpg", second)
		refused := stage(t, token, filepath.Join("sub", "unsafe.jpg"), third)

		// The refused file is deleted, and nothing is imported yet.
		require.Equal(t, http.StatusForbidden, request(t, http.MethodPut, token, nil))
		assert.Equal(t, []string{"first.jpg", "second.jpg", "unsafe.jpg"}, screened())
		assert.NoFileExists(t, refused)
		assert.False(t, firstImported())

		// Another request imports the other files without screening them again.
		require.Equal(t, http.StatusOK, request(t, http.MethodPut, token, nil))
		assert.Len(t, screened(), 3)
		assert.True(t, firstImported())
		assert.True(t, secondImported())
		assert.False(t, thirdImported())
	})
	t.Run("Undecided", func(t *testing.T) {
		conf.Options().UploadNSFW = false
		stubNSFWByName(t)
		prevAudit := event.AuditLog
		logger, hook := logtest.NewNullLogger()
		event.AuditLog = logger
		t.Cleanup(func() { event.AuditLog = prevAudit })
		token := rnd.Base36(10)
		data, imported := picture(t)
		stage(t, token, "undecided.jpg", data)

		require.Equal(t, http.StatusOK, request(t, http.MethodPut, token, nil))

		audited := ""
		for _, entry := range hook.AllEntries() {
			audited += entry.Message + "\n"
		}
		assert.Contains(t, audited, "upload files › admitted without a screening decision")
		assert.True(t, imported())
	})
	t.Run("Replaced", func(t *testing.T) {
		conf.Options().UploadNSFW = false
		screened := stubNSFWByName(t)
		token := rnd.Base36(10)
		first, _ := picture(t)
		second, imported := picture(t)
		require.Equal(t, http.StatusOK, request(t, http.MethodPost, token, map[string][]byte{"first.jpg": first}))
		stage(t, token, "first.jpg", second)

		require.Equal(t, http.StatusOK, request(t, http.MethodPut, token, nil))

		assert.Equal(t, []string{"first.jpg", "first.jpg"}, screened())
		assert.True(t, imported())
	})
	t.Run("ScreeningOff", func(t *testing.T) {
		conf.Options().UploadNSFW = true
		screened := stubNSFWByName(t)
		token := rnd.Base36(10)
		data, imported := picture(t)
		stage(t, token, "unsafe.jpg", data)

		require.Equal(t, http.StatusOK, request(t, http.MethodPut, token, nil))

		assert.Empty(t, screened())
		assert.True(t, imported())
	})
}
