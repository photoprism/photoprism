package entity

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/config/customize"
	"github.com/photoprism/photoprism/internal/thumb/crop"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/media/colors"
	"github.com/photoprism/photoprism/pkg/media/projection"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestFile_RegenerateIndex(t *testing.T) {
	t.Run("ID", func(t *testing.T) {
		Db().Model(&File{ID: 1000000}).Update("media_id", gorm.Expr("null")).Update("photo_taken_at", gorm.Expr("null")).Update("time_index", gorm.Expr("null"))
		File{ID: 1000000}.RegenerateIndex()
		result := File{}
		if err := Db().Model(&File{ID: 1000000}).First(&result).Error; err != nil {
			t.Error(err)
		}
		assert.False(t, result.PhotoTakenAt.IsZero())
		assert.NotNil(t, result.MediaID)
		assert.NotNil(t, result.TimeIndex)
	})
	t.Run("PhotoID", func(t *testing.T) {
		Db().Model(&File{}).Where("photo_id = ?", 1000039).Update("media_id", gorm.Expr("null")).Update("photo_taken_at", gorm.Expr("null")).Update("time_index", gorm.Expr("null"))
		File{PhotoID: 1000039}.RegenerateIndex()
		result := File{}
		if err := Db().Model(&File{}).Where("photo_id = ?", 1000039).First(&result).Error; err != nil {
			t.Error(err)
		}
		assert.False(t, result.PhotoTakenAt.IsZero())
		assert.NotNil(t, result.MediaID)
		assert.NotNil(t, result.TimeIndex)
	})
	t.Run("PhotoUID", func(t *testing.T) {
		Db().Model(&File{}).Where("photo_uid = ?", "ps6sg6byk7wrbk32").Update("media_id", gorm.Expr("null")).Update("photo_taken_at", gorm.Expr("null")).Update("time_index", gorm.Expr("null"))
		File{PhotoUID: "ps6sg6byk7wrbk32"}.RegenerateIndex()
		result := File{}
		if err := Db().Model(&File{}).Where("photo_uid = ?", "ps6sg6byk7wrbk32").First(&result).Error; err != nil {
			t.Error(err)
		}
		assert.False(t, result.PhotoTakenAt.IsZero())
		assert.NotNil(t, result.MediaID)
		assert.NotNil(t, result.TimeIndex)
		assert.Equal(t, time.Date(2020, 11, 11, 15, 7, 18, 0, time.UTC), result.PhotoTakenAt)
		if result.MediaID != nil {
			assert.Equal(t, "9998999960-0-fs6sg6bw15bnl342", *result.MediaID)
		}
		if result.TimeIndex != nil {
			assert.Equal(t, "79798888849282-9998999960-0-fs6sg6bw15bnl342", *result.TimeIndex)
		}
	})
	t.Run("FirstFileByHash", func(t *testing.T) {
		f, err := FirstFileByHash("2cad9168fa6acc5c5c2965ddf6ec465ca42fd818")
		if err != nil {
			t.Fatal(err)
		}
		Db().Model(&f).Update("media_id", gorm.Expr("null")).Update("photo_taken_at", gorm.Expr("null")).Update("time_index", gorm.Expr("null"))
		f.RegenerateIndex()

		result, err := FirstFileByHash("2cad9168fa6acc5c5c2965ddf6ec465ca42fd818")
		require.NoError(t, err)
		assert.False(t, result.PhotoTakenAt.IsZero())
		assert.NotNil(t, result.MediaID)
		assert.NotNil(t, result.TimeIndex)
	})
	t.Run("All", func(t *testing.T) {
		Db().Exec("UPDATE files SET media_id = null, photo_taken_at = null, time_index = null WHERE photo_id IS NOT NULL")
		File{}.RegenerateIndex()
		count := int64(0)
		Db().Model(&File{}).Where(gorm.Expr("photo_id IS NOT NULL AND photo_taken_at IS NOT NULL")).Count(&count)
		assert.Greater(t, count, int64(67))
		count = int64(0)
		Db().Model(&File{}).Where(gorm.Expr("photo_id IS NOT NULL AND media_id IS NOT NULL")).Count(&count)
		assert.Greater(t, count, int64(67))
		count = int64(0)
		Db().Model(&File{}).Where(gorm.Expr("photo_id IS NOT NULL AND time_index IS NOT NULL")).Count(&count)
		assert.Greater(t, count, int64(67))
	})
}

func TestRegenerateIndexForPhotoIDs(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		RegenerateIndexForPhotoIDs(nil)
		RegenerateIndexForPhotoIDs([]uint{})
	})
	t.Run("UpdatesFileIndex", func(t *testing.T) {
		// Find a photo whose primary file carries a search time index.
		var f File
		if err := UnscopedDb().Where("photo_id > 0 AND file_primary = TRUE AND time_index IS NOT NULL").First(&f).Error; err != nil {
			t.Skip("no suitable file fixture")
			return
		}

		var photo Photo
		require.NoError(t, UnscopedDb().First(&photo, f.PhotoID).Error)

		origIndex := ""
		if f.TimeIndex != nil {
			origIndex = *f.TimeIndex
		}
		origLocal := photo.TakenAtLocal

		// Shift the photo date so the derived index must change.
		newLocal := time.Date(1975, 6, 15, 12, 0, 0, 0, time.UTC)
		if origLocal.Year() == newLocal.Year() {
			newLocal = time.Date(1985, 6, 15, 12, 0, 0, 0, time.UTC)
		}
		require.NoError(t, UnscopedDb().Model(&Photo{}).Where("id = ?", photo.ID).UpdateColumn("taken_at_local", newLocal).Error)

		RegenerateIndexForPhotoIDs([]uint{photo.ID})

		var got File
		require.NoError(t, UnscopedDb().First(&got, f.ID).Error)
		if assert.NotNil(t, got.TimeIndex) {
			assert.NotEqual(t, origIndex, *got.TimeIndex, "time_index must change after the date changes")
		}
		assert.Equal(t, newLocal.Year(), got.PhotoTakenAt.Year())

		// Restore the original state.
		require.NoError(t, UnscopedDb().Model(&Photo{}).Where("id = ?", photo.ID).UpdateColumn("taken_at_local", origLocal).Error)
		RegenerateIndexForPhotoIDs([]uint{photo.ID})
	})
}

func TestFirstFileByHash(t *testing.T) {
	t.Run("NotExistingFile", func(t *testing.T) {
		f, err := FirstFileByHash("xxx")

		assert.EqualError(t, err, "record not found")
		assert.Equal(t, uint(0), f.ID)
	})
	t.Run("ExistingFile", func(t *testing.T) {
		f, err := FirstFileByHash("2cad9168fa6acc5c5c2965ddf6ec465ca42fd818")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, uint(0xf4240), f.ID)
	})
}

func TestFilesByName(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		files, err := FilesByName(RootOriginals, "")
		require.NoError(t, err)
		assert.Empty(t, files)
	})
	t.Run("NotFound", func(t *testing.T) {
		files, err := FilesByName(RootOriginals, "zz-name/missing.jpg")
		require.NoError(t, err)
		assert.Empty(t, files)
	})
	t.Run("Found", func(t *testing.T) {
		row := &File{PhotoID: 1000000, FileRoot: RootOriginals, FileName: "zz-name/found.xmp", FileHash: "zz-name"}
		require.NoError(t, row.Save())
		t.Cleanup(func() { _ = UnscopedDb().Delete(row).Error })
		require.NoError(t, row.Delete(false))

		files, err := FilesByName(RootOriginals, "zz-name/found.xmp")
		require.NoError(t, err)
		require.Len(t, files, 1)
		assert.Equal(t, row.ID, files[0].ID)

		files, err = FilesByName(RootSidecar, "zz-name/found.xmp")
		require.NoError(t, err)
		assert.Empty(t, files)
	})
}

func TestFilesByHash(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		unhashed := &File{PhotoID: 1000000, FileRoot: RootOriginals, FileName: "zz-hash/unhashed.jpg"}
		require.NoError(t, unhashed.Save())
		t.Cleanup(func() { _ = UnscopedDb().Delete(unhashed).Error })

		files, err := FilesByHash("")
		require.NoError(t, err)
		assert.Empty(t, files)
	})
	t.Run("NotFound", func(t *testing.T) {
		files, err := FilesByHash("xxx")
		require.NoError(t, err)
		assert.Empty(t, files)
	})
	t.Run("All", func(t *testing.T) {
		hash := "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"
		second := &File{PhotoID: 1000000, FileRoot: RootOriginals, FileName: "zz-hash/second.jpg", FileHash: hash}
		require.NoError(t, second.Save())
		t.Cleanup(func() { _ = UnscopedDb().Delete(second).Error })
		require.NoError(t, second.Delete(false))

		files, err := FilesByHash(hash)
		require.NoError(t, err)
		require.Len(t, files, 2)
		assert.Equal(t, uint(0xf4240), files[0].ID)
		assert.Equal(t, second.ID, files[1].ID)
	})
}

func TestFile_ShareFileName(t *testing.T) {
	t.Run("WithPhotoTitle", func(t *testing.T) {
		photo := &Photo{TakenAtLocal: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC), PhotoTitle: "Berlin / Morning Mood"}
		file := &File{Photo: photo, FileType: "jpg", FileUID: "foobar345678765", FileHash: "e98eb86480a72bd585d228a709f0622f90e86cbc"}

		filename := file.ShareBase(0)

		assert.Contains(t, filename, "20190115-000000-Berlin-Morning-Mood")
		assert.Equal(t, "20190115-000000-Berlin-Morning-Mood.jpg", filename)
		assert.Contains(t, filename, fs.ExtJpeg)
	})
	t.Run("WithPhotoTitleSequence", func(t *testing.T) {
		photo := &Photo{TakenAtLocal: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC), PhotoTitle: "Berlin / Morning Mood"}
		file := &File{Photo: photo, FileType: "jpg", FileUID: "foobar345678765", FileHash: "e98eb86480a72bd585d228a709f0622f90e86cbc"}

		filename := file.ShareBase(2)

		assert.Contains(t, filename, "20190115-000000-Berlin-Morning-Mood")
		assert.Equal(t, "20190115-000000-Berlin-Morning-Mood (2).jpg", filename)
		assert.Contains(t, filename, fs.ExtJpeg)
	})
	t.Run("LongPhotoTitle", func(t *testing.T) {
		// A title that transliterates to a long slug is shortened, so the name fits a file system.
		photo := &Photo{TakenAtLocal: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC), PhotoTitle: strings.Repeat("東京タワー", 40)}
		file := &File{Photo: photo, FileType: "jpg", FileUID: "foobar345678765", FileHash: "e98eb86480a72bd585d228a709f0622f90e86cbc"}

		for _, seq := range []int{0, 2, 9999} {
			filename := file.ShareBase(seq)
			assert.LessOrEqual(t, len(filename), fs.NameMaxLen, filename)
			assert.Greater(t, len(filename), fs.NameMaxLen-10, filename)
			assert.True(t, strings.HasPrefix(filename, "20190115-000000-Dong"), filename)
			assert.True(t, strings.HasSuffix(filename, ".jpg"), filename)
			if seq > 0 {
				assert.True(t, strings.HasSuffix(filename, fmt.Sprintf(" (%d).jpg", seq)), filename)
			}
			assert.NotContains(t, filename, "-.", filename)
			assert.NotContains(t, filename, "- (", filename)
		}
	})
	t.Run("EmptyPhotoTitle", func(t *testing.T) {
		photo := &Photo{TakenAtLocal: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC), PhotoTitle: ""}
		file := &File{Photo: photo, FileType: "jpg", PhotoUID: "123", FileUID: "foobar345678765", FileHash: "e98eb86480a72bd585d228a709f0622f90e86cbc"}

		filename := file.ShareBase(0)

		assert.Equal(t, "20190115-000000-E98eb86480a72bd585d228a709f0622f90e86cbc.jpg", filename)
	})
	t.Run("NoRelatedPhoto", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileUID: "foobar345678765", FileHash: "e98eb86480a72bd585d228a709f0622f90e86cbc"}

		filename := file.ShareBase(0)

		assert.Equal(t, "19700101-000000-E98eb86480a72bd585d228a709f0622f90e86cbc.jpg", filename)
	})
	t.Run("FileWithoutPhoto", func(t *testing.T) {
		file := FileFixtures.Get("FileWithoutPhoto.mp4")

		filename := file.ShareBase(0)

		assert.Equal(t, "20201206-020651-Filewithoutphoto-Mp4.mp4", filename)
	})
	t.Run("ShortFileHash", func(t *testing.T) {
		photo := &Photo{TakenAtLocal: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC), PhotoTitle: "Berlin / Morning Mood"}

		file := &File{Photo: photo, FileType: "jpg", FileUID: "foobar345678765", FileHash: "e98"}

		assert.True(t, rnd.IsUUID(fs.BasePrefix(file.ShareBase(0), true)))
		assert.True(t, rnd.IsUUID(fs.BasePrefix(file.ShareBase(1), true)))
		assert.True(t, rnd.IsUUID(fs.BasePrefix(file.ShareBase(2), true)))
	})
	t.Run("EmptyFileUID", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileHash: "e98ijhyt"}

		filename := file.ShareBase(0)

		assert.Equal(t, "19700101-000000-E98ijhyt.jpg", filename)
	})
}

func TestFile_Changed(t *testing.T) {
	var deletedAt = time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC)
	t.Run("DifferentModifiedTimes", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileSize: 500, ModTime: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC).Unix()}
		d := time.Date(2020, 01, 15, 0, 0, 0, 0, time.UTC)
		assert.Equal(t, true, file.Changed(500, d))
	})
	t.Run("DifferentSizes", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileSize: 600, ModTime: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC).Unix()}
		d := time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC)
		assert.Equal(t, true, file.Changed(500, d))
	})
	t.Run("NoChange", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileSize: 500, ModTime: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC).Unix()}
		d := time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC)
		assert.Equal(t, false, file.Changed(500, d))
	})
	t.Run("Deleted", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileSize: 500, ModTime: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC).Unix(), DeletedAt: DeletedAtTime(deletedAt)}
		d := time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC)
		assert.Equal(t, false, file.Changed(500, d))
	})
}

func TestFile_Missing(t *testing.T) {
	var deletedAt = time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC)

	t.Run("Deleted", func(t *testing.T) {
		file := &File{FileMissing: false, Photo: nil, FileType: "jpg", FileSize: 500, ModTime: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC).Unix(), DeletedAt: DeletedAtTime(deletedAt)}
		assert.Equal(t, true, file.Missing())
	})
	t.Run("Missing", func(t *testing.T) {
		file := &File{FileMissing: true, Photo: nil, FileType: "jpg", FileSize: 500, ModTime: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC).Unix()}
		assert.Equal(t, true, file.Missing())
	})
	t.Run("NotMissing", func(t *testing.T) {
		file := &File{FileMissing: false, Photo: nil, FileType: "jpg", FileSize: 500, ModTime: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC).Unix()}
		assert.Equal(t, false, file.Missing())
	})
}

func TestFile_Create(t *testing.T) {
	t.Run("PhotoIdEqualZero", func(t *testing.T) {
		file := File{PhotoID: 0}

		assert.Error(t, file.Create())
	})
	t.Run("FileAlreadyExists", func(t *testing.T) {
		file := &File{PhotoID: 123, FileType: "jpg", FileSize: 500, ModTime: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC).Unix()}
		assert.Nil(t, file.Create())
		assert.Error(t, file.Create())
	})
	t.Run("Success", func(t *testing.T) {
		photo := &Photo{TakenAtLocal: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC), PhotoTitle: "Berlin / Morning Mood"}

		file := &File{Photo: photo, FileType: "jpg", FileSize: 500, PhotoID: 766, FileName: "testname", FileRoot: "xyz"}

		err := file.Create()

		if err != nil {
			t.Fatal(err)
		}
	})
}

func TestFile_Purge(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileSize: 500}
		assert.Equal(t, nil, file.Purge())
	})
}

func TestFile_Found(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileSize: 500}
		assert.Equal(t, nil, file.Purge())
		assert.Equal(t, true, file.FileMissing)
		err := file.Found()

		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, false, file.FileMissing)
	})
}

func TestFile_AllFilesMissing(t *testing.T) {
	t.Run("True", func(t *testing.T) {
		file := FileFixtures.Get("missing.jpg")
		assert.True(t, file.AllFilesMissing())
	})
	t.Run("False", func(t *testing.T) {
		file := FileFixtures.Get("Quality1FavoriteTrue.jpg")
		assert.False(t, file.AllFilesMissing())
	})
}

func TestFile_Save(t *testing.T) {
	t.Run("SaveWithoutPhoto", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", PhotoUID: "123", FileUID: "123"}
		err := file.Save()

		if err == nil {
			t.Fatal("error must not be nil")
		}

		if file.ID != 0 {
			t.Fatalf("file id should be 0: %d", file.ID)
		}

		assert.Equal(t, "file 123: cannot save file with empty photo id", err.Error())
	})
	t.Run("Success", func(t *testing.T) {
		photo := &Photo{TakenAtLocal: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC), PhotoTitle: "Berlin / Morning Mood"}

		file := &File{Photo: photo, FileType: "jpg", FileSize: 500, PhotoID: 766, FileName: "Food", FileRoot: "", UpdatedAt: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC)}

		err := file.Save()

		if err != nil {
			t.Fatal(err)
		}
	})
}

func TestFile_UpdateVideoInfos(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		file := &File{FileType: "jpg", FileWidth: 600, FileName: "VideoUpdate", PhotoID: 1000003}

		assert.Equal(t, "1990/04/bridge2.mp4", FileFixturesExampleBridgeVideo.FileName)
		assert.Equal(t, int(1200), FileFixturesExampleBridgeVideo.FileWidth)

		err := file.UpdateVideoInfos()

		if err != nil {
			t.Fatal(err)
		}

		var files Files

		if err := Db().Where("photo_id = ? AND file_video = TRUE", file.PhotoID).Find(&files).Error; err != nil {
			t.Fatal(err)
		}

		assert.Len(t, files, 1)

		for _, f := range files {
			assert.Equal(t, "1990/04/bridge2.mp4", f.FileName)
			assert.Equal(t, 1200, f.FileWidth)
		}
	})
}

func TestFile_Update(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		file := &File{FileType: "jpg", FileSize: 500, FileName: "ToBeUpdated", FileRoot: "", PhotoID: 5678}

		err := file.Save()

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "ToBeUpdated", file.FileName)

		err2 := file.Update("FileName", "Happy")

		if err2 != nil {
			t.Fatal(err2)
		}
		assert.Equal(t, "Happy", file.FileName)
	})
}

func TestFile_Links(t *testing.T) {
	t.Run("Result", func(t *testing.T) {
		file := FileFixturesExampleBridge
		links := file.Links()
		if len(links) == 0 {
			t.Fatal("one link expected")
		} else {
			assert.Equal(t, "5jxf3jfn2k", links[0].LinkToken)
		}
	})
}

func TestFile_NoJpeg(t *testing.T) {
	t.Run("True", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "xmp", FileSize: 500}
		assert.True(t, file.NoJpeg())
	})
	t.Run("False", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileSize: 500}
		assert.False(t, file.NoJpeg())
	})
}

func TestFile_NoPng(t *testing.T) {
	t.Run("True", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "xmp", FileSize: 500}
		assert.True(t, file.NoPng())
	})
	t.Run("False", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "png", FileSize: 500}
		assert.False(t, file.NoPng())
	})
}

func TestFile_Type(t *testing.T) {
	t.Run("Xmp", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "xmp", FileSize: 500}
		assert.Equal(t, fs.SidecarXMP, file.Type())
	})
	t.Run("Png", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "png", FileSize: 500}
		assert.Equal(t, fs.ImagePng, file.Type())
	})
}

func TestFile_Panorama(t *testing.T) {
	t.Run("Num3000", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileSidecar: false, FileWidth: 3000, FileHeight: 1000}
		assert.True(t, file.Panorama())
	})
	t.Run("Num1999", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileSidecar: false, FileWidth: 1910, FileHeight: 1000}
		assert.True(t, file.Panorama())
	})
	t.Run("Num2000", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileSidecar: false, FileWidth: 2000, FileHeight: 1000}
		assert.True(t, file.Panorama())
	})
	t.Run("False", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileSidecar: false, FileWidth: 1500, FileHeight: 1000}
		assert.False(t, file.Panorama())
	})
	t.Run("Equirectangular", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileSidecar: false, FileWidth: 1500, FileHeight: 1000, FileProjection: projection.Equirectangular.String()}
		assert.True(t, file.Panorama())
	})
	t.Run("TransverseCylindrical", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileSidecar: false, FileWidth: 1500, FileHeight: 1000, FileProjection: projection.TransverseCylindrical.String()}
		assert.True(t, file.Panorama())
	})
	t.Run("Sidecar", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "xmp", FileSidecar: true, FileWidth: 3000, FileHeight: 1000}
		assert.False(t, file.Panorama())
	})
}

func TestFile_SetProjection(t *testing.T) {
	t.Run("Unknown", func(t *testing.T) {
		m := &File{}
		m.SetProjection(Unknown)
		assert.True(t, projection.Unknown.Equal(m.FileProjection))
		assert.Equal(t, Unknown, m.FileProjection)
		assert.Equal(t, projection.Unknown.String(), m.FileProjection)
	})
	t.Run(projection.Cubestrip.String(), func(t *testing.T) {
		m := &File{}
		m.SetProjection(projection.Cubestrip.String())
		assert.True(t, projection.Cubestrip.Equal(m.FileProjection))
		assert.Equal(t, projection.Cubestrip.String(), m.FileProjection)
	})
	t.Run(projection.Cylindrical.String(), func(t *testing.T) {
		m := &File{}
		m.SetProjection(projection.Cylindrical.String())
		assert.True(t, projection.Cylindrical.Equal(m.FileProjection))
		assert.Equal(t, projection.Cylindrical.String(), m.FileProjection)
	})
	t.Run(projection.TransverseCylindrical.String(), func(t *testing.T) {
		m := &File{}
		m.SetProjection(projection.TransverseCylindrical.String())
		assert.Equal(t, projection.TransverseCylindrical.String(), m.FileProjection)
	})
	t.Run(projection.PseudocylindricalCompromise.String(), func(t *testing.T) {
		m := &File{}
		m.SetProjection(projection.PseudocylindricalCompromise.String())
		assert.Equal(t, projection.PseudocylindricalCompromise.String(), m.FileProjection)
		assert.Equal(t, projection.PseudocylindricalCompromise, projection.Find(m.FileProjection))
	})
	t.Run("New", func(t *testing.T) {
		m := &File{}
		p := projection.New(" 幸福 Hanzi are logograms developed for the writing of Chinese! Expressions in an index may not ...!")
		m.SetProjection(p.String())
		assert.Equal(t, p.String(), m.FileProjection)
		assert.GreaterOrEqual(t, clean.LengthType, len(m.FileProjection))
	})
}

func TestFile_Delete(t *testing.T) {
	t.Run("Permanently", func(t *testing.T) {
		file := &File{FileType: "jpg", FileSize: 500, FileName: "ToBePermanentlyDeleted", FileRoot: "", PhotoID: 5678}

		err := file.Save()

		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "ToBePermanentlyDeleted", file.FileName)

		err2 := file.Delete(true)

		assert.Nil(t, err2)
	})
	t.Run("NotPermanently", func(t *testing.T) {
		file := &File{FileType: "jpg", FileSize: 500, FileName: "ToBeDeleted", FileRoot: "", PhotoID: 5678}

		err := file.Save()

		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "ToBeDeleted", file.FileName)

		err2 := file.Delete(false)

		assert.Nil(t, err2)
	})
}

func TestPrimaryFile(t *testing.T) {
	file, err := PrimaryFile("ps6sg6be2lvl0y17")
	if err != nil {
		t.Fatal(err)
	}
	assert.Equal(t, "Holiday/Video.jpg", file.FileName)
}

func TestFile_OriginalBase(t *testing.T) {
	t.Run("OriginalNameEmptyFilenameEmpty", func(t *testing.T) {
		photo := &Photo{TakenAtLocal: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC), PhotoTitle: "Berlin / Morning Mood"}
		file := &File{Photo: photo, FileType: "jpg", FileUID: "foobar345678765", FileHash: "e98eb86480a72bd585d228a709f0622f90e86cbc", OriginalName: "", FileName: ""}

		filename := file.OriginalBase(0)

		assert.Contains(t, filename, "20190115-000000-Berlin-Morning-Mood")
		assert.Contains(t, filename, fs.ExtJpeg)

		filename2 := file.OriginalBase(1)
		assert.Contains(t, filename2, "20190115-000000-Berlin-Morning-Mood")
		assert.Contains(t, filename2, "(1)")
		assert.Contains(t, filename2, fs.ExtJpeg)
	})
	t.Run("OriginalNameEmpty", func(t *testing.T) {
		photo := &Photo{TakenAtLocal: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC), PhotoTitle: "Berlin / Morning Mood"}
		file := &File{Photo: photo, FileType: "jpg", FileUID: "foobar345678765", FileHash: "e98eb86480a72bd585d228a709f0622f90e86cbc", OriginalName: "", FileName: "sonnenaufgang.jpg"}

		filename := file.OriginalBase(0)

		assert.Contains(t, filename, "sonnenaufgang")
		assert.Contains(t, filename, fs.ExtJpeg)

		filename2 := file.OriginalBase(1)
		assert.Contains(t, filename2, "sonnenaufgang")
		assert.Contains(t, filename2, "(1)")
		assert.Contains(t, filename2, fs.ExtJpeg)
	})
	t.Run("OriginalNameNotEmpty", func(t *testing.T) {
		photo := &Photo{TakenAtLocal: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC), PhotoTitle: "Berlin / Morning Mood"}
		file := &File{Photo: photo, FileType: "jpg", FileUID: "foobar345678765", FileHash: "e98eb86480a72bd585d228a709f0622f90e86cbc", OriginalName: "Sonnenaufgang.jpg", FileName: "123.jpg"}

		filename := file.OriginalBase(0)

		assert.Contains(t, filename, "Sonnenaufgang")
		assert.Contains(t, filename, fs.ExtJpeg)

		filename2 := file.OriginalBase(1)
		assert.Contains(t, filename2, "Sonnenaufgang")
		assert.Contains(t, filename2, "(1)")
		assert.Contains(t, filename2, fs.ExtJpeg)
	})
}

func TestFile_DownloadName(t *testing.T) {
	t.Run("DownloadNameFile", func(t *testing.T) {
		photo := &Photo{TakenAtLocal: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC), PhotoTitle: "Berlin / Morning Mood"}
		file := &File{Photo: photo, FileType: "jpg", FileUID: "foobar345678765", FileHash: "e98eb86480a72bd585d228a709f0622f90e86cbc", OriginalName: "originalName.jpg", FileName: "filename.jpg"}

		filename := file.DownloadName(customize.DownloadNameFile, 0)
		assert.Contains(t, filename, "filename")
		assert.Contains(t, filename, fs.ExtJpeg)

		filename2 := file.DownloadName(customize.DownloadNameOriginal, 1)
		assert.Contains(t, filename2, "originalName")
		assert.Contains(t, filename2, "(1)")
		assert.Contains(t, filename2, fs.ExtJpeg)

		filename3 := file.DownloadName("xxx", 0)
		assert.Contains(t, filename3, "20190115-000000-Berlin-Morning-Mood")
	})
	t.Run("ControlCharacters", func(t *testing.T) {
		photo := &Photo{TakenAtLocal: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC), PhotoTitle: "Morning"}
		file := &File{Photo: photo, FileType: "jpg", FileUID: "foobar345678765", FileHash: "e98eb86480a72bd585d228a709f0622f90e86cbc",
			OriginalName: "orig\x00inal\u202Eabc.jpg", FileName: "2019/file\x1b\nname.jpg"}

		assert.Equal(t, "file name.jpg", file.DownloadName(customize.DownloadNameFile, 0))
		assert.Equal(t, "file name (2).jpg", file.DownloadName(customize.DownloadNameFile, 2))
		assert.Equal(t, "originalabc.jpg", file.DownloadName(customize.DownloadNameOriginal, 0))
	})
	t.Run("NonLatin", func(t *testing.T) {
		file := &File{FileType: "jpg", FileHash: "e98eb86480a72bd585d228a709f0622f90e86cbc", FileName: "2019/صورة 日本.jpg"}
		assert.Equal(t, "صورة 日本.jpg", file.DownloadName(customize.DownloadNameFile, 0))
	})
	t.Run("Avc", func(t *testing.T) {
		photo := &Photo{TakenAtLocal: time.Date(2019, 01, 15, 0, 0, 0, 0, time.UTC), PhotoTitle: "Morning"}
		file := &File{Photo: photo, FileType: "avc", FileRoot: RootSidecar, FileHash: "e98eb86480a72bd585d228a709f0622f90e86cbc", FileName: "2019/clip.mov.avc"}
		assert.Equal(t, "clip.mp4", file.DownloadName(customize.DownloadNameFile, 0))
		assert.Equal(t, "clip.mp4", file.DownloadName(customize.DownloadNameOriginal, 0))
		assert.Equal(t, "20190115-000000-Morning.mp4", file.DownloadName(customize.DownloadNameShare, 0))
		file.OriginalName = "camera/Holiday.MOV.avc"
		assert.Equal(t, "Holiday.mp4", file.DownloadName(customize.DownloadNameOriginal, 0))
	})
	t.Run("AvcOriginal", func(t *testing.T) {
		file := &File{FileType: "avc", FileRoot: RootOriginals, FileHash: "e98eb86480a72bd585d228a709f0622f90e86cbc", FileName: "2019/clip.h264"}
		assert.Equal(t, "clip.h264", file.DownloadName(customize.DownloadNameFile, 0))
	})
	t.Run("Mp4", func(t *testing.T) {
		file := &File{FileType: "mp4", FileHash: "e98eb86480a72bd585d228a709f0622f90e86cbc", FileName: "2019/clip.gif.mp4"}
		assert.Equal(t, "clip.gif.mp4", file.DownloadName(customize.DownloadNameFile, 0))
	})
}

func TestFile_Undelete(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		file := &File{PhotoID: 1000000, FileUID: rnd.GenerateUID(FileUID), FileName: "undelete/" + rnd.Base36(8) + ".jpg", FileRoot: RootOriginals, FileType: "jpg", FileSize: 500}
		require.NoError(t, file.Create())
		t.Cleanup(func() { _ = UnscopedDb().Delete(file).Error })

		assert.Equal(t, nil, file.Purge())
		assert.Equal(t, true, file.FileMissing)
		err := file.Undelete()

		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, false, file.FileMissing)

		found := File{}
		require.NoError(t, UnscopedDb().Where("id = ?", file.ID).First(&found).Error)
		assert.False(t, found.FileMissing)
		assert.False(t, found.DeletedAt.Valid)
	})
	t.Run("NoKey", func(t *testing.T) {
		file := &File{FileType: "jpg", FileSize: 500, FileMissing: true}

		assert.ErrorIs(t, file.Undelete(), gorm.ErrMissingWhereClause)
	})
	t.Run("FileNotMissing", func(t *testing.T) {
		file := &File{Photo: nil, FileType: "jpg", FileSize: 500}
		assert.Equal(t, false, file.FileMissing)
		err := file.Undelete()

		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, false, file.FileMissing)
	})
}

func TestFile_AddFaces(t *testing.T) {
	t.Run("Primary", func(t *testing.T) {
		file := &File{FileUID: "fs6sg6bp4sjk3kdn", FileHash: "346b3897eec9ef75e35fbf0bbc4c83c55ca41e31", FileType: "jpg", FileWidth: 720, FileName: "FacesTest", PhotoID: 1000003, FilePrimary: true}

		faces := face.Faces{face.Face{
			Rows:       480,
			Cols:       720,
			Score:      45,
			Area:       face.NewArea("face", 250, 200, 10),
			Eyes:       face.Areas{face.NewArea("eye_l", 240, 195, 1), face.NewArea("eye_r", 240, 205, 1)},
			Landmarks:  face.Areas{face.NewArea("a", 250, 185, 2), face.NewArea("b", 250, 215, 2)},
			Embeddings: face.Embeddings{{0.012816238, 0.0054710666, 0.06963101, 0.037285835, 0.04412884, 0.017333193, 0.03373656, -0.033069234, 0.025952332, -0.0035901065, -0.029420156, 0.07464688, -0.043232113, 0.060328174, 0.028897963, -0.027495274, -0.02622295, 0.038605634, -0.030962847, 0.05343173, -0.05042871, 0.010407827, 0.014773584, 0.04305641, -0.045918103, 0.014705811, 0.0031296816, 0.08703609, 0.012646829, 0.040463835, 0.080548696, -0.04496776, 0.032542497, -0.046235666, 0.0018886769, -0.09422433, -0.006701393, 0.0601084, 0.05649471, -0.02277308, 0.048038833, -0.022022927, -0.024692882, -0.0067683067, 0.02597589, -0.026766079, -0.04489042, -0.060946267, 0.052194964, 0.0098239435, -0.063547, 0.008626338, -0.041202333, -0.057555206, -0.05206756, -0.007974572, -0.036597952, -0.04232167, 0.0064586936, 0.011131428, -0.076106876, -0.014716604, 0.027977718, 0.060634963, 0.0046368516, -0.035929997, -0.079733424, -0.051017676, -0.03521493, -0.0062531913, -0.030387852, 0.101194955, -0.027980363, -0.010152243, -0.005128962, -0.026926627, 0.008371125, -0.088778615, 0.022396773, -0.025815062, -0.0027552384, -0.049987435, -0.019902563, -0.024667386, 0.064883195, -0.010091326, -0.024541432, -0.03390568, -0.04975766, -0.05255319, 0.0462333, -0.062871166, 0.070803925, -0.020970127, 0.012365979, -0.048543453, 0.027297763, 0.02785581, 0.09220687, -0.021206442, 0.015040259, 0.11726589, 0.00079200073, 0.08544253, 0.08694455, -0.037786104, -0.09956117, 0.07473473, 0.086737245, 0.02916126, 0.0355523, 0.067868374, -0.056218974, 0.007066174, 0.046310645, -0.025015457, -0.019863142, -0.018884404, 0.00076502684, -0.0699868, 0.043558553, 0.11221989, -0.036503807, -0.07346668, 0.023614183, 0.008353507, 0.05629068, -0.05628395, -0.030611087, 0.013364313, -0.014508443, 0.013493559, 0.061809033, 0.06598724, -0.03538405, -0.08597677, -0.06253287, -0.032587055, 0.030790405, 0.031729434, 0.0349981, 0.09145327, 0.012044479, 0.09593962, -0.011460096, -0.014851449, -0.041916795, 0.0037967677, -0.028313408, -0.016944066, -0.023236271, 0.046519253, 0.09026307, -0.014203754, 0.0048228586, 0.012194195, -0.062746234, -0.02189861, -0.030368697, 0.004226377, -0.044146035, 0.04542304, 0.046805177, 0.03882082, -0.06006401, 0.06286592, 0.03714168, -0.011287339, -0.0129849315, 0.01757729, -0.031555075, 0.005606887, 0.0045785876, 0.031963747, 0.040269036, 0.033833507, -0.06477002, -0.0039275866, 0.079373375, 0.044617712, 0.012070597, -0.06322144, 0.011061547, -0.006825576, 0.033158936, -0.10063759, -0.016583988, 0.008227036, 0.05604638, -0.0039418507, 0.030264255, 0.006545456, -0.046788998, -0.06612186, 0.019110108, 0.010173552, -0.0015304928, -0.02745248, 0.08436771, -0.05111628, 0.03491268, -0.018905425, 0.009436589, -0.071091056, 0.06312779, 0.055885248, -0.008187491, 0.013967105, 0.049851406, -0.046775173, -0.05380721, -0.02520902, 0.048415728, -0.053037673, 0.08821214, -0.04349023, -0.002511317, -0.013129268, -0.04000359, -0.0100794975, -0.0659472, 0.044489317, -0.03651276, 0.0032823374, -0.004647774, -0.019675476, 0.11854173, 0.035627883, 0.015952459, -0.017490689, -0.009468227, -0.034936972, -0.0040077316, -0.014501512, -0.040732305, -0.004475036, 0.026295308, 0.11893579, -0.012221011, 0.01921595, 0.003704211, -0.00081420684, 0.031362444, 0.021526098, -0.03796045, -0.04051389, 0.08994492, 0.020430982, -0.13368618, 0.059530005, 0.02978135, -0.020171875, 0.07243986, 0.08047519, 0.014236827, 0.023928184, -0.056827813, 0.030533543, -0.01695773, 0.0019564428, 0.019315101, 0.048426118, 0.012069902, 0.014532966, 0.07157925, -0.00082132005, -0.03102693, 0.05207618, 0.033050887, -0.06816059, 0.037159886, 0.012156096, 0.0906456, 0.05786973, 0.021087963, -0.03615757, -0.0006905898, 0.0062891473, 0.054622658, -0.02605763, -0.050890833, -0.00017370642, -0.010385195, 0.022578984, 0.001822225, -0.045328267, 0.015035055, 0.05529688, 0.046605356, -0.0007772419, -0.09158666, -0.039371215, -0.0026332953, 0.022653094, 0.077683136, -0.027678892, -0.07956019, -0.08317627, 0.012950206, -0.04643972, 0.027308058, -0.007675166, 0.009162879, -0.0064983773, -0.0073145335, 0.041186735, -0.027793638, -0.00047516363, 0.014808601, 0.052241515, 0.07800082, 0.048793413, 0.018123679, 0.06639319, 0.0056572245, -0.0023089426, -0.0012806753, 0.07676211, -0.08715853, -0.02962473, -0.009583457, -0.028001878, -0.0037823156, 0.048585914, -0.017176645, -0.028013503, -0.04553737, -0.04014757, -0.012503475, -0.098679036, -0.031309552, -0.07011677, 0.0286711, -0.007448121, -0.03362688, 0.014612736, 0.006140878, 0.050224025, -0.03131365, 0.017277641, -0.012991993, -0.045904126, 0.006959225, 0.044762693, -0.0052471757, -0.009494742, 0.020247253, -0.025165197, -0.007513343, -0.007732138, -0.03059627, -0.027137207, 0.030832471, -0.0006397405, 0.026458293, 0.048394475, -0.014066572, -0.008397393, 0.030369336, -0.0018644024, -0.08373501, 0.02299318, 0.08410273, 0.03791566, 0.016693544, -0.022285318, -0.107647866, 0.008533737, 0.05805777, 0.063223496, 0.043848637, -0.033787355, 0.013578734, 0.020149017, 0.059982095, -0.016969858, 0.04481642, 0.027871825, 0.037242968, 0.04364479, -0.05280717, 0.008205654, -0.03536789, 0.020066299, 0.02891452, 0.029394835, 0.09834288, 0.03443311, 0.038843676, -0.023331352, -0.0022070059, 0.039741606, 0.033018216, 0.04989029, 0.035506245, 0.026467659, 0.034031004, 0.029856045, -0.06866382, -0.0496181, 0.063887335, -0.02873221, 0.024889331, 0.01833896, -0.010304041, -0.048351713, -0.083444275, -0.030584292, -0.092650875, 0.012108162, -0.022506258, 0.014489741, -0.037093587, -0.0041784635, 0.08624283, -0.012284314, -0.014817595, -0.0073567405, -0.013233772, -0.07208923, 0.049182527, -0.019994823, 0.006094942, -0.014795295, -0.017715558, -0.021894615, -0.01329216, 0.0032535691, -0.061918758, -0.0027641011, -0.04525581, 0.051380426, -0.027817326, 0.040541418, 0.020033667, 0.027792405, -0.059075374, 0.026320897, 0.012968171, -0.002865264, -0.017004456, 0.041212566, 0.0038082711, -0.08282011, -0.052709907, -0.041330304, 0.06054631, -0.08095043, 0.017253665, 0.066494696, -0.0356273, -0.059468318, 0.032792054, 0.10238864, 0.029640062, 0.06367693, -0.000065915876, -0.07408563, -0.035968937, -0.06602596, 0.024129247, 0.002624706, -0.0044429703, -0.038953166, -0.02367998, -0.009588521, 0.031618122, -0.063372254, 0.05579818, -0.00065322284, -0.012777491, -0.04045443, -0.015359356, -0.08424052, 0.016582847, 0.04319089, 0.03904139, -0.004957754, 0.03633682, 0.016728338, 0.0071737715, 0.07263827, -0.059946816, 0.020960696, 0.05819421, -0.0047716517, -0.00028777352, -0.044942997, 0.019640505, -0.0060415184, -0.009499886, 0.03395488, -0.05268878, -0.040615927, 0.05501862, 0.0143708, -0.084489234, -0.046911728, -0.04033474, 0.050277222, 0.04054947, 0.014454217, -0.023438897, -0.05800994, -0.029950928, 0.0032126154, 0.0017874262, 0.025801007, 0.08680619, 0.017868958, 0.0035924045, -0.04201902}},
		}}

		file.AddFaces(faces)

		assert.Equal(t, 1, len(*file.Markers()))

		if err := file.Save(); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, false, file.FileMissing)
		assert.NotEmpty(t, file.FileUID)
		assert.NotEmpty(t, file.Markers())
	})
	t.Run("WidthDisagreesWithModel", func(t *testing.T) {
		// A vector that claims a model but does not have that model's width belongs to no
		// embedding space, which is what a remote service returning the wrong shape looks
		// like. Comparing it with anything later would silently compare nothing.
		file := &File{FileUID: "fs6sg6bp4sjk3kd2", FileHash: "246b3897eec9ef75e35fbf0bbc4c83c55ca41e31", FileType: "jpg", FileWidth: 720, FileName: "FacesTest", PhotoID: 1000003, FilePrimary: false}

		file.AddFaces(face.Faces{face.Face{
			Rows:       480,
			Cols:       720,
			Score:      45,
			Area:       face.NewArea("face", 250, 200, 10),
			EmbedModel: face.ModelSFace,
			Embeddings: face.Embeddings{{0.1, 0.2, 0.3}},
		}})

		assert.Empty(t, *file.Markers())
	})
	t.Run("NoEmbeddings", func(t *testing.T) {
		file := &File{FileUID: "fs6sg6bp4sjk3kd1", FileHash: "146b3897eec9ef75e35fbf0bbc4c83c55ca41e31", FileType: "jpg", FileWidth: 720, FileName: "FacesTest", PhotoID: 1000003, FilePrimary: false}

		faces := face.Faces{face.Face{
			Rows:      480,
			Cols:      720,
			Score:     45,
			Area:      face.NewArea("face", 250, 200, 10),
			Eyes:      face.Areas{face.NewArea("eye_l", 240, 195, 1), face.NewArea("eye_r", 240, 205, 1)},
			Landmarks: face.Areas{face.NewArea("a", 250, 185, 2), face.NewArea("b", 250, 215, 2)},
		}}

		file.AddFaces(faces)

		assert.Equal(t, 0, len(*file.Markers()))
	})
}

// TestFile_AddFaceUpgradesProvenance pins that upgrading an embedding-less marker carries the
// detector's own numbers with the vector. Left behind, the size bar falls back to an XMP box extent
// and the score bar is looked up by the newly written detect_model.
func TestFile_AddFaceUpgradesProvenance(t *testing.T) {
	file := &File{
		FileUID:    "fs6sg6bw45bnlqdw",
		FileHash:   "0e3d3e2e5b2f4b1a9a3d7c1e5f6a8b9c0d1e2f30",
		FileWidth:  3000,
		FileHeight: 2000,
	}

	// A sidecar region: a generous box, no embedding, and a score from no detector.
	area := crop.Area{Name: "face", X: 0.4, Y: 0.4, W: 0.2, H: 0.2}
	existing := NewMarker(*file, area, "", SrcXmp, MarkerFace, MarkerSize(area, *file), 10)
	require.NotNil(t, existing)
	require.NoError(t, existing.Create())
	t.Cleanup(func() { UnscopedDb().Delete(existing) })

	markers := Markers{*existing}
	file.markers = &markers

	f := face.Face{
		Rows:        2000,
		Cols:        3000,
		Score:       88,
		Area:        face.NewArea("face", 1000, 1500, 300),
		Embeddings:  face.Embeddings{face.RandomEmbedding()},
		EmbedModel:  face.EmbeddingModelName(),
		ThumbSize:   97,
		EmbedDetail: 87,
	}

	file.AddFace(f, "")

	stored := &Marker{}
	require.NoError(t, UnscopedDb().First(stored, "marker_uid = ?", existing.MarkerUID).Error)

	assert.Equal(t, 97, stored.ThumbSize, "the extent the vector was sampled at must be recorded")
	assert.Equal(t, 87, stored.EmbedDetail, "and how much of the crop that extent supplied")
	assert.Equal(t, 88, stored.Score, "the score must come from the detector that produced the vector")
	assert.Equal(t, 97, (*file.Markers())[0].ThumbSize, "and the in-memory marker must match the row")
	assert.Equal(t, 87, (*file.Markers())[0].EmbedDetail)
}

func TestFile_ValidFaceCount(t *testing.T) {
	t.Run("FileFixturesExampleBridge", func(t *testing.T) {
		file := FileFixturesExampleBridge

		result := file.ValidFaceCount()

		assert.GreaterOrEqual(t, result, 3)
	})
}

func TestFile_Rename(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		m := FileFixtures.Get("exampleFileName.jpg")

		assert.Equal(t, "2790/07/27900704_070228_D6D51B6C.jpg", m.FileName)
		assert.Equal(t, RootOriginals, m.FileRoot)
		assert.Equal(t, false, m.FileMissing)
		assert.False(t, m.DeletedAt.Valid)

		p := m.RelatedPhoto()

		assert.Equal(t, "2790/07", p.PhotoPath)
		assert.Equal(t, "27900704_070228_D6D51B6C", p.PhotoName)

		if err := m.Rename("x/y/newName.jpg", "newRoot", "x/y", "newBase"); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "x/y/newName.jpg", m.FileName)
		assert.Equal(t, "newRoot", m.FileRoot)
		assert.Equal(t, false, m.FileMissing)
		assert.False(t, m.DeletedAt.Valid)
		assert.Equal(t, "x/y", p.PhotoPath)
		assert.Equal(t, "newBase", p.PhotoName)

		if err := m.Rename("2790/07/27900704_070228_D6D51B6C.jpg", RootOriginals, "2790/07", "27900704_070228_D6D51B6C"); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "2790/07/27900704_070228_D6D51B6C.jpg", m.FileName)
		assert.Equal(t, RootOriginals, m.FileRoot)
		assert.Equal(t, false, m.FileMissing)
		assert.False(t, m.DeletedAt.Valid)
		assert.Equal(t, "2790/07", p.PhotoPath)
		assert.Equal(t, "27900704_070228_D6D51B6C", p.PhotoName)
	})
}

func TestFile_SubjectNames(t *testing.T) {
	t.Run("PhotoNum27Jpg", func(t *testing.T) {
		m := FileFixtures.Get("Photo27.jpg")

		names := m.SubjectNames()
		t.Log(len(names))
		if len(names) != 1 {
			t.Errorf("there should be one name: %#v", names)
		} else {
			assert.Equal(t, "Actress A", names[0])
		}
	})
	t.Run("VideoJpg", func(t *testing.T) {
		m := FileFixtures.Get("Video.jpg")

		names := m.SubjectNames()
		t.Log(len(names))
		if len(names) != 1 {
			t.Errorf("there should be one name: %#v", names)
		} else {
			assert.Equal(t, "Actor A", names[0])
		}
	})
	t.Run("BridgeJpg", func(t *testing.T) {
		m := FileFixtures.Get("bridge.jpg")

		names := m.SubjectNames()

		if len(names) != 2 {
			t.Errorf("two names expected: %#v", names)
		} else {
			assert.Equal(t, []string{"Corn McCornface", "Jens Mander"}, names)
		}
	})
}

func TestFile_UnsavedMarkers(t *testing.T) {
	t.Run("Bridge2Jpg", func(t *testing.T) {
		m := FileFixtures.Get("bridge2.jpg")
		assert.Equal(t, "fs6sg6bw15bnlqdw", m.FileUID)
		assert.False(t, m.UnsavedMarkers())

		markers := m.Markers()

		assert.Equal(t, 1, m.ValidFaceCount())
		assert.Equal(t, 1, markers.ValidFaceCount())
		assert.Equal(t, 1, markers.DetectedFaceCount())
		assert.False(t, m.UnsavedMarkers())
		assert.False(t, markers.Unsaved())

		newMarker := *NewMarker(m, cropArea1, "ls6sg6b1wowuy1c1", SrcManual, MarkerFace, 100, 65)

		markers.Append(newMarker)

		assert.Equal(t, 1, m.ValidFaceCount())
		assert.Equal(t, 2, markers.ValidFaceCount())
		assert.Equal(t, 1, markers.DetectedFaceCount())
		assert.True(t, m.UnsavedMarkers())
		assert.True(t, markers.Unsaved())
	})
}

func TestFile_ReplaceHash(t *testing.T) {
	t.Run("ExampleFileNameJpg", func(t *testing.T) {
		m := FileFixtures.Get("exampleFileName.jpg")

		if err := m.ReplaceHash(""); err != nil {
			t.Fatal(err)
		}

		if err := m.ReplaceHash(FileFixtures.Get("exampleFileName.jpg").FileHash); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("exampleXmpFile.xmp", func(t *testing.T) {
		m := FileFixtures.Get("exampleXmpFile.xmp")

		if err := m.ReplaceHash("ocad9168fa6acc5c5c2965ddf6ec465ca42fdbib"); err != nil {
			t.Fatal(err)
		}

		if err := m.ReplaceHash(FileFixtures.Get("exampleXmpFile.xmp").FileHash); err != nil {
			t.Fatal(err)
		}
	})
}

func TestFile_SetHDR(t *testing.T) {
	t.Run("Ok", func(t *testing.T) {
		m := FileFixtures.Get("exampleFileName.jpg")

		assert.Equal(t, false, m.IsHDR())
		m.SetHDR(false)
		assert.Equal(t, false, m.IsHDR())
		m.SetHDR(true)
		assert.Equal(t, true, m.IsHDR())
		m.ResetHDR()
		assert.Equal(t, false, m.IsHDR())
	})
}

func TestFile_SetColorProfile(t *testing.T) {
	t.Run("DisplayP3", func(t *testing.T) {
		m := FileFixtures.Get("exampleFileName.jpg")

		assert.Equal(t, "", m.ColorProfile())
		assert.True(t, m.HasColorProfile(colors.Default))
		assert.False(t, m.HasColorProfile(colors.ProfileDisplayP3))

		m.SetColorProfile(string(colors.ProfileDisplayP3))

		assert.Equal(t, "Display P3", m.ColorProfile())
		assert.False(t, m.HasColorProfile(colors.Default))
		assert.True(t, m.HasColorProfile(colors.ProfileDisplayP3))

		m.SetColorProfile("")

		assert.Equal(t, "Display P3", m.ColorProfile())
		assert.False(t, m.HasColorProfile(colors.Default))
		assert.True(t, m.HasColorProfile(colors.ProfileDisplayP3))

		m.ResetColorProfile()

		assert.Equal(t, "", m.ColorProfile())
		assert.True(t, m.HasColorProfile(colors.Default))
		assert.False(t, m.HasColorProfile(colors.ProfileDisplayP3))
	})
}

func TestFile_SetInstanceID(t *testing.T) {
	t.Run("Stored", func(t *testing.T) {
		m := &File{}
		m.SetInstanceID("xmp.iid:6f1c8b2e-0000-4000-8000-000000000001")
		assert.Equal(t, "xmp.iid:6f1c8b2e-0000-4000-8000-000000000001", m.InstanceID)
	})
	t.Run("EmptyKeepsCurrent", func(t *testing.T) {
		m := &File{InstanceID: "xmp.iid:keep"}
		m.SetInstanceID("")
		assert.Equal(t, "xmp.iid:keep", m.InstanceID)
	})
	t.Run("OversizeClippedOnRuneBoundary", func(t *testing.T) {
		// instance_id is VARBINARY(255), so an oversized multi-byte value must be clipped
		// on a rune boundary, keeping the stored value within budget and valid UTF-8.
		m := &File{}
		m.SetInstanceID(strings.Repeat("世", 100)) // 100 runes x 3 bytes = 300 bytes.
		assert.NotEmpty(t, m.InstanceID)
		assert.LessOrEqual(t, len(m.InstanceID), InstanceIDBytes)
		assert.True(t, utf8.ValidString(m.InstanceID))
	})
}

func TestFile_updateFrames(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		m := File{FileDuration: 3 * time.Second, FileFPS: 50}
		m.updateFrames()
		assert.Equal(t, 150, m.FileFrames)
	})
	t.Run("SubSecondAndLowFPS", func(t *testing.T) {
		m := File{FileDuration: 500 * time.Millisecond, FileFPS: 50}
		m.updateFrames()
		assert.Equal(t, 25, m.FileFrames)

		m = File{FileDuration: time.Minute, FileFPS: 0.5}
		m.updateFrames()
		assert.Equal(t, 30, m.FileFrames)
	})
	t.Run("OverflowClearsFrames", func(t *testing.T) {
		m := File{FileDuration: 6 * time.Second, FileFPS: 500001000, FileFrames: 123}
		m.updateFrames()
		assert.Zero(t, m.FileFrames)
	})
	t.Run("MissingInputPreservesFrames", func(t *testing.T) {
		m := File{FileDuration: time.Minute, FileFPS: 0, FileFrames: 600}
		m.updateFrames()
		assert.Equal(t, 600, m.FileFrames)

		m = File{FileDuration: 0, FileFPS: 30, FileFrames: 600}
		m.updateFrames()
		assert.Equal(t, 600, m.FileFrames)
	})
}

func TestFile_SetFPS(t *testing.T) {
	t.Run("FileDuration", func(t *testing.T) {
		m := File{FileDuration: time.Second * 60}

		assert.Equal(t, time.Minute, m.FileDuration)
		assert.Equal(t, 0.0, m.FileFPS)
		assert.Equal(t, 0, m.FileFrames)

		m.SetFPS(10)

		assert.Equal(t, time.Minute, m.FileDuration)
		assert.Equal(t, 10.0, m.FileFPS)
		assert.Equal(t, 600, m.FileFrames)

		m.SetFPS(20)

		assert.Equal(t, time.Minute, m.FileDuration)
		assert.Equal(t, 20.0, m.FileFPS)
		assert.Equal(t, 1200, m.FileFrames)
	})
	t.Run("RescanCorrection", func(t *testing.T) {
		m := File{FileDuration: 3 * time.Second, FileFPS: 500001000, FileFrames: 1500003000}

		m.SetDuration(3 * time.Second)
		m.SetFPS(50)
		m.SetFrames(0)

		assert.Equal(t, 3*time.Second, m.FileDuration)
		assert.Equal(t, 50.0, m.FileFPS)
		assert.Equal(t, 150, m.FileFrames)
	})
	t.Run("InvalidIgnored", func(t *testing.T) {
		m := File{FileDuration: 3 * time.Second, FileFPS: 50, FileFrames: 150}

		for _, v := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1)} {
			m.SetFPS(v)
		}

		assert.Equal(t, 50.0, m.FileFPS)
		assert.Equal(t, 150, m.FileFrames)
	})
}

func TestFile_SetFrames(t *testing.T) {
	t.Run("FileDuration", func(t *testing.T) {
		m := File{FileDuration: time.Second * 60}

		assert.Equal(t, time.Minute, m.FileDuration)
		assert.Equal(t, 0.0, m.FileFPS)
		assert.Equal(t, 0, m.FileFrames)

		m.SetFrames(120)

		assert.Equal(t, time.Minute, m.FileDuration)
		assert.Equal(t, 2.0, m.FileFPS)
		assert.Equal(t, 120, m.FileFrames)

		m.SetFrames(30)

		assert.Equal(t, time.Minute, m.FileDuration)
		assert.Equal(t, 2.0, m.FileFPS)
		assert.Equal(t, 30, m.FileFrames)

		m.FileFPS = 0
		m.SetFrames(30)

		assert.Equal(t, time.Minute, m.FileDuration)
		assert.Equal(t, 0.5, m.FileFPS)
		assert.Equal(t, 30, m.FileFrames)
	})
	t.Run("OverflowIgnored", func(t *testing.T) {
		if math.MaxInt <= math.MaxInt32 {
			t.Skip("int is 32-bit on this platform")
		}
		m := File{FileDuration: 3 * time.Second, FileFPS: 50, FileFrames: 150}
		m.SetFrames(math.MaxInt)
		assert.Equal(t, 150, m.FileFrames)
	})
}

func TestFile_SetPages(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		m := File{FilePages: 4}

		assert.Equal(t, 4, m.FilePages)

		m.SetPages(120)

		assert.Equal(t, 120, m.FilePages)

		m.SetPages(30)

		assert.Equal(t, 30, m.FilePages)

		m.SetPages(0)

		assert.Equal(t, 30, m.FilePages)
	})
}

func TestFile_SetDuration(t *testing.T) {
	t.Run("FileFPS", func(t *testing.T) {
		m := File{FileFPS: 20}

		assert.Equal(t, time.Duration(0), m.FileDuration)
		assert.Equal(t, 20.0, m.FileFPS)
		assert.Equal(t, 0, m.FileFrames)

		m.SetDuration(time.Second * 10)

		assert.Equal(t, time.Second*10, m.FileDuration)
		assert.Equal(t, 20.0, m.FileFPS)
		assert.Equal(t, 200, m.FileFrames)

		m.SetDuration(time.Minute)

		assert.Equal(t, time.Minute, m.FileDuration)
		assert.Equal(t, 20.0, m.FileFPS)
		assert.Equal(t, 1200, m.FileFrames)
	})
	t.Run("RoundedZeroDuration", func(t *testing.T) {
		m := File{FileFrames: 600}
		m.SetDuration(time.Millisecond)
		assert.Zero(t, m.FileDuration)
		assert.Zero(t, m.FileFPS)
		assert.Equal(t, 600, m.FileFrames)
	})
	t.Run("FileFrames", func(t *testing.T) {
		m := File{FileFrames: 600}

		assert.Equal(t, time.Duration(0), m.FileDuration)
		assert.Equal(t, 0.0, m.FileFPS)
		assert.Equal(t, 600, m.FileFrames)

		m.SetDuration(time.Minute)

		assert.Equal(t, time.Minute, m.FileDuration)
		assert.Equal(t, 10.0, m.FileFPS)
		assert.Equal(t, 600, m.FileFrames)

		m.FileFPS = 0
		m.FileFrames = 0

		m.SetDuration(time.Hour)
		m.SetFrames(216000)

		assert.Equal(t, time.Hour, m.FileDuration)
		assert.Equal(t, 60.0, m.FileFPS)
		assert.Equal(t, 216000, m.FileFrames)
	})
}

func TestFile_Bitrate(t *testing.T) {
	t.Run("HasDuration", func(t *testing.T) {
		m := File{FileDuration: 1e9 * 20.302, FileSize: 1826192}

		assert.InEpsilon(t, 0.719, m.Bitrate(), 0.01)
	})
	t.Run("NoDuration", func(t *testing.T) {
		m := File{FileDuration: 0, FileSize: 1826192}

		assert.Equal(t, float64(0), m.Bitrate())
	})
	t.Run("NoSize", func(t *testing.T) {
		m := File{FileDuration: 1e9 * 20.302, FileSize: 0}

		assert.Equal(t, float64(0), m.Bitrate())
	})
}

func TestFile_Orientation(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		m := File{FileOrientation: 8}
		assert.Equal(t, 8, m.Orientation())
	})
	t.Run("Empty", func(t *testing.T) {
		m := File{FileOrientation: 0}
		assert.Equal(t, 0, m.Orientation())
	})
	t.Run("Invalid", func(t *testing.T) {
		m := File{FileOrientation: 10}
		assert.Equal(t, 0, m.Orientation())
	})
	t.Run("Negative", func(t *testing.T) {
		m := File{FileOrientation: -1}
		assert.Equal(t, 0, m.Orientation())
	})
}

func TestFile_SetOrientation(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		m := File{FileOrientation: 8}
		assert.Equal(t, 8, m.Orientation())
		assert.Equal(t, "", m.FileOrientationSrc)
		m.SetOrientation(1, SrcManual)
		assert.Equal(t, 1, m.Orientation())
		assert.Equal(t, SrcManual, m.FileOrientationSrc)
	})
	t.Run("Invalid", func(t *testing.T) {
		m := File{FileOrientation: 8}
		assert.Equal(t, 8, m.Orientation())
		assert.Equal(t, "", m.FileOrientationSrc)
		m.SetOrientation(-1, SrcManual)
		assert.Equal(t, 8, m.Orientation())
		assert.Equal(t, "", m.FileOrientationSrc)
	})
}

func TestFile_ContentType(t *testing.T) {
	t.Run("Image", func(t *testing.T) {
		m := FileFixtures.Get("exampleFileName.jpg")
		assert.Equal(t, false, m.FileVideo)
		assert.Equal(t, header.ContentTypeJpeg, m.ContentType())
	})
	t.Run("Video", func(t *testing.T) {
		avc := FileFixtures.Get("Video.mp4")
		assert.Equal(t, true, avc.FileVideo)
		assert.Equal(t, header.ContentTypeMp4AvcMain, avc.ContentType())
		hevc := FileFixtures.Get("Photo21.mp4")
		assert.Equal(t, true, hevc.FileVideo)
		assert.Equal(t, header.ContentTypeMp4HvcMain10, hevc.ContentType())
	})
}

func TestFile_MissingPhotoID(t *testing.T) {
	t.Run("No PhotoID or Photo", func(t *testing.T) {
		file := File{}
		err := file.Create()
		assert.Error(t, err)
		assert.ErrorContains(t, err, "file: cannot create file with empty photo id")
	})
	t.Run("No PhotoID and Photo.ID = 0", func(t *testing.T) {
		file := File{Photo: &Photo{ID: 0}}
		err := file.Create()
		assert.Error(t, err)
		assert.ErrorContains(t, err, "file: cannot create file with empty photo id")
	})
	t.Run("PhotoID = 0 and Photo.ID = 0", func(t *testing.T) {
		file := File{PhotoID: 0, Photo: &Photo{ID: 0}}
		err := file.Create()
		assert.Error(t, err)
		assert.ErrorContains(t, err, "file: cannot create file with empty photo id")
	})
}

// TestFile_KeepStacked verifies that files stacked under another capture file's name are identified by
// their current or original name.
func TestFile_KeepStacked(t *testing.T) {
	t.Run("FileName", func(t *testing.T) {
		assert.True(t, (&File{FileName: "2022/VID_20220625_140410_10_008.insv"}).KeepStacked())
		assert.False(t, (&File{FileName: "2022/IMG_20220625_140410_10_008.insp"}).KeepStacked())
		assert.False(t, (&File{FileName: "2022/VID_20220625_140410_00_008.insv"}).KeepStacked())
	})
	t.Run("OriginalName", func(t *testing.T) {
		assert.True(t, (&File{FileName: "2026/09/20260925_135937_07784009.00001.insv", OriginalName: "VID_20220625_140410_10_008.insv"}).KeepStacked())
		assert.True(t, (&File{FileName: "2026/09/20260925_135941_024C6289.insv", OriginalName: "upload/LRV_20220625_140410_11_008.insv"}).KeepStacked())
	})
	t.Run("OriginalNameOtherType", func(t *testing.T) {
		assert.False(t, (&File{FileName: "2026/09/20260925_135937_07784009.mp4", OriginalName: "VID_20220625_140410_10_008.insv"}).KeepStacked())
	})
	t.Run("Other", func(t *testing.T) {
		assert.False(t, (&File{FileName: "2022/VID_20220625_140410_10_008.insv.jpg"}).KeepStacked())
		assert.False(t, (&File{FileName: "2026/09/20260925_135937_07784009.insv", OriginalName: "insta360.insv"}).KeepStacked())
		assert.False(t, (&File{FileName: "2022/IMG_1234.jpg"}).KeepStacked())
		assert.False(t, (*File)(nil).KeepStacked())
	})
}

// TestFile_StackGroup verifies the shared stack name of capture originals.
func TestFile_StackGroup(t *testing.T) {
	assert.Equal(t, "VID_20220625_140410_00_008", (&File{FileName: "2022/VID_20220625_140410_00_008.insv"}).StackGroup())
	assert.Equal(t, "VID_20220625_140410_00_008", (&File{FileName: "2026/09/20260925_135937_07784009.insv", OriginalName: "VID_20220625_140410_00_008.insv"}).StackGroup())
	assert.Equal(t, "", (&File{FileName: "2026/09/20260925_135937_07784009.mp4", OriginalName: "VID_20220625_140410_00_008.insv"}).StackGroup())
	assert.Equal(t, "", (&File{FileName: "2022/IMG_1234.jpg"}).StackGroup())
	assert.Equal(t, "", (*File)(nil).StackGroup())
}

// TestFile_KeepStackedWith verifies that a left lens stays with the other originals of its capture.
func TestFile_KeepStackedWith(t *testing.T) {
	left := File{FileUID: "fs6sg6bw45bnlq00", FileName: "2022/VID_20220625_140410_00_008.insv", FileRoot: RootOriginals}
	right := File{FileUID: "fs6sg6bw45bnlq10", FileName: "2022/VID_20220625_140410_10_008.insv", FileRoot: RootOriginals}
	other := File{FileUID: "fs6sg6bw45bnlq11", FileName: "2022/VID_20220625_140410_10_008.mp4", FileRoot: RootOriginals}
	preview := File{FileUID: "fs6sg6bw45bnlq12", FileName: "2022/VID_20220625_140410_10_008.insv.jpg", FileRoot: RootSidecar, FileSidecar: true}
	unrelated := File{FileUID: "fs6sg6bw45bnlq13", FileName: "2022/VID_20220625_140411_10_008.insv", FileRoot: RootOriginals}

	t.Run("Capture", func(t *testing.T) {
		files := Files{left, right, other, preview}
		assert.True(t, left.KeepStackedWith(files))
		assert.True(t, right.KeepStackedWith(files))
		assert.False(t, other.KeepStackedWith(files))
	})
	t.Run("SingleFile", func(t *testing.T) {
		assert.False(t, left.KeepStackedWith(Files{left, other, preview}))
		assert.False(t, left.KeepStackedWith(Files{left, unrelated}))
		assert.False(t, left.KeepStackedWith(nil))
		missing := right
		missing.FileMissing = true
		assert.False(t, left.KeepStackedWith(Files{left, missing}))
	})
	t.Run("Nil", func(t *testing.T) {
		assert.False(t, (*File)(nil).KeepStackedWith(Files{right}))
	})
}

func TestShareName(t *testing.T) {
	t.Run("Short", func(t *testing.T) {
		assert.Equal(t, "20190115-000000-Berlin.jpg", ShareName("20190115-000000", "Berlin", 0, "jpg"))
		assert.Equal(t, "20190115-000000-Berlin (3).jpg", ShareName("20190115-000000", "Berlin", 3, "jpg"))
	})
	t.Run("AtLimit", func(t *testing.T) {
		title := strings.Repeat("a", fs.NameMaxLen-len("20190115-000000-.jpg"))
		name := ShareName("20190115-000000", title, 0, "jpg")
		assert.Len(t, name, fs.NameMaxLen)
		assert.Contains(t, name, title)
	})
	t.Run("Shortened", func(t *testing.T) {
		// The cut falls right after a dash, which is removed.
		room := fs.NameMaxLen - len("20190115-000000-") - len(" (12).mp4")
		title := strings.Repeat("A", room-1) + "-" + strings.Repeat("B", 100)
		name := ShareName("20190115-000000", title, 12, "mp4")
		assert.Len(t, name, fs.NameMaxLen-1)
		assert.True(t, strings.HasSuffix(name, "A (12).mp4"), name)
	})
	t.Run("MultiByte", func(t *testing.T) {
		// A cut never splits a character.
		name := ShareName("20190115-000000", strings.Repeat("é", 200), 0, "jpg")
		assert.LessOrEqual(t, len(name), fs.NameMaxLen)
		assert.True(t, utf8.ValidString(name))
	})
	t.Run("LongFileType", func(t *testing.T) {
		// A file type that leaves no room for a title is cut as well.
		name := ShareName("20190115-000000", "Berlin", 3, strings.Repeat("x", fs.NameMaxLen))
		assert.Len(t, name, fs.NameMaxLen)
		assert.True(t, strings.HasPrefix(name, "20190115-000000- (3)."), name)
	})
}

func TestFileHashExists(t *testing.T) {
	t.Run("Fixture", func(t *testing.T) {
		found, err := FileHashExists(FileFixtures.Get("exampleFileName.jpg").FileHash)
		require.NoError(t, err)
		assert.True(t, found)
	})
	t.Run("Unknown", func(t *testing.T) {
		found, err := FileHashExists(coverTestHash())
		require.NoError(t, err)
		assert.False(t, found)
	})
	t.Run("Empty", func(t *testing.T) {
		found, err := FileHashExists("")
		require.NoError(t, err)
		assert.False(t, found)
	})
	t.Run("DeletedFile", func(t *testing.T) {
		hash := coverTestHash()
		file := coverTestFile(t, hash)
		require.NoError(t, UnscopedDb().Model(file).UpdateColumn("deleted_at", time.Now().UTC()).Error)
		found, err := FileHashExists(hash)
		require.NoError(t, err)
		assert.False(t, found)
	})
}
