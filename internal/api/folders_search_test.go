package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/sortby"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/fs"
)

func TestGetFoldersOriginals(t *testing.T) {
	get.FolderCache().Flush()

	t.Run("Flat", func(t *testing.T) {
		app, router, conf := NewApiTest()
		_ = conf.CreateDirectories()
		expected, err := fs.Dirs(conf.OriginalsPath(), false, true)

		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_type = ? and album_slug in (?)", "folder", "2025").Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Folder{}, "path in (?)", "2025").Error)
		})

		if len(expected) == 0 {
			// create something so that the test does some work.
			newpath := filepath.Join(conf.OriginalsPath(), "2025/01")
			assert.NoError(t, os.MkdirAll(newpath, fs.ModeDir))
			t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(conf.OriginalsPath(), "2025")) })
			expected, err = fs.Dirs(conf.OriginalsPath(), false, true)
			if err != nil {
				t.Fatal(err)
			}
		}

		SearchFoldersOriginals(router)
		r := PerformRequest(app, "GET", "/api/v1/folders/originals")

		// t.Logf("RESPONSE: %s", r.Body.Bytes())

		var resp FoldersResponse
		err = json.Unmarshal(r.Body.Bytes(), &resp)

		if err != nil {
			t.Fatal(err)
		}

		folders := resp.Folders

		if len(folders) != len(expected) {
			t.Fatalf("response contains %d folders", len(folders))
		}

		if len(folders) == 0 {
			// There are no existing folders, that's ok.
			return
		}

		for _, folder := range folders {
			assert.Equal(t, "", folder.FolderDescription)
			assert.Equal(t, entity.MediaUnknown, folder.FolderType)
			assert.Equal(t, sortby.Name, folder.FolderOrder)
			assert.Equal(t, entity.RootOriginals, folder.Root)
			assert.IsType(t, "", folder.FolderUID)
			assert.Equal(t, false, folder.FolderFavorite)
			assert.Equal(t, false, folder.FolderIgnore)
			assert.Equal(t, false, folder.FolderWatch)
		}
	})
	t.Run("Recursive", func(t *testing.T) {
		app, router, conf := NewApiTest()
		_ = conf.CreateDirectories()
		expected, err := fs.Dirs(conf.OriginalsPath(), true, true)

		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_type = ? and album_slug in (?,?)", "folder", "2025", "2025-01").Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Folder{}, "path in (?, ?)", "2025", "2025/01").Error)
		})

		SearchFoldersOriginals(router)
		r := PerformRequest(app, "GET", "/api/v1/folders/originals?recursive=true")

		// t.Logf("RESPONSE: %s", r.Body.Bytes())

		var resp FoldersResponse
		err = json.Unmarshal(r.Body.Bytes(), &resp)

		if err != nil {
			t.Fatal(err)
		}

		folders := resp.Folders

		if len(folders) != len(expected) {
			t.Fatalf("response contains %d folders", len(folders))
		}

		for _, folder := range folders {
			assert.Equal(t, "", folder.FolderDescription)
			assert.Equal(t, entity.MediaUnknown, folder.FolderType)
			assert.Equal(t, sortby.Name, folder.FolderOrder)
			assert.Equal(t, entity.RootOriginals, folder.Root)
			assert.IsType(t, "", folder.FolderUID)
			assert.Equal(t, false, folder.FolderFavorite)
			assert.Equal(t, false, folder.FolderIgnore)
			assert.Equal(t, false, folder.FolderWatch)
		}
	})
}

func TestSearchFolders_RealNames(t *testing.T) {
	get.FolderCache().Flush()
	app, router, conf := NewApiTest()
	_ = conf.CreateDirectories()
	SearchFoldersOriginals(router)

	const parent = "api-folder-names"
	family := "Family \U0001F469\u200D\U0001F469\u200D\U0001F467"
	names := []string{family, "Screenshots 10.00\u202FAM", "mi\u200Cxwaham"}

	for _, name := range names {
		assert.NoError(t, os.MkdirAll(filepath.Join(conf.OriginalsPath(), parent, name, "2026"), fs.ModeDir))
	}

	t.Cleanup(func() {
		assert.NoError(t, os.RemoveAll(filepath.Join(conf.OriginalsPath(), parent)))
		assert.NoError(t, entity.UnscopedDb().Where("root = ? AND (path = ? OR path LIKE ?)",
			entity.RootOriginals, parent, parent+"/%").Delete(&entity.Folder{}).Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_type = ? and album_slug like ?", "folder", "api-folder-names%").Error)
	})

	listFolders := func(t *testing.T, folderPath string) []string {
		t.Helper()
		r := PerformRequest(app, "GET", "/api/v1/folders/originals/"+url.PathEscape(parent)+folderPath+"?uncached=true")
		assert.Equal(t, http.StatusOK, r.Code)

		var resp FoldersResponse
		assert.NoError(t, json.Unmarshal(r.Body.Bytes(), &resp))

		paths := make([]string, 0, len(resp.Folders))

		for _, folder := range resp.Folders {
			paths = append(paths, folder.Path)
		}

		return paths
	}

	t.Run("Parent", func(t *testing.T) {
		paths := listFolders(t, "")
		for _, name := range names {
			assert.Contains(t, paths, parent+"/"+name)
		}
	})
	t.Run("Child", func(t *testing.T) {
		for _, name := range names {
			assert.Equal(t, []string{parent + "/" + name + "/2026"}, listFolders(t, "/"+url.PathEscape(name)), "%+q", name)
		}
	})
}

func TestSearchFolders_Headers(t *testing.T) {
	get.FolderCache().Flush()
	app, router, conf := NewApiTest()
	_ = conf.CreateDirectories()
	SearchFoldersOriginals(router)
	t.Cleanup(func() {
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Album{}, "album_type = ? and album_slug in (?,?)", "folder", "2025", "2025-01").Error)
		require.NoError(t, entity.UnscopedDb().Delete(&entity.Folder{}, "path in (?, ?)", "2025", "2025/01").Error)
	})

	// Request uncached results.
	r := PerformRequest(app, "GET", "/api/v1/folders/originals?uncached=true")
	assert.Equal(t, http.StatusOK, r.Code)
	result := r.Result()

	xFiles, err := strconv.Atoi(result.Header.Get("X-Files"))
	assert.NoError(t, err, "X-Files header should be an integer")
	xFolders, err := strconv.Atoi(result.Header.Get("X-Folders"))
	assert.NoError(t, err, "X-Folders header should be an integer")
	xCount, err := strconv.Atoi(result.Header.Get("X-Count"))
	assert.NoError(t, err, "X-Count header should be an integer")

	// X-Count is the combined number of files and folders returned.
	assert.Equal(t, xFiles+xFolders, xCount)

	// An unpaginated request reports the form's zero-value count and offset.
	assert.Equal(t, "0", result.Header.Get("X-Limit"))
	assert.Equal(t, "0", result.Header.Get("X-Offset"))
}

// TestSearchFolders_CachedHeaders checks that a cached folder search answer carries the same count,
// pagination and token headers as the uncached answer it was cached from.
func TestSearchFolders_CachedHeaders(t *testing.T) {
	app, router, conf := NewApiTest()
	require.NoError(t, conf.CreateDirectories())
	conf.SetAuthMode(config.AuthModePasswd)
	t.Cleanup(func() { conf.SetAuthMode(config.AuthModePublic) })
	SearchFoldersOriginals(router)

	// newSession creates a session of the named admin account that is deleted after the test.
	newSession := func(name string) *entity.Session {
		user := entity.FindUserByName(name)
		require.NotNil(t, user, name)
		s := entity.NewSession(conf.SessionMaxAge(), conf.SessionTimeout()).SetUser(user)
		require.NoError(t, s.Create())
		t.Cleanup(func() { _ = s.Delete() })
		return s
	}
	first, second := newSession("admin"), newSession("alice")
	require.NotEqual(t, SessionPreviewToken(first), SessionPreviewToken(second))

	get.FolderCache().Flush()
	t.Cleanup(get.FolderCache().Flush)

	target := "/api/v1/folders/originals?count=50&offset=2"
	uncached := AuthenticatedRequest(app, http.MethodGet, target, first.AuthToken())
	require.Equal(t, http.StatusOK, uncached.Code)
	require.Equal(t, 1, get.FolderCache().ItemCount())
	cached := AuthenticatedRequest(app, http.MethodGet, target, second.AuthToken())
	require.Equal(t, http.StatusOK, cached.Code)
	assert.JSONEq(t, uncached.Body.String(), cached.Body.String())

	for _, name := range []string{"X-Files", "X-Folders", "X-Count", "X-Limit", "X-Offset"} {
		assert.NotEmpty(t, uncached.Header().Get(name), name)
		assert.Equal(t, uncached.Header().Get(name), cached.Header().Get(name), name)
	}

	// The token headers belong to the session that made the request, not to the one the answer was cached for.
	assert.Equal(t, SessionPreviewToken(first), uncached.Header().Get("X-Preview-Token"))
	assert.Equal(t, SessionPreviewToken(second), cached.Header().Get("X-Preview-Token"))
	if token := cached.Header().Get("X-Download-Token"); strings.Contains(token, ".") {
		assert.Contains(t, token, "."+second.ID+".")
	} else {
		assert.Equal(t, SessionDownloadToken(second), token)
	}

	// The counts of a cached answer come from the cached entry.
	for key := range get.FolderCache().Items() {
		get.FolderCache().SetDefault(key, FoldersResponse{Root: entity.RootOriginals, Cached: true})
	}
	empty := AuthenticatedRequest(app, http.MethodGet, target, second.AuthToken())
	require.Equal(t, http.StatusOK, empty.Code)
	assert.Equal(t, "0", empty.Header().Get("X-Folders"))
	assert.Equal(t, "0", empty.Header().Get("X-Count"))
	assert.Equal(t, "50", empty.Header().Get("X-Limit"))
}

func TestAddFoldersHeaders(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		resp := FoldersResponse{Files: make([]entity.File, 2), Folders: make([]entity.Folder, 3)}
		addFoldersHeaders(c, nil, form.SearchFolders{Count: 10, Offset: 5}, resp)
		h := c.Writer.Header()
		assert.Equal(t, "2", h.Get("X-Files"))
		assert.Equal(t, "3", h.Get("X-Folders"))
		assert.Equal(t, "5", h.Get("X-Count"))
		assert.Equal(t, "10", h.Get("X-Limit"))
		assert.Equal(t, "5", h.Get("X-Offset"))
		assert.Empty(t, h.Get("X-Preview-Token"))
		assert.Empty(t, h.Get("X-Download-Token"))
	})
	t.Run("Empty", func(t *testing.T) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		addFoldersHeaders(c, nil, form.SearchFolders{}, FoldersResponse{})
		assert.Equal(t, "0", c.Writer.Header().Get("X-Count"))
		assert.Equal(t, "0", c.Writer.Header().Get("X-Limit"))
	})
}

func TestGetFoldersImport(t *testing.T) {
	get.FolderCache().Flush()
	t.Run("Flat", func(t *testing.T) {
		app, router, conf := NewApiTest()
		_ = conf.CreateDirectories()
		expected, err := fs.Dirs(conf.ImportPath(), false, true)

		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Folder{}, "root = ? and path in (?, ?)", "import", "iphone", "raw").Error)
		})

		SearchFoldersImport(router)
		r := PerformRequest(app, "GET", "/api/v1/folders/import")

		// t.Logf("RESPONSE: %s", r.Body.Bytes())

		var resp FoldersResponse
		err = json.Unmarshal(r.Body.Bytes(), &resp)

		if err != nil {
			t.Fatal(err)
		}

		folders := resp.Folders

		if len(folders) != len(expected) {
			t.Fatalf("response contains %d folders", len(folders))
		}

		if len(folders) == 0 {
			// There are no existing folders, that's ok.
			return
		}

		for _, folder := range folders {
			assert.Equal(t, "", folder.FolderDescription)
			assert.Equal(t, entity.MediaUnknown, folder.FolderType)
			assert.Equal(t, sortby.Name, folder.FolderOrder)
			assert.Equal(t, entity.RootImport, folder.Root)
			assert.IsType(t, "", folder.FolderUID)
			assert.Equal(t, false, folder.FolderFavorite)
			assert.Equal(t, false, folder.FolderIgnore)
			assert.Equal(t, false, folder.FolderWatch)
		}

	})
	t.Run("Recursive", func(t *testing.T) {
		app, router, conf := NewApiTest()
		_ = conf.CreateDirectories()
		expected, err := fs.Dirs(conf.ImportPath(), true, true)

		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Folder{}, "root = ? and path in (?, ?)", "import", "iphone", "raw").Error)
		})

		SearchFoldersImport(router)
		r := PerformRequest(app, "GET", "/api/v1/folders/import?recursive=true")

		var resp FoldersResponse
		err = json.Unmarshal(r.Body.Bytes(), &resp)

		if err != nil {
			t.Fatal(err)
		}

		folders := resp.Folders

		if len(folders) != len(expected) {
			t.Fatalf("response contains %d folders", len(folders))
		}

		for _, folder := range folders {
			assert.Equal(t, "", folder.FolderDescription)
			assert.Equal(t, entity.MediaUnknown, folder.FolderType)
			assert.Equal(t, sortby.Name, folder.FolderOrder)
			assert.Equal(t, entity.RootImport, folder.Root)
			assert.IsType(t, "", folder.FolderUID)
			assert.Equal(t, false, folder.FolderFavorite)
			assert.Equal(t, false, folder.FolderIgnore)
			assert.Equal(t, false, folder.FolderWatch)
		}
	})
}
