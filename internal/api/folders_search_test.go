package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/sortby"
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

	// Request uncached results so the count headers are always written
	// (a cache hit returns early before the headers are added).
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
