package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/webdav"

	"github.com/photoprism/photoprism/pkg/fs"
)

// TestWebDAVStorageFolders checks that a storage folder inside the mount, at any depth and through a link,
// is not there: it cannot be read, listed or written, and a folder that contains it cannot be moved or deleted.
func TestWebDAVStorageFolders(t *testing.T) {
	conf := newWebDAVTestConfig(t)
	require.NoError(t, conf.CreateDirectories())
	root := conf.OriginalsPath()
	for name, content := range map[string]string{
		"nested/storage/" + fs.PPStorageFilename: "1",
		"nested/storage/index.db":                "storage-control",
		"nested/storage/config/options.yml":      "storage-control",
		"nested/photo.jpg":                       "visible-control",
		"visible.jpg":                            "visible-control",
	} {
		filename := filepath.Join(root, name)
		require.NoError(t, fs.MkdirAll(filepath.Dir(filename)))
		require.NoError(t, os.WriteFile(filename, []byte(content), fs.ModeFile))
	}
	require.NoError(t, os.Symlink(filepath.Join(root, "nested", "storage"), filepath.Join(root, "linked")))
	router := setupWebDAVRouter(conf)
	base := conf.BaseUri(WebDAVOriginals)
	// request performs an authenticated request with an optional body and destination.
	request := func(method, name, body, destination, depth string) *httptest.ResponseRecorder {
		req := webDAVRequest(method, base+name, body)
		req.Header.Set("Depth", depth)
		if destination != "" {
			req.Header.Set("Destination", base+destination)
			req.Header.Set("Overwrite", "T")
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		return out
	}
	// intact checks that the storage folder still holds its files unchanged.
	intact := func(t *testing.T) {
		t.Helper()
		for _, name := range []string{"index.db", "config/options.yml"} {
			data, err := os.ReadFile(filepath.Join(root, "nested", "storage", name)) //nolint:gosec // Test reads its temporary filesystem control.
			require.NoError(t, err)
			assert.Equal(t, "storage-control", string(data))
		}
		assert.NoFileExists(t, filepath.Join(root, "nested", "storage", "new.jpg"))
		assert.NoDirExists(t, filepath.Join(root, "nested", "storage", "sub"))
	}
	t.Run("NotThere", func(t *testing.T) {
		for _, name := range []string{"/nested/storage", "/nested/storage/index.db", "/nested/storage/config/options.yml", "/nested/storage/new.jpg", "/nested/storage/sub", "/linked", "/linked/index.db"} {
			for _, method := range []string{"GET", "HEAD", "PROPFIND", "PUT", "MKCOL", "DELETE", "COPY", "MOVE", "LOCK", "PROPPATCH"} {
				out := request(method, name, "replacement", "/destination.jpg", "infinity")
				assert.Equal(t, http.StatusNotFound, out.Code, method+" "+name)
				assert.NotContains(t, out.Body.String(), "storage-control")
			}
		}
		assert.NoFileExists(t, filepath.Join(root, "destination.jpg"))
		intact(t)
	})
	t.Run("WriteInto", func(t *testing.T) {
		for _, method := range []string{"COPY", "MOVE"} {
			assert.Equal(t, http.StatusForbidden, request(method, "/visible.jpg", "", "/nested/storage/new.jpg", "0").Code, method)
			assert.Equal(t, http.StatusForbidden, request(method, "/visible.jpg", "", "/linked/new.jpg", "0").Code, method)
		}
		assert.FileExists(t, filepath.Join(root, "visible.jpg"))
		intact(t)
	})
	t.Run("ContainingFolder", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, request("DELETE", "/nested", "", "", "infinity").Code)
		assert.Equal(t, http.StatusForbidden, request("MOVE", "/nested", "", "/moved", "infinity").Code)
		assert.Equal(t, http.StatusForbidden, request("COPY", "/visible.jpg", "", "/nested", "0").Code)
		assert.NoDirExists(t, filepath.Join(root, "moved"))
		intact(t)
		require.Equal(t, http.StatusCreated, request("COPY", "/nested", "", "/copied", "infinity").Code)
		assert.FileExists(t, filepath.Join(root, "copied", "photo.jpg"))
		assert.NoDirExists(t, filepath.Join(root, "copied", "storage"))
	})
	t.Run("Listings", func(t *testing.T) {
		for name, visible := range map[string]string{"/": "visible.jpg", "/nested/": "photo.jpg"} {
			for _, depth := range []string{"1", "infinity"} {
				out := request("PROPFIND", name, "", "", depth)
				require.Equal(t, http.StatusMultiStatus, out.Code)
				assert.Contains(t, out.Body.String(), visible)
				assert.NotContains(t, out.Body.String(), "/storage")
				assert.NotContains(t, out.Body.String(), "index.db")
				assert.NotContains(t, out.Body.String(), base+"/linked")
			}
		}
	})
	t.Run("Visible", func(t *testing.T) {
		out := request("GET", "/nested/photo.jpg", "", "", "0")
		require.Equal(t, http.StatusOK, out.Code)
		assert.Equal(t, "visible-control", out.Body.String())
		require.Equal(t, http.StatusCreated, request("PUT", "/nested/new.jpg", "new-control", "", "0").Code)
		require.Equal(t, http.StatusCreated, request("MKCOL", "/nested/sub", "", "", "0").Code)
		require.Equal(t, http.StatusNoContent, request("DELETE", "/nested/new.jpg", "", "", "0").Code)
	})
}

// TestWebDAVFileSystem_StorageEntries checks the folder entries a listing returns, the tree check of a COPY source
// that contains a storage folder, and that refused names are reported as missing paths.
func TestWebDAVFileSystem_StorageEntries(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{
		"nested/storage/" + fs.PPStorageFilename: "1",
		"nested/storage/config/options.yml":      "storage-control",
		"nested/photo.jpg":                       "visible-control",
	} {
		filename := filepath.Join(root, name)
		require.NoError(t, fs.MkdirAll(filepath.Dir(filename)))
		require.NoError(t, os.WriteFile(filename, []byte(content), fs.ModeFile))
	}
	require.NoError(t, os.Symlink(filepath.Join(root, "nested", "storage"), filepath.Join(root, "linked")))
	d := newWebDAVFileSystem(root)
	ctx := withStorageFolders(httptest.NewRequest(http.MethodGet, "/", nil)).Context()

	t.Run("Readdir", func(t *testing.T) {
		for dir, expected := range map[string][]string{"/nested": {"photo.jpg"}, "/": {"nested"}} {
			f, err := d.OpenFile(ctx, dir, os.O_RDONLY, 0)
			require.NoError(t, err)
			entries, err := f.Readdir(0)
			require.NoError(t, err)
			require.NoError(t, f.Close())
			names := make([]string, 0, len(entries))
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			assert.ElementsMatch(t, expected, names, dir)
		}
	})
	t.Run("AllowedEntry", func(t *testing.T) {
		for _, folders := range []*fs.StorageFolders{nil, storageFolders(ctx)} {
			info, err := os.Lstat(filepath.Join(root, "nested", "storage"))
			require.NoError(t, err)
			assert.False(t, d.allowedEntry(folders, "nested/storage", info))
			info, err = os.Lstat(filepath.Join(root, "linked"))
			require.NoError(t, err)
			assert.False(t, d.allowedEntry(folders, "linked", info))
			info, err = os.Lstat(filepath.Join(root, "nested", "photo.jpg"))
			require.NoError(t, err)
			assert.True(t, d.allowedEntry(folders, "nested/photo.jpg", info))
			assert.False(t, d.allowedEntry(folders, "nested/"+fs.PPStorageFilename, info))
			assert.True(t, d.allowedEntry(folders, "nested", nil))
		}
	})
	t.Run("CopySource", func(t *testing.T) {
		// A session without managed-file authority may copy a folder that contains a storage folder, which the copy omits.
		assert.NoError(t, d.checkTree(ctx, "nested", webDAVMutationEntries, true))
		assert.ErrorIs(t, d.checkTree(ctx, "nested", webDAVMutationEntries, false), os.ErrPermission)
	})
	t.Run("ListedFiles", func(t *testing.T) {
		// A listing records its regular files, so checking them again within the request needs no stat.
		listed := withStorageFolders(httptest.NewRequest(http.MethodGet, "/", nil)).Context()
		require.NoError(t, os.WriteFile(filepath.Join(root, "listed.jpg"), []byte("x"), fs.ModeFile))
		f, err := d.OpenFile(listed, "/", os.O_RDONLY, 0)
		require.NoError(t, err)
		_, err = f.Readdir(0)
		require.NoError(t, err)
		require.NoError(t, f.Close())
		require.NoError(t, os.Remove(filepath.Join(root, "listed.jpg")))
		require.NoError(t, fs.MkdirAll(filepath.Join(root, "listed.jpg")))
		require.NoError(t, os.WriteFile(filepath.Join(root, "listed.jpg", fs.PPStorageFilename), []byte("1"), fs.ModeFile))
		assert.True(t, d.allowed(listed, "listed.jpg"))
		assert.False(t, d.allowed(ctx, "listed.jpg"))
	})
	t.Run("NotExist", func(t *testing.T) {
		_, err := d.Stat(ctx, "nested/storage/config/options.yml")
		var pathErr *os.PathError
		require.ErrorAs(t, err, &pathErr)
		assert.ErrorIs(t, err, os.ErrNotExist)
		_, err = d.OpenFile(ctx, "linked/config/options.yml", os.O_RDONLY, 0)
		require.ErrorAs(t, err, &pathErr)
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
}

// TestServeWebDAV_StorageFolders checks that every request the WebDAV handler serves remembers its storage
// folder checks.
func TestServeWebDAV_StorageFolders(t *testing.T) {
	var folders *fs.StorageFolders
	srv := &webdav.Handler{
		Prefix:     "/originals",
		FileSystem: newWebDAVFileSystem(t.TempDir()),
		LockSystem: webdav.NewMemLS(),
		Logger:     func(r *http.Request, err error) { folders = storageFolders(r.Context()) },
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	req := httptest.NewRequest("PROPFIND", "/originals/", nil)
	req.Header.Set("Depth", "1")
	ServeWebDAV(c.Writer, req, srv)
	assert.NotNil(t, folders)
	assert.Nil(t, storageFolders(req.Context()))
	assert.Nil(t, storageFolders(nil)) //nolint:staticcheck // A missing context checks without a memo.
}
