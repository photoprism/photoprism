package photoprism

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestDeletePhoto(t *testing.T) {
	testconfig.CleanupTestRemoveOriginalsSidecar(t)
	c := Config()

	// newPhoto creates a photo with the given path and name in the index.
	newPhoto := func(t *testing.T, photoPath, photoName string) *entity.Photo {
		t.Helper()
		p := &entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoPath: photoPath, PhotoName: photoName}
		require.NoError(t, p.Create())
		return p
	}

	// writeYaml writes a YAML backup with the given relative name to the sidecar folder.
	writeYaml := func(t *testing.T, relName string) string {
		t.Helper()
		fileName := filepath.Join(c.SidecarPath(), relName)
		require.NoError(t, fs.MkdirAll(filepath.Dir(fileName)))
		require.NoError(t, os.WriteFile(fileName, []byte("UID: test\n"), fs.ModeFile))
		t.Cleanup(func() { _ = os.Remove(fileName) })
		return fileName
	}

	t.Run("Success", func(t *testing.T) {
		folder := "delete-photo-" + rnd.Base36(8)
		p := newPhoto(t, folder, "IMG_1")
		yamlName := writeYaml(t, filepath.Join(folder, "IMG_1.yml"))
		numFiles, err := DeletePhoto(p, false, false)
		require.NoError(t, err)
		assert.Equal(t, 1, numFiles)
		assert.NoFileExists(t, yamlName)
	})
	t.Run("NotFileName", func(t *testing.T) {
		// The backup named after the folder belongs to another photo.
		for _, name := range []string{"", "."} {
			folder := "delete-photo-" + rnd.Base36(8)
			p := newPhoto(t, folder, name)
			yamlName := writeYaml(t, folder+".yml")
			numFiles, err := DeletePhoto(p, false, false)
			require.NoError(t, err)
			assert.Equal(t, 0, numFiles)
			assert.FileExists(t, yamlName)
		}
	})
	t.Run("RootDot", func(t *testing.T) {
		// A root-level photo named "." would name the backup of the photo named after the originals folder.
		p := newPhoto(t, "", ".")
		yamlName := writeYaml(t, filepath.Join(filepath.Dir(c.OriginalsPath()), filepath.Base(c.OriginalsPath())+".yml"))
		numFiles, err := DeletePhoto(p, false, false)
		require.NoError(t, err)
		assert.Equal(t, 0, numFiles)
		assert.FileExists(t, yamlName)
	})
	t.Run("Nil", func(t *testing.T) {
		_, err := DeletePhoto(nil, false, false)
		assert.Error(t, err)
	})
	t.Run("InvalidPhoto", func(t *testing.T) {
		// An invalid photo is refused before its files are read.
		_, err := DeletePhoto(&entity.Photo{}, true, false)
		assert.Error(t, err)
	})
	t.Run("OriginalExists", func(t *testing.T) {
		// The files of a photo whose original is back stay, the YAML backup with its metadata edits included.
		p := newPurgeTestPhoto(t)
		// As for cleanup, whose photos have only deleted file rows.
		_, err := p.photo.Delete(false)
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(filepath.Dir(p.original), fs.ModeDir))
		require.NoError(t, os.WriteFile(p.original, []byte("raw"), fs.ModeFile))
		numFiles, err := DeletePhoto(p.photo, true, false)
		require.NoError(t, err)
		assert.Zero(t, numFiles)
		assert.Equal(t, []bool{true, true, true, true}, p.remaining())
		assert.FileExists(t, p.original)
		// The rows still go.
		var count int64
		require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("photo_id = ?", p.photo.ID).Count(&count).Error)
		assert.Zero(t, count)
	})
	t.Run("WithOriginals", func(t *testing.T) {
		// Deleting a photo with its originals removes an existing original.
		p := newPurgeTestPhoto(t)
		require.NoError(t, os.MkdirAll(filepath.Dir(p.original), fs.ModeDir))
		require.NoError(t, os.WriteFile(p.original, []byte("raw"), fs.ModeFile))
		_, err := DeletePhoto(p.photo, true, true)
		require.NoError(t, err)
		assert.NoFileExists(t, p.original)
		assert.Equal(t, []bool{false, false, false, true}, p.remaining())
	})
}

func TestDeleteFiles(t *testing.T) {
	c := Config()

	// write creates a file with the given name and removes it when the test ends.
	write := func(t *testing.T, fileName string) string {
		t.Helper()
		require.NoError(t, fs.MkdirAll(filepath.Dir(fileName)))
		require.NoError(t, os.WriteFile(fileName, []byte("{}"), fs.ModeFile))
		t.Cleanup(func() { _ = os.Remove(fileName) })
		return fileName
	}

	t.Run("MissingOriginal", func(t *testing.T) {
		folder := "delete-files-" + rnd.Base36(8)
		t.Cleanup(func() {
			_ = os.RemoveAll(filepath.Join(c.OriginalsPath(), folder))
			_ = os.RemoveAll(filepath.Join(c.SidecarPath(), folder))
		})
		file := entity.File{FileRoot: entity.RootOriginals, FileName: folder + "/IMG_2.jpg", FileHash: rnd.GenerateUID('h')}
		jsonName := write(t, filepath.Join(c.OriginalsPath(), folder, "IMG_2.jpg.json"))
		sidecarName := write(t, filepath.Join(c.SidecarPath(), folder, "IMG_2.jpg.jpg"))
		otherName := write(t, filepath.Join(c.SidecarPath(), folder, "IMG_3.jpg.jpg"))
		require.NoFileExists(t, filepath.Join(c.OriginalsPath(), file.FileName))

		assert.Equal(t, 2, DeleteFiles(entity.Files{file}, true))
		assert.NoFileExists(t, jsonName)
		assert.NoFileExists(t, sidecarName)
		assert.FileExists(t, otherName)
	})
	t.Run("SidecarPathIsOriginals", func(t *testing.T) {
		// Files next to a missing original are kept when the sidecar folder is the originals folder.
		prev := c.Options().SidecarPath
		c.Options().SidecarPath = c.OriginalsPath()
		t.Cleanup(func() { c.Options().SidecarPath = prev })

		folder := "delete-files-" + rnd.Base36(8)
		t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(c.OriginalsPath(), folder)) })
		file := entity.File{FileRoot: entity.RootOriginals, FileName: folder + "/IMG_6.jpg", FileHash: rnd.GenerateUID('h')}
		otherName := write(t, filepath.Join(c.OriginalsPath(), folder, "IMG_6.heic"))

		assert.Equal(t, 0, DeleteFiles(entity.Files{file}, false))
		assert.FileExists(t, otherName)
	})
	t.Run("RelativeSidecarPath", func(t *testing.T) {
		// Files next to a missing original are kept with a relative sidecar path, also when run from the originals folder.
		prev := c.Options().SidecarPath
		c.Options().SidecarPath = "."
		t.Cleanup(func() { c.Options().SidecarPath = prev })
		t.Chdir(c.OriginalsPath())

		folder := "delete-files-" + rnd.Base36(8)
		t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(c.OriginalsPath(), folder)) })
		file := entity.File{FileRoot: entity.RootOriginals, FileName: folder + "/IMG_7.jpg", FileHash: rnd.GenerateUID('h')}
		otherName := write(t, filepath.Join(c.OriginalsPath(), folder, "IMG_7.heic"))

		assert.Equal(t, 0, DeleteFiles(entity.Files{file}, false))
		assert.FileExists(t, otherName)
	})
	t.Run("MissingOriginalJsonKept", func(t *testing.T) {
		folder := "delete-files-" + rnd.Base36(8)
		t.Cleanup(func() {
			_ = os.RemoveAll(filepath.Join(c.OriginalsPath(), folder))
			_ = os.RemoveAll(filepath.Join(c.SidecarPath(), folder))
		})
		file := entity.File{FileRoot: entity.RootOriginals, FileName: folder + "/IMG_4.jpg", FileHash: rnd.GenerateUID('h')}
		jsonName := write(t, filepath.Join(c.OriginalsPath(), folder, "IMG_4.jpg.json"))
		sidecarName := write(t, filepath.Join(c.SidecarPath(), folder, "IMG_4.jpg.jpg"))

		// The JSON sidecar in originals stays unless originals are deleted too.
		assert.Equal(t, 1, DeleteFiles(entity.Files{file}, false))
		assert.FileExists(t, jsonName)
		assert.NoFileExists(t, sidecarName)
	})
	t.Run("SymlinksAndFolders", func(t *testing.T) {
		// Links that match are removed without following them; folders are not removed.
		folder := "delete-files-" + rnd.Base36(8)
		t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(c.SidecarPath(), folder)) })
		target := write(t, filepath.Join(c.SidecarPath(), folder, "target.txt"))
		link := filepath.Join(c.SidecarPath(), folder, "IMG_8.jpg.link")
		require.NoError(t, os.Symlink(target, link))
		dangling := filepath.Join(c.SidecarPath(), folder, "IMG_8.jpg.dangling")
		require.NoError(t, os.Symlink(filepath.Join(c.SidecarPath(), folder, "missing.txt"), dangling))
		dir := filepath.Join(c.SidecarPath(), folder, "IMG_8.jpg.dir")
		require.NoError(t, os.MkdirAll(dir, fs.ModeDir))
		file := entity.File{FileRoot: entity.RootOriginals, FileName: folder + "/IMG_8.jpg", FileHash: rnd.GenerateUID('h')}
		assert.Equal(t, 2, DeleteFiles(entity.Files{file}, false))
		for _, name := range []string{link, dangling} {
			_, err := os.Lstat(name)
			assert.True(t, os.IsNotExist(err), name)
		}
		assert.FileExists(t, target)
		assert.DirExists(t, dir)
	})
	t.Run("SidecarRowOutsideFolder", func(t *testing.T) {
		outside := write(t, filepath.Join(filepath.Dir(c.SidecarPath()), "delete-files-"+rnd.Base36(8)+".jpg"))
		outsideJson := write(t, outside+".json")
		file := entity.File{FileRoot: entity.RootSidecar, FileName: "../" + filepath.Base(outside), FileHash: rnd.GenerateUID('h')}
		assert.Zero(t, DeleteFiles(entity.Files{file}, false))
		assert.FileExists(t, outside)
		assert.FileExists(t, outsideJson)
	})
	t.Run("SidecarRowSidecarPathIsImport", func(t *testing.T) {
		// The file of a sidecar row is kept when the sidecar folder is a library folder.
		prev := c.Options().SidecarPath
		c.Options().SidecarPath = c.ImportPath()
		t.Cleanup(func() { c.Options().SidecarPath = prev })
		folder := "delete-files-" + rnd.Base36(8)
		t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(c.ImportPath(), folder)) })
		preview := write(t, filepath.Join(c.ImportPath(), folder, "IMG_9.cr2.jpg"))
		previewJson := write(t, preview+".json")
		file := entity.File{FileRoot: entity.RootSidecar, FileName: folder + "/IMG_9.cr2.jpg", FileHash: rnd.GenerateUID('h')}
		assert.Zero(t, DeleteFiles(entity.Files{file}, false))
		assert.FileExists(t, preview)
		assert.FileExists(t, previewJson)
	})
	t.Run("EmptyName", func(t *testing.T) {
		// A row without a name does not name the originals folder and its neighbors.
		jsonName := write(t, c.OriginalsPath()+".json")
		assert.Zero(t, DeleteFiles(entity.Files{{FileRoot: entity.RootOriginals, FileName: "", FileHash: rnd.GenerateUID('h')}}, true))
		assert.FileExists(t, jsonName)
	})
	t.Run("SidecarPathInOriginals", func(t *testing.T) {
		// A sidecar folder in a storage folder inside the originals: sidecar rows are judged by their own root.
		storage := filepath.Join(c.OriginalsPath(), ".photoprism")
		require.NoDirExists(t, storage, "other tests expect the originals folder to stay empty")
		t.Cleanup(func() { _ = os.RemoveAll(storage) })
		prev := c.Options().SidecarPath
		c.Options().SidecarPath = filepath.Join(storage, "sidecar")
		t.Cleanup(func() { c.Options().SidecarPath = prev })
		folder := "delete-files-" + rnd.Base36(8)
		preview := write(t, filepath.Join(c.SidecarPath(), folder, "other.jpg"))
		previewJson := write(t, preview+".json")
		file := entity.File{FileRoot: entity.RootSidecar, FileName: folder + "/other.jpg", FileHash: rnd.GenerateUID('h')}
		assert.Equal(t, 2, DeleteFiles(entity.Files{file}, false))
		assert.NoFileExists(t, preview)
		assert.NoFileExists(t, previewJson)
	})
	t.Run("SidecarRow", func(t *testing.T) {
		// The file a sidecar row names is removed, also where the name search of the original does not find it.
		folder := "delete-files-" + rnd.Base36(8)
		t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(c.SidecarPath(), folder)) })
		preview := write(t, filepath.Join(c.SidecarPath(), folder, "other.jpg"))
		previewJson := write(t, preview+".json")
		file := entity.File{FileRoot: entity.RootSidecar, FileName: folder + "/other.jpg", FileHash: rnd.GenerateUID('h')}
		assert.Equal(t, 2, DeleteFiles(entity.Files{file}, false))
		assert.NoFileExists(t, preview)
		assert.NoFileExists(t, previewJson)
	})
	t.Run("ExifToolCache", func(t *testing.T) {
		// cacheFile writes the ExifTool cache of a new hash and returns the hash and the file name.
		cacheFile := func(t *testing.T) (string, string) {
			hash := testHash()
			fileName, err := ExifToolCacheName(hash)
			require.NoError(t, err)
			return hash, write(t, fileName)
		}
		missing := func(hash string) entity.File {
			return entity.File{FileRoot: entity.RootOriginals, FileName: "delete-files-" + rnd.Base36(8) + "/IMG.jpg", FileHash: hash}
		}
		t.Run("Unused", func(t *testing.T) {
			hash, fileName := cacheFile(t)
			assert.Equal(t, 1, DeleteFiles(entity.Files{missing(hash)}, false))
			assert.NoFileExists(t, fileName)
		})
		t.Run("OtherFile", func(t *testing.T) {
			hash, fileName := cacheFile(t)
			photo := entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID)}
			require.NoError(t, photo.Create())
			t.Cleanup(func() { _, _ = photo.DeletePermanently() })
			other := entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileName: "delete-files-" + rnd.Base36(8) + "/copy.jpg", FileRoot: entity.RootSidecar, FileHash: hash}
			require.NoError(t, other.Create())
			assert.Zero(t, DeleteFiles(entity.Files{missing(hash)}, false))
			assert.FileExists(t, fileName)
		})
		t.Run("Thumb", func(t *testing.T) {
			// A cover keeps the thumbnails of a hash, not the ExifTool export of the deleted file.
			hash, fileName := cacheFile(t)
			label := entity.NewLabel("Delete Files "+rnd.Base36(8), 0)
			require.NoError(t, label.Create())
			t.Cleanup(func() { _ = entity.UnscopedDb().Delete(label).Error })
			require.NoError(t, entity.UnscopedDb().Model(label).UpdateColumn("thumb", hash).Error)
			assert.Equal(t, 1, DeleteFiles(entity.Files{missing(hash)}, false))
			assert.NoFileExists(t, fileName)
		})
	})
}

func TestOriginalExists(t *testing.T) {
	c := Config()
	folder := "original-exists-" + rnd.Base36(8)
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(c.OriginalsPath(), folder)) })
	fileName := filepath.Join(c.OriginalsPath(), folder, "IMG_1.jpg")
	require.NoError(t, fs.MkdirAll(filepath.Dir(fileName)))
	require.NoError(t, os.WriteFile(fileName, []byte("jpg"), fs.ModeFile))
	t.Run("Exists", func(t *testing.T) {
		assert.True(t, originalExists(entity.Files{{FileRoot: entity.RootOriginals, FileName: folder + "/IMG_1.jpg"}}))
	})
	t.Run("Missing", func(t *testing.T) {
		assert.False(t, originalExists(entity.Files{{FileRoot: entity.RootOriginals, FileName: folder + "/IMG_2.jpg"}}))
	})
	t.Run("SidecarRow", func(t *testing.T) {
		assert.False(t, originalExists(entity.Files{{FileRoot: entity.RootSidecar, FileName: folder + "/IMG_1.jpg"}}))
	})
	t.Run("EmptyName", func(t *testing.T) {
		// A row without a name does not name the originals folder itself.
		assert.False(t, originalExists(entity.Files{{FileRoot: entity.RootOriginals, FileName: ""}}))
	})
	t.Run("EmptyRoot", func(t *testing.T) {
		assert.True(t, originalExists(entity.Files{{FileRoot: "", FileName: folder + "/IMG_1.jpg"}}))
	})
	t.Run("DanglingLink", func(t *testing.T) {
		// A link to a drive that is not mounted counts as an existing original.
		require.NoError(t, os.Symlink(filepath.Join(t.TempDir(), "unmounted.jpg"), filepath.Join(c.OriginalsPath(), folder, "IMG_3.jpg")))
		assert.True(t, originalExists(entity.Files{{FileRoot: entity.RootOriginals, FileName: folder + "/IMG_3.jpg"}}))
	})
	t.Run("None", func(t *testing.T) {
		assert.False(t, originalExists(nil))
	})
}

func TestRemovableFile(t *testing.T) {
	dir := t.TempDir()
	fileName := filepath.Join(dir, "file.txt")
	require.NoError(t, os.WriteFile(fileName, []byte("txt"), fs.ModeFile))
	link := filepath.Join(dir, "link")
	require.NoError(t, os.Symlink(filepath.Join(dir, "missing"), link))
	t.Run("File", func(t *testing.T) {
		assert.True(t, removableFile(fileName))
	})
	t.Run("DanglingLink", func(t *testing.T) {
		assert.True(t, removableFile(link))
	})
	t.Run("Folder", func(t *testing.T) {
		assert.False(t, removableFile(dir))
	})
	t.Run("Missing", func(t *testing.T) {
		assert.False(t, removableFile(filepath.Join(dir, "missing")))
	})
}

func TestInSidecarFolder(t *testing.T) {
	c := Config()
	t.Run("Inside", func(t *testing.T) {
		assert.True(t, inSidecarFolder(filepath.Join(c.SidecarPath(), "dir", "IMG_1.jpg")))
	})
	t.Run("Folder", func(t *testing.T) {
		assert.False(t, inSidecarFolder(c.SidecarPath()))
	})
	t.Run("Outside", func(t *testing.T) {
		assert.False(t, inSidecarFolder(filepath.Join(filepath.Dir(c.SidecarPath()), "IMG_1.jpg")))
	})
	t.Run("SidecarPathIsOriginals", func(t *testing.T) {
		prev := c.Options().SidecarPath
		c.Options().SidecarPath = c.OriginalsPath()
		t.Cleanup(func() { c.Options().SidecarPath = prev })
		assert.False(t, inSidecarFolder(filepath.Join(c.OriginalsPath(), "IMG_1.jpg")))
	})
}
