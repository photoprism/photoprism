package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// fileTestFolder creates a folder in the originals and removes it, its photos and their files when the test ends.
func fileTestFolder(t *testing.T, conf *config.Config, name string) (folder, dir string) {
	t.Helper()

	folder = name + rnd.Base36(10)
	dir = filepath.Join(conf.OriginalsPath(), folder)
	require.NoError(t, fs.MkdirAll(dir))

	t.Cleanup(func() {
		db := entity.UnscopedDb().Unscoped().Session(&gorm.Session{})
		var photos []entity.Photo
		require.NoError(t, db.Where("photo_path = ? OR photo_path LIKE ?", folder, folder+"/%").Find(&photos).Error)
		var files []entity.File
		require.NoError(t, db.Where("file_name LIKE ?", folder+"/%").Find(&files).Error)
		for _, file := range files {
			require.NoError(t, db.Delete(&entity.Marker{}, "file_uid = ?", file.FileUID).Error)
			require.NoError(t, db.Delete(&entity.FileShare{}, "file_id = ?", file.ID).Error)
			require.NoError(t, db.Delete(&entity.FileSync{}, "file_id = ?", file.ID).Error)
		}
		for _, photo := range photos {
			require.NoError(t, db.Delete(&entity.Details{}, "photo_id = ?", photo.ID).Error)
			require.NoError(t, db.Delete(&entity.PhotoLabel{}, "photo_id = ?", photo.ID).Error)
			require.NoError(t, db.Delete(&entity.PhotoKeyword{}, "photo_id = ?", photo.ID).Error)
			require.NoError(t, db.Delete(&entity.PhotoAlbum{}, "photo_uid = ?", photo.PhotoUID).Error)
		}
		require.NoError(t, db.Delete(&entity.File{}, "file_name LIKE ?", folder+"/%").Error)
		require.NoError(t, db.Delete(&entity.Photo{}, "photo_path = ? OR photo_path LIKE ?", folder, folder+"/%").Error)
		require.NoError(t, os.RemoveAll(dir))
	})

	return folder, dir
}

// newTestPhoto creates a photo in the folder and a file for each name, the first one primary, copying src for each
// file in the originals; a name ending in "@sidecar" creates a primary file in the sidecar root instead.
func newTestPhoto(t *testing.T, folder, dir, photoName, src string, names ...string) (*entity.Photo, []*entity.File) {
	t.Helper()

	photo := entity.NewUserPhoto(true, "")
	photo.PhotoPath = folder
	photo.PhotoName = photoName
	require.NoError(t, photo.Create())

	files := make([]*entity.File, 0, len(names))

	for i, name := range names {
		root := entity.RootOriginals

		if base, ok := strings.CutSuffix(name, "@sidecar"); ok {
			name, root = base, entity.RootSidecar
		} else {
			require.NoError(t, fs.Copy(src, filepath.Join(dir, name), true))
		}

		file := &entity.File{
			FileUID: rnd.GenerateUID(entity.FileUID), PhotoID: photo.ID, PhotoUID: photo.PhotoUID,
			FileName: folder + "/" + name, FileRoot: root, FilePrimary: i == 0,
			FileHash: rnd.GenerateUID(entity.FileUID), FileType: fs.ImageJpeg.String(),
		}
		require.NoError(t, file.Create())
		files = append(files, file)
	}

	return &photo, files
}

// findTestFile returns the stored file with the UID, also when it was deleted.
func findTestFile(t *testing.T, fileUid string) entity.File {
	t.Helper()

	var file entity.File
	require.NoError(t, entity.UnscopedDb().Unscoped().First(&file, "file_uid = ?", fileUid).Error)

	return file
}

// TestPhotoFileMembership checks that the file actions of a photo act only on a file of the photo in the URL.
func TestPhotoFileMembership(t *testing.T) {
	app, router, conf := NewApiTest()
	PhotoUnstack(router)
	PhotoPrimary(router)
	ChangeFileOrientation(router)
	DeleteFile(router)

	folder, dir := fileTestFolder(t, conf, "membership")
	other, _ := newTestPhoto(t, folder, dir, "other", "./testdata/face_160x160.jpg", "other.jpg")
	stack, stackFiles := newTestPhoto(t, folder, dir, "stack", "./testdata/london_160x160.jpg", "stack.jpg", "edited.jpg")
	file := stackFiles[1]

	var photos int64
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_path = ?", folder).Count(&photos).Error)

	for name, req := range map[string]func() int{
		"Unstack": func() int {
			return PerformRequest(app, http.MethodPost, "/api/v1/photos/"+other.PhotoUID+"/files/"+file.FileUID+"/unstack").Code
		},
		"Primary": func() int {
			return PerformRequest(app, http.MethodPost, "/api/v1/photos/"+other.PhotoUID+"/files/"+file.FileUID+"/primary").Code
		},
		"Orientation": func() int {
			return PerformRequestWithBody(app, http.MethodPut, "/api/v1/photos/"+other.PhotoUID+"/files/"+file.FileUID+"/orientation", `{"Orientation": 6}`).Code
		},
		"Delete": func() int {
			return PerformRequest(app, http.MethodDelete, "/api/v1/photos/"+other.PhotoUID+"/files/"+file.FileUID).Code
		},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, http.StatusNotFound, req())

			// The file stays with its photo, unchanged on disk, and no photo is added.
			stored := findTestFile(t, file.FileUID)
			assert.Equal(t, stack.PhotoUID, stored.PhotoUID)
			assert.False(t, stored.FilePrimary)
			assert.False(t, stored.DeletedAt.Valid)
			assert.Equal(t, file.FileName, stored.FileName)
			assert.FileExists(t, filepath.Join(conf.OriginalsPath(), file.FileName))

			var count int64
			require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_path = ?", folder).Count(&count).Error)
			assert.Equal(t, photos, count)
		})
	}
	t.Run("PrimaryOfOwnPhoto", func(t *testing.T) {
		// The same request for the photo the file belongs to succeeds.
		r := PerformRequest(app, http.MethodPost, "/api/v1/photos/"+stack.PhotoUID+"/files/"+file.FileUID+"/primary")
		assert.Equal(t, http.StatusOK, r.Code)
		assert.True(t, findTestFile(t, file.FileUID).FilePrimary)
		assert.False(t, findTestFile(t, stackFiles[0].FileUID).FilePrimary)
	})
	t.Run("PrimaryInvalidFile", func(t *testing.T) {
		// A file UID that is not valid does not select a file.
		r := PerformRequest(app, http.MethodPost, "/api/v1/photos/"+stack.PhotoUID+"/files/x/primary")
		assert.Equal(t, http.StatusNotFound, r.Code)
	})
}

// TestPhotoFileActions_OwnPhoto checks that the file actions work on a file of the photo in the URL.
func TestPhotoFileActions_OwnPhoto(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	app, router, conf := NewApiTest()
	PhotoUnstack(router)
	ChangeFileOrientation(router)
	DeleteFile(router)

	folder, dir := fileTestFolder(t, conf, "ownphoto")

	t.Run("UnstackPair", func(t *testing.T) {
		// A file stacked under the name of its photo is renamed and moved to a new photo once.
		photo, files := newTestPhoto(t, folder, dir, "pair", "./testdata/london_160x160.jpg", "pair.jpg", "pair.jpeg")
		require.NoError(t, fs.Copy("./testdata/face_160x160.jpg", filepath.Join(dir, "pair.jpeg"), true))
		second := files[1]

		r := PerformRequest(app, http.MethodPost, "/api/v1/photos/"+photo.PhotoUID+"/files/"+second.FileUID+"/unstack")
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		moved := findTestFile(t, second.FileUID)
		assert.NotEqual(t, photo.PhotoUID, moved.PhotoUID)
		assert.NotEqual(t, second.FileName, moved.FileName)
		assert.FileExists(t, filepath.Join(conf.OriginalsPath(), moved.FileName))

		// Repeating the request, or unstacking the file from its new photo, changes nothing.
		r = PerformRequest(app, http.MethodPost, "/api/v1/photos/"+photo.PhotoUID+"/files/"+second.FileUID+"/unstack")
		assert.Equal(t, http.StatusNotFound, r.Code)
		r = PerformRequest(app, http.MethodPost, "/api/v1/photos/"+moved.PhotoUID+"/files/"+second.FileUID+"/unstack")
		assert.Equal(t, http.StatusBadRequest, r.Code)
		assert.Equal(t, moved.FileName, findTestFile(t, second.FileUID).FileName)
		assert.FileExists(t, filepath.Join(conf.OriginalsPath(), moved.FileName))
	})
	t.Run("Orientation", func(t *testing.T) {
		if conf.DisableExifTool() {
			t.Skip("exiftool is disabled")
		}

		photo, files := newTestPhoto(t, folder, dir, "rotate", "./testdata/london_160x160.jpg", "rotate.jpg")
		r := PerformRequestWithBody(app, http.MethodPut, "/api/v1/photos/"+photo.PhotoUID+"/files/"+files[0].FileUID+"/orientation", `{"Orientation": 6}`)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		rotated := findTestFile(t, files[0].FileUID)
		assert.Equal(t, 6, rotated.Orientation())
	})
	t.Run("Delete", func(t *testing.T) {
		photo, files := newTestPhoto(t, folder, dir, "remove", "./testdata/london_160x160.jpg", "remove.jpg", "remove-copy.jpg")
		r := PerformRequest(app, http.MethodDelete, "/api/v1/photos/"+photo.PhotoUID+"/files/"+files[1].FileUID)
		require.Equal(t, http.StatusOK, r.Code, r.Body.String())
		assert.NoFileExists(t, filepath.Join(dir, "remove-copy.jpg"))
		assert.FileExists(t, filepath.Join(dir, "remove.jpg"))
	})
}
