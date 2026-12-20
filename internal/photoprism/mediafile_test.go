package photoprism

import (
	"encoding/binary"
	"errors"
	"image"
	iofs "io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/media/projection"
	"github.com/photoprism/photoprism/pkg/rnd"
)

var testSamplesPath = fs.Abs("../../assets/samples")

func TestMediaFileOk(t *testing.T) {
	c := config.TestConfig()
	cases := []struct {
		name      string
		path      string
		expectErr bool
		wantOk    bool
	}{
		{name: "existing file", path: c.SamplesPath() + "/cat_black.jpg", wantOk: true},
		{name: "missing file", path: c.SamplesPath() + "/xxz.jpg", expectErr: true, wantOk: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mf, err := NewMediaFile(tc.path)
			if tc.expectErr {
				assert.Error(t, err)
				assert.NotNil(t, mf)
			} else {
				assert.NoError(t, err)
			}

			assert.Equal(t, tc.wantOk, mf.Ok())
		})
	}
}

func TestMediaFileEmpty(t *testing.T) {
	c := config.TestConfig()
	cases := []struct {
		name      string
		path      string
		expectErr bool
		wantEmpty bool
	}{
		{name: "existing file", path: c.SamplesPath() + "/cat_black.jpg", wantEmpty: false},
		{name: "missing file", path: c.SamplesPath() + "/xxz.jpg", expectErr: true, wantEmpty: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mf, err := NewMediaFile(tc.path)
			if tc.expectErr {
				assert.Error(t, err)
				assert.NotNil(t, mf)
			} else {
				assert.NoError(t, err)
			}

			assert.Equal(t, tc.wantEmpty, mf.Empty())
		})
	}
}

func TestMediaFile_DateCreated(t *testing.T) {
	c := config.TestConfig()
	t.Run("TelegramNum2020Num01Num30Num09Num57EighteenJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/telegram_2020-01-30_09-57-18.jpg")
		if err != nil {
			t.Fatal(err)
		}
		date := mediaFile.DateCreated().UTC()
		assert.Equal(t, "2020-01-30 09:57:18 +0000 UTC", date.String())
	})
	t.Run("ScreenshotNum2019Num05Num21AtTenNum45Num52Png", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/Screenshot 2019-05-21 at 10.45.52.png")
		if err != nil {
			t.Fatal(err)
		}
		date := mediaFile.DateCreated().UTC()
		assert.Equal(t, "2019-05-21 10:45:52 +0000 UTC", date.String())
	})
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")
		if err != nil {
			t.Fatal(err)
		}
		date := mediaFile.DateCreated().UTC()
		assert.Equal(t, "2018-09-10 03:16:13 +0000 UTC", date.String())
	})
	t.Run("IphoneFifteenProHeic", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_15_pro.heic")
		if err != nil {
			t.Fatal(err)
		}
		date := mediaFile.DateCreated().UTC()
		assert.Equal(t, "2023-10-31 10:44:43 +0000 UTC", date.String())
		assert.Equal(t, "2023-10-31 10:44:43 +0000 UTC", mediaFile.DateCreated().String())
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/canon_eos_6d.dng")
		if err != nil {
			t.Fatal(err)
		}
		date := mediaFile.DateCreated().UTC()
		assert.Equal(t, "2019-06-06 07:29:51 +0000 UTC", date.String())
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")
		if err != nil {
			t.Fatal(err)
		}
		date := mediaFile.DateCreated().UTC()
		assert.Equal(t, "2013-11-26 13:53:55 +0000 UTC", date.String())
	})
	t.Run("DogCreatedNum1919Jpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/dog_created_1919.jpg")
		if err != nil {
			t.Fatal(err)
		}
		date := mediaFile.DateCreated().UTC()
		assert.Equal(t, "1919-05-04 05:59:26 +0000 UTC", date.String())
	})
}

func TestMediaFile_TakenAt(t *testing.T) {
	c := config.TestConfig()
	t.Run("TestdataNum2018Num04TwelveNineteenNum24Num49Gif", func(t *testing.T) {
		mediaFile, err := NewMediaFile("testdata/2018-04-12 19_24_49.gif")
		if err != nil {
			t.Fatal(err)
		}

		date, local, src := mediaFile.TakenAt()
		assert.Equal(t, "2018-04-12 19:24:49 +0000 UTC", date.String())
		assert.Equal(t, "2018-04-12 19:24:49 +0000 UTC", local.String())
		assert.Equal(t, entity.SrcName, src)
	})
	t.Run("TestdataNum2018Num04TwelveNineteenNum24Num49Jpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile("testdata/2018-04-12 19_24_49.jpg")
		if err != nil {
			t.Fatal(err)
		}

		date, local, src := mediaFile.TakenAt()
		assert.Equal(t, "2018-04-12 19:24:49 +0000 UTC", date.String())
		assert.Equal(t, "2018-04-12 19:24:49 +0000 UTC", local.String())
		assert.Equal(t, entity.SrcName, src)
	})
	t.Run("TelegramNum2020Num01Num30Num09Num57EighteenJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/telegram_2020-01-30_09-57-18.jpg")
		if err != nil {
			t.Fatal(err)
		}

		date, local, src := mediaFile.TakenAt()
		assert.Equal(t, "2020-01-30 09:57:18 +0000 UTC", date.String())
		assert.Equal(t, "2020-01-30 09:57:18 +0000 UTC", local.String())
		assert.Equal(t, entity.SrcName, src)
	})
	t.Run("ScreenshotNum2019Num05Num21AtTenNum45Num52Png", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/Screenshot 2019-05-21 at 10.45.52.png")
		if err != nil {
			t.Fatal(err)
		}

		date, local, src := mediaFile.TakenAt()
		assert.Equal(t, "2019-05-21 10:45:52 +0000 UTC", date.String())
		assert.Equal(t, "2019-05-21 10:45:52 +0000 UTC", local.String())
		assert.Equal(t, entity.SrcName, src)
	})
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")
		if err != nil {
			t.Fatal(err)
		}

		date, local, src := mediaFile.TakenAt()
		assert.Equal(t, "2018-09-10 03:16:13 +0000 UTC", date.String())
		assert.Equal(t, "2018-09-10 03:16:13 +0000 UTC", local.String())
		assert.Equal(t, entity.SrcMeta, src)
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/canon_eos_6d.dng")
		if err != nil {
			t.Fatal(err)
		}

		date, local, src := mediaFile.TakenAt()
		assert.Equal(t, "2019-06-06 07:29:51 +0000 UTC", date.String())
		assert.Equal(t, "2019-06-06 07:29:51 +0000 UTC", local.String())
		assert.Equal(t, entity.SrcMeta, src)
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")
		if err != nil {
			t.Fatal(err)
		}

		date, local, src := mediaFile.TakenAt()
		assert.Equal(t, "2013-11-26 13:53:55 +0000 UTC", date.String())
		assert.Equal(t, "2013-11-26 13:53:55 +0000 UTC", local.String())
		assert.Equal(t, entity.SrcMeta, src)
	})
	t.Run("DogCreatedNum1919Jpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/dog_created_1919.jpg")
		if err != nil {
			t.Fatal(err)
		}

		date, local, src := mediaFile.TakenAt()
		assert.Equal(t, "1919-05-04 05:59:26 +0000 UTC", date.String())
		assert.Equal(t, "1919-05-04 05:59:26 +0000 UTC", local.String())
		assert.Equal(t, entity.SrcMeta, src)
	})
}

func TestMediaFile_HasTimeAndPlace(t *testing.T) {
	c := config.TestConfig()
	t.Run("BeachWoodJpg", func(t *testing.T) {

		mediaFile, err := NewMediaFile(c.SamplesPath() + "/beach_wood.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.HasTimeAndPlace())
	})
	t.Run("PeacockBlueJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/peacock_blue.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.HasTimeAndPlace())
	})
}

func TestMediaFile_CameraModel(t *testing.T) {
	c := config.TestConfig()
	t.Run("BeachWoodJpg", func(t *testing.T) {

		mediaFile, err := NewMediaFile(c.SamplesPath() + "/beach_wood.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "iPhone SE", mediaFile.CameraModel())
	})
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "iPhone 7", mediaFile.CameraModel())
	})
}

func TestMediaFile_CameraMake(t *testing.T) {
	c := config.TestConfig()
	t.Run("BeachWoodJpg", func(t *testing.T) {

		mediaFile, err := NewMediaFile(c.SamplesPath() + "/beach_wood.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "Apple", mediaFile.CameraMake())
	})
	t.Run("PeacockBlueJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/peacock_blue.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "", mediaFile.CameraMake())
	})
}

func TestMediaFile_LensModel(t *testing.T) {
	c := config.TestConfig()
	t.Run("BeachWoodJpg", func(t *testing.T) {

		mediaFile, err := NewMediaFile(c.SamplesPath() + "/beach_wood.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "iPhone SE back camera 4.15mm f/2.2", mediaFile.LensModel())
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/canon_eos_6d.dng")
		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "EF24-105mm f/4L IS USM", mediaFile.LensModel())
	})
}

func TestMediaFile_LensMake(t *testing.T) {
	c := config.TestConfig()
	t.Run("CatBrownJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/cat_brown.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "Apple", mediaFile.LensMake())
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "", mediaFile.LensMake())
	})
}

func TestMediaFile_FocalLength(t *testing.T) {
	c := config.TestConfig()
	t.Run("CatBrownJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/cat_brown.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, 29, mediaFile.FocalLength())
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, 111, mediaFile.FocalLength())
	})
}

func TestMediaFile_FNumber(t *testing.T) {
	c := config.TestConfig()
	t.Run("CatBrownJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/cat_brown.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, float32(2.2), mediaFile.FNumber())
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, float32(10.0), mediaFile.FNumber())
	})
}

func TestMediaFile_Iso(t *testing.T) {
	c := config.TestConfig()
	t.Run("CatBrownJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/cat_brown.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, 32, mediaFile.Iso())
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, 200, mediaFile.Iso())
	})
}

func TestMediaFile_Exposure(t *testing.T) {
	c := config.TestConfig()
	t.Run("CatBrownJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/cat_brown.jpg")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "1/50", mediaFile.Exposure())
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "1/640", mediaFile.Exposure())
	})
}

func TestMediaFileCanonicalName(t *testing.T) {
	c := config.TestConfig()

	mediaFile, err := NewMediaFile(c.SamplesPath() + "/beach_wood.jpg")

	if err != nil {
		t.Fatal(err)
	}

	assert.Equal(t, "2018_01_11-11_09_38_7D8F8A23", mediaFile.CanonicalName("2006_01_02-15_04_05_"))
	assert.Equal(t, "180111-110938_7D8F8A23", mediaFile.CanonicalName("060102-150405_"))
	assert.Equal(t, "20180111_110938_7D8F8A23", mediaFile.CanonicalName(""))
	assert.Equal(t, "20180111_110938_7D8F8A23", mediaFile.CanonicalNameDefault())
}

func TestMediaFileCanonicalNameFromFile(t *testing.T) {
	c := config.TestConfig()
	t.Run("BeachWoodJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/beach_wood.jpg")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "beach_wood", mediaFile.CanonicalNameFromFile())
	})
	t.Run("AirportGrey", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/airport_grey")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "airport_grey", mediaFile.CanonicalNameFromFile())
	})
}

func TestMediaFile_CanonicalNameFromFileWithDirectory(t *testing.T) {
	c := config.TestConfig()

	mediaFile, err := NewMediaFile(c.SamplesPath() + "/beach_wood.jpg")
	if err != nil {
		t.Fatal(err)
	}
	assert.Equal(t, c.SamplesPath()+"/beach_wood", mediaFile.CanonicalNameFromFileWithDirectory())
}

func TestMediaFile_EditedFilename(t *testing.T) {
	c := config.TestConfig()
	t.Run("ImgNum4120Jpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/IMG_4120.JPG")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, c.SamplesPath()+"/IMG_E4120.JPG", mediaFile.EditedName())
	})
	t.Run("FernGreenJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/fern_green.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "", mediaFile.EditedName())
	})
}

func TestMediaFile_SetFilename(t *testing.T) {
	c := config.TestConfig()

	mediaFile, err := NewMediaFile(c.SamplesPath() + "/turtle_brown_blue.jpg")
	if err != nil {
		t.Fatal(err)
	}
	mediaFile.SetFileName("newFilename")
	assert.Equal(t, "newFilename", mediaFile.fileName)
	mediaFile.SetFileName("turtle_brown_blue")
	assert.Equal(t, "turtle_brown_blue", mediaFile.fileName)
}

func TestMediaFile_RootRelName(t *testing.T) {
	c := config.TestConfig()

	mediaFile, err := NewMediaFile(c.SamplesPath() + "/tree_white.jpg")

	if err != nil {
		t.Fatal(err)
	}

	t.Run("SamplesPath", func(t *testing.T) {
		filename := mediaFile.RootRelName()
		assert.Equal(t, "tree_white.jpg", filename)
	})
}

func TestMediaFile_RootRelPath(t *testing.T) {
	c := config.TestConfig()

	mediaFile, err := NewMediaFile(c.SamplesPath() + "/tree_white.jpg")
	mediaFile.fileRoot = entity.RootImport

	if err != nil {
		t.Fatal(err)
	}

	t.Run("SamplesPath", func(t *testing.T) {
		path := mediaFile.RootRelPath()
		assert.Equal(t, c.SamplesPath(), path)
	})
}

func TestMediaFile_Root(t *testing.T) {
	c := config.TestConfig()

	t.Run("Originals", func(t *testing.T) {
		m := &MediaFile{fileName: filepath.Join(c.OriginalsPath(), "2024", "test.jpg")}
		assert.Equal(t, entity.RootOriginals, m.Root())
	})
	t.Run("SiblingPrefix", func(t *testing.T) {
		m := &MediaFile{fileName: c.OriginalsPath() + "2/2024/test.jpg"}
		assert.Equal(t, entity.RootUnknown, m.Root())
	})
	t.Run("SiblingSidecarPath", func(t *testing.T) {
		// A sidecar folder named like the originals folder plus a suffix is not part of it.
		prev := c.Options().SidecarPath
		c.Options().SidecarPath = c.OriginalsPath() + "-sidecar"
		t.Cleanup(func() { c.Options().SidecarPath = prev })
		m := &MediaFile{fileName: filepath.Join(c.OriginalsPath()+"-sidecar", "2024", "test.heic.jpg")}
		assert.Equal(t, entity.RootSidecar, m.Root())
		assert.Equal(t, entity.RootSidecar, Root(m.FileName()))
	})
	t.Run("MediaCache", func(t *testing.T) {
		m := &MediaFile{fileName: filepath.Join(c.MediaCachePath(), "a", "b", "c", "abc.mp4")}
		assert.Equal(t, entity.RootMedia, m.Root())
		assert.Equal(t, c.MediaCachePath(), m.RootPath())
		assert.Equal(t, "a/b/c/abc.mp4", m.RootRelName())
	})
	t.Run("RelPathSiblingPrefix", func(t *testing.T) {
		m := &MediaFile{fileName: c.OriginalsPath() + "2/2024/test.jpg"}
		assert.Equal(t, filepath.Dir(m.FileName()), m.RelPath(c.OriginalsPath()))
		m = &MediaFile{fileName: filepath.Join(c.OriginalsPath(), "2024", "test.jpg")}
		assert.Equal(t, "2024", m.RelPath(c.OriginalsPath()))
	})
}

func TestMediaFile_InMedia(t *testing.T) {
	c := Config()

	t.Run("MediaCache", func(t *testing.T) {
		m := &MediaFile{fileName: filepath.Join(c.MediaCachePath(), "a", "b", "c", "abc.mp4")}
		assert.True(t, m.InMedia())
		assert.False(t, m.InOriginals())
		assert.False(t, m.InSidecar())
	})
	t.Run("Originals", func(t *testing.T) {
		m := &MediaFile{fileName: filepath.Join(c.OriginalsPath(), "2024", "test.jpg")}
		assert.False(t, m.InMedia())
	})
	t.Run("Sidecar", func(t *testing.T) {
		m := &MediaFile{fileName: filepath.Join(c.SidecarPath(), "2024", "test.jpg.json")}
		assert.False(t, m.InMedia())
	})
	t.Run("Unknown", func(t *testing.T) {
		m := &MediaFile{fileName: filepath.Join(t.TempDir(), "abc.mp4")}
		assert.False(t, m.InMedia())
	})
	t.Run("StorageInOriginals", func(t *testing.T) {
		// Without a storage path, the cache and the sidecar folder lie in the originals folder.
		storage := config.NewMinimalTestConfig(t.TempDir())
		storage.Options().OriginalsPath = t.TempDir()
		storagePath := filepath.Join(storage.OriginalsPath(), fs.PPHiddenPathname, fs.StorageDir)
		storage.Options().SidecarPath = filepath.Join(storagePath, fs.SidecarDir)
		storage.Options().CachePath = filepath.Join(storagePath, fs.CacheDir)
		usePackageConfig(t, storage)

		cached := &MediaFile{fileName: filepath.Join(storage.MediaCachePath(), "a", "b", "c", "abc.mp4")}
		assert.True(t, cached.InMedia())
		assert.False(t, cached.InOriginals())
		assert.Equal(t, entity.RootMedia, Root(cached.FileName()))
		sidecar := &MediaFile{fileName: filepath.Join(storage.SidecarPath(), "2024", "test.jpg.json")}
		assert.False(t, sidecar.InMedia())
		assert.Equal(t, entity.RootOriginals, sidecar.Root())
		assert.Equal(t, entity.RootOriginals, Root(sidecar.FileName()))
		original := &MediaFile{fileName: filepath.Join(storage.OriginalsPath(), "2024", "test.jpg")}
		assert.Equal(t, entity.RootOriginals, original.Root())
		thumb := &MediaFile{fileName: filepath.Join(storage.ThumbCachePath(), "a", "b", "c", "abc_tile_224.jpg")}
		assert.False(t, thumb.InMedia())
	})
}

func TestMediaFile_RootPath(t *testing.T) {
	c := config.TestConfig()

	mediaFile, err := NewMediaFile(c.SamplesPath() + "/tree_white.jpg")

	if err != nil {
		t.Fatal(err)
	}

	mediaFile.fileRoot = entity.RootImport
	t.Run("SamplesPath", func(t *testing.T) {
		path := mediaFile.RootPath()
		assert.Contains(t, path, "import")
	})
}

func TestMediaFile_RelName(t *testing.T) {
	c := config.TestConfig()

	mediaFile, err := NewMediaFile(c.SamplesPath() + "/tree_white.jpg")

	if err != nil {
		t.Fatal(err)
	}

	t.Run("DirectoryWithEndSlash", func(t *testing.T) {
		filename := mediaFile.RelName(c.AssetsPath())
		assert.Equal(t, "samples/tree_white.jpg", filename)
	})
	t.Run("DirectoryWithoutEndSlash", func(t *testing.T) {
		filename := mediaFile.RelName(c.AssetsPath())
		assert.Equal(t, "samples/tree_white.jpg", filename)
	})
	t.Run("DirectoryNotPartOfFilename", func(t *testing.T) {
		filename := mediaFile.RelName("xxx/")
		assert.Equal(t, c.SamplesPath()+"/tree_white.jpg", filename)
	})
	t.Run("DirectoryEqualsExamplePath", func(t *testing.T) {
		filename := mediaFile.RelName(c.SamplesPath())
		assert.Equal(t, "tree_white.jpg", filename)
	})
}

func TestMediaFile_RelativePath(t *testing.T) {
	c := config.TestConfig()

	mediaFile, err := NewMediaFile(c.SamplesPath() + "/tree_white.jpg")

	if err != nil {
		t.Fatal(err)
	}

	t.Run("DirectoryWithEndSlash", func(t *testing.T) {
		path := mediaFile.RelPath(c.AssetsPath() + "/")
		assert.Equal(t, "samples", path)
	})
	t.Run("DirectoryWithoutEndSlash", func(t *testing.T) {
		path := mediaFile.RelPath(c.AssetsPath())
		assert.Equal(t, "samples", path)
	})
	t.Run("DirectoryEqualsFilepath", func(t *testing.T) {
		path := mediaFile.RelPath(c.SamplesPath())
		assert.Equal(t, "", path)
	})
	t.Run("DirectoryDoesNotMatchFilepath", func(t *testing.T) {
		path := mediaFile.RelPath("xxx")
		assert.Equal(t, c.SamplesPath(), path)
	})

	mediaFile, err = NewMediaFile(c.SamplesPath() + "/.photoprism/example.jpg")

	if err != nil {
		t.Fatal(err)
	}

	t.Run("Hidden", func(t *testing.T) {
		path := mediaFile.RelPath(c.SamplesPath())
		assert.Equal(t, "", path)
	})
	t.Run("HiddenEmpty", func(t *testing.T) {
		path := mediaFile.RelPath("")
		assert.Equal(t, c.SamplesPath(), path)
	})
	t.Run("HiddenRoot", func(t *testing.T) {
		path := mediaFile.RelPath(filepath.Join(c.SamplesPath(), fs.PPHiddenPathname))
		assert.Equal(t, "", path)
	})
}

func TestMediaFile_RelativeBasename(t *testing.T) {
	c := config.TestConfig()

	mediaFile, err := NewMediaFile(c.SamplesPath() + "/tree_white.jpg")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("DirectoryWithEndSlash", func(t *testing.T) {
		basename := mediaFile.RelPrefix(c.AssetsPath()+"/", true)
		assert.Equal(t, "samples/tree_white", basename)
	})
	t.Run("DirectoryWithoutEndSlash", func(t *testing.T) {
		basename := mediaFile.RelPrefix(c.AssetsPath(), true)
		assert.Equal(t, "samples/tree_white", basename)
	})
	t.Run("DirectoryEqualsExamplePath", func(t *testing.T) {
		basename := mediaFile.RelPrefix(c.SamplesPath(), true)
		assert.Equal(t, "tree_white", basename)
	})

}

func TestMediaFile_Directory(t *testing.T) {
	c := config.TestConfig()
	t.Run("LimesJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/limes.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, c.SamplesPath(), mediaFile.Dir())
	})
}

func TestMediaFile_AbsPrefix(t *testing.T) {
	c := config.TestConfig()
	t.Run("LimesJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/limes.jpg")
		if err != nil {
			t.Fatal(err)
		}

		expected := c.SamplesPath() + "/limes"
		assert.Equal(t, expected, mediaFile.AbsPrefix(true))
	})
	t.Run("ImgNum4120CopyJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/IMG_4120 copy.JPG")
		if err != nil {
			t.Fatal(err)
		}

		expected := c.SamplesPath() + "/IMG_4120"
		assert.Equal(t, expected, mediaFile.AbsPrefix(true))
	})
	t.Run("ImgNum4120OneJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/IMG_4120 (1).JPG")
		if err != nil {
			t.Fatal(err)
		}

		expected := c.SamplesPath() + "/IMG_4120"
		assert.Equal(t, expected, mediaFile.AbsPrefix(true))
	})
}

func TestMediaFile_BasePrefix(t *testing.T) {
	c := config.TestConfig()
	t.Run("LimesJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/limes.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "limes", mediaFile.BasePrefix(true))
	})
	t.Run("ImgNum4120CopyJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/IMG_4120 copy.JPG")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "IMG_4120", mediaFile.BasePrefix(true))
	})
	t.Run("ImgNum4120OneJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/IMG_4120 (1).JPG")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "IMG_4120", mediaFile.BasePrefix(true))
	})
}

func TestMediaFile_MimeType(t *testing.T) {
	c := config.TestConfig()
	t.Run("ElephantsJpg", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "image/jpeg", f.MimeType())
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/canon_eos_6d.dng")
		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "image/dng", f.MimeType())
		assert.True(t, f.IsDng())
		assert.True(t, f.IsRaw())
	})
	t.Run("IphoneSevenXmp", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/iphone_7.xmp")

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, fs.SameType(header.ContentTypeText, f.BaseType()))
		assert.Equal(t, "text/plain", f.BaseType())
		assert.Equal(t, "text/plain; charset=utf-8", f.MimeType())
		assert.True(t, f.HasMimeType("text/plain"))
	})
	t.Run("IphoneSevenJson", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/iphone_7.json")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, fs.SameType(header.ContentTypeJson, f.MimeType()))
	})
	t.Run("FoxProfile0EightBpcYuv420Avif", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/fox.profile0.8bpc.yuv420.avif")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, fs.SameType(header.ContentTypeAvif, f.MimeType()))
		assert.True(t, f.IsAvif())
	})
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, fs.SameType(header.ContentTypeHeic, f.MimeType()))
		assert.True(t, f.IsHeic())
		assert.False(t, f.IsMov())
		assert.False(t, f.IsVideo())
	})
	t.Run("ImgNum4120Aae", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/IMG_4120.AAE")
		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, fs.SameType(header.ContentTypeXml, f.BaseType()))
		assert.Equal(t, "text/xml", f.BaseType())
		assert.True(t, strings.EqualFold("text/xml; charset=utf-8", f.MimeType()))
		assert.True(t, f.HasMimeType("text/xml"))
		assert.False(t, f.IsMov())
	})
	t.Run("EarthMov", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "earth.mov")); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, "video/quicktime", f.MimeType())
			assert.False(t, f.IsHeic())
			assert.True(t, f.IsMov())
			assert.True(t, f.IsVideo())
		}
	})
	t.Run("BlueGoVideoMp4", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "blue-go-video.mp4")); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, "video/mp4", f.MimeType())
			assert.False(t, f.IsHeic())
			assert.False(t, f.IsMov())
			assert.True(t, f.IsVideo())
		}
	})
	t.Run("BearM2ts", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "bear.m2ts")); err != nil {
			t.Fatal(err)
		} else {
			assert.True(t, f.IsM2TS())
			assert.Equal(t, fs.VideoM2TS, f.FileType())
			assert.Equal(t, header.ContentTypeM2TS, f.MimeType())
			assert.Equal(t, header.ContentTypeM2TS, f.ContentType())
		}
	})
	t.Run("M2tsMp4", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "m2ts.mp4")); err != nil {
			t.Fatal(err)
		} else {
			assert.False(t, f.IsM2TS())
			assert.Equal(t, fs.VideoMp4, f.FileType())
			assert.Equal(t, header.ContentTypeMp4, f.MimeType())
			assert.Equal(t, header.ContentTypeMp4, f.ContentType())
		}
	})
	t.Run("EarthAvi", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "earth.avi")); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, "video/x-msvideo", f.MimeType())
		}
	})
	t.Run("AgplSvg", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/agpl.svg"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, "image/svg+xml", f.MimeType())
		}
	})
	t.Run("FaviconIco", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/favicon.ico"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, "image/x-icon", f.MimeType())
		}
	})
	t.Run("PhotoshopStandardSmallPsd", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(testSamplesPath, "photoshop-standard-small.psd")); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, header.ContentTypePsd, f.MimeType())
			assert.True(t, f.IsPsd())
		}
	})
}

func TestMediaFile_Exists(t *testing.T) {
	c := config.TestConfig()

	exists, err := NewMediaFile(c.SamplesPath() + "/cat_black.jpg")

	if err != nil {
		t.Fatal(err)
	}

	assert.NotNil(t, exists)
	assert.True(t, exists.Exists())
	assert.True(t, exists.Ok())
	assert.False(t, exists.Empty())

	missing, err := NewMediaFile(c.SamplesPath() + "/xxz.jpg")

	assert.NotNil(t, missing)
	assert.Error(t, err)
	assert.Equal(t, int64(-1), missing.FileSize())
	assert.False(t, missing.Ok())
	assert.True(t, missing.Empty())
}

func TestMediaFile_SetModTime(t *testing.T) {
	c := config.TestConfig()

	f1, err := NewMediaFile(c.SamplesPath() + "/cat_black.jpg")

	if err != nil {
		t.Fatal(err)
	}

	modTime := f1.ModTime()
	chTime := time.Unix(631152061, 0).UTC()

	assert.True(t, modTime.After(time.Unix(946684861, 0)))

	f1.SetModTime(chTime)

	assert.False(t, f1.ModTime().After(time.Unix(946684861, 0)))

	f2, err2 := NewMediaFile(c.SamplesPath() + "/cat_black.jpg")

	if err2 != nil {
		t.Fatal(err2)
	}

	assert.False(t, f2.ModTime().After(time.Unix(946684861, 0)))

	f1.SetModTime(modTime)

	assert.True(t, f1.ModTime().After(time.Unix(946684861, 0)))
	assert.Equal(t, modTime, f1.ModTime())
	assert.Equal(t, chTime, f2.ModTime())
}

func TestMediaFile_Move(t *testing.T) {
	c := config.TestConfig()
	t.Run("Success", func(t *testing.T) {
		tmpPath := c.CachePath() + "/_tmp/TestMediaFile_Move"
		origName := tmpPath + "/original.jpg"
		destName := tmpPath + "/destination.jpg"

		if err := fs.MkdirAll(tmpPath); err != nil {
			t.Fatal(err)
		}

		defer os.RemoveAll(tmpPath)

		f, err := NewMediaFile(c.SamplesPath() + "/table_white.jpg")

		if err != nil {
			t.Fatal(err)
		}

		if copyErr := f.Copy(origName, false); copyErr != nil {
			t.Fatal(copyErr)
		}

		assert.True(t, fs.FileExists(origName))

		m, err := NewMediaFile(origName)
		if err != nil {
			t.Fatal(err)
		}

		if moveErr := m.Move(destName, false); moveErr != nil {
			t.Error(moveErr)
		}

		assert.True(t, fs.FileExists(destName))
		assert.Equal(t, destName, m.FileName())
	})
}

func TestMediaFile_Copy(t *testing.T) {
	c := config.TestConfig()
	t.Run("Success", func(t *testing.T) {
		tmpPath := c.CachePath() + "/_tmp/TestMediaFile_Copy"

		if err := fs.MkdirAll(tmpPath); err != nil {
			t.Fatal(err)
		}

		defer os.RemoveAll(tmpPath)

		mediaFile, err := NewMediaFile(c.SamplesPath() + "/table_white.jpg")

		if err != nil {
			t.Fatal(err)
		}

		if copyErr := mediaFile.Copy(tmpPath+"table_whitecopy.jpg", false); copyErr != nil {
			t.Fatal(copyErr)
		}

		assert.True(t, fs.FileExists(tmpPath+"table_whitecopy.jpg"))
	})
}

func TestMediaFile_Extension(t *testing.T) {
	c := config.TestConfig()
	t.Run("IphoneSevenJson", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.json")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, ".json", mediaFile.Extension())
	})
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, ".heic", mediaFile.Extension())
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/canon_eos_6d.dng")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, ".dng", mediaFile.Extension())
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, fs.ExtJpeg, mediaFile.Extension())
	})
}

func TestMediaFile_IsJpeg(t *testing.T) {
	c := config.TestConfig()
	t.Run("IphoneSevenJson", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.json")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsJpeg())
	})
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsJpeg())
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/canon_eos_6d.dng")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsJpeg())
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.IsJpeg())
	})
}

func TestMediaFile_HasType(t *testing.T) {
	c := config.TestConfig()
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.HasFileType("jpg"))
	})
	t.Run("FoxProfile0EightBpcYuv420Avif", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/fox.profile0.8bpc.yuv420.avif")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.HasFileType("avif"))
	})
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.HasFileType("heic"))
	})
	t.Run("IphoneSevenXmp", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.xmp")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.HasFileType("xmp"))
	})
}

func TestMediaFile_IsInsp(t *testing.T) {
	t.Run("Insp", func(t *testing.T) {
		f, err := NewMediaFile("testdata/insta360.insp")
		assert.NoError(t, err)
		assert.True(t, f.IsInsp())
		assert.False(t, f.IsInsv())
		assert.True(t, f.IsImage())
	})
	t.Run("Jpeg", func(t *testing.T) {
		f, err := NewMediaFile("testdata/flash.jpg")
		assert.NoError(t, err)
		assert.False(t, f.IsInsp())
	})
}

func TestMediaFile_IsInsv(t *testing.T) {
	t.Run("Insv", func(t *testing.T) {
		f, err := NewMediaFile("testdata/insta360.insv")
		assert.NoError(t, err)
		assert.True(t, f.IsInsv())
		assert.False(t, f.IsInsp())
		assert.True(t, f.IsVideo())
	})
}

func TestMediaFile_IsInsta360(t *testing.T) {
	t.Run("Insp", func(t *testing.T) {
		f, err := NewMediaFile("testdata/insta360.insp")
		assert.NoError(t, err)
		assert.True(t, f.IsInsta360())
	})
	t.Run("Insv", func(t *testing.T) {
		f, err := NewMediaFile("testdata/insta360.insv")
		assert.NoError(t, err)
		assert.True(t, f.IsInsta360())
	})
	t.Run("Jpeg", func(t *testing.T) {
		f, err := NewMediaFile("testdata/flash.jpg")
		assert.NoError(t, err)
		assert.False(t, f.IsInsta360())
	})
}

// TestMediaFile_Insta360CameraModel verifies EXIF and video-trailer model resolution.
func TestMediaFile_Insta360CameraModel(t *testing.T) {
	t.Run("OneRSImageMetadata", func(t *testing.T) {
		f, err := NewMediaFile(oneRSInspFixture(t, t.TempDir(), "camera.insp"))
		assert.NoError(t, err)
		assert.Equal(t, "Insta360 OneRS", f.Insta360CameraModel())
	})
	t.Run("OneRSVideoTrailer", func(t *testing.T) {
		f, err := NewMediaFile(oneRSInsvFixture(t, t.TempDir(), "camera.insv"))
		assert.NoError(t, err)
		assert.Equal(t, "Insta360 OneRS", f.Insta360CameraModel())
	})
	t.Run("UnknownVideo", func(t *testing.T) {
		f, err := NewMediaFile("testdata/insta360.insv")
		assert.NoError(t, err)
		assert.Empty(t, f.Insta360CameraModel())
	})
	t.Run("NonInsta360", func(t *testing.T) {
		f, err := NewMediaFile("testdata/flash.jpg")
		assert.NoError(t, err)
		assert.Empty(t, f.Insta360CameraModel())
	})
}

func TestMediaFile_DualFisheye(t *testing.T) {
	t.Run("Insp", func(t *testing.T) {
		f, err := NewMediaFile("testdata/insta360.insp")
		assert.NoError(t, err)
		assert.True(t, f.DualFisheye())
	})
	t.Run("Insv", func(t *testing.T) {
		f, err := NewMediaFile("testdata/insta360.insv")
		assert.NoError(t, err)
		assert.True(t, f.DualFisheye())
	})
	t.Run("Jpeg", func(t *testing.T) {
		f, err := NewMediaFile("testdata/flash.jpg")
		assert.NoError(t, err)
		assert.False(t, f.DualFisheye())
	})
}

func TestMediaFile_DualFisheyeLayout(t *testing.T) {
	t.Run("KnownTwoToOne", func(t *testing.T) {
		// insta360.insp is 1024x512; copied to a .jpg it is decoded natively so the aspect is known.
		dir := t.TempDir()
		f, err := NewMediaFile(copyFixture(t, dir, "wide.jpg", "testdata/insta360.insp"))
		assert.NoError(t, err)
		assert.True(t, f.DualFisheyeLayout())
	})
	t.Run("KnownSquare", func(t *testing.T) {
		f, err := NewMediaFile("testdata/flash.jpg") // 500x500 native → known, not 2:1.
		assert.NoError(t, err)
		assert.False(t, f.DualFisheyeLayout())
	})
	t.Run("UnknownProceeds", func(t *testing.T) {
		f, err := NewMediaFile("testdata/insta360.insp") // no metadata → unknown aspect → proceed.
		assert.NoError(t, err)
		assert.True(t, f.DualFisheyeLayout())
	})
}

func TestMediaFile_StackedDualFisheyeLayout(t *testing.T) {
	f, err := NewMediaFile("testdata/flash.jpg")
	assert.NoError(t, err)

	f.width = 3264
	f.height = 6528
	assert.True(t, f.StackedDualFisheyeLayout())

	f.width = 6528
	f.height = 3264
	assert.False(t, f.StackedDualFisheyeLayout())

	f.width = 3264
	f.height = 3264
	assert.False(t, f.StackedDualFisheyeLayout())
}

func TestMediaFile_FisheyeDng(t *testing.T) {
	dir := t.TempDir()
	t.Run("Insta360Dng", func(t *testing.T) {
		f, err := NewMediaFile(dngFixture(t, dir, "insta360.dng", true))
		assert.NoError(t, err)
		assert.True(t, f.FisheyeDng())
		assert.Equal(t, projection.Fisheye, f.FisheyeDngProjection())

		f.width = 3264
		f.height = 6528
		assert.Equal(t, projection.DualFisheye, f.FisheyeDngProjection())
	})
	t.Run("OrdinaryDng", func(t *testing.T) {
		f, err := NewMediaFile(dngFixture(t, dir, "canon.dng", false))
		assert.NoError(t, err)
		assert.False(t, f.FisheyeDng())
		assert.Equal(t, projection.Unknown, f.FisheyeDngProjection())
	})
	t.Run("Model360NotFisheye", func(t *testing.T) {
		// A non-360 camera whose model merely contains "360" must not be treated as fisheye.
		cnf := config.TestConfig()
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool is required to build the model fixture")
		}
		dst := copyFixture(t, dir, "sx360.dng", filepath.Join(cnf.SamplesPath(), "canon_eos_6d.dng"))
		// #nosec G204 -- arguments are the configured ExifTool binary and a temp file path.
		if err := exec.Command(cnf.ExifToolBin(), "-q", "-overwrite_original", "-Model=PowerShot SX360", dst).Run(); err != nil {
			t.Fatal(err)
		}
		f, err := NewMediaFile(dst)
		assert.NoError(t, err)
		assert.False(t, f.FisheyeDng())
	})
	t.Run("NotDng", func(t *testing.T) {
		f, err := NewMediaFile("testdata/flash.jpg")
		assert.NoError(t, err)
		assert.False(t, f.FisheyeDng())
	})
}

// copyFixture copies srcName into dir/name and returns the new path, so tests can assemble fixtures
// without committing extra binaries.
func copyFixture(t *testing.T, dir, name, srcName string) string {
	t.Helper()
	src, err := NewMediaFile(srcName)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, name)
	if err = src.Copy(dst, false); err != nil {
		t.Fatal(err)
	}
	return dst
}

// oneRSInsvFixture appends a valid OneRS camera-model field to a copied INSV fixture.
func oneRSInsvFixture(t *testing.T, dir, name string) string {
	t.Helper()

	payload, err := os.ReadFile("testdata/insta360.insv")

	if err != nil {
		t.Fatal(err)
	}

	payload = append(payload, append([]byte{0x12, 0x0e}, []byte("Insta360 OneRS")...)...)
	dst := filepath.Join(dir, name)

	// #nosec G703 -- dir and name are controlled by this test helper.
	if err = os.WriteFile(dst, payload, fs.ModeFile); err != nil {
		t.Fatal(err)
	}

	return dst
}

// oneRSInspFixture appends a valid OneRS camera-model field to a copied INSP fixture.
func oneRSInspFixture(t *testing.T, dir, name string) string {
	t.Helper()

	payload, err := os.ReadFile("testdata/insta360.insp")

	if err != nil {
		t.Fatal(err)
	}

	payload = append(payload, []byte("\x00Arashi Vision\x00Insta360 OneRS\x00")...)
	dst := filepath.Join(dir, name)

	// #nosec G703 -- dir and name are controlled by this test helper.
	if err = os.WriteFile(dst, payload, fs.ModeFile); err != nil {
		t.Fatal(err)
	}

	return dst
}

// dngFixture builds a DNG fixture in dir by copying the repo's sample DNG. When insta360 is true it
// rewrites the maker metadata via ExifTool so FisheyeDng() detects it (skipping if ExifTool is
// unavailable). This avoids committing duplicate 400 KB DNG binaries just for tests.
func dngFixture(t *testing.T, dir, name string, insta360 bool) string {
	t.Helper()
	cnf := config.TestConfig()
	dst := copyFixture(t, dir, name, filepath.Join(cnf.SamplesPath(), "canon_eos_6d.dng"))

	if insta360 {
		if !cnf.ExifToolEnabled() {
			t.Skip("ExifTool is required to build a fisheye DNG fixture")
		}
		// #nosec G204 -- arguments are the configured ExifTool binary and a temp file path.
		if err := exec.Command(cnf.ExifToolBin(), "-q", "-overwrite_original", "-Make=Insta360", "-Model=Insta360 X4", dst).Run(); err != nil {
			t.Fatal(err)
		}
	}

	return dst
}

func TestMediaFile_IsHeic(t *testing.T) {
	c := config.TestConfig()
	t.Run("IphoneSevenJson", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.json")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsHeic())
	})
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.IsHeic())
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/canon_eos_6d.dng")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsHeic())
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsHeic())
	})
}

func TestMediaFile_IsRaw(t *testing.T) {
	c := config.TestConfig()
	t.Run("IphoneSevenJson", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.json")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsRaw())
	})
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsRaw())
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/canon_eos_6d.dng")
		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, mediaFile.IsRaw())
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsRaw())
	})
}

func TestMediaFile_IsPng(t *testing.T) {
	c := config.TestConfig()
	t.Run("IphoneSevenJson", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.json")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsPng())
	})
	t.Run("TweethogPng", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/tweethog.png")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, fs.ImagePng, mediaFile.FileType())
		assert.Equal(t, "image/png", mediaFile.MimeType())
		assert.True(t, mediaFile.IsPng())
	})
	t.Run("AnimatedPng", func(t *testing.T) {
		mediaFile, err := NewMediaFile("testdata/animated.png")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, fs.ImagePng, mediaFile.FileType())
		assert.Equal(t, header.ContentTypeAPng, mediaFile.MimeType())
		assert.True(t, mediaFile.IsPng())
	})
	t.Run("AnimatedPngExt", func(t *testing.T) {
		mediaFile, err := NewMediaFile("testdata/animated.apng")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, fs.ImagePng, mediaFile.FileType())
		assert.Equal(t, header.ContentTypeAPng, mediaFile.MimeType())
		assert.True(t, mediaFile.IsPng())
	})
}

func TestMediaFile_IsTiff(t *testing.T) {
	c := config.TestConfig()
	t.Run("IphoneSevenJson", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.json")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, fs.SidecarJson, mediaFile.FileType())
		assert.Equal(t, header.ContentTypeJson, mediaFile.MimeType())
		assert.False(t, mediaFile.IsTiff())
	})
	t.Run("PurpleTiff", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/purple.tiff")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, fs.ImageTiff, mediaFile.FileType())
		assert.Equal(t, "image/tiff", mediaFile.MimeType())
		assert.True(t, mediaFile.IsTiff())
	})
	t.Run("ExampleTiff", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/example.tif")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, fs.ImageTiff, mediaFile.FileType())
		assert.Equal(t, "image/tiff", mediaFile.MimeType())
		assert.True(t, mediaFile.IsTiff())
	})
}

func TestMediaFile_IsPsd(t *testing.T) {
	t.Run("PhotoshopStandardSmallPsd", func(t *testing.T) {
		mediaFile, err := NewMediaFile(filepath.Join(testSamplesPath, "photoshop-standard-small.psd"))
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, fs.ImagePsd, mediaFile.FileType())
		assert.Equal(t, header.ContentTypePsd, mediaFile.MimeType())
		assert.True(t, mediaFile.IsPsd())
		assert.True(t, mediaFile.ExifSupported())
		assert.False(t, mediaFile.IsImageOther())
	})
}

func TestMediaFile_IsImageOther(t *testing.T) {
	c := config.TestConfig()
	t.Run("IphoneSevenJson", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.json")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsImageOther())
	})
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.IsImageOther())
		assert.True(t, mediaFile.IsImageNative())
	})
	t.Run("FoxProfileAvif", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/fox.profile0.8bpc.yuv420.avif")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.IsImageOther())
		assert.True(t, mediaFile.IsImageNative())
	})
	t.Run("PurpleTiff", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/purple.tiff")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.IsImageOther())
	})
	t.Run("PhotoshopStandardSmallPsd", func(t *testing.T) {
		mediaFile, err := NewMediaFile(filepath.Join(testSamplesPath, "photoshop-standard-small.psd"))
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.IsPsd())
		assert.False(t, mediaFile.IsImageOther())
		assert.False(t, mediaFile.IsImageNative())
	})
	t.Run("TweethogPng", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/tweethog.png")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsJpeg())
		assert.False(t, mediaFile.IsGif())
		assert.True(t, mediaFile.IsPng())
		assert.False(t, mediaFile.IsBmp())
		assert.False(t, mediaFile.IsWebp())
		assert.True(t, mediaFile.IsImage())
		assert.True(t, mediaFile.IsImageNative())
		assert.True(t, mediaFile.IsImageOther())
		assert.False(t, mediaFile.IsVideo())
		assert.True(t, mediaFile.SkipTranscoding())
	})
	t.Run("YellowRoseSmallBmp", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/yellow_rose-small.bmp")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, fs.ImageBmp, mediaFile.FileType())
		assert.Equal(t, "image/bmp", mediaFile.MimeType())
		assert.False(t, mediaFile.IsJpeg())
		assert.False(t, mediaFile.IsGif())
		assert.True(t, mediaFile.IsBmp())
		assert.False(t, mediaFile.IsWebp())
		assert.True(t, mediaFile.IsImage())
		assert.True(t, mediaFile.IsImageNative())
		assert.True(t, mediaFile.IsImageOther())
		assert.False(t, mediaFile.IsVideo())
		assert.True(t, mediaFile.SkipTranscoding())
	})
	t.Run("PreloaderGif", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/preloader.gif")
		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, fs.ImageGif, mediaFile.FileType())
		assert.Equal(t, "image/gif", mediaFile.MimeType())
		assert.False(t, mediaFile.IsJpeg())
		assert.True(t, mediaFile.IsGif())
		assert.False(t, mediaFile.IsBmp())
		assert.False(t, mediaFile.IsWebp())
		assert.True(t, mediaFile.IsImage())
		assert.True(t, mediaFile.IsImageNative())
		assert.True(t, mediaFile.IsImageOther())
		assert.False(t, mediaFile.IsVideo())
		assert.True(t, mediaFile.SkipTranscoding())
	})
	t.Run("NorwayKjetilMoeWebp", func(t *testing.T) {
		mediaFile, err := NewMediaFile("testdata/norway-kjetil-moe.webp")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, fs.ImageWebp, mediaFile.FileType())
		assert.Equal(t, header.ContentTypeWebp, mediaFile.MimeType())
		assert.False(t, mediaFile.IsJpeg())
		assert.False(t, mediaFile.IsGif())
		assert.False(t, mediaFile.IsBmp())
		assert.True(t, mediaFile.IsWebp())
		assert.True(t, mediaFile.IsImage())
		assert.True(t, mediaFile.IsImageNative())
		assert.True(t, mediaFile.IsImageOther())
		assert.False(t, mediaFile.IsVideo())
		assert.True(t, mediaFile.SkipTranscoding())
	})
}

func TestMediaFile_bmpHeaderReadable(t *testing.T) {
	core := []byte{'B', 'M', 0x22, 0, 0, 0, 0, 0, 0, 0, 0x1A, 0, 0, 0, 0x0C, 0, 0, 0, 1, 0, 1, 0, 1, 0, 0x18, 0, 0, 0, 0xFF, 0, 0, 0, 0, 0}

	// newFile writes data to a temporary BMP file.
	newFile := func(t *testing.T, data []byte) *MediaFile {
		t.Helper()
		fileName := filepath.Join(t.TempDir(), "image.bmp")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))
		f, err := NewMediaFile(fileName)
		require.NoError(t, err)
		return f
	}

	t.Run("CoreHeader", func(t *testing.T) {
		assert.True(t, newFile(t, core).bmpHeaderReadable())
	})
	t.Run("OtherSignature", func(t *testing.T) {
		assert.False(t, newFile(t, append([]byte("CI"), core[2:]...)).bmpHeaderReadable())
	})
	t.Run("Truncated", func(t *testing.T) {
		assert.False(t, newFile(t, core[:16]).bmpHeaderReadable())
	})
	t.Run("Missing", func(t *testing.T) {
		f := newFile(t, core)
		require.NoError(t, os.Remove(f.FileName()))
		assert.False(t, f.bmpHeaderReadable())
	})
}

func TestMediaFile_CheckType(t *testing.T) {
	c := config.TestConfig()
	t.Run("JPEG", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/flash.jpg"); err != nil {
			t.Fatal(err)
		} else {
			assert.NoError(t, f.CheckType())
		}
	})
	t.Run("GIF", func(t *testing.T) {
		f, err := NewMediaFile("testdata/2018-04-12 19_24_49.gif")
		require.NoError(t, err)
		assert.NoError(t, f.CheckType())
	})
	t.Run("PNG", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/orientation.png"); err != nil {
			t.Fatal(err)
		} else {
			assert.NoError(t, f.CheckType())
		}
	})
	t.Run("AnimatedPNG", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/animated.png"); err != nil {
			t.Fatal(err)
		} else {
			assert.NoError(t, f.CheckType())
		}
	})
	t.Run("AnimatedPNGExt", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/animated.apng"); err != nil {
			t.Fatal(err)
		} else {
			assert.NoError(t, f.CheckType())
		}
	})
	t.Run("PSD", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(testSamplesPath, "photoshop-standard-small.psd")); err != nil {
			t.Fatal(err)
		} else {
			assert.NoError(t, f.CheckType())
		}
	})
	t.Run("WebP", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/windows95.webp"); err != nil {
			t.Fatal(err)
		} else {
			assert.NoError(t, f.CheckType())
		}
	})
	t.Run("HEIC", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "iphone_7.heic")); err != nil {
			t.Fatal(err)
		} else {
			assert.NoError(t, f.CheckType())
		}
	})
	t.Run("DNG", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "canon_eos_6d.dng")); err != nil {
			t.Fatal(err)
		} else {
			assert.NoError(t, f.CheckType())
		}
	})
	t.Run("MP4", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "christmas.mp4")); err != nil {
			t.Fatal(err)
		} else {
			assert.NoError(t, f.CheckType())
		}
	})
	t.Run("SVG", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/agpl.svg"); err != nil {
			t.Fatal(err)
		} else {
			assert.NoError(t, f.CheckType())
		}
	})
	t.Run("JSON", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "iphone_7.json")); err != nil {
			t.Fatal(err)
		} else {
			assert.NoError(t, f.CheckType())
		}
	})
	t.Run("Zip", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "example.zip")); err != nil {
			t.Fatal(err)
		} else {
			assert.NoError(t, f.CheckType())
		}
	})
	t.Run("Invalid", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/wrong.heic"); err != nil {
			t.Fatal(err)
		} else {
			result := f.CheckType()
			t.Log(result)
			assert.Error(t, result)
		}
	})
	t.Run("ContentTypes", func(t *testing.T) {
		jpegData, err := os.ReadFile("testdata/flash.jpg")
		require.NoError(t, err)
		pngData, err := os.ReadFile("testdata/orientation.png")
		require.NoError(t, err)

		// copyAs writes data to a temporary file with the given name.
		copyAs := func(t *testing.T, name string, data []byte) *MediaFile {
			t.Helper()
			fileName := filepath.Join(t.TempDir(), name)
			require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile)) //nolint:gosec // G703: test-owned path
			f, newErr := NewMediaFile(fileName)
			require.NoError(t, newErr)
			return f
		}

		// sample returns a media file from the samples path.
		sample := func(t *testing.T, name string) *MediaFile {
			t.Helper()
			f, newErr := NewMediaFile(filepath.Join(c.SamplesPath(), name))
			require.NoError(t, newErr)
			return f
		}

		t.Run("Bmp", func(t *testing.T) {
			assert.NoError(t, sample(t, "example.bmp").CheckType())
			assert.Error(t, copyAs(t, "image.bmp", jpegData).CheckType())
			// A bitmap with a 12-byte core header is not identified and is accepted.
			core := []byte{'B', 'M', 0x22, 0, 0, 0, 0, 0, 0, 0, 0x1A, 0, 0, 0, 0x0C, 0, 0, 0, 1, 0, 1, 0, 1, 0, 0x18, 0, 0, 0, 0xFF, 0, 0, 0, 0, 0}
			assert.NoError(t, copyAs(t, "core.bmp", core).CheckType())
			// Other signatures, which ImageMagick also decodes as bitmaps, are refused.
			for _, sig := range []string{"bm", "Bm", "BA", "CI"} {
				other := append([]byte(sig), core[2:]...)
				assert.Error(t, copyAs(t, "other.bmp", other).CheckType(), sig)
			}
		})
		t.Run("SvgUnderOtherExtensions", func(t *testing.T) {
			svgData := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>`)
			assert.NoError(t, copyAs(t, "image.svg", svgData).CheckType())
			assert.Error(t, copyAs(t, "image.cin", svgData).CheckType())
			assert.Error(t, copyAs(t, "image.avif", svgData).CheckType())
			assert.Error(t, copyAs(t, "image.nef", svgData).CheckType())
		})
		t.Run("WebP", func(t *testing.T) {
			assert.Error(t, copyAs(t, "image.webp", pngData).CheckType())
			assert.Error(t, copyAs(t, "image.webp", jpegData).CheckType())
		})
		t.Run("JpegXL", func(t *testing.T) {
			assert.NoError(t, sample(t, "dice.jxl").CheckType())
			assert.Error(t, copyAs(t, "image.jxl", jpegData).CheckType())
			assert.Error(t, copyAs(t, "image.jxl", pngData).CheckType())
		})
		t.Run("Mpo", func(t *testing.T) {
			assert.NoError(t, copyAs(t, "image.mpo", jpegData).CheckType())
			assert.Error(t, copyAs(t, "image.mpo", pngData).CheckType())
		})
		t.Run("Insp", func(t *testing.T) {
			f, newErr := NewMediaFile("testdata/insta360.insp")
			require.NoError(t, newErr)
			assert.NoError(t, f.CheckType())
			assert.Error(t, copyAs(t, "image.insp", pngData).CheckType())
		})
		t.Run("Video", func(t *testing.T) {
			assert.NoError(t, sample(t, "blue-go-video.mp4").CheckType())
			assert.NoError(t, sample(t, "earth.avi").CheckType())
			assert.NoError(t, sample(t, "earth.mov").CheckType())
			err := copyAs(t, "video.mp4", jpegData).CheckType()
			assert.Error(t, err)
			assert.Contains(t, err.Error(), "image/jpeg")
			assert.Error(t, copyAs(t, "video.avi", pngData).CheckType())
		})
		t.Run("VideoNotIdentified", func(t *testing.T) {
			assert.NoError(t, copyAs(t, "video.dv", []byte("not identified video content")).CheckType())
			// An image sequence brand is not a still image format the native decoders read.
			sequence := []byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'm', 's', 'f', '1', 0, 0, 0, 0, 'm', 's', 'f', '1', 'h', 'e', 'v', 'c'}
			assert.NoError(t, copyAs(t, "video.mp4", sequence).CheckType())
		})
		t.Run("MotionJpeg", func(t *testing.T) {
			assert.NoError(t, copyAs(t, "video.mjpeg", append(append([]byte{}, jpegData...), jpegData...)).CheckType())
			assert.Error(t, copyAs(t, "video.mjpg", pngData).CheckType())
		})
		t.Run("VideoWithJpeg2000", func(t *testing.T) {
			jp2 := []byte{0, 0, 0, 0x0C, 'j', 'P', ' ', ' ', 0x0D, 0x0A, 0x87, 0x0A, 0, 0, 0, 0x14, 'f', 't', 'y', 'p', 'j', 'p', '2', ' ', 0, 0, 0, 0, 'j', 'p', '2', ' '}
			assert.Error(t, copyAs(t, "video.mp4", jp2).CheckType())
		})
		t.Run("Raw", func(t *testing.T) {
			assert.NoError(t, sample(t, "canon_eos_6d.dng").CheckType())
			tiffData, readErr := os.ReadFile("../../pkg/fs/testdata/decode-lzw.tif")
			require.NoError(t, readErr)
			textData := []byte("not a raw file\n")
			// A DNG must have the DNGVersion tag, so text, JPEG and plain TIFF content is refused.
			err := copyAs(t, "text.dng", textData).CheckType()
			require.Error(t, err)
			assert.Equal(t, "has content that does not match its raw format", err.Error())
			assert.Error(t, copyAs(t, "jpeg.dng", jpegData).CheckType())
			assert.Error(t, copyAs(t, "tiff.dng", tiffData).CheckType())
			// Other RAW formats vary by maker, so only text content is refused.
			assert.Error(t, copyAs(t, "text.nef", textData).CheckType())
			assert.Error(t, copyAs(t, "text.CR2", textData).CheckType())
			assert.Error(t, copyAs(t, "json.nef", []byte(`{"a": 1}`)).CheckType())
			if os.Geteuid() != 0 {
				// A DNG that cannot be read is not reported as content that does not match.
				unreadable := copyAs(t, "unreadable.dng", textData)
				require.NoError(t, os.Chmod(unreadable.FileName(), 0o200))
				assert.Equal(t, "could not be read", unreadable.CheckType().Error())
			}
			assert.NoError(t, copyAs(t, "tiff.cr2", tiffData).CheckType())
			assert.NoError(t, copyAs(t, "jpeg.raw", jpegData).CheckType())
		})
		t.Run("OtherFormats", func(t *testing.T) {
			assert.NoError(t, sample(t, "fox.profile0.8bpc.yuv420.avif").CheckType())
			f, newErr := NewMediaFile("testdata/animated-earth.thm")
			require.NoError(t, newErr)
			assert.NoError(t, f.CheckType())
		})
	})
	t.Run("HeifBrands", func(t *testing.T) {
		// The detected type follows the major brand of the writer, e.g. "mif1" or AV1 coding.
		data, err := os.ReadFile(filepath.Join(c.SamplesPath(), "iphone_7.heic"))
		require.NoError(t, err)
		dir := t.TempDir()
		for _, brand := range []string{"heic", "heix", "mif1", "msf1", "avif"} {
			for _, ext := range []string{".heic", ".heif", ".hif"} {
				fileName := filepath.Join(dir, brand+ext)
				patched := append([]byte(nil), data...)
				copy(patched[8:12], brand)
				require.NoError(t, os.WriteFile(fileName, patched, fs.ModeFile)) //nolint:gosec // G703: test-owned path
				f, newErr := NewMediaFile(fileName)
				require.NoError(t, newErr)
				assert.NoError(t, f.CheckType(), brand+ext)
				assert.True(t, f.IsHeic(), brand+ext)
			}
		}
	})
	t.Run("BigTiff", func(t *testing.T) {
		f, err := NewMediaFile(filepath.Join(fs.Abs("../../pkg/fs/testdata"), "bigtiff.tif"))
		require.NoError(t, err)
		assert.NoError(t, f.CheckType())
	})
}

// TestIsHeifType verifies which media types belong to the HEIF container.
func TestIsHeifType(t *testing.T) {
	for _, mimeType := range []string{header.ContentTypeHeic, header.ContentTypeHeicS, "image/heif", "image/heif-sequence", header.ContentTypeAvif, header.ContentTypeAvifS} {
		assert.True(t, isHeifType(mimeType), mimeType)
	}
	for _, mimeType := range []string{"", header.ContentTypeJpeg, header.ContentTypePng, header.ContentTypeMp4, "image/x-icon"} {
		assert.False(t, isHeifType(mimeType), mimeType)
	}
}

// TestIsImageType verifies which media types count as images that video files must not contain.
func TestIsImageType(t *testing.T) {
	t.Run("Image", func(t *testing.T) {
		for _, mimeType := range []string{header.ContentTypeJpeg, header.ContentTypePng, header.ContentTypeGif, header.ContentTypeBmp, header.ContentTypeWebp, header.ContentTypeTiff, "image/jp2", header.ContentTypeJpegXL} {
			assert.True(t, isImageType(mimeType), mimeType)
		}
	})
	t.Run("Other", func(t *testing.T) {
		for _, mimeType := range []string{"", header.ContentTypeHeic, header.ContentTypeAvif, "image/heif-sequence", "image/x-icon", header.ContentTypeMp4} {
			assert.False(t, isImageType(mimeType), mimeType)
		}
	})
}

func TestMediaFile_IsSidecar(t *testing.T) {
	cfg := config.TestConfig()
	t.Run("ExampleZip", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/example.zip")
		assert.Nil(t, err)
		assert.True(t, mediaFile.IsArchive())
	})
	t.Run("IphoneSevenXmp", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/iphone_7.xmp")
		assert.Nil(t, err)
		assert.True(t, mediaFile.IsSidecar())
	})
	t.Run("ImgNum4120Aae", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/IMG_4120.AAE")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.IsSidecar())
	})
	t.Run("TestXml", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/test.xml")

		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.IsSidecar())
	})
	t.Run("TestTxt", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/test.txt")

		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.IsSidecar())
	})
	t.Run("TestYml", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/test.yml")

		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.IsSidecar())
	})
	t.Run("TestMd", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/test.md")

		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, mediaFile.IsSidecar())
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/canon_eos_6d.dng")

		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsSidecar())
	})
}

func TestMediaFile_IsArchive(t *testing.T) {
	cfg := config.TestConfig()
	t.Run("ExampleZip", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/example.zip")
		assert.Nil(t, err)
		assert.True(t, mediaFile.IsArchive())
	})
	t.Run("IphoneSevenXmp", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/iphone_7.xmp")
		assert.Nil(t, err)
		assert.False(t, mediaFile.IsArchive())
	})
	t.Run("ImgNum4120Aae", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/IMG_4120.AAE")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsArchive())
	})
	t.Run("TestXml", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/test.xml")

		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsArchive())
	})
	t.Run("TestTxt", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/test.txt")

		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsArchive())
	})
	t.Run("TestYml", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/test.yml")

		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsArchive())
	})
	t.Run("TestMd", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/test.md")

		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsArchive())
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/canon_eos_6d.dng")

		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, mediaFile.IsArchive())
	})
}
func TestMediaFile_IsImage(t *testing.T) {
	c := config.TestConfig()
	t.Run("IphoneSevenJson", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/iphone_7.json")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, f.IsImage())
		assert.False(t, f.IsRaw())
		assert.True(t, f.IsSidecar())
	})
	t.Run("IphoneSevenXmp", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/iphone_7.xmp")
		assert.Nil(t, err)
		assert.False(t, f.IsImage())
		assert.False(t, f.IsRaw())
		assert.True(t, f.IsSidecar())
	})
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, f.IsImage())
		assert.False(t, f.IsRaw())
		assert.False(t, f.IsSidecar())
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/canon_eos_6d.dng")
		if err != nil {
			t.Fatal(err)
		}
		assert.False(t, f.IsImage())
		assert.True(t, f.IsRaw())
		assert.False(t, f.IsSidecar())
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.True(t, f.IsImage())
		assert.False(t, f.IsRaw())
		assert.False(t, f.IsSidecar())
	})
}

func TestMediaFile_IsVideo(t *testing.T) {
	c := config.TestConfig()
	t.Run("ChristmasMp4", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "christmas.mp4")); err != nil {
			t.Fatal(err)
		} else {
			assert.False(t, f.IsRaw())
			assert.False(t, f.IsImage())
			assert.True(t, f.IsVideo())
			assert.False(t, f.IsJSON())
			assert.False(t, f.IsSidecar())
		}
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "canon_eos_6d.dng")); err != nil {
			t.Fatal(err)
		} else {
			assert.True(t, f.IsRaw())
			assert.False(t, f.IsImage())
			assert.False(t, f.IsVideo())
			assert.False(t, f.IsJSON())
			assert.False(t, f.IsSidecar())
		}
	})
	t.Run("IphoneSevenJson", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "iphone_7.json")); err != nil {
			t.Fatal(err)
		} else {
			assert.False(t, f.IsRaw())
			assert.False(t, f.IsImage())
			assert.False(t, f.IsVideo())
			assert.True(t, f.IsJSON())
			assert.True(t, f.IsSidecar())
		}
	})
}

func TestMediaFile_IsLive(t *testing.T) {
	c := config.TestConfig()
	t.Run("Num2018Num04TwelveNineteenNum24Num49Jpg", func(t *testing.T) {
		fileName := fs.Abs("testdata/2018-04-12 19_24_49.jpg")
		if f, err := NewMediaFile(fileName); err != nil {
			t.Fatal(err)
		} else {
			assert.False(t, f.IsLive(media.LiveMaxDuration)) // Image is not in originals path.
			assert.False(t, f.IsRaw())
			assert.True(t, f.IsImage())
			assert.False(t, f.IsVideo())
			assert.False(t, f.IsJSON())
			assert.False(t, f.IsSidecar())
		}
	})
	t.Run("ChristmasMp4", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "christmas.mp4")); err != nil {
			t.Fatal(err)
		} else {
			assert.False(t, f.IsLive(time.Second*3))
			assert.False(t, f.IsRaw())
			assert.False(t, f.IsImage())
			assert.True(t, f.IsVideo())
			assert.False(t, f.IsJSON())
			assert.False(t, f.IsSidecar())
		}
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "canon_eos_6d.dng")); err != nil {
			t.Fatal(err)
		} else {
			assert.False(t, f.IsLive(time.Second*3))
			assert.True(t, f.IsRaw())
			assert.False(t, f.IsImage())
			assert.False(t, f.IsVideo())
			assert.False(t, f.IsJSON())
			assert.False(t, f.IsSidecar())
		}
	})
	t.Run("IphoneSevenJson", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "iphone_7.json")); err != nil {
			t.Fatal(err)
		} else {
			assert.False(t, f.IsLive(time.Second*3))
			assert.False(t, f.IsRaw())
			assert.False(t, f.IsImage())
			assert.False(t, f.IsVideo())
			assert.True(t, f.IsJSON())
			assert.True(t, f.IsSidecar())
		}
	})
}

func TestMediaFile_IsAnimated(t *testing.T) {
	c := config.TestConfig()
	t.Run("StarAvifs", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/star.avifs"); err != nil {
			t.Fatal(err)
		} else {
			assert.True(t, f.IsImage())
			assert.True(t, f.IsAvifS())
			assert.True(t, f.IsAnimated())
			assert.False(t, f.NotAnimated())
			assert.True(t, f.IsAnimatedImage())
			assert.True(t, f.ExifSupported())
			assert.False(t, f.IsVideo())
			assert.False(t, f.IsGif())
			assert.False(t, f.IsWebp())
			assert.False(t, f.IsAvif())
			assert.False(t, f.IsHeic())
			assert.False(t, f.IsHeicS())
			assert.False(t, f.IsSidecar())
		}
	})
	t.Run("Windows95Webp", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/windows95.webp"); err != nil {
			t.Fatal(err)
		} else {
			assert.True(t, f.IsImage())
			assert.True(t, f.IsWebp())
			assert.True(t, f.IsAnimated())
			assert.False(t, f.NotAnimated())
			assert.True(t, f.IsAnimatedImage())
			assert.False(t, f.ExifSupported())
			assert.False(t, f.IsVideo())
			assert.False(t, f.IsGif())
			assert.False(t, f.IsAvif())
			assert.False(t, f.IsAvifS())
			assert.False(t, f.IsHeic())
			assert.False(t, f.IsHeicS())
			assert.False(t, f.IsSidecar())
		}
	})
	t.Run("ExampleGif", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "example.gif")); err != nil {
			t.Fatal(err)
		} else {
			assert.True(t, f.IsImage())
			assert.False(t, f.IsVideo())
			assert.False(t, f.IsAnimated())
			assert.True(t, f.NotAnimated())
			assert.True(t, f.IsGif())
			assert.False(t, f.IsAnimatedImage())
			assert.False(t, f.IsSidecar())
		}
	})
	t.Run("PythagorasGif", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "pythagoras.gif")); err != nil {
			t.Fatal(err)
		} else {
			assert.True(t, f.IsImage())
			assert.False(t, f.IsVideo())
			assert.True(t, f.IsAnimated())
			assert.False(t, f.NotAnimated())
			assert.True(t, f.IsGif())
			assert.True(t, f.IsAnimatedImage())
			assert.False(t, f.IsSidecar())
		}
	})
	t.Run("ChristmasMp4", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(c.SamplesPath(), "christmas.mp4")); err != nil {
			t.Fatal(err)
		} else {
			assert.False(t, f.IsImage())
			assert.True(t, f.IsVideo())
			assert.True(t, f.IsAnimated())
			assert.False(t, f.NotAnimated())
			assert.False(t, f.IsGif())
			assert.False(t, f.IsAnimatedImage())
			assert.False(t, f.IsSidecar())
		}
	})
}

func TestMediaFile_HasPreviewImage(t *testing.T) {
	t.Run("RandomDocx", func(t *testing.T) {
		cfg := config.TestConfig()

		f, err := NewMediaFile(cfg.SamplesPath() + "/Random.docx")

		if err != nil {
			t.Fatal(err)
		}

		assert.False(t, f.HasPreviewImage())
	})
	t.Run("FerriswheelColorfulJpg", func(t *testing.T) {
		cfg := config.TestConfig()

		f, err := NewMediaFile(cfg.SamplesPath() + "/ferriswheel_colorful.jpg")

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, f.HasPreviewImage())
	})
	t.Run("RandomDocxWithJpg", func(t *testing.T) {
		cfg := config.TestConfig()

		f, err := NewMediaFile(cfg.SamplesPath() + "/Random.docx")
		f.hasPreviewImage = true
		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, f.HasPreviewImage())
	})
}

func TestMediaFile_PreviewImage(t *testing.T) {
	t.Run("RandomDocx", func(t *testing.T) {
		cfg := config.TestConfig()

		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/Random.docx")

		if err != nil {
			t.Fatal(err)
		}

		file, err := mediaFile.PreviewImage()

		if file != nil {
			t.Fatal("file should be nil")
		}

		if err == nil {
			t.Fatal("err should NOT be nil")
		}

		assert.Equal(t, "no preview image found for Random.docx", err.Error())
	})
	t.Run("FerriswheelColorfulJpg", func(t *testing.T) {
		cfg := config.TestConfig()

		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/ferriswheel_colorful.jpg")

		if err != nil {
			t.Fatal(err)
		}

		file, err := mediaFile.PreviewImage()

		if err != nil {
			t.Fatal(err)
		}

		assert.FileExists(t, file.fileName)
	})
	t.Run("IphoneSevenJson", func(t *testing.T) {
		cfg := config.TestConfig()

		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/test.md")

		if err != nil {
			t.Fatal(err)
		}

		file, err := mediaFile.PreviewImage()

		if file != nil {
			t.Fatal("file should be nil")
		}

		if err == nil {
			t.Fatal("err should NOT be nil")
		}

		assert.Equal(t, "no preview image found for test.md", err.Error())
	})
}

func TestMediaFile_decodeDimension(t *testing.T) {
	t.Run("RandomDocx", func(t *testing.T) {
		cfg := config.TestConfig()

		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/Random.docx")

		if err != nil {
			t.Fatal(err)
		}

		decodeErr := mediaFile.decodeDimensions()

		assert.EqualError(t, decodeErr, ".docx is not a valid media file")
	})
	t.Run("ClockPurpleJpg", func(t *testing.T) {
		cfg := config.TestConfig()

		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/clock_purple.jpg")

		if err != nil {
			t.Fatal(err)
		}

		if err := mediaFile.decodeDimensions(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		cfg := config.TestConfig()

		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/iphone_7.heic")

		if err != nil {
			t.Fatal(err)
		}

		if err := mediaFile.decodeDimensions(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("ExamplePng", func(t *testing.T) {
		cfg := config.TestConfig()

		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/example.png")

		if err != nil {
			t.Fatal(err)
		}

		if err := mediaFile.decodeDimensions(); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, 100, mediaFile.Width())
		assert.Equal(t, 67, mediaFile.Height())
	})
	t.Run("ExampleGif", func(t *testing.T) {
		cfg := config.TestConfig()

		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/example.gif")

		if err != nil {
			t.Fatal(err)
		}

		if err = mediaFile.decodeDimensions(); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, 100, mediaFile.Width())
		assert.Equal(t, 67, mediaFile.Height())
	})
	t.Run("BlueGoVideoMp4", func(t *testing.T) {
		cfg := config.TestConfig()

		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/blue-go-video.mp4")

		if err != nil {
			t.Fatal(err)
		}

		if err = mediaFile.decodeDimensions(); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, 1920, mediaFile.Width())
		assert.Equal(t, 1080, mediaFile.Height())
	})
	t.Run("BlueGoVideoMp4WithOrientationGreaterThanFourAndLessThanEight", func(t *testing.T) {
		cfg := config.TestConfig()

		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/blue-go-video.mp4")
		mediaFile.metaData.Orientation = 5
		if err != nil {
			t.Fatal(err)
		}

		if err = mediaFile.decodeDimensions(); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, 1080, mediaFile.Width())
		assert.Equal(t, 1920, mediaFile.Height())
	})
	t.Run("Layered16BitTiffFallsBackToMetadata", func(t *testing.T) {
		mediaFile, err := NewMediaFile(filepath.Join(testSamplesPath, "layered-16bit-small.tif"))

		if err != nil {
			t.Fatal(err)
		}

		if err = mediaFile.decodeDimensions(); err != nil {
			t.Fatal(err)
		}

		assert.Positive(t, mediaFile.Width())
		assert.Positive(t, mediaFile.Height())
	})
}

func TestMediaFile_Width(t *testing.T) {
	t.Run("RandomDocx", func(t *testing.T) {
		cfg := config.TestConfig()

		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/Random.docx")
		if err != nil {
			t.Fatal(err)
		}
		width := mediaFile.Width()
		assert.Equal(t, 0, width)
	})
	t.Run("ElephantMonoJpg", func(t *testing.T) {
		cfg := config.TestConfig()

		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/elephant_mono.jpg")
		if err != nil {
			t.Fatal(err)
		}
		width := mediaFile.Width()
		assert.Equal(t, 416, width)
	})
}

func TestMediaFile_Height(t *testing.T) {
	t.Run("RandomDocx", func(t *testing.T) {
		conf := config.TestConfig()

		mediaFile, err := NewMediaFile(conf.SamplesPath() + "/Random.docx")

		if err != nil {
			t.Fatal(err)
		}

		height := mediaFile.Height()
		assert.Equal(t, 0, height)
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		conf := config.TestConfig()

		mediaFile, err := NewMediaFile(conf.SamplesPath() + "/elephants.jpg")

		if err != nil {
			t.Fatal(err)
		}

		height := mediaFile.Height()
		assert.Equal(t, 331, height)
	})
}

func TestSidecarSearchable(t *testing.T) {
	dir := t.TempDir()
	originals, imports := filepath.Join(dir, "originals"), filepath.Join(dir, "import")
	t.Run("Success", func(t *testing.T) {
		assert.True(t, sidecarSearchable(filepath.Join(dir, "storage/sidecar"), originals, imports))
		assert.True(t, sidecarSearchable(filepath.Join(originals, ".photoprism"), originals, imports))
		assert.True(t, sidecarSearchable(filepath.Join(dir, "storage/sidecar"), originals, ""))
	})
	t.Run("Refused", func(t *testing.T) {
		assert.False(t, sidecarSearchable(".", originals, imports))
		assert.False(t, sidecarSearchable("sidecar", originals, imports))
		assert.False(t, sidecarSearchable(originals, originals, imports))
		assert.False(t, sidecarSearchable(dir, originals, imports))
		assert.False(t, sidecarSearchable(imports+"/", originals, imports))
	})
}

func TestEvalPath(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	link := filepath.Join(dir, "link")
	require.NoError(t, os.Mkdir(target, fs.ModeDir))
	require.NoError(t, os.Symlink(target, link))
	resolved, err := filepath.EvalSymlinks(target)
	require.NoError(t, err)

	t.Run("Link", func(t *testing.T) {
		assert.Equal(t, resolved, evalPath(link))
	})
	t.Run("Missing", func(t *testing.T) {
		assert.Equal(t, filepath.Join(dir, "missing"), evalPath(dir+"/missing/../missing/"))
	})
}

func TestMediaFile_Megapixels(t *testing.T) {
	conf := config.TestConfig()

	t.Run("RandomDocx", func(t *testing.T) {
		if f, err := NewMediaFile(conf.SamplesPath() + "/Random.docx"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, 0, f.Megapixels())
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("ElephantMonoJpg", func(t *testing.T) {
		if f, err := NewMediaFile(conf.SamplesPath() + "/elephant_mono.jpg"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, 0, f.Megapixels())
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("TelegramNum2020Num01Num30Num09Num57EighteenJpg", func(t *testing.T) {
		if f, err := NewMediaFile(conf.SamplesPath() + "/telegram_2020-01-30_09-57-18.jpg"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, 1, f.Megapixels())
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("Num6720PxWhiteJpg", func(t *testing.T) {
		if f, err := NewMediaFile(conf.SamplesPath() + "/6720px_white.jpg"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, 30, f.Megapixels())
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		if f, err := NewMediaFile(conf.SamplesPath() + "/canon_eos_6d.dng"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, 0, f.Megapixels())
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("ExampleBmp", func(t *testing.T) {
		if f, err := NewMediaFile(conf.SamplesPath() + "/example.bmp"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, 0, f.Megapixels())
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("Panorama360Jpg", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/panorama360.jpg"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, 0, f.Megapixels())
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("Panorama360Json", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/panorama360.json"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, 0, f.Megapixels())
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("Num2018Num04TwelveNineteenNum24Num49Gif", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/2018-04-12 19_24_49.gif"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, 0, f.Megapixels())
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("Num2018Num04TwelveNineteenNum24Num49Mov", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/2018-04-12 19_24_49.mov"); err != nil {
			t.Fatal(err)
		} else {
			assert.False(t, f.Ok())
			assert.True(t, f.Empty())
		}
	})
	t.Run("RotateSixPng", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/rotate/6.png"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, 1, f.Megapixels())
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("RotateSixTiff", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/rotate/6.tiff"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, 0, f.Megapixels())
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("NorwayKjetilMoeWebp", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/norway-kjetil-moe.webp"); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, 0, f.Megapixels())
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
}

func TestMediaFile_ExceedsBytes(t *testing.T) {
	t.Run("NorwayKjetilMoeWebp", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/norway-kjetil-moe.webp"); err != nil {
			t.Fatal(err)
		} else {
			actual, err := f.ExceedsBytes(3145728)
			assert.NoError(t, err)
			assert.Equal(t, int64(30320), actual)
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("TelegramNum2020Num01Num30Num09Num57EighteenJpg", func(t *testing.T) {
		if f, err := NewMediaFile(conf.SamplesPath() + "/telegram_2020-01-30_09-57-18.jpg"); err != nil {
			t.Fatal(err)
		} else {
			actual, err := f.ExceedsBytes(-1)
			assert.NoError(t, err)
			assert.Equal(t, int64(128471), actual)
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("Num6720PxWhiteJpg", func(t *testing.T) {
		if f, err := NewMediaFile(conf.SamplesPath() + "/6720px_white.jpg"); err != nil {
			t.Fatal(err)
		} else {
			actual, err := f.ExceedsBytes(0)
			assert.NoError(t, err)
			assert.Equal(t, int64(162877), actual)
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		if f, err := NewMediaFile(conf.SamplesPath() + "/canon_eos_6d.dng"); err != nil {
			t.Fatal(err)
		} else {
			actual, err := f.ExceedsBytes(10485760)
			assert.NoError(t, err)
			assert.Equal(t, int64(411944), actual)
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
	t.Run("ExampleBmp", func(t *testing.T) {
		if f, err := NewMediaFile(conf.SamplesPath() + "/example.bmp"); err != nil {
			t.Fatal(err)
		} else {
			actual, err := f.ExceedsBytes(10485760)
			assert.NoError(t, err)
			assert.Equal(t, int64(20156), actual)
			assert.True(t, f.Ok())
			assert.False(t, f.Empty())
		}
	})
}
func TestMediaFile_DecodeConfig(t *testing.T) {
	t.Run("Num6720PxWhiteJpg", func(t *testing.T) {
		f, err := NewMediaFile(conf.SamplesPath() + "/6720px_white.jpg")

		if err != nil {
			t.Fatal(err)
		}

		cfg1, err1 := f.DecodeConfig()

		assert.Nil(t, err1)
		assert.IsType(t, &image.Config{}, cfg1)
		assert.Equal(t, 6720, cfg1.Width)
		assert.Equal(t, 4480, cfg1.Height)

		cfg2, err2 := f.DecodeConfig()

		assert.Nil(t, err2)
		assert.IsType(t, &image.Config{}, cfg2)
		assert.Equal(t, 6720, cfg2.Width)
		assert.Equal(t, 4480, cfg2.Height)

		cfg3, err3 := f.DecodeConfig()

		assert.Nil(t, err3)
		assert.IsType(t, &image.Config{}, cfg3)
		assert.Equal(t, 6720, cfg3.Width)
		assert.Equal(t, 4480, cfg3.Height)
	})
}

func TestMediaFile_ExceedsResolution(t *testing.T) {
	t.Run("NorwayKjetilMoeWebp", func(t *testing.T) {
		if f, err := NewMediaFile("testdata/norway-kjetil-moe.webp"); err != nil {
			t.Fatal(err)
		} else {
			actual, err := f.ExceedsResolution(3)
			assert.NoError(t, err)
			assert.Equal(t, 0, actual)
		}
	})
	t.Run("TelegramNum2020Num01Num30Num09Num57EighteenJpg", func(t *testing.T) {
		if f, err := NewMediaFile(conf.SamplesPath() + "/telegram_2020-01-30_09-57-18.jpg"); err != nil {
			t.Fatal(err)
		} else {
			actual, err := f.ExceedsResolution(3)
			assert.NoError(t, err)
			assert.Equal(t, 1, actual)
		}
	})
	t.Run("Num6720PxWhiteJpg", func(t *testing.T) {
		f, err := NewMediaFile(conf.SamplesPath() + "/6720px_white.jpg")

		if err != nil {
			t.Fatal(err)
		}

		actual3, err3 := f.ExceedsResolution(3)

		assert.Error(t, err3)
		assert.Equal(t, 30, actual3)

		actual30, err30 := f.ExceedsResolution(30)

		assert.NoError(t, err30)
		assert.Equal(t, 30, actual30)

		actual33, err33 := f.ExceedsResolution(33)

		assert.NoError(t, err33)
		assert.Equal(t, 30, actual33)
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		if f, err := NewMediaFile(conf.SamplesPath() + "/canon_eos_6d.dng"); err != nil {
			t.Fatal(err)
		} else {
			actual, err := f.ExceedsResolution(3)
			assert.NoError(t, err)
			assert.Equal(t, 0, actual)
		}
	})
	t.Run("ExampleBmp", func(t *testing.T) {
		if f, err := NewMediaFile(conf.SamplesPath() + "/example.bmp"); err != nil {
			t.Fatal(err)
		} else {
			actual, err := f.ExceedsResolution(3)
			assert.NoError(t, err)
			assert.Equal(t, 0, actual)
		}
	})
	t.Run("Rle8Bmp", func(t *testing.T) {
		le := binary.LittleEndian
		data := []byte{'B', 'M'}
		data = le.AppendUint32(data, 56)
		data = le.AppendUint32(data, 0)
		data = le.AppendUint32(data, 54)
		data = le.AppendUint32(data, 40)
		data = le.AppendUint32(data, 13000)
		data = le.AppendUint32(data, 13000)
		data = le.AppendUint16(data, 1)
		data = le.AppendUint16(data, 8)
		data = le.AppendUint32(data, 1)
		data = append(data, make([]byte, 20)...)
		data = append(data, 0, 1)

		fileName := filepath.Join(t.TempDir(), "rle8.bmp")
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))

		f, err := NewMediaFile(fileName)
		require.NoError(t, err)

		actual, err := f.ExceedsResolution(150)
		assert.Error(t, err)
		assert.Equal(t, 169, actual)
		assert.Equal(t, 13000, f.Width())
		assert.Equal(t, 13000, f.Height())

		// A header size the MIME detector does not identify.
		binary.LittleEndian.PutUint32(data[14:18], 100)
		require.NoError(t, os.WriteFile(fileName, data, fs.ModeFile))

		f, err = NewMediaFile(fileName)
		require.NoError(t, err)
		require.NoError(t, f.CheckType())

		actual, err = f.ExceedsResolution(150)
		assert.Error(t, err)
		assert.Equal(t, 169, actual)
	})
}

func TestMediaFile_AspectRatio(t *testing.T) {
	c := config.TestConfig()
	t.Run("IphoneSevenHeic", func(t *testing.T) {

		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")

		if err != nil {
			t.Fatal(err)
		}

		ratio := mediaFile.AspectRatio()
		assert.Equal(t, float32(0.75), ratio)
		assert.False(t, mediaFile.Square())
	})
	t.Run("FernGreenJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/fern_green.jpg")

		if err != nil {
			t.Fatal(err)
		}

		ratio := mediaFile.AspectRatio()
		assert.Equal(t, float32(1), ratio)
		assert.True(t, mediaFile.Square())
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/elephants.jpg")

		if err != nil {
			t.Fatal(err)
		}

		ratio := mediaFile.AspectRatio()
		assert.Equal(t, float32(1.5), ratio)
		assert.False(t, mediaFile.Square())
	})
}

func TestMediaFile_Orientation(t *testing.T) {
	c := config.TestConfig()
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")

		if err != nil {
			t.Fatal(err)
		}

		orientation := mediaFile.Orientation()

		assert.Equal(t, 6, orientation)
	})
	t.Run("IphoneFifteenProHeic", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_15_pro.heic")

		if err != nil {
			t.Fatal(err)
		}

		orientation := mediaFile.Orientation()

		assert.Equal(t, 6, orientation)
	})
	t.Run("TurtleBrownBlueJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/turtle_brown_blue.jpg")

		if err != nil {
			t.Fatal(err)
		}

		orientation := mediaFile.Orientation()
		assert.Equal(t, 1, orientation)
	})
}

func TestMediaFile_FileType(t *testing.T) {
	t.Run("InvalidExtension", func(t *testing.T) {
		m, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "this-is-a-jpeg.png"))

		if err != nil {
			t.Fatal(err)
		}

		// Thumbnails and other JPEGs with an unsupported file extension are no longer indexed as
		// JPEG to improve performance (skips mime type detection) and to avoid follow-up issues
		// with external tools that rely on a correct file extension.
		assert.False(t, m.IsJpeg())
		assert.False(t, m.IsPng())
		assert.Equal(t, "png", string(m.FileType()))
		assert.Equal(t, "image/jpeg", m.MimeType())
		assert.Equal(t, "image/jpeg", m.BaseType())
		assert.True(t, m.HasMimeType("image/jpeg"))
		assert.Equal(t, fs.ImagePng, m.FileType())
		assert.Equal(t, ".png", m.Extension())
	})
	t.Run("ImageThumb", func(t *testing.T) {
		m, err := NewMediaFile("testdata/animated-earth.thm")

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, m.IsThumb())
		assert.False(t, m.IsJpeg())
		assert.False(t, m.IsPng())
		assert.Equal(t, "thm", string(m.FileType()))
		assert.Equal(t, "image/jpeg", m.MimeType())
		assert.True(t, m.HasMimeType("image/jpeg"))
		assert.Equal(t, fs.ImageThumb, m.FileType())
		assert.Equal(t, ".thm", m.Extension())
	})
}

func TestMediaFile_Stat(t *testing.T) {
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		c := config.TestConfig()

		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")

		if err != nil {
			t.Fatal(err)
		}

		size, time, err := mediaFile.Stat()

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, int64(785743), size)
		assert.IsType(t, time, time)
	})
}

func TestMediaFile_FileInfo(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		name := filepath.Join(t.TempDir(), "a.jpg")
		writeTestJpeg(t, name, 333)
		modTime := time.Date(2026, time.October, 16, 12, 0, 0, 123456789, time.UTC)
		require.NoError(t, os.Chtimes(name, modTime, modTime))
		mediaFile, err := NewMediaFile(name)
		require.NoError(t, err)

		info := mediaFile.FileInfo()
		require.NotNil(t, info)
		stat, err := os.Stat(name)
		require.NoError(t, err)
		assert.True(t, os.SameFile(stat, info))
		assert.True(t, stat.ModTime().Equal(info.ModTime()), "the modification time is not truncated")
		assert.Equal(t, mediaFile.FileSize(), info.Size())
	})
	t.Run("NotFound", func(t *testing.T) {
		mediaFile := &MediaFile{fileName: "/missing.jpg", fileNameResolved: "/missing.jpg"}
		assert.Nil(t, mediaFile.FileInfo())
	})
}

func TestMediaFile_FileSize(t *testing.T) {
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		c := config.TestConfig()

		mediaFile, err := NewMediaFile(c.SamplesPath() + "/iphone_7.heic")

		if err != nil {
			t.Fatal(err)
		}

		size := mediaFile.FileSize()
		assert.Equal(t, int64(785743), size)
	})
}

func TestMediaFile_JsonName(t *testing.T) {
	t.Run("BlueGoVideoMp4", func(t *testing.T) {
		c := config.TestConfig()

		mediaFile, err := NewMediaFile(c.SamplesPath() + "/blue-go-video.mp4")

		if err != nil {
			t.Fatal(err)
		}

		name := mediaFile.SidecarJsonName()
		assert.True(t, strings.HasSuffix(name, "/assets/samples/blue-go-video.mp4.json"))
	})
}

func TestMediaFile_PathNameInfo(t *testing.T) {
	c := config.TestConfig()
	t.Run("BlueGoVideoMp4", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/blue-go-video.mp4")

		if err != nil {
			t.Fatal(err)
		}

		root, base, path, name := mediaFile.PathNameInfo(true)
		assert.Equal(t, "samples", root)
		assert.Equal(t, "blue-go-video", base)
		assert.Equal(t, "", path)
		assert.Equal(t, "blue-go-video.mp4", name)

	})
	t.Run("BeachSandSidecar", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/beach_sand.jpg")

		if err != nil {
			t.Fatal(err)
		}

		initialName := mediaFile.FileName()
		mediaFile.SetFileName(".photoprism/beach_sand.jpg")

		root, base, path, name := mediaFile.PathNameInfo(true)
		assert.Equal(t, "", root)
		assert.Equal(t, "beach_sand", base)
		assert.Equal(t, "", path)
		assert.Equal(t, ".photoprism/beach_sand.jpg", name)
		mediaFile.SetFileName(initialName)
	})
	t.Run("BeachSandImport", func(t *testing.T) {
		t.Log(Config().SidecarPath())
		t.Log(Config().ImportPath())

		mediaFile, err := NewMediaFile(filepath.Join(c.SamplesPath(), "beach_sand.jpg"))

		if err != nil {
			t.Fatal(err)
		}

		initialName := mediaFile.FileName()
		t.Log(initialName)
		mediaFile.SetFileName(filepath.Join(c.ImportPath(), "beach_sand.jpg"))

		root, base, path, name := mediaFile.PathNameInfo(true)
		assert.Equal(t, "import", root)
		assert.Equal(t, "beach_sand", base)
		assert.Equal(t, "", path)
		assert.Equal(t, "beach_sand.jpg", name)
		mediaFile.SetFileName(initialName)
	})
	t.Run("BeachSandUnknownRoot", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/beach_sand.jpg")

		if err != nil {
			t.Fatal(err)
		}

		initialName := mediaFile.FileName()
		mediaFile.SetFileName("/go/src/github.com/photoprism/notExisting/xxx/beach_sand.jpg")

		root, base, path, name := mediaFile.PathNameInfo(false)
		assert.Equal(t, "", root)
		assert.Equal(t, "beach_sand", base)
		assert.Equal(t, "/go/src/github.com/photoprism/notExisting/xxx", path)
		assert.Equal(t, "/go/src/github.com/photoprism/notExisting/xxx/beach_sand.jpg", name)
		mediaFile.SetFileName(initialName)
	})
	t.Run("Insta360RightLens", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/beach_sand.jpg")

		if err != nil {
			t.Fatal(err)
		}

		initialName := mediaFile.FileName()
		mediaFile.SetFileName(filepath.Join(c.SamplesPath(), "360", "VID_20220625_140410_10_008.insv"))

		root, base, path, name := mediaFile.PathNameInfo(false)
		assert.Equal(t, "samples", root)
		assert.Equal(t, "VID_20220625_140410_00_008", base)
		assert.Equal(t, "360", path)
		assert.Equal(t, "360/VID_20220625_140410_10_008.insv", name)
		assert.Equal(t, "VID_20220625_140410_10_008", mediaFile.BasePrefix(false))
		mediaFile.SetFileName(initialName)
	})
	t.Run("SequenceOnly", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/beach_sand.jpg")
		require.NoError(t, err)

		initialName := mediaFile.FileName()
		mediaFile.SetFileName(filepath.Join(c.SamplesPath(), "b2", "(1).heic"))

		_, base, _, _ := mediaFile.PathNameInfo(true)
		assert.Equal(t, "(1)", base)
		mediaFile.SetFileName(filepath.Join(c.SamplesPath(), "b2", "IMG_1 (2).heic"))
		_, base, _, _ = mediaFile.PathNameInfo(true)
		assert.Equal(t, "IMG_1", base)
		mediaFile.SetFileName(initialName)
	})
}

// TestMediaFile_StackPrefix verifies that capture files share the stack name of the left lens.
func TestMediaFile_StackPrefix(t *testing.T) {
	t.Run("Insta360", func(t *testing.T) {
		for _, fileName := range []string{
			"/originals/360/VID_20220625_140410_10_008.insv",
			"/originals/360/LRV_20220625_140410_11_008.insv",
			"/originals/360/VID_20220625_140410_10_008.insv.jpg",
		} {
			mediaFile := &MediaFile{fileName: fileName}
			assert.Equal(t, "VID_20220625_140410_00_008", mediaFile.StackPrefix(false), fileName)
			assert.Equal(t, "VID_20220625_140410_00_008", mediaFile.StackPrefix(true), fileName)
		}
	})
	t.Run("Other", func(t *testing.T) {
		mediaFile := &MediaFile{fileName: "/originals/IMG_1234 (2).jpg"}
		assert.Equal(t, "IMG_1234 (2)", mediaFile.StackPrefix(false))
		assert.Equal(t, "IMG_1234", mediaFile.StackPrefix(true))
	})
}

func TestMediaFile_SubDirectory(t *testing.T) {
	c := config.TestConfig()
	t.Run("BlueGoVideoMp4", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/blue-go-video.mp4")

		if err != nil {
			t.Fatal(err)
		}

		subdir := mediaFile.SubDir("xxx")
		assert.True(t, strings.HasSuffix(subdir, "/assets/samples/xxx"))
	})
}

func TestMediaFile_HasSameName(t *testing.T) {
	c := config.TestConfig()
	t.Run("False", func(t *testing.T) {
		mediaFile, err := NewMediaFile(c.SamplesPath() + "/blue-go-video.mp4")

		if err != nil {
			t.Fatal(err)
		}

		mediaFile2, err := NewMediaFile(c.SamplesPath() + "/beach_sand.jpg")

		if err != nil {
			t.Fatal(err)
		}

		assert.False(t, mediaFile.HasSameName(nil))
		assert.False(t, mediaFile.HasSameName(mediaFile2))

	})
}

func TestMediaFile_IsJson(t *testing.T) {
	t.Run("False", func(t *testing.T) {
		conf := config.TestConfig()

		mediaFile, err := NewMediaFile(conf.SamplesPath() + "/blue-go-video.mp4")

		if err != nil {
			t.Fatal(err)
		}

		assert.False(t, mediaFile.IsJSON())
	})
	t.Run("True", func(t *testing.T) {
		conf := config.TestConfig()

		mediaFile, err := NewMediaFile(conf.SamplesPath() + "/blue-go-video.json")

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, mediaFile.IsJSON())
	})
}

func TestMediaFile_NeedsTranscoding(t *testing.T) {
	c := config.TestConfig()
	t.Run("Json", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/blue-go-video.json")

		if err != nil {
			t.Fatal(err)
		}

		assert.False(t, f.NeedsTranscoding())
	})
	t.Run("Mp4", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/blue-go-video.mp4")

		if err != nil {
			t.Fatal(err)
		}

		assert.False(t, f.NeedsTranscoding())
	})
	t.Run("Mov", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/earth.mov")

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, f.NeedsTranscoding())
	})
	t.Run("Gif", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/pythagoras.gif")

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, f.NeedsTranscoding())
	})
}

func TestMediaFile_AvcFile(t *testing.T) {
	c := config.TestConfig()

	t.Run("Existing", func(t *testing.T) {
		original, err := NewMediaFile(c.SamplesPath() + "/earth.mov")
		if err != nil {
			t.Fatal(err)
		}

		avcName, err := fs.FileName(original.FileName(), c.SidecarPath(), c.OriginalsPath(), fs.ExtAvc)
		assert.NoError(t, err)
		t.Cleanup(func() { _ = os.Remove(avcName) })
		avcFixture, err := NewMediaFile(c.SamplesPath() + "/blue-go-video.mp4")
		assert.NoError(t, err)
		assert.NoError(t, avcFixture.Copy(avcName, false))

		assert.NotNil(t, original.AvcFile())
	})
	t.Run("Missing", func(t *testing.T) {
		original, err := NewMediaFile(c.SamplesPath() + "/gopher-video.mp4")
		assert.NoError(t, err)
		assert.Nil(t, original.AvcFile())
	})
	t.Run("Nil", func(t *testing.T) {
		assert.Nil(t, (*MediaFile)(nil).AvcFile())
	})
}

func TestMediaFile_SkipTranscoding(t *testing.T) {
	c := config.TestConfig()
	t.Run("Json", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/blue-go-video.json")

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, f.SkipTranscoding())
	})
	t.Run("Mp4", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/blue-go-video.mp4")

		if err != nil {
			t.Fatal(err)
		}

		assert.True(t, f.SkipTranscoding())
	})
	t.Run("Mov", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/earth.mov")

		if err != nil {
			t.Fatal(err)
		}

		assert.False(t, f.SkipTranscoding())
	})
	t.Run("Gif", func(t *testing.T) {
		f, err := NewMediaFile(c.SamplesPath() + "/pythagoras.gif")

		if err != nil {
			t.Fatal(err)
		}

		assert.False(t, f.SkipTranscoding())
	})
}

func TestMediaFile_RenameSidecarFiles(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		c := config.TestConfig()

		jpegExample := filepath.Join(c.SamplesPath(), "/limes.jpg")
		jpegPath := filepath.Join(c.OriginalsPath(), "2020", "12")
		jpegName := filepath.Join(jpegPath, "foobar.jpg")

		if err := fs.Copy(jpegExample, jpegName, false); err != nil {
			t.Fatal(err)
		}

		mf, err := NewMediaFile(jpegName)

		if err != nil {
			t.Fatal(err)
		}

		if err = fs.MkdirAll(filepath.Join(c.SidecarPath(), "foo")); err != nil {
			t.Fatal(err)
		}

		srcName := filepath.Join(c.SidecarPath(), "foo/bar.jpg.json")
		dstName := filepath.Join(c.SidecarPath(), "2020/12/foobar.jpg.json")

		if err = os.WriteFile(srcName, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}

		if renamed, err := mf.RenameSidecarFiles(filepath.Join(c.OriginalsPath(), "foo/bar.jpg")); err != nil {
			t.Fatal(err)
		} else if len(renamed) != 1 {
			t.Errorf("len should be 2: %#v", renamed)
		} else {
			t.Logf("renamed: %#v", renamed)
		}

		if fs.FileExists(srcName) {
			t.Errorf("src file still exists: %s", srcName)
		}

		if !fs.FileExists(dstName) {
			t.Errorf("dst file not found: %s", srcName)
		}

		_ = os.Remove(srcName)
		_ = os.Remove(dstName)
	})
}

func TestMediaFile_RemoveSidecarFiles(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		c := config.TestConfig()

		jpegExample := filepath.Join(c.SamplesPath(), "/limes.jpg")
		jpegPath := filepath.Join(c.OriginalsPath(), "2020", "12")
		jpegName := filepath.Join(jpegPath, "foobar.jpg")

		if err := fs.Copy(jpegExample, jpegName, true); err != nil {
			t.Fatal(err)
		}

		mf, err := NewMediaFile(jpegName)

		if err != nil {
			t.Fatal(err)
		}

		sidecarName := filepath.Join(c.SidecarPath(), "2020/12/foobar.jpg.json")

		if mkdirErr := fs.MkdirAll(filepath.Dir(sidecarName)); mkdirErr != nil {
			t.Fatal(mkdirErr)
		}

		if writeErr := os.WriteFile(sidecarName, []byte("{}"), 0o600); writeErr != nil {
			t.Fatal(writeErr)
		}

		if n, rmErr := mf.RemoveSidecarFiles(); rmErr != nil {
			t.Fatal(rmErr)
		} else if fs.FileExists(sidecarName) {
			t.Errorf("src file still exists: %s", sidecarName)
		} else if n == 0 {
			t.Errorf("number of files should be > 0: %s", sidecarName)
		}

		_ = os.Remove(sidecarName)
	})
	t.Run("SameName", func(t *testing.T) {
		// Only files whose name without extensions equals the original's own are removed.
		c := Config()
		removed := []string{"IMG_1234.CR2.jpg", "IMG_1234.jpg.json", "IMG_1234.yml", "IMG_1234.xmp"}
		kept := []string{"IMG_1234.edited.jpg", "IMG_1234.edited.yml", "IMG_1234 (1).jpg"}
		for _, original := range []string{"IMG_1234.CR2", "IMG_1234.jpg"} {
			t.Run(original, func(t *testing.T) {
				folder := "remove-sidecar-" + rnd.Base36(8)
				dir := filepath.Join(c.SidecarPath(), folder)
				require.NoError(t, fs.MkdirAll(dir))
				t.Cleanup(func() { _ = os.RemoveAll(dir) })
				for _, name := range append(append([]string{}, removed...), kept...) {
					require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(name), fs.ModeFile))
				}
				fileName := filepath.Join(c.OriginalsPath(), folder, original)
				// The original is missing, as for a purged picture, so the media file keeps the indexed name.
				mf, _ := NewMediaFileSkipResolve(fileName, fileName)
				require.NotNil(t, mf)
				n, err := mf.RemoveSidecarFiles()
				require.NoError(t, err)
				assert.Equal(t, len(removed), n)
				for _, name := range removed {
					assert.NoFileExists(t, filepath.Join(dir, name))
				}
				for _, name := range kept {
					assert.FileExists(t, filepath.Join(dir, name))
				}
			})
		}
	})
}

func TestMediaFile_ColorProfile(t *testing.T) {
	t.Run("IphoneSevenJson", func(t *testing.T) {
		mediaFile, err := NewMediaFile(conf.SamplesPath() + "/iphone_7.json")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "", mediaFile.ColorProfile())
	})
	t.Run("IphoneSevenXmp", func(t *testing.T) {
		mediaFile, err := NewMediaFile(conf.SamplesPath() + "/iphone_7.xmp")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "", mediaFile.ColorProfile())
	})
	t.Run("IphoneSevenHeic", func(t *testing.T) {
		mediaFile, err := NewMediaFile(conf.SamplesPath() + "/iphone_7.heic")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "", mediaFile.ColorProfile())
	})
	t.Run("CanonEosSixDDng", func(t *testing.T) {
		mediaFile, err := NewMediaFile(conf.SamplesPath() + "/canon_eos_6d.dng")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "", mediaFile.ColorProfile())
	})
	t.Run("ElephantsJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(conf.SamplesPath() + "/elephants.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "Adobe RGB (1998)", mediaFile.ColorProfile())
	})
	t.Run("BeachWoodJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(conf.SamplesPath() + "/beach_wood.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "", mediaFile.ColorProfile())
	})
	t.Run("PeacockBlueJpg", func(t *testing.T) {
		mediaFile, err := NewMediaFile(conf.SamplesPath() + "/peacock_blue.jpg")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "sRGB IEC61966-2.1", mediaFile.ColorProfile())
	})
}

func TestMediaFile_Duration(t *testing.T) {
	t.Run("EarthMov", func(t *testing.T) {
		if f, err := NewMediaFile(filepath.Join(conf.SamplesPath(), "blue-go-video.mp4")); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, "2.42s", f.Duration().String())
		}
	})
}

func TestMediaFile_SetRelatedMain(t *testing.T) {
	c := config.TestConfig()

	t.Run("Seeded", func(t *testing.T) {
		m, err := NewMediaFile(filepath.Join(c.SamplesPath(), "beach_wood.jpg"))
		if err != nil {
			t.Fatal(err)
		}
		main, err := NewMediaFile(filepath.Join(c.SamplesPath(), "canon_eos_6d.dng"))
		if err != nil {
			t.Fatal(err)
		}
		assert.Nil(t, m.RelatedMain(), "an unseeded file must report no group")
		m.SetRelatedMain(main)
		if m.RelatedMain() == nil {
			t.Fatal("expected the seeded group main file")
		}
		assert.Equal(t, main.FileName(), m.RelatedMain().FileName())
	})
	t.Run("NilReceiver", func(t *testing.T) {
		var m *MediaFile
		m.SetRelatedMain(nil)
		assert.Nil(t, m.RelatedMain())
	})
}

func TestNewMediaFileSkipResolve(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		c := config.TestConfig()
		fileName := c.SamplesPath() + "/telegram_2020-01-30_09-57-18.jpg"
		mediaFile, err := NewMediaFileSkipResolve(fileName, fileName)

		assert.NoError(t, err)
		assert.Equal(t, fileName, mediaFile.FileName())
	})
	t.Run("MissingFile", func(t *testing.T) {
		// The name is carried as the error's path, so that a renderer can remove it.
		fileName := filepath.Join(t.TempDir(), "missing.jpg")
		_, err := NewMediaFileSkipResolve(fileName, fileName)

		assert.Error(t, err)

		var pathErr *iofs.PathError

		assert.True(t, errors.As(err, &pathErr), "the error must carry the name as a path")
		assert.Equal(t, fileName, pathErr.Path)
		assert.NotContains(t, clean.Error(err), fileName)
		assert.Contains(t, clean.Error(err), "***")
	})
}
