package query

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestFilesByPath(t *testing.T) {
	t.Run("Holiday", func(t *testing.T) {
		files, err := FilesByPath(10, 0, entity.RootOriginals, "Holiday", false)

		t.Logf("files: %+v", files)

		if err != nil {
			t.Fatal(err)
		}

		assert.LessOrEqual(t, 1, len(files))
	})
	t.Run("SlashHoliday", func(t *testing.T) {
		files, err := FilesByPath(10, 0, entity.RootOriginals, "/Holiday", false)

		t.Logf("files: %+v", files)

		if err != nil {
			t.Fatal(err)
		}

		assert.LessOrEqual(t, 1, len(files))
	})
	t.Run("Num2790Public", func(t *testing.T) {
		files, err := FilesByPath(10, 0, entity.RootOriginals, "2790/07", true)

		t.Logf("files: %+v", files)

		if err != nil {
			t.Fatal(err)
		}

		assert.LessOrEqual(t, 1, len(files))
	})
	t.Run("HolidayPublic", func(t *testing.T) {
		files, err := FilesByPath(10, 0, entity.RootOriginals, "Holiday", true)

		t.Logf("files: %+v", files)

		if err != nil {
			t.Fatal(err)
		}

		assert.LessOrEqual(t, 1, len(files))
	})
}

func TestExistingFiles(t *testing.T) {
	t.Run("FilesFound", func(t *testing.T) {
		files, err := Files(1000, 0, "/", true)

		t.Logf("files: %+v", files)

		if err != nil {
			t.Fatal(err)
		}
		assert.LessOrEqual(t, 5, len(files))
	})
	t.Run("FilesFoundIncludeMissingFalse", func(t *testing.T) {
		files, err := Files(1000, 0, "/", false)

		t.Logf("files: %+v", files)

		if err != nil {
			t.Fatal(err)
		}
		assert.LessOrEqual(t, 5, len(files))
	})
	t.Run("SearchForFilesPath", func(t *testing.T) {
		files, err := Files(1000, 0, "Photos", true)

		t.Logf("files: %+v", files)

		if err != nil {
			t.Fatal(err)
		}

		assert.Empty(t, files)
	})
}

func TestFilesByUID(t *testing.T) {
	t.Run("FilesFound", func(t *testing.T) {
		files, err := FilesByUID([]string{"fs6sg6bw45bnlqdw"}, 100, 0)

		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, 1, len(files))
		assert.Equal(t, "2790/07/27900704_070228_D6D51B6C.jpg", files[0].FileName)
	})
	t.Run("NoFilesFound", func(t *testing.T) {
		files, err := FilesByUID([]string{"fs6sg6bw45bnlxxx"}, 100, 0)

		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, 0, len(files))
	})
	t.Run("InvalidLimit", func(t *testing.T) {
		_, err := FilesByUID([]string{"fs6sg6bw45bnlxxx"}, -100, 0)
		assert.Error(t, err)
	})

	t.Run("Negative limit with offset", func(t *testing.T) {
		_, err := FilesByUID([]string{"fs6sg6bw45bnlqdw"}, -100, 100)
		assert.Error(t, err)
	})

	t.Run("offset and limit", func(t *testing.T) {
		files, err := FilesByUID([]string{"fs6sg6bw45bnlxxx"}, 10, 100)

		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, 0, len(files))
	})
}

func TestFileByPhotoUID(t *testing.T) {
	t.Run("FilesFound", func(t *testing.T) {
		file, err := FileByPhotoUID("ps6sg6be2lvl0y11")

		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "Germany/bridge.jpg", file.FileName)
	})
	t.Run("NoFilesFound", func(t *testing.T) {
		file, err := FileByPhotoUID("111")

		assert.Error(t, err, "record not found")
		t.Log(file)
	})
}

func TestVideoByPhotoUID(t *testing.T) {
	t.Run("FilesFound", func(t *testing.T) {
		file, err := VideoByPhotoUID("ps6sg6be2lvl0yh0")

		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "1990/04/bridge2.mp4", file.FileName)
	})
	t.Run("NoFilesFound", func(t *testing.T) {
		file, err := VideoByPhotoUID("111")

		assert.Error(t, err, "record not found")
		t.Log(file)
	})
}

func TestDocumentByPhotoUID(t *testing.T) {
	t.Run("FileFound", func(t *testing.T) {
		file, err := DocumentByPhotoUID("ps6sg6byk7wrbk48")

		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "pdf", file.FileType)
		assert.Equal(t, "education/university/BSc-Thesis.pdf", file.FileName)
	})
	t.Run("NoFileFound", func(t *testing.T) {
		_, err := DocumentByPhotoUID("111")

		assert.Error(t, err)
	})
	t.Run("EmptyUID", func(t *testing.T) {
		_, err := DocumentByPhotoUID("")

		assert.Error(t, err)
	})
}

func TestFileByUID(t *testing.T) {
	t.Run("FilesFound", func(t *testing.T) {
		file, err := FileByUID("fs6sg6bw45bnlqdw")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "2790/07/27900704_070228_D6D51B6C.jpg", file.FileName)
	})
	t.Run("NoFilesFound", func(t *testing.T) {
		file, err := FileByUID("111")

		if err == nil {
			t.Fatal("error expected")
		}

		assert.Error(t, err, "record not found")
		t.Log(file)
	})
}

func TestFileByHash(t *testing.T) {
	t.Run("FilesFound", func(t *testing.T) {
		file, err := FileByHash("2cad9168fa6acc5c5c2965ddf6ec465ca42fd818")

		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "2790/07/27900704_070228_D6D51B6C.jpg", file.FileName)
	})
	t.Run("NoFilesFound", func(t *testing.T) {
		file, err := FileByHash("111")

		assert.Error(t, err, "record not found")
		t.Log(file)
	})
}

func TestSetPhotoPrimary(t *testing.T) {
	// primaryFiles returns the UIDs of a photo's primary files.
	primaryFiles := func(t *testing.T, photoUid string) (uids []string) {
		require.NoError(t, Db().Model(&entity.File{}).Where("photo_uid = ? AND file_primary = TRUE", photoUid).Pluck("file_uid", &uids).Error)
		return uids
	}
	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, false, entity.FileFixturesExampleXMP.FilePrimary)
		t.Cleanup(func() { assert.NoError(t, SetPhotoPrimary("ps6sg6be2lvl0yh0", "fs6sg6bw15bnlqdw")) })

		require.NoError(t, SetPhotoPrimary("ps6sg6be2lvl0yh0", "fs6sg6bwhhbnlqdn"))
		assert.Equal(t, []string{"fs6sg6bwhhbnlqdn"}, primaryFiles(t, "ps6sg6be2lvl0yh0"))
	})
	t.Run("OtherPhoto", func(t *testing.T) {
		before := primaryFiles(t, "ps6sg6be2lvl0yh7")
		require.NotEmpty(t, before)

		err := SetPhotoPrimary("ps6sg6be2lvl0yh7", "fs6sg6bwhhbnlqdn")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cannot find file")
		assert.Equal(t, before, primaryFiles(t, "ps6sg6be2lvl0yh7"))
	})
	t.Run("UnknownFile", func(t *testing.T) {
		before := primaryFiles(t, "ps6sg6be2lvl0yh7")

		require.Error(t, SetPhotoPrimary("ps6sg6be2lvl0yh7", "fs6sg6bw45bn9999"))
		assert.Equal(t, before, primaryFiles(t, "ps6sg6be2lvl0yh7"))
	})
	t.Run("NoFileUid", func(t *testing.T) {
		err := SetPhotoPrimary("ps6sg6be2lvl0yh7", "")

		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("NoUid", func(t *testing.T) {
		err := SetPhotoPrimary("", "")

		if err == nil {
			t.Fatal("error expected")
		}
	})
	t.Run("FileMissing", func(t *testing.T) {
		err := SetPhotoPrimary("ps6sg6be2lvl0y22", "")

		if err == nil {
			t.Fatal("error expected")
		}
		assert.Contains(t, err.Error(), "cannot find primary file")
	})
}

func TestSetFileError(t *testing.T) {
	assert.Equal(t, "", entity.FileFixturesExampleXMP.FileError)

	SetFileError("fs6sg6bwhhbnlqdn", "errorFromTest")

	// TODO How to assert
	// assert.Equal(t, true, entity.FileFixturesExampleXMP.FilePrimary)
}

func TestRenameFile(t *testing.T) {
	t.Run("EmptyName", func(t *testing.T) {
		err := RenameFile("xxx", "", "yyy", "yyy")

		if err == nil {
			t.Fatal(err)
		}
	})
	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, "2790/02/Photo01.xmp", entity.FileFixturesExampleXMP.FileName)
		assert.Equal(t, "/", entity.FileFixturesExampleXMP.FileRoot)
		err := RenameFile("/", "exampleXmpFile.xmp", "test-root", "yyy.jpg")

		if err != nil {
			t.Fatal(err)
		}
		// TODO how to assert?
		// assert.Equal(t, "", entity.FileFixturesExampleXMP.FileName)
	})

}

func TestIndexedFiles(t *testing.T) {
	if err := entity.AddDuplicate(
		"Photo18.jpg",
		entity.RootSidecar,
		"3cad9168fa6acc5c5c2965ddf6ec465ca42fd818",
		661858,
		time.Date(2019, 3, 6, 2, 6, 51, 0, time.UTC).Unix(),
	); err != nil {
		t.Fatal(err)
	}

	result, err := IndexedFiles()

	if err != nil {
		t.Fatal(err)
	}

	t.Logf("indexed files: %#v", result)
}

func TestOrphanFiles(t *testing.T) {
	files, err := OrphanFiles()

	if err != nil {
		t.Fatal(err)
	}

	assert.IsType(t, entity.Files{}, files)
}

// TestFilesByPath_OmitsMarkers pins that the folder listing carries no markers. Its response is
// cached across sessions under a key that names none of them, so a marker list resolved for
// whoever asked first must not be what the next session reads.
func TestFilesByPath_OmitsMarkers(t *testing.T) {
	files, err := FilesByPath(100, 0, entity.RootOriginals, "1990/04", false)
	require.NoError(t, err)
	require.NotEmpty(t, files, "the fixture has to hold files for this to mean anything")

	for i := range files {
		assert.True(t, files[i].OmitMarkers, files[i].FileUID)
		assert.Empty(t, *files[i].Markers())
	}

	// The key stays, carrying an empty list: a non-nil pointer is never omitted, and an absent
	// field would be a wider response change than this needs to be.
	b, err := json.Marshal(files)
	require.NoError(t, err)

	var res []struct {
		Markers []map[string]any
	}

	require.NoError(t, json.Unmarshal(b, &res))

	for i := range res {
		assert.Empty(t, res[i].Markers)
	}
}

func TestFilesByPhotoIDs(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		photo := entity.PhotoFixtures.Get("19800101_000002_D640C559")

		files, err := FilesByPhotoIDs([]uint{photo.ID})

		require.NoError(t, err)
		require.NotEmpty(t, files)

		for _, f := range files {
			assert.Equal(t, photo.ID, f.PhotoID)
		}
	})
	t.Run("Duplicates", func(t *testing.T) {
		photo := entity.PhotoFixtures.Get("19800101_000002_D640C559")

		once, err := FilesByPhotoIDs([]uint{photo.ID})
		require.NoError(t, err)

		twice, err := FilesByPhotoIDs([]uint{photo.ID, 0, photo.ID})
		require.NoError(t, err)

		assert.Len(t, twice, len(once))
		assert.NotEmpty(t, twice[0].FileName)
	})
	t.Run("None", func(t *testing.T) {
		files, err := FilesByPhotoIDs(nil)

		require.NoError(t, err)
		assert.Empty(t, files)
	})
}

// TestOriginalsByPhotoID verifies that only the originals of a picture are returned, with all columns.
func TestOriginalsByPhotoID(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		photo := entity.PhotoFixtures.Get("19800101_000002_D640C559")

		files, err := OriginalsByPhotoID(photo.ID)

		require.NoError(t, err)
		require.NotEmpty(t, files)

		for _, f := range files {
			assert.Equal(t, photo.ID, f.PhotoID)
			assert.Equal(t, entity.RootOriginals, f.FileRoot)
			assert.False(t, f.FileSidecar)
			assert.False(t, f.FileMissing)
			assert.NotEmpty(t, f.FileUID)
		}
	})
	t.Run("NotFound", func(t *testing.T) {
		files, err := OriginalsByPhotoID(0)

		require.NoError(t, err)
		assert.Empty(t, files)
	})
}

func TestFiles_DirContainment(t *testing.T) {
	base := "zz-like-" + rnd.Base36(6)
	inDir := likeTestPhoto(t, base+"_a%", "in-dir")
	sibling := likeTestPhoto(t, base+"Xa%Y", "sibling")
	likeTestPhoto(t, base+"_aZ", "sibling-z")
	likeTestPhoto(t, base+"_A%", "sibling-case")

	files, err := Files(1000, 0, base+"_a%", true)
	require.NoError(t, err)

	var uids []string

	for _, f := range files {
		uids = append(uids, f.PhotoUID)
	}

	assert.Equal(t, []string{inDir.PhotoUID}, uids)
	assert.NotContains(t, uids, sibling.PhotoUID)
}

func TestPhotoFileNames(t *testing.T) {
	photo := entity.PhotoFixtures.Get("Photo04")
	missing := "ps6sg6be2lvl0000"
	bare := &entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoPath: "names", PhotoName: rnd.Base36(10), PhotoQuality: 3}
	require.NoError(t, bare.Create())
	t.Cleanup(func() { _, _ = bare.DeletePermanently() })

	for i, name := range []string{"names/deleted.jpg", "names/a.jpg", "names/b.jpg"} {
		file := &entity.File{PhotoID: bare.ID, PhotoUID: bare.PhotoUID, FileRoot: entity.RootOriginals, FileName: name, FileHash: rnd.Base36(20)}
		require.NoError(t, file.Create())

		if i == 0 {
			require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("file_uid = ?", file.FileUID).UpdateColumns(entity.Values{"deleted_at": entity.Now(), "file_primary": true}).Error)
			names, err := FileNames([]string{file.FileUID, "fs6sg6bw45bn0000"})
			require.NoError(t, err)
			assert.Equal(t, map[string]FileName{file.FileUID: {PhotoUID: bare.PhotoUID, FileUID: file.FileUID, FileRoot: "/", FileName: name}}, names)
		}
	}

	primary, err := entity.PrimaryFile(photo.PhotoUID)
	require.NoError(t, err)

	names, err := PhotoFileNames([]string{photo.PhotoUID, missing, bare.PhotoUID})
	require.NoError(t, err)
	assert.Len(t, names, 2)
	assert.Equal(t, FileName{PhotoUID: photo.PhotoUID, FileUID: primary.FileUID, FileRoot: primary.FileRoot, FileName: primary.FileName}, names[photo.PhotoUID])
	assert.Equal(t, "names/a.jpg", names[bare.PhotoUID].FileName, "deleted files are ignored")

	names, err = PhotoFileNames(nil)
	require.NoError(t, err)
	assert.Empty(t, names)
}

// TestPhotoFileNames_Originals checks that the original is named instead of a file that was created from it.
func TestPhotoFileNames_Originals(t *testing.T) {
	type file struct {
		root, name                         string
		primary, sidecar, missing, deleted bool
	}

	originals, sidecar := entity.RootOriginals, entity.RootSidecar
	tests := []struct {
		name     string
		files    []file
		expected string
	}{
		{"Raw", []file{{root: originals, name: "a.CR2"}, {root: sidecar, name: "a.CR2.jpg", primary: true}}, "/%s/a.CR2"},
		{"RawWithJpeg", []file{{root: originals, name: "a.CR2"}, {root: originals, name: "a.jpg", primary: true}, {root: sidecar, name: "a.CR2.jpg"}}, "/%s/a.jpg"},
		{"LivePhoto", []file{{root: originals, name: "a.MOV"}, {root: originals, name: "a.HEIC"}, {root: sidecar, name: "a.HEIC.jpg", primary: true}}, "/%s/a.HEIC"},
		{"Video", []file{{root: originals, name: "a.xmp", sidecar: true}, {root: originals, name: "a.mts"}, {root: sidecar, name: "a.mts.avc"}, {root: sidecar, name: "a.mts.jpg", primary: true}}, "/%s/a.mts"},
		{"OtherName", []file{{root: originals, name: "b.xmp", sidecar: true}, {root: originals, name: "b.dng"}, {root: originals, name: "c.dng"}, {root: sidecar, name: "a.dng.jpg", primary: true}}, "/%s/b.dng"},
		{"Folder", []file{{root: originals, name: "b/a.dng"}, {root: originals, name: "a.dng"}, {root: sidecar, name: "a.dng.jpg", primary: true}}, "/%s/a.dng"},
		{"NoPrimary", []file{{root: sidecar, name: "a.heic.jpg"}, {root: originals, name: "a.heic"}}, "/%s/a.heic"},
		{"SidecarFileOnly", []file{{root: originals, name: "a.xmp", sidecar: true}, {root: sidecar, name: "a.heic.jpg", primary: true}}, "sidecar/%s/a.heic.jpg"},
		{"Missing", []file{{root: originals, name: "a.heic", missing: true}, {root: sidecar, name: "a.heic.jpg", primary: true}}, "sidecar/%s/a.heic.jpg"},
		{"Deleted", []file{{root: originals, name: "a.heic", deleted: true}, {root: sidecar, name: "a.heic.jpg", primary: true}}, "sidecar/%s/a.heic.jpg"},
		{"PrimaryMissing", []file{{root: originals, name: "b.jpg"}, {root: originals, name: "a.jpg", primary: true, missing: true}}, "/%s/a.jpg"},
	}

	uids := make([]string, len(tests))
	expected := make([]string, len(tests))

	for i, tc := range tests {
		photo := &entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoPath: "names", PhotoName: rnd.Base36(10), PhotoQuality: 3}
		require.NoError(t, photo.Create())
		t.Cleanup(func() { _, _ = photo.DeletePermanently() })

		uids[i], expected[i] = photo.PhotoUID, fmt.Sprintf(tc.expected, photo.PhotoUID)

		for _, f := range tc.files {
			m := &entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileRoot: f.root, FileName: photo.PhotoUID + "/" + f.name, FileHash: rnd.Base36(20)}
			require.NoError(t, m.Create())

			values := entity.Values{"file_primary": f.primary, "file_sidecar": f.sidecar, "file_missing": f.missing}

			if f.deleted {
				values["deleted_at"] = entity.Now()
			}

			require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("file_uid = ?", m.FileUID).UpdateColumns(values).Error)
		}
	}

	all, err := PhotoFileNames(uids)
	require.NoError(t, err)
	require.Len(t, all, len(tests))

	for i, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, expected[i], all[uids[i]].Path(), "together with others")
			assert.Equal(t, uids[i], all[uids[i]].PhotoUID)

			names, err := PhotoFileNames(uids[i : i+1])
			require.NoError(t, err)
			assert.Equal(t, all[uids[i]], names[uids[i]])
		})
	}
}

func TestFileName_Path(t *testing.T) {
	assert.Equal(t, "/2026/a.jpg", FileName{FileRoot: entity.RootOriginals, FileName: "2026/a.jpg"}.Path())
	assert.Equal(t, "sidecar/2026/a.cr2.jpg", FileName{FileRoot: entity.RootSidecar, FileName: "2026/a.cr2.jpg"}.Path())
	assert.Empty(t, FileName{}.Path())
}
