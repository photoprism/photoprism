package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
)

// webDAVActivityTest sends requests to the WebDAV routes of a config of its own.
type webDAVActivityTest struct {
	conf   *config.Config
	router *gin.Engine
}

// newWebDAVActivityTest registers the WebDAV routes for a test.
func newWebDAVActivityTest(t *testing.T, readOnly bool) *webDAVActivityTest {
	t.Helper()

	conf := newWebDAVTestConfig(t)
	require.NoError(t, conf.CreateDirectories())
	conf.Options().ReadOnly = readOnly
	conf.SetAuthMode(config.AuthModePasswd)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	registerWebDAVRoutes(router, conf)

	return &webDAVActivityTest{conf: conf, router: router}
}

// stoppedWriter is a client that closes the connection after the first bytes.
type stoppedWriter struct {
	*httptest.ResponseRecorder
}

// Write accepts the first bytes only.
func (w *stoppedWriter) Write(b []byte) (int, error) {
	n, _ := w.ResponseRecorder.Write(b[:min(len(b), 100)])

	return n, io.ErrClosedPipe
}

// send sends a request and returns the response.
func (w *webDAVActivityTest) send(method, path, body string, h ...string) *httptest.ResponseRecorder {
	r := httptest.NewRecorder()
	w.router.ServeHTTP(r, w.request(method, path, body, h...))

	return r
}

// request returns a request of the account with the app password "alice_token_webdav", unless the headers name another one.
func (w *webDAVActivityTest) request(method, path, body string, h ...string) *http.Request {
	req := httptest.NewRequest(method, w.conf.BaseUri(path), strings.NewReader(body))
	sess := entity.SessionFixtures.Get("alice_token_webdav")
	header.SetAuthorization(req, sess.AuthToken())

	for i := 0; i+1 < len(h); i += 2 {
		req.Header.Set(h[i], h[i+1])
	}

	return req
}

// TestWebDAVActivity checks which requests are recorded, and with which values.
func TestWebDAVActivity(t *testing.T) {
	dav := newWebDAVActivityTest(t, false)
	alice := entity.FindUserByName("alice")
	photo := entity.PhotoFixtures.Get("Photo04")
	log := activitytest.Start(t)
	webdavLogins.Reset()
	t.Cleanup(webdavLogins.Reset)

	require.Equal(t, http.StatusMultiStatus, dav.send(header.MethodPropfind, "/originals/", "", "Depth", "0").Code)
	assert.Equal(t, []string{"session/login"}, activitytest.Names(log.Events()), "browsing is not recorded")

	// addFile adds a file of the picture to the index.
	addFile := func(t *testing.T, name string) *entity.File {
		file := &entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileRoot: entity.RootOriginals, FileName: name, FileHash: "webdav-activity-" + name}
		require.NoError(t, file.Create())
		t.Cleanup(func() { entity.UnscopedDb().Unscoped().Delete(file) })

		return file
	}

	t.Run("Put", func(t *testing.T) {
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/a.txt", "hello").Code)
		e := log.One(activity.ChannelWebDAV, activity.ActionUpload)
		assert.Equal(t, []any{"alice", alice.UserUID, "webdav", "succeeded", "a.txt", http.StatusCreated}, []any{e.UserName, e.OwnerUID, e.Source, e.Outcome, e.Path, e.Status})
		assert.Equal(t, map[string]any{"root": "originals", "size": 5.0, "replaced": false}, e.Values)
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/a.txt", "again!").Code)
		e = log.One(activity.ChannelWebDAV, activity.ActionUpload)
		assert.Equal(t, []any{6.0, true}, []any{e.Values["size"], e.Values["replaced"]})
	})
	t.Run("Import", func(t *testing.T) {
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/import/b.txt", "hello").Code)
		assert.Equal(t, "import", log.One(activity.ChannelWebDAV, activity.ActionUpload).Values["root"])
	})
	t.Run("Mkcol", func(t *testing.T) {
		require.Equal(t, http.StatusCreated, dav.send(header.MethodMkcol, "/originals/folder", "").Code)
		assert.Equal(t, "folder", log.One(activity.ChannelWebDAV, activity.ActionMkcol).Path)
		require.Equal(t, http.StatusMethodNotAllowed, dav.send(header.MethodMkcol, "/originals/folder/", "").Code)
		require.Equal(t, http.StatusMethodNotAllowed, dav.send(header.MethodMkcol, "/originals/", "").Code)
		assert.Empty(t, log.Events(), "sync apps create folders that exist")
		require.Equal(t, http.StatusMethodNotAllowed, dav.send(header.MethodMkcol, "/originals/a.txt", "").Code)
		assert.Equal(t, "failed", log.One(activity.ChannelWebDAV, activity.ActionMkcol).Outcome, "a file has this name")
	})
	t.Run("CopyAndMove", func(t *testing.T) {
		file := addFile(t, "folder/c.txt")
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/folder/c.txt", "hello").Code)
		log.Events()

		dest := func(name string) string {
			return "http://user:secret@example.com" + dav.conf.BaseUri("/originals/"+name)
		}
		require.Equal(t, http.StatusCreated, dav.send(header.MethodCopy, "/originals/folder/c.txt", "", "Destination", dest("d.txt")).Code)
		e := log.One(activity.ChannelWebDAV, activity.ActionCopy)
		assert.Equal(t, map[string]any{"root": "originals", "destination": "d.txt", "replaced": false, "count": 1.0}, e.Values)
		assert.Contains(t, e.Targets, file.FileUID)
		assert.Contains(t, e.Targets, photo.PhotoUID)
		assert.NotContains(t, e.JSON(), "secret")

		require.Equal(t, http.StatusNoContent, dav.send(header.MethodMove, "/originals/folder", "", "Destination", dest("d.txt"), "Overwrite", "T").Code)
		e = log.One(activity.ChannelWebDAV, activity.ActionMove)
		assert.Equal(t, []any{"folder", true, true, 1.0}, []any{e.Path, e.Values["replaced"], e.Values["folder"], e.Values["count"]})
		assert.Contains(t, e.Targets, file.FileUID)

		require.Equal(t, http.StatusPreconditionFailed, dav.send(header.MethodMove, "/originals/d.txt", "", "Destination", dest("a.txt"), "Overwrite", "F").Code)
		e = log.One(activity.ChannelWebDAV, activity.ActionMove)
		assert.Equal(t, []any{"failed", http.StatusPreconditionFailed}, []any{e.Outcome, e.Status})
		assert.Equal(t, map[string]any{"root": "originals", "destination": "a.txt"}, e.Values, "nothing was changed")
		assert.Empty(t, e.Targets)
	})
	t.Run("Replaced", func(t *testing.T) {
		// The files that a request destroys are named.
		dest := func(name string) string { return "http://example.com" + dav.conf.BaseUri("/originals/"+name) }
		full, empty := filepath.Join(dav.conf.OriginalsPath(), "full"), filepath.Join(dav.conf.OriginalsPath(), "empty")
		file := addFile(t, "full/sub/a.txt")

		// prepare creates a folder with a file and an empty one.
		prepare := func() {
			require.NoError(t, fs.MkdirAll(filepath.Join(full, "sub")))
			require.NoError(t, fs.MkdirAll(empty))
			require.NoError(t, os.WriteFile(filepath.Join(full, "sub", "a.txt"), []byte("x"), fs.ModeFile))
		}

		prepare()
		require.Equal(t, http.StatusNoContent, dav.send(header.MethodMove, "/originals/empty/", "", "Destination", dest("full"), "Overwrite", "T").Code)
		e := log.One(activity.ChannelWebDAV, activity.ActionMove)
		assert.Equal(t, map[string]any{"root": "originals", "destination": "full", "replaced": true, "folder": true, "count": 0.0, "replacedFiles": 1.0, "files": []any{"/full/sub/a.txt"}}, e.Values)
		assert.Contains(t, e.Targets, file.FileUID)

		// A move that is refused after the destination was removed is not a refusal.
		prepare()
		code := dav.send(header.MethodMove, "/originals/full", "", "Destination", dest("full/sub"), "Overwrite", "T").Code
		require.GreaterOrEqual(t, code, http.StatusBadRequest)
		e = log.One(activity.ChannelWebDAV, activity.ActionMove)
		assert.Equal(t, "failed", e.Outcome)

		if _, err := os.Stat(filepath.Join(full, "sub")); os.IsNotExist(err) {
			assert.Equal(t, []any{true, 1.0}, []any{e.Values["replaced"], e.Values["replacedFiles"]})
			assert.Contains(t, e.Targets, file.FileUID)
		} else {
			assert.NotContains(t, e.Values, "replaced")
		}

		// An upload names the picture whose file it replaces.
		prepare()
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/full/sub/a.txt", "new").Code)
		assert.Contains(t, log.One(activity.ChannelWebDAV, activity.ActionUpload).Targets, file.FileUID)

		// A copy without the content has no files.
		require.Equal(t, http.StatusCreated, dav.send(header.MethodCopy, "/originals/full", "", "Destination", dest("shallow"), "Depth", "0").Code)
		e = log.One(activity.ChannelWebDAV, activity.ActionCopy)
		assert.Equal(t, []any{0.0, true}, []any{e.Values["count"], e.Values["folder"]})
		assert.Empty(t, e.Targets)
	})
	t.Run("NothingChanged", func(t *testing.T) {
		// A request that is refused before the file is opened does not replace it.
		limit := dav.conf.Options().OriginalsLimit
		t.Cleanup(func() { dav.conf.Options().OriginalsLimit = limit })
		dav.conf.Options().OriginalsLimit = 1
		req := strings.Repeat("x", 1024*1024+1)
		require.Equal(t, http.StatusRequestEntityTooLarge, dav.send(header.MethodPut, "/originals/a.txt", req).Code)
		e := log.One(activity.ChannelWebDAV, activity.ActionUpload)
		assert.Equal(t, []any{"failed", map[string]any{"root": "originals"}}, []any{e.Outcome, e.Values})
		require.Equal(t, http.StatusBadGateway, dav.send(header.MethodMove, "/originals/a.txt", "", "Destination", "http://other.example/originals/b.txt").Code)
		assert.Equal(t, "failed", log.One(activity.ChannelWebDAV, activity.ActionMove).Outcome)
	})
	t.Run("OtherDestination", func(t *testing.T) {
		require.GreaterOrEqual(t, dav.send(header.MethodMove, "/originals/a.txt", "", "Destination", "user:secret@example.com/other").Code, http.StatusBadRequest)
		e := log.One(activity.ChannelWebDAV, activity.ActionMove)
		assert.NotContains(t, e.Values, "destination")
		assert.NotContains(t, e.JSON(), "secret")
	})
	t.Run("Proppatch", func(t *testing.T) {
		body := `<?xml version="1.0"?><D:propertyupdate xmlns:D="DAV:"><D:set><D:prop><x xmlns="t">1</x></D:prop></D:set></D:propertyupdate>`
		require.Equal(t, http.StatusMultiStatus, dav.send(header.MethodProppatch, "/originals/a.txt", body).Code)
		assert.Empty(t, log.Events(), "the server stores no properties")
	})
	t.Run("DriveLetter", func(t *testing.T) {
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/C:x.txt", "hello").Code)
		assert.Equal(t, 5.0, log.One(activity.ChannelWebDAV, activity.ActionUpload).Values["size"])
		require.Equal(t, http.StatusNoContent, dav.send(header.MethodDelete, "/originals/C:x.txt", "").Code)
		assert.Equal(t, 1.0, log.One(activity.ChannelWebDAV, activity.ActionDelete).Values["count"])
	})
	t.Run("EncodedName", func(t *testing.T) {
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/a%20b.txt", "hello").Code)
		assert.Equal(t, "a b.txt", log.One(activity.ChannelWebDAV, activity.ActionUpload).Path)
	})
	t.Run("Delete", func(t *testing.T) {
		require.NoError(t, fs.MkdirAll(filepath.Join(dav.conf.OriginalsPath(), "gone")))

		for i := range 3 {
			require.NoError(t, os.WriteFile(filepath.Join(dav.conf.OriginalsPath(), "gone", strconv.Itoa(i)+".txt"), []byte("x"), fs.ModeFile))
		}

		file := addFile(t, "gone/0.txt")
		require.Equal(t, http.StatusNoContent, dav.send(header.MethodDelete, "/originals/gone", "").Code)
		e := log.One(activity.ChannelWebDAV, activity.ActionDelete)
		assert.Equal(t, map[string]any{"root": "originals", "folder": true, "count": 3.0, "files": []any{"/gone/0.txt"}}, e.Values, "the indexed files are named")
		assert.Contains(t, e.Targets, file.FileUID)
		require.Equal(t, http.StatusNotFound, dav.send(header.MethodDelete, "/originals/gone", "").Code)
		assert.Equal(t, "failed", log.One(activity.ChannelWebDAV, activity.ActionDelete).Outcome)

		// The shared folder itself cannot be deleted, so its files are not named.
		require.Equal(t, http.StatusMethodNotAllowed, dav.send(header.MethodDelete, "/originals/", "").Code)
		e = log.One(activity.ChannelWebDAV, activity.ActionDelete)
		assert.Equal(t, "failed", e.Outcome)
		assert.Empty(t, e.Targets)
	})
	t.Run("LinkedFolder", func(t *testing.T) {
		// The files in a folder that is linked into the shared one are named.
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "0.txt"), []byte("x"), fs.ModeFile))
		require.NoError(t, os.Symlink(dir, filepath.Join(dav.conf.OriginalsPath(), "linked")))
		file := addFile(t, "linked/0.txt")
		require.Equal(t, http.StatusMethodNotAllowed, dav.send(header.MethodMkcol, "/originals/linked", "").Code)
		assert.Empty(t, log.Events(), "the folder exists")
		require.Equal(t, http.StatusNoContent, dav.send(header.MethodDelete, "/originals/linked", "").Code)
		e := log.One(activity.ChannelWebDAV, activity.ActionDelete)
		assert.Equal(t, []any{true, 1.0}, []any{e.Values["folder"], e.Values["count"]})
		assert.Contains(t, e.Targets, file.FileUID)
		assert.FileExists(t, filepath.Join(dir, "0.txt"))
	})
	t.Run("Download", func(t *testing.T) {
		indexed := addFile(t, "a.txt")

		for range 3 {
			r := dav.send(header.MethodGet, "/originals/a.txt", "")
			require.Equal(t, http.StatusOK, r.Code)
			b, _ := io.ReadAll(r.Body)
			require.Equal(t, "again!", string(b))
		}

		e := log.One(activity.ChannelWebDAV, activity.ActionDownload)
		assert.Equal(t, []any{"a.txt", "originals", 6.0}, []any{e.Path, e.Values["root"], e.Values["size"]})
		assert.Contains(t, e.Targets, indexed.FileUID)
		require.Equal(t, http.StatusOK, dav.send(header.MethodGet, "/import/b.txt", "").Code)
		log.One(activity.ChannelWebDAV, activity.ActionDownload)
		require.Equal(t, http.StatusNotFound, dav.send(header.MethodGet, "/originals/missing.txt", "").Code)
		assert.Empty(t, log.Events())

		// Other content is another file, even if it has the same name.
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/a.txt", "changed").Code)
		log.Events()
		require.Equal(t, http.StatusOK, dav.send(header.MethodGet, "/originals/a.txt", "").Code)
		log.One(activity.ChannelWebDAV, activity.ActionDownload)
	})
	t.Run("DownloadInParts", func(t *testing.T) {
		name := filepath.Join(dav.conf.OriginalsPath(), "parts.heic")
		require.NoError(t, os.WriteFile(name, []byte(strings.Repeat("x", 300000)), fs.ModeFile))

		// The client stops the response, continues with the rest, and then reads the file again.
		stopped := &stoppedWriter{ResponseRecorder: httptest.NewRecorder()}
		dav.router.ServeHTTP(stopped, dav.request(header.MethodGet, "/originals/parts.heic", ""))
		require.Equal(t, http.StatusOK, stopped.Code)
		e := log.One(activity.ChannelWebDAV, activity.ActionDownload)
		assert.Equal(t, []any{"succeeded", map[string]any{"root": "originals", "size": 300000.0}}, []any{e.Outcome, e.Values})
		require.Equal(t, http.StatusPartialContent, dav.send(header.MethodGet, "/originals/parts.heic", "", "Range", "bytes=100-").Code)
		require.Equal(t, http.StatusOK, dav.send(header.MethodGet, "/originals/parts.heic", "").Code)
		assert.Empty(t, log.Events())

		require.NoError(t, os.WriteFile(name, []byte("changed"), fs.ModeFile))
		require.Equal(t, http.StatusPartialContent, dav.send(header.MethodGet, "/originals/parts.heic", "", "Range", "bytes=1-2").Code)
		e = log.One(activity.ChannelWebDAV, activity.ActionDownload)
		assert.Equal(t, []any{"succeeded", 7.0, http.StatusPartialContent}, []any{e.Outcome, e.Values["size"], e.Status})

		// The same size at another time, and another size at the same time, are other files.
		later := time.Now().Add(time.Hour)
		require.NoError(t, os.Chtimes(name, later, later))
		require.Equal(t, http.StatusPartialContent, dav.send(header.MethodGet, "/originals/parts.heic", "", "Range", "bytes=0-0,2-3").Code)
		assert.Equal(t, 7.0, log.One(activity.ChannelWebDAV, activity.ActionDownload).Values["size"])
		require.NoError(t, os.WriteFile(name, []byte("other size"), fs.ModeFile))
		require.NoError(t, os.Chtimes(name, later, later))
		require.Equal(t, http.StatusOK, dav.send(header.MethodGet, "/originals/parts.heic", "").Code)
		assert.Equal(t, 10.0, log.One(activity.ChannelWebDAV, activity.ActionDownload).Values["size"])
	})
	t.Run("DownloadCompressed", func(t *testing.T) {
		dav.conf.Options().HttpCompression = "zstd, gzip"
		compressed := gin.New()
		compressed.Use(NewCompressMiddleware(dav.conf))
		registerWebDAVRoutes(compressed, dav.conf)

		for _, encoding := range []string{"gzip", "zstd"} {
			for name, size := range map[string]int{encoding + ".txt": 5000, encoding + ".heic": 300000, encoding + "-small.txt": 3} {
				require.NoError(t, os.WriteFile(filepath.Join(dav.conf.OriginalsPath(), name), []byte(strings.Repeat("x", size)), fs.ModeFile))
				r := httptest.NewRecorder()
				compressed.ServeHTTP(r, dav.request(header.MethodGet, "/originals/"+name, "", header.AcceptEncoding, encoding))
				require.Equal(t, []any{http.StatusOK, encoding}, []any{r.Code, r.Header().Get(header.ContentEncoding)})
				e := log.One(activity.ChannelWebDAV, activity.ActionDownload)
				assert.Equal(t, []any{"succeeded", map[string]any{"root": "originals", "size": float64(size)}}, []any{e.Outcome, e.Values}, name)
			}
		}

		// A part is not compressed.
		require.NoError(t, os.WriteFile(filepath.Join(dav.conf.OriginalsPath(), "range.txt"), []byte(strings.Repeat("x", 5000)), fs.ModeFile))
		r := httptest.NewRecorder()
		compressed.ServeHTTP(r, dav.request(header.MethodGet, "/originals/range.txt", "", header.AcceptEncoding, "gzip", "Range", "bytes=0-9"))
		require.Equal(t, []any{http.StatusPartialContent, ""}, []any{r.Code, r.Header().Get(header.ContentEncoding)})
		e := log.One(activity.ChannelWebDAV, activity.ActionDownload)
		assert.Equal(t, []any{"succeeded", 5000.0}, []any{e.Outcome, e.Values["size"]})
	})
	t.Run("DownloadCreatedMeanwhile", func(t *testing.T) {
		// The file did not exist when the request was received.
		require.NoError(t, os.WriteFile(filepath.Join(dav.conf.OriginalsPath(), "late.txt"), []byte("late"), fs.ModeFile))
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Status(http.StatusOK)
		_, _ = c.Writer.Write([]byte("late"))
		w := &webDAVActivity{root: "originals", name: "late.txt", fs: newWebDAVFileSystem(dav.conf.OriginalsPath())}
		w.recordDownload(c, activity.Entry{Actor: activity.Actor{UserUID: alice.UserUID}, Channel: activity.ChannelWebDAV, Action: activity.ActionDownload, Path: w.name})
		assert.Equal(t, 4.0, log.One(activity.ChannelWebDAV, activity.ActionDownload).Values["size"])
	})
	t.Run("Lock", func(t *testing.T) {
		body := `<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockinfo>`
		require.Equal(t, http.StatusOK, dav.send(header.MethodLock, "/originals/a.txt", body).Code)
		assert.Empty(t, log.Events())
		require.Equal(t, http.StatusCreated, dav.send(header.MethodLock, "/originals/new.txt", body).Code)
		assert.FileExists(t, filepath.Join(dav.conf.OriginalsPath(), "new.txt"))
		assert.Empty(t, log.Events(), "the new file is empty")
	})
	t.Run("Finder", func(t *testing.T) {
		// Uploading a picture with Finder takes many requests, of which one has the content.
		body := `<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype></D:lockinfo>`
		locked := func(method, name, content string) {
			r := dav.send(header.MethodLock, "/originals/"+name, body)
			require.Contains(t, []int{http.StatusOK, http.StatusCreated}, r.Code)
			token := r.Header().Get("Lock-Token")
			require.Less(t, dav.send(method, "/originals/"+name, content, "If", "("+token+")").Code, http.StatusBadRequest)
			require.Equal(t, http.StatusNoContent, dav.send("UNLOCK", "/originals/"+name, "", "Lock-Token", token).Code)
		}

		for _, send := range []func(method, name, content string){locked, func(method, name, content string) {
			require.Less(t, dav.send(method, "/originals/"+name, content).Code, http.StatusBadRequest)
		}} {
			send(header.MethodPut, "a.heic", "")
			send(header.MethodDelete, "a.heic", "")
			send(header.MethodPut, "a.heic", "")
			send(header.MethodPut, "._a.heic", "")
			send(header.MethodPut, "._a.heic", "attributes")
			send(header.MethodPut, "a.heic", "content")
			send(header.MethodPut, ".DS_Store", "settings")
			require.Equal(t, http.StatusOK, dav.send(header.MethodGet, "/originals/._a.heic", "").Code)
			require.Equal(t, http.StatusOK, dav.send(header.MethodGet, "/originals/.DS_Store", "").Code)

			e := log.One(activity.ChannelWebDAV, activity.ActionUpload)
			assert.Equal(t, []any{"a.heic", "succeeded", map[string]any{"root": "originals", "size": 7.0, "replaced": false}}, []any{e.Path, e.Outcome, e.Values})
			send(header.MethodDelete, "._a.heic", "")
			assert.Empty(t, log.Events())
			send(header.MethodDelete, "a.heic", "")
			log.One(activity.ChannelWebDAV, activity.ActionDelete)
		}
	})
	t.Run("MacFiles", func(t *testing.T) {
		dest := func(name string) string { return "http://example.com" + dav.conf.BaseUri("/originals/"+name) }

		// transfer moves or copies a file, and returns the entries.
		transfer := func(method, from, to string) []activitytest.Event {
			require.Less(t, dav.send(method, "/originals/"+from, "", "Destination", dest(to), "Overwrite", "T").Code, http.StatusBadRequest, from)
			return log.Events()
		}

		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/%2E_b.jpg", "hidden").Code)
		assert.Empty(t, transfer(header.MethodMove, "._b.jpg", "._c.jpg"))
		assert.Empty(t, transfer(header.MethodCopy, "._c.jpg", "._b.jpg"))

		// Content that gets a normal name, or loses it, is recorded.
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/normal.jpg", "content").Code)
		log.Events()

		for _, method := range []string{header.MethodCopy, header.MethodMove} {
			for from, to := range map[string]string{"._b.jpg": "mac-" + method + ".jpg", "normal.jpg": "._a-" + method + ".jpg"} {
				events := transfer(method, from, to)
				require.Len(t, events, 1, "%s %s", method, from)
				assert.Equal(t, []any{"succeeded", from, to}, []any{events[0].Outcome, events[0].Path, events[0].Values["destination"]})
			}
		}

		// The rule is about the files with these names, and not about folders or what is in them.
		require.Equal(t, http.StatusCreated, dav.send(header.MethodMkcol, "/originals/._x", "").Code)
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/._x/a.jpg", "content").Code)
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/._x/._a.jpg", "attributes").Code)
		require.Equal(t, http.StatusOK, dav.send(header.MethodGet, "/originals/._x/a.jpg", "").Code)
		assert.Equal(t, []string{"webdav/mkcol", "webdav/upload", "webdav/download"}, activitytest.Names(log.Events()))
		require.Len(t, transfer(header.MethodMove, "._x", "._y"), 1)
		require.Len(t, transfer(header.MethodMove, "._c.jpg", "._y"), 1, "a folder is replaced")
		require.Equal(t, http.StatusNoContent, dav.send(header.MethodDelete, "/originals/.DS_Store", "").Code)
		require.Equal(t, http.StatusCreated, dav.send(header.MethodMkcol, "/originals/.DS_Store", "").Code)
		require.Len(t, transfer(header.MethodCopy, ".DS_Store", "._z"), 2)
		require.Equal(t, http.StatusNoContent, dav.send(header.MethodDelete, "/originals/.DS_Store", "").Code)
		assert.Len(t, log.Events(), 1)

		// A link stands for the file to which it leads.
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/real.jpg", "content").Code)
		require.NoError(t, os.Symlink(filepath.Join(dav.conf.OriginalsPath(), "real.jpg"), filepath.Join(dav.conf.OriginalsPath(), "._link.jpg")))
		log.Events()
		require.Equal(t, http.StatusOK, dav.send(header.MethodGet, "/originals/._link.jpg", "").Code)
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/._link.jpg", "other").Code)
		assert.Equal(t, []string{"webdav/download", "webdav/upload"}, activitytest.Names(log.Events()))
		require.Len(t, transfer(header.MethodMove, "._link.jpg", "._link2.jpg"), 1)
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/._new.jpg", "attributes").Code)
		require.Len(t, transfer(header.MethodCopy, "._new.jpg", "._link2.jpg"), 1)

		for _, name := range []string{".DS_STORE", ".ds_store", ".hidden.jpg", "_.a.jpg", "a._b.jpg", ".ppignore"} {
			require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/"+name, "x").Code)
			assert.Equal(t, name, log.One(activity.ChannelWebDAV, activity.ActionUpload).Path)
		}

		// A request that fails is recorded.
		require.Equal(t, http.StatusNotFound, dav.send(header.MethodDelete, "/originals/._missing.jpg", "").Code)
		assert.Equal(t, "failed", log.One(activity.ChannelWebDAV, activity.ActionDelete).Outcome)
	})
	t.Run("EmptyFiles", func(t *testing.T) {
		put := func(name, content string) {
			require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, name, content).Code)
		}

		for _, root := range []string{"/originals/", "/import/"} {
			put(root+"empty.txt", "")
			put(root+"empty.txt", "")
			require.Equal(t, http.StatusNoContent, dav.send(header.MethodDelete, root+"empty.txt", "").Code)
			assert.Empty(t, log.Events())
			put(root+"empty.txt", "")
			put(root+"empty.txt", "new")
			assert.Equal(t, []any{3.0, false}, webDAVUploadOf(log))

			// Content that is removed is recorded.
			put(root+"empty.txt", "")
			assert.Equal(t, []any{0.0, true}, webDAVUploadOf(log))
			put(root+"empty.txt", "again")
			assert.Equal(t, []any{5.0, false}, webDAVUploadOf(log))
			require.Equal(t, http.StatusNoContent, dav.send(header.MethodDelete, root+"empty.txt", "").Code)
			log.One(activity.ChannelWebDAV, activity.ActionDelete)
		}

		// The length of the content does not have to be known before.
		for content, count := range map[string]int{"": 0, "chunked": 1} {
			req := dav.request(header.MethodPut, "/originals/chunked"+content+".txt", "")
			req.Body, req.ContentLength = io.NopCloser(strings.NewReader(content)), -1
			r := httptest.NewRecorder()
			dav.router.ServeHTTP(r, req)
			require.Equal(t, http.StatusCreated, r.Code)
			events := log.Events()
			require.Len(t, events, count)

			if count > 0 {
				assert.Equal(t, []any{"chunkedchunked.txt", 7.0}, []any{events[0].Path, events[0].Values["size"]})
			}
		}

		// The file is at another place when the upload ends.
		for _, name := range []string{"d", "f"} {
			require.NoError(t, fs.MkdirAll(filepath.Join(dav.conf.OriginalsPath(), name)))
		}

		put("/originals/f/x.jpg", "")
		req := dav.request(header.MethodPut, "/originals/d/x.jpg", "")
		req.ContentLength = -1
		req.Body = io.NopCloser(io.MultiReader(strings.NewReader("content"), readerFunc(func([]byte) (int, error) {
			for _, name := range [][]string{{"d", "e"}, {"f", "d"}} {
				assert.NoError(t, os.Rename(filepath.Join(dav.conf.OriginalsPath(), name[0]), filepath.Join(dav.conf.OriginalsPath(), name[1])))
			}

			return 0, io.EOF
		})))
		r := httptest.NewRecorder()
		dav.router.ServeHTTP(r, req)
		require.Equal(t, http.StatusCreated, r.Code)
		assert.Equal(t, "d/x.jpg", log.One(activity.ChannelWebDAV, activity.ActionUpload).Path)

		// An indexed file is known by its name, even if it has no content.
		file := addFile(t, "indexed.txt")
		put("/originals/indexed.txt", "")
		assert.Empty(t, log.Events(), "the file is new")
		put("/originals/indexed.txt", "")
		assert.Equal(t, []any{0.0, false}, webDAVUploadOf(log))
		require.Equal(t, http.StatusNoContent, dav.send(header.MethodDelete, "/originals/indexed.txt", "").Code)
		assert.Contains(t, log.One(activity.ChannelWebDAV, activity.ActionDelete).Targets, file.FileUID)

		// A file that is moved can replace another one.
		put("/originals/moved.txt", "")
		require.Equal(t, http.StatusCreated, dav.send(header.MethodMove, "/originals/moved.txt", "", "Destination", "http://example.com"+dav.conf.BaseUri("/originals/moved2.txt")).Code)
		assert.Equal(t, "moved2.txt", log.One(activity.ChannelWebDAV, activity.ActionMove).Values["destination"])

		// The flag of a favorite is recorded with the file.
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/empty-fav.jpg", "", header.XFavorite, "1").Code)
		assert.Equal(t, true, log.One(activity.ChannelWebDAV, activity.ActionUpload).Values["favorite"])
	})
	t.Run("Favorite", func(t *testing.T) {
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/fav.jpg", "x", header.XFavorite, "1").Code)
		assert.Equal(t, true, log.One(activity.ChannelWebDAV, activity.ActionUpload).Values["favorite"], "the file is not indexed yet")

		addFile(t, "fav2.jpg")
		require.False(t, photo.PhotoFavorite)
		require.Equal(t, http.StatusCreated, dav.send(header.MethodPut, "/originals/fav2.jpg", "x", header.XFavorite, "1").Code)
		events := log.Events()
		require.Equal(t, []string{"update/photo", "webdav/upload"}, activitytest.Names(events))
		assert.Equal(t, map[string]any{"old": false, "new": true}, events[0].Targets[photo.PhotoUID]["Favorite"])
		assert.NotContains(t, events[1].Values, "favorite")
	})
	t.Run("Denied", func(t *testing.T) {
		prev := acl.Rules[acl.ResourceWebDAV][acl.RoleAdmin]
		acl.Rules[acl.ResourceWebDAV][acl.RoleAdmin] = acl.GrantNone
		t.Cleanup(func() { acl.Rules[acl.ResourceWebDAV][acl.RoleAdmin] = prev })
		require.Equal(t, http.StatusUnauthorized, dav.send(header.MethodDelete, "/originals/a.txt", "").Code)
		e := log.One(activity.ChannelWebDAV, activity.ActionDelete)
		assert.Equal(t, []any{"alice", "denied", "a.txt", http.StatusUnauthorized}, []any{e.UserName, e.Outcome, e.Path, e.Status})
		assert.Equal(t, map[string]any{"root": "originals"}, e.Values)
		assert.Empty(t, e.Targets)

		require.Equal(t, http.StatusUnauthorized, dav.send(header.MethodGet, "/originals/.DS_Store", "").Code)
		assert.Equal(t, "denied", log.One(activity.ChannelWebDAV, activity.ActionDownload).Outcome)

		// Apps lock a file before they upload it, and give up if that is refused.
		require.Equal(t, http.StatusUnauthorized, dav.send(header.MethodLock, "/originals/a.txt", "").Code)
		assert.Equal(t, "denied", log.One(activity.ChannelWebDAV, activity.ActionUpload).Outcome)

		// Also with the account password, before and after it is cached.
		acl.Rules[acl.ResourceWebDAV][acl.RoleAdmin] = acl.Grant{acl.AccessAll: true, acl.ActionView: true, acl.ActionSearch: true, acl.ActionDownload: true}
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.SetBasicAuth("alice", "Alice123!")

		for range 2 {
			require.Equal(t, http.StatusForbidden, dav.send(header.MethodDelete, "/originals/a.txt", "", header.Auth, req.Header.Get(header.Auth)).Code)
			events := slices.DeleteFunc(log.Events(), func(e activitytest.Event) bool { return e.Channel == "session" })
			require.Equal(t, []string{"webdav/delete"}, activitytest.Names(events))
			assert.Equal(t, []string{"alice", "denied"}, []string{events[0].UserName, events[0].Outcome})
		}

		// Sign in again.
		acl.Rules[acl.ResourceWebDAV][acl.RoleAdmin] = prev
		webdavLogins.Reset()
		entity.FlushSessionCache()
		require.Equal(t, http.StatusMultiStatus, dav.send(header.MethodPropfind, "/originals/", "", "Depth", "0").Code)
		log.Events()
	})
	t.Run("ManagedFile", func(t *testing.T) {
		// The checks before a request refuse this one, so nothing is looked up.
		prev := acl.Rules[acl.ResourcePhotos][acl.RoleAdmin]
		acl.Rules[acl.ResourcePhotos][acl.RoleAdmin] = acl.GrantViewShared
		t.Cleanup(func() { acl.Rules[acl.ResourcePhotos][acl.RoleAdmin] = prev })
		require.Equal(t, http.StatusForbidden, dav.send(header.MethodPut, "/originals/a.yml", "x").Code)
		e := log.One(activity.ChannelWebDAV, activity.ActionUpload)
		assert.Equal(t, []any{"denied", map[string]any{"root": "originals"}}, []any{e.Outcome, e.Values})
	})
	t.Run("Unknown", func(t *testing.T) {
		require.Equal(t, http.StatusUnauthorized, dav.send(header.MethodDelete, "/originals/a.txt", "", header.Auth, "").Code)
		require.Equal(t, http.StatusUnauthorized, dav.send(header.MethodDelete, "/originals/a.txt", "", header.Auth, "Bearer 5d0rGx-EvsDnV-DcKtYY-HT1aWX").Code)
		assert.Empty(t, log.Events())
	})
	t.Run("AccountPassword", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.SetBasicAuth("alice", "Alice123!")

		for range 2 {
			require.Equal(t, http.StatusOK, dav.send(header.MethodGet, "/originals/a.txt", "", header.Auth, req.Header.Get(header.Auth)).Code)
		}

		events := log.Events()
		require.Equal(t, []string{"session/login", "webdav/download"}, activitytest.Names(events), "another credential is another download")
		assert.Equal(t, []string{"alice", alice.UserUID, "", "webdav", alice.AuthProvider}, []string{events[1].UserName, events[1].UserUID, events[1].SessionRef, events[1].Source, events[1].AuthProvider})
		assert.NotEmpty(t, alice.AuthProvider)
	})
}

// readerFunc is a function that is called to read from a body.
type readerFunc func([]byte) (int, error)

// Read calls the function.
func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// webDAVUploadOf returns the size of the only recorded upload, and whether it has replaced a file.
func webDAVUploadOf(log *activitytest.Log) []any {
	e := log.One(activity.ChannelWebDAV, activity.ActionUpload)

	return []any{e.Values["size"], e.Values["replaced"]}
}

func TestIsMacFile(t *testing.T) {
	for _, name := range []string{"._a.jpg", "2026/._a.jpg", "._", ".DS_Store", "._.DS_Store", "._x/.DS_Store"} {
		assert.True(t, isMacFile(name), name)
	}

	for _, name := range []string{"", ".", "a.jpg", "._x/a.jpg", ".DS_Store/a.jpg", ".ds_store", ".DS_Store2", "a._b", ".a._b", "_.a"} {
		assert.False(t, isMacFile(name), name)
	}
}

func TestReceivedBody(t *testing.T) {
	body := &receivedBody{ReadCloser: io.NopCloser(strings.NewReader("content"))}
	n, err := io.CopyN(io.Discard, body, 3)
	require.NoError(t, err)
	assert.Equal(t, []int64{3, 3}, []int64{n, body.size})
	_, err = io.Copy(io.Discard, body)
	require.NoError(t, err)
	assert.Equal(t, int64(7), body.size)
}

func TestIsEmptyFile(t *testing.T) {
	dir := t.TempDir()
	stat := func(name, content string) os.FileInfo {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), fs.ModeFile))
		info, err := os.Stat(filepath.Join(dir, name))
		require.NoError(t, err)

		return info
	}

	assert.True(t, isEmptyFile(stat("empty", "")))
	assert.False(t, isEmptyFile(stat("file", "x")))
	assert.False(t, isEmptyFile(nil))
	info, err := os.Stat(dir)
	require.NoError(t, err)
	assert.False(t, isEmptyFile(info))
}

// TestWebDAVActivity_LeftOut checks the cases that do not occur with a single client.
func TestWebDAVActivity_LeftOut(t *testing.T) {
	dir := t.TempDir()
	info := func(name, content string) os.FileInfo {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), fs.ModeFile))
		result, err := os.Stat(filepath.Join(dir, name))
		require.NoError(t, err)

		return result
	}
	empty, full := info("empty", ""), info("full", "x")

	w := &webDAVActivity{name: "a.jpg", received: &receivedBody{}}
	assert.True(t, w.leftOut(header.MethodPut, empty))
	assert.False(t, w.leftOut(header.MethodPut, full))
	assert.False(t, w.leftOut(header.MethodPut, nil), "the file was removed meanwhile")
	assert.True(t, w.leftOut(header.MethodLock, empty))
	w.received.size = 1
	assert.False(t, w.leftOut(header.MethodPut, empty), "the file was replaced meanwhile")

	// If it is not known whether the file is indexed, it is recorded.
	w = &webDAVActivity{name: "a.jpg", before: empty, received: &receivedBody{}}
	assert.True(t, w.leftOut(header.MethodDelete, nil))
	w.source.indexed = true
	assert.False(t, w.leftOut(header.MethodDelete, nil))
	assert.False(t, w.leftOut(header.MethodPut, empty))
	assert.False(t, w.leftOut(header.MethodMkcol, nil))

	// What was moved or deleted must be known.
	w = &webDAVActivity{name: "._a.jpg", dest: "._b.jpg"}
	assert.False(t, w.leftOut(header.MethodDelete, nil))
	assert.False(t, w.leftOut(header.MethodMove, nil))
	w.before = full
	assert.True(t, w.leftOut(header.MethodDelete, nil))
	assert.True(t, w.leftOut(header.MethodMove, nil))
	w.linked = true
	assert.False(t, w.leftOut(header.MethodMove, nil))
}

// TestWebDAVActivity_Files checks that files are treated as indexed if this cannot be determined.
func TestWebDAVActivity_Files(t *testing.T) {
	dav := newWebDAVActivityTest(t, false)
	name := filepath.Join(dav.conf.OriginalsPath(), "a.txt")
	require.NoError(t, os.WriteFile(name, nil, fs.ModeFile))
	info, err := os.Stat(name)
	require.NoError(t, err)

	w := &webDAVActivity{originals: true, name: "a.txt", fs: newWebDAVFileSystem(dav.conf.OriginalsPath())}
	assert.False(t, w.files("a.txt", info).indexed)

	const callback = "test:fail_files"
	db := entity.Db()
	require.NoError(t, db.Callback().Row().Before("gorm:row").Register(callback, func(tx *gorm.DB) { _ = tx.AddError(io.ErrUnexpectedEOF) }))
	t.Cleanup(func() { _ = db.Callback().Row().Remove(callback) })
	assert.True(t, w.files("a.txt", info).indexed)
}

// TestWebDAVActivity_ReadOnly checks that write requests are recorded as refused in read-only mode.
func TestWebDAVActivity_ReadOnly(t *testing.T) {
	dav := newWebDAVActivityTest(t, true)
	log := activitytest.Start(t)
	require.Equal(t, http.StatusMultiStatus, dav.send(header.MethodPropfind, "/originals/", "", "Depth", "0").Code)
	log.Events()

	for _, method := range []string{header.MethodPut, header.MethodMkcol} {
		for name, content := range map[string]string{"a.txt": "x", "empty.txt": "", "._a.txt": "x", ".DS_Store": "x"} {
			require.Equal(t, http.StatusMethodNotAllowed, dav.send(method, "/originals/"+name, content).Code)
			events := log.Events()
			require.Len(t, events, 1, "%s %s", method, name)
			assert.Equal(t, "denied", events[0].Outcome)
		}
	}
}

// TestWebDAVActivity_Panic checks that a request is recorded as failed if its handler panics.
func TestWebDAVActivity_Panic(t *testing.T) {
	log := activitytest.Start(t)
	conf := newWebDAVTestConfig(t)
	router := gin.New()
	router.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) { c.AbortWithStatus(http.StatusInternalServerError) }))
	router.PUT("/originals/*path", WebDAVActivity(conf), func(c *gin.Context) {
		setWebDAVAccount(c, entity.FindUserByName("alice"), nil)
		panic("test")
	})
	r := httptest.NewRecorder()
	router.ServeHTTP(r, httptest.NewRequest(http.MethodPut, "/originals/a.txt", nil))
	require.Equal(t, http.StatusInternalServerError, r.Code)
	e := log.One(activity.ChannelWebDAV, activity.ActionUpload)
	assert.Equal(t, []any{"alice", "failed", http.StatusInternalServerError}, []any{e.UserName, e.Outcome, e.Status})
}

// TestWebDAVActivity_SetPaths checks the names below a base path, which does not count as a part of them.
func TestWebDAVActivity_SetPaths(t *testing.T) {
	conf := newWebDAVTestConfig(t)
	conf.Options().SiteUrl = "http://example.com/i/test/"
	conf.Propagate()
	require.Equal(t, "/i/test/originals", conf.BaseUri(WebDAVOriginals))

	for _, tc := range []struct{ path, dest, root, name, expected string }{
		{"/i/test/originals/a/b.jpg", "http://example.com/i/test/originals/c%20d.jpg", "originals", "a/b.jpg", "c d.jpg"},
		{"/i/test/import/a/", "/i/test/import/b/", "import", "a", "b"},
		{"/i/test/import/a", "/i/test/originals/b", "import", "a", ""},
		{"/i/test/originals", "", "originals", "", ""},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(header.MethodMove, tc.path, nil)
		c.Request.Header.Set("Destination", tc.dest)
		w := &webDAVActivity{}
		w.setPaths(c, conf)
		assert.Equal(t, []any{tc.root, tc.root == "originals", tc.name, tc.expected}, []any{w.root, w.originals, w.name, w.dest}, tc.path)
	}
}

// TestSameFile checks when a file counts as unchanged.
func TestSameFile(t *testing.T) {
	name := filepath.Join(t.TempDir(), "a.txt")

	// stat returns the current state of the file.
	stat := func() os.FileInfo { info, _ := os.Lstat(name); return info }

	assert.True(t, sameFile(nil, nil))
	require.NoError(t, os.WriteFile(name, []byte("a"), fs.ModeFile))
	before := stat()
	assert.True(t, sameFile(before, stat()))
	assert.False(t, sameFile(nil, before))
	require.NoError(t, os.WriteFile(name, []byte("ab"), fs.ModeFile))
	assert.False(t, sameFile(before, stat()))
	require.NoError(t, os.Remove(name))
	assert.False(t, sameFile(before, nil))
}

// TestWebDAVActivity_Off checks that nothing is prepared while recording is off.
func TestWebDAVActivity_Off(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPut, "/originals/a.txt", nil)
	WebDAVActivity(newWebDAVTestConfig(t))(c)
	assert.Nil(t, webDAVActivityOf(c.Request))
	setWebDAVAccount(c, &entity.User{}, nil)
}

func TestWebDAVRelName(t *testing.T) {
	for name, expected := range map[string]string{
		"/originals":                "",
		"/originals/":               "",
		"/originals/a/b.jpg":        "a/b.jpg",
		"/originals/a//b/":          "a/b",
		"/originals/../../etc/name": "etc/name",
	} {
		assert.Equal(t, expected, webDAVRelName(name, "/originals"), name)
	}
}

func TestCountFiles(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, fs.MkdirAll(filepath.Join(dir, "sub")))

	for _, name := range []string{"a", "b", "sub/c"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), nil, fs.ModeFile))
	}

	assert.Equal(t, 3, countFiles(dir, 10))
	assert.Equal(t, 2, countFiles(dir, 2))
	assert.Zero(t, countFiles(filepath.Join(dir, "missing"), 10))
}
