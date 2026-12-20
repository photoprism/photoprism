package photoprism

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
)

func TestFileName(t *testing.T) {
	c := config.TestConfig()
	t.Run("Sidecar", func(t *testing.T) {
		assert.Equal(t, c.SidecarPath()+"/test.jpg", FileName("sidecar", "test.jpg"))
	})
	t.Run("Import", func(t *testing.T) {
		assert.Equal(t, c.ImportPath()+"/test.jpg", FileName("import", "test.jpg"))
	})
	t.Run("Examples", func(t *testing.T) {
		assert.Equal(t, c.SamplesPath()+"/test.jpg", FileName(entity.RootSamples, "test.jpg"))
	})
	t.Run("MediaCache", func(t *testing.T) {
		assert.Equal(t, c.MediaCachePath()+"/a/b/c/test.mp4", FileName(entity.RootMedia, "a/b/c/test.mp4"))
	})
}

func TestConfigFileName(t *testing.T) {
	c := config.TestConfig()
	t.Run("Sidecar", func(t *testing.T) {
		assert.Equal(t, c.SidecarPath()+"/test.jpg", ConfigFileName(c, entity.RootSidecar, "test.jpg"))
	})
	t.Run("Import", func(t *testing.T) {
		assert.Equal(t, c.ImportPath()+"/test.jpg", ConfigFileName(c, entity.RootImport, "test.jpg"))
	})
	t.Run("Examples", func(t *testing.T) {
		assert.Equal(t, c.SamplesPath()+"/test.jpg", ConfigFileName(c, entity.RootSamples, "test.jpg"))
	})
	t.Run("MediaCache", func(t *testing.T) {
		assert.Equal(t, c.MediaCachePath()+"/a/b/c/test.mp4", ConfigFileName(c, entity.RootMedia, "a/b/c/test.mp4"))
	})
	t.Run("Originals", func(t *testing.T) {
		// An unknown root resolves against originals, which is where indexed files live.
		assert.Equal(t, c.OriginalsPath()+"/test.jpg", ConfigFileName(c, "", "test.jpg"))
	})
	t.Run("MatchesPackageConfig", func(t *testing.T) {
		assert.Equal(t, FileName(entity.RootSidecar, "test.jpg"), ConfigFileName(Config(), entity.RootSidecar, "test.jpg"))
	})
	t.Run("NilConfig", func(t *testing.T) {
		// Without a configuration there is no root to resolve against, so the name is
		// returned unchanged rather than joined onto an empty path.
		assert.Equal(t, "test.jpg", ConfigFileName(nil, entity.RootOriginals, "test.jpg"))
	})
}

func TestCacheName(t *testing.T) {
	t.Run("CacheKeyEmpty", func(t *testing.T) {
		r, err := CacheName("abcdghoj", "test", "")
		assert.Error(t, err)
		assert.Empty(t, r)
	})
	t.Run("Success", func(t *testing.T) {
		r, err := CacheName("abcdghoj", "test", "juh")
		if err != nil {
			t.Fatal(err)
		}
		assert.Contains(t, r, "test/a/b/c/abcdghoj_juh")
	})
	t.Run("FilehashTooShort", func(t *testing.T) {
		r, err := CacheName("ab", "test", "juh")
		assert.Error(t, err)
		assert.Empty(t, r)
	})
}

func TestRelName(t *testing.T) {
	c := config.TestConfig()
	t.Run("SidecarPath", func(t *testing.T) {
		assert.Equal(t, "foo/test.jpg", RelName(FileName("sidecar", "foo/test.jpg"), c.SidecarPath()))
	})
}

func TestRootPath(t *testing.T) {
	c := config.TestConfig()
	t.Run("SidecarPath", func(t *testing.T) {
		assert.Equal(t, c.SidecarPath(), RootPath(FileName("sidecar", "test.jpg")))
	})
	t.Run("MediaCachePath", func(t *testing.T) {
		assert.Equal(t, c.MediaCachePath(), RootPath(filepath.Join(c.MediaCachePath(), "a", "b", "c", "abc.mp4")))
	})
}

func TestRoot(t *testing.T) {
	t.Run("SidecarPath", func(t *testing.T) {
		assert.Equal(t, entity.RootSidecar, Root(FileName("sidecar", "test.jpg")))
	})
	t.Run("SiblingPrefix", func(t *testing.T) {
		assert.Equal(t, entity.RootOriginals, Root(FileName(entity.RootOriginals, "2024/test.jpg")))
		assert.Equal(t, entity.RootUnknown, Root(Config().OriginalsPath()+"2/2024/test.jpg"))
		assert.Equal(t, entity.RootUnknown, Root(Config().SidecarPath()+"-other/test.jpg"))
	})
	t.Run("MediaCache", func(t *testing.T) {
		assert.Equal(t, entity.RootMedia, Root(filepath.Join(Config().MediaCachePath(), "a", "b", "c", "abc.mp4")))
		assert.Equal(t, entity.RootUnknown, Root(filepath.Join(Config().ThumbCachePath(), "a", "b", "c", "abc_tile_224.jpg")))
		assert.Equal(t, entity.RootUnknown, Root(Config().MediaCachePath()+"-other/test.jpg"))
	})
}

func TestRoot_Layouts(t *testing.T) {
	// useLayout makes a config with the given folders, relative to a new temporary folder, the package config.
	useLayout := func(t *testing.T, originals, importPath, sidecar, cache string) string {
		dir := t.TempDir()
		c := config.NewMinimalTestConfig(t.TempDir())
		c.Options().OriginalsPath = filepath.Join(dir, originals)
		c.Options().ImportPath = filepath.Join(dir, importPath)
		c.Options().SidecarPath = filepath.Join(dir, sidecar)
		c.Options().CachePath = filepath.Join(dir, cache)
		usePackageConfig(t, c)
		return dir
	}

	t.Run("SeparateFolders", func(t *testing.T) {
		dir := useLayout(t, "originals", "import", "storage/sidecar", "storage/cache")
		assert.Equal(t, entity.RootOriginals, Root(filepath.Join(dir, "originals/2024/a.jpg")))
		assert.Equal(t, entity.RootImport, Root(filepath.Join(dir, "import/a.jpg")))
		assert.Equal(t, entity.RootSidecar, Root(filepath.Join(dir, "storage/sidecar/2024/a.jpg.json")))
		assert.Equal(t, entity.RootMedia, Root(filepath.Join(dir, "storage/cache/media/a/b/c/abc.mp4")))
		assert.Equal(t, entity.RootUnknown, Root(filepath.Join(dir, "storage/cache/thumbnails/a/b/c/abc_tile_224.jpg")))
		assert.Equal(t, entity.RootUnknown, Root(filepath.Join(dir, "storage/other/a.jpg")))
		assert.Equal(t, entity.RootUnknown, Root(filepath.Join(dir, "storage/cache/media-other/a.jpg")))
	})
	t.Run("StorageInOriginals", func(t *testing.T) {
		// Without a storage path, the storage folder lies in the originals folder.
		dir := useLayout(t, "originals", "import", "originals/.photoprism/storage/sidecar", "originals/.photoprism/storage/cache")
		assert.Equal(t, entity.RootOriginals, Root(filepath.Join(dir, "originals/2024/a.jpg")))
		assert.Equal(t, entity.RootOriginals, Root(filepath.Join(dir, "originals/.photoprism/storage/sidecar/2024/a.jpg.json")))
		assert.Equal(t, entity.RootMedia, Root(filepath.Join(dir, "originals/.photoprism/storage/cache/media/a/b/c/abc.mp4")))
		assert.Equal(t, entity.RootOriginals, Root(filepath.Join(dir, "originals/.photoprism/storage/cache/thumbnails/a/b/c/abc_tile_224.jpg")))
	})
	t.Run("CacheIsStorage", func(t *testing.T) {
		// Only the media cache decides, so library folders next to it keep their roots.
		dir := useLayout(t, "originals", "storage/import", "storage/sidecar", "storage")
		assert.Equal(t, entity.RootSidecar, Root(filepath.Join(dir, "storage/sidecar/2024/a.jpg.json")))
		assert.Equal(t, entity.RootImport, Root(filepath.Join(dir, "storage/import/a.jpg")))
		assert.Equal(t, entity.RootMedia, Root(filepath.Join(dir, "storage/media/a/b/c/abc.mp4")))
	})
	t.Run("OriginalsInCache", func(t *testing.T) {
		dir := useLayout(t, "data/originals", "data/import", "data/sidecar", "data")
		assert.Equal(t, entity.RootOriginals, Root(filepath.Join(dir, "data/originals/2024/a.jpg")))
		assert.Equal(t, entity.RootSidecar, Root(filepath.Join(dir, "data/sidecar/2024/a.jpg.json")))
		assert.Equal(t, entity.RootMedia, Root(filepath.Join(dir, "data/media/a/b/c/abc.mp4")))
	})
}

func TestRootRelName(t *testing.T) {
	t.Run("SidecarPath", func(t *testing.T) {
		assert.Equal(t, "foo/test.jpg", RootRelName(FileName("sidecar", "foo/test.jpg")))
	})
}

// TestDisplayFolder verifies the folder names shown in notifications.
func TestDisplayFolder(t *testing.T) {
	t.Run("Subfolder", func(t *testing.T) {
		assert.Equal(t, "2024/trip", displayFolder("/photoprism/originals/2024/trip", "/photoprism/originals"))
	})
	t.Run("Base", func(t *testing.T) {
		assert.Equal(t, "/", displayFolder("/photoprism/originals", "/photoprism/originals"))
	})
	t.Run("NoBase", func(t *testing.T) {
		assert.Equal(t, "batch1", displayFolder("/photoprism/storage/users/u1/upload/batch1", ""))
	})
	t.Run("Uncleaned", func(t *testing.T) {
		assert.Equal(t, "etc/x", displayFolder("/photoprism/import//etc/x/", "/photoprism/import"))
		assert.Equal(t, "x", displayFolder("/photoprism/import/../import/./x", "/photoprism/import"))
	})
	t.Run("OutsideBase", func(t *testing.T) {
		assert.Equal(t, "other", displayFolder("/tmp/other", "/photoprism/import"))
	})
}
