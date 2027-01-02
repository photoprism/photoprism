package photoprism

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media/video"
)

// TestIndex_MediaFile_VideoFrameRate verifies fractional and implausible video frame rates
// during initial indexing and complete rescan.
func TestIndex_MediaFile_VideoFrameRate(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	setup := func(t *testing.T, name, sidecarJSON string) (*Index, IndexOptions, string) {
		t.Helper()
		useTestDb(t, name)
		cfg := config.NewMinimalTestConfigWithDb(name, filepath.Join(t.TempDir(), "storage"))
		oldCfg := Config()
		SetConfig(cfg)
		t.Cleanup(func() {
			SetConfig(oldCfg)
			_ = cfg.CloseDb()
			oldCfg.RegisterDb()
		})

		src, err := NewMediaFile("../../pkg/media/video/testdata/isom-avc1.mp4")
		require.NoError(t, err)
		dst := filepath.Join(cfg.OriginalsPath(), "gopro-hero.mp4")
		require.NoError(t, src.Copy(dst, false))
		require.NoError(t, os.WriteFile(dst+".json", []byte(sidecarJSON), fs.ModeFile))

		opt := IndexOptionsSingle(cfg)
		opt.Convert, opt.DetectFaces, opt.ImportFaceTags, opt.GenerateLabels, opt.DetectNsfw = false, false, false, false, false
		ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())
		return ind, opt, dst
	}

	t.Run("FractionalAndRescan", func(t *testing.T) {
		sidecar := `[{"ExifToolVersion":13.0,"FileName":"gopro-hero.mp4","FileType":"MP4","MIMEType":"video/mp4","ImageWidth":1920,"ImageHeight":1080,"Duration":6,"VideoFrameRate":"50000 1000"}]`
		ind, opt, dst := setup(t, "video-fps-frac", sidecar)

		mf, err := NewMediaFile(dst)
		require.NoError(t, err)
		res := ind.MediaFile(mf, opt, "", "")
		require.True(t, res.Success(), "%v", res.Err)

		var file entity.File
		require.NoError(t, entity.UnscopedDb().First(&file, "file_uid = ?", res.FileUID).Error)
		assert.Equal(t, 50.0, file.FileFPS)
		assert.Equal(t, 300, file.FileFrames)
		assert.Equal(t, 6*time.Second, file.FileDuration)

		require.NoError(t, file.Updates(entity.Values{"FileFPS": 500001000.0, "FileFrames": 1500003000, "FileDuration": 3 * time.Second}))
		require.NoError(t, os.WriteFile(dst+".json", []byte(`[{"ExifToolVersion":13.0,"FileName":"gopro-hero.mp4","FileType":"MP4","MIMEType":"video/mp4","ImageWidth":1920,"ImageHeight":1080,"Duration":3,"VideoFrameRate":"50000 1000"}]`), fs.ModeFile))

		mf, err = NewMediaFile(dst)
		require.NoError(t, err)
		res = ind.MediaFile(mf, opt, "", "")
		require.True(t, res.Success(), "%v", res.Err)

		require.NoError(t, entity.UnscopedDb().First(&file, file.ID).Error)
		assert.Equal(t, 50.0, file.FileFPS)
		assert.Equal(t, 150, file.FileFrames)
		assert.Equal(t, 3*time.Second, file.FileDuration)
	})
	t.Run("ImplausibleIgnored", func(t *testing.T) {
		sidecar := `[{"ExifToolVersion":13.0,"FileName":"gopro-hero.mp4","FileType":"MP4","MIMEType":"video/mp4","ImageWidth":1920,"ImageHeight":1080,"Duration":6,"VideoFrameRate":"500001000"}]`
		ind, opt, dst := setup(t, "video-fps-bad", sidecar)

		mf, err := NewMediaFile(dst)
		require.NoError(t, err)
		res := ind.MediaFile(mf, opt, "", "")
		require.True(t, res.Success(), "%v", res.Err)

		var file entity.File
		require.NoError(t, entity.UnscopedDb().First(&file, "file_uid = ?", res.FileUID).Error)
		assert.Zero(t, file.FileFPS)
		assert.Zero(t, file.FileFrames)
		assert.Equal(t, 6*time.Second, file.FileDuration)
	})
}

// TestIndex_MediaFile_JpegFrames verifies new JPEGs and repairs stale animation metadata.
func TestIndex_MediaFile_JpegFrames(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	for _, name := range []string{"Static", "MetadataError", "EmbeddedVideo", "UnreadableVideo"} {
		t.Run(name, func(t *testing.T) {
			useTestDb(t, "jpeg-frames")
			cfg := config.NewMinimalTestConfigWithDb("jpeg-frames", filepath.Join(t.TempDir(), "storage"))
			oldCfg := Config()
			SetConfig(cfg)
			t.Cleanup(func() {
				SetConfig(oldCfg)
				_ = cfg.CloseDb()
				oldCfg.RegisterDb()
			})

			src, err := NewMediaFile("testdata/flash.jpg")
			require.NoError(t, err)
			dst := filepath.Join(cfg.OriginalsPath(), "pixel-hdr.jpg")
			require.NoError(t, src.Copy(dst, false))
			require.NoError(t, fs.Copy("../meta/testdata/pixel-hdr.jpg.json", dst+".json", false))

			opt := IndexOptionsSingle(cfg)
			opt.Convert, opt.DetectFaces, opt.ImportFaceTags, opt.GenerateLabels, opt.DetectNsfw = false, false, false, false, false
			ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())
			mf, err := NewMediaFile(dst)
			require.NoError(t, err)
			res := ind.MediaFile(mf, opt, "", "")
			require.True(t, res.Success(), "%v", res.Err)

			var file entity.File
			require.NoError(t, entity.UnscopedDb().First(&file, "file_uid = ?", res.FileUID).Error)
			assert.Zero(t, file.FileFrames)
			assert.Zero(t, file.FileFPS)
			assert.Zero(t, file.FileDuration)
			assert.Equal(t, entity.MediaImage, file.MediaType)
			assert.False(t, file.FileVideo)

			require.NoError(t, file.Updates(entity.Values{"FileFrames": 6, "FileFPS": 30, "FileDuration": time.Second}))
			companion := entity.File{
				PhotoID: file.PhotoID, PhotoUID: file.PhotoUID, FileName: "pixel-hdr.mp4",
				FileType: "mp4", MediaType: entity.MediaVideo, FileVideo: true,
				FileFrames: 48, FileFPS: 24, FileDuration: 2 * time.Second,
			}
			require.NoError(t, companion.Create())

			for pass := 0; pass < 2; pass++ {
				mf, err = NewMediaFile(dst)
				require.NoError(t, err)
				require.NoError(t, mf.MetaData().Error)
				switch name {
				case "MetadataError":
					mf.metaData.Error = errors.New("metadata unavailable")
				case "EmbeddedVideo":
					mf.metaData.HasVideoEmbedded = true
					mf.videoOnce.Do(func() {
						mf.videoInfo = video.Info{Compatible: true, Frames: 48, FPS: 24, Duration: 2 * time.Second}
					})
				case "UnreadableVideo":
					mf.metaData.HasVideoEmbedded = true
					mf.videoOnce.Do(func() {
						mf.videoInfo = video.Info{Compatible: false}
					})
				}

				res = ind.MediaFile(mf, opt, "", "")
				require.True(t, res.Success(), "%v", res.Err)
				require.NoError(t, entity.UnscopedDb().First(&file, file.ID).Error)
				switch name {
				case "Static":
					assert.Zero(t, file.FileFrames)
					assert.Zero(t, file.FileFPS)
					assert.Zero(t, file.FileDuration)
					assert.False(t, file.IsAnimated())
				case "MetadataError":
					assert.Equal(t, 6, file.FileFrames)
					assert.Equal(t, float64(30), file.FileFPS)
					assert.Equal(t, time.Second, file.FileDuration)
				case "EmbeddedVideo":
					assert.Equal(t, 48, file.FileFrames)
					assert.Equal(t, float64(24), file.FileFPS)
					assert.Equal(t, 2*time.Second, file.FileDuration)
					assert.Equal(t, entity.MediaLive, file.MediaType)
					assert.True(t, file.FileVideo)
				case "UnreadableVideo":
					assert.Zero(t, file.FileFrames)
					assert.Zero(t, file.FileFPS)
					assert.Zero(t, file.FileDuration)
					assert.Equal(t, entity.MediaImage, file.MediaType)
					assert.False(t, file.FileVideo)
					assert.False(t, file.IsAnimated())
				}
				require.NoError(t, entity.UnscopedDb().First(&companion, companion.ID).Error)
				assert.Equal(t, 48, companion.FileFrames)
				assert.Equal(t, float64(24), companion.FileFPS)
				assert.Equal(t, 2*time.Second, companion.FileDuration)
			}
		})
	}
}

func TestIndex_MediaFile(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	t.Run("FlashJpg", func(t *testing.T) {
		cfg := config.TestConfig()

		initErr := cfg.InitializeTestData()
		assert.NoError(t, initErr)

		convert := NewConvert(cfg)

		ind := NewIndex(cfg, convert, NewFiles(), NewPhotos())
		indexOpt := IndexOptionsAll(cfg)
		mediaFile, err := NewMediaFile("testdata/flash.jpg")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "", mediaFile.metaData.Keywords.String())

		result := ind.MediaFile(mediaFile, indexOpt, "flash.jpg", "")

		words := mediaFile.metaData.Keywords.String()

		t.Logf("size in megapixel: %d", mediaFile.Megapixels())

		if _, limitErr := mediaFile.ExceedsResolution(cfg.ResolutionLimit()); limitErr != nil {
			t.Logf("index: %s", limitErr)
		}

		assert.Contains(t, words, "marienkäfer")
		assert.Contains(t, words, "burst")
		assert.Contains(t, words, "flash")
		assert.Contains(t, words, "panorama")
		assert.Equal(t, "Animal with green eyes on table burst", mediaFile.metaData.Caption)
		assert.Equal(t, IndexStatus("added"), result.Status)
	})
	t.Run("BlueGoVideoMp4", func(t *testing.T) {
		cfg := config.TestConfig()

		initErr := cfg.InitializeTestData()
		assert.NoError(t, initErr)

		convert := NewConvert(cfg)

		ind := NewIndex(cfg, convert, NewFiles(), NewPhotos())
		indexOpt := IndexOptionsAll(cfg)
		mediaFile, err := NewMediaFile(cfg.SamplesPath() + "/blue-go-video.mp4")
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, "", mediaFile.metaData.Title)

		result := ind.UserMediaFile(mediaFile, indexOpt, "blue-go-video.mp4", "", entity.Admin.GetUID())

		assert.Equal(t, "Blue Gopher", mediaFile.metaData.Title)
		assert.Equal(t, IndexStatus("added"), result.Status)
	})
	t.Run("Error", func(t *testing.T) {
		cfg := config.TestConfig()

		initErr := cfg.InitializeTestData()
		assert.NoError(t, initErr)

		convert := NewConvert(cfg)

		ind := NewIndex(cfg, convert, NewFiles(), NewPhotos())
		indexOpt := IndexOptionsAll(cfg)

		result := ind.MediaFile(nil, indexOpt, "blue-go-video.mp4", "")
		assert.Equal(t, IndexStatus("failed"), result.Status)
	})
}

// TestIndex_UserMediaFile_ParallelDuplicates verifies that byte-identical files indexed
// concurrently by multiple workers result in exactly one photo and N-1 duplicate records.
func TestIndex_UserMediaFile_ParallelDuplicates(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	// The package-wide test config points all test configs at one shared database,
	// so this test needs one of its own for reliable row counts.
	useTestDb(t, "index-dup-race")

	cfg := config.NewMinimalTestConfigWithDb("index-dup-race", filepath.Join(t.TempDir(), "storage"))

	// MediaFile.Root() resolves paths against the package-level config, so it
	// must point to the test config for files to be detected as originals.
	oldCfg := Config()
	SetConfig(cfg)

	t.Cleanup(func() {
		SetConfig(oldCfg)
		_ = cfg.CloseDb()
		oldCfg.RegisterDb()
	})

	testFile, err := NewMediaFile("testdata/flash.jpg")

	if err != nil {
		t.Fatal(err)
	}

	const numCopies = 3

	copyNames := make([]string, numCopies)

	for i := range copyNames {
		copyNames[i] = filepath.Join(cfg.OriginalsPath(), fmt.Sprintf("folder%d", i), "flash.jpg")

		if copyErr := testFile.Copy(copyNames[i], false); copyErr != nil {
			t.Fatal(copyErr)
		}
	}

	ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())
	indexOpt := IndexOptionsSingle(cfg)

	// The test database is seeded with entity fixtures, so all row counts are compared as deltas.
	var basePhotos, baseFiles, baseDuplicates int64

	assert.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Count(&basePhotos).Error)
	assert.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Count(&baseFiles).Error)
	assert.NoError(t, entity.UnscopedDb().Model(&entity.Duplicate{}).Count(&baseDuplicates).Error)

	mediaFiles := make([]*MediaFile, numCopies)

	for i, name := range copyNames {
		if mediaFiles[i], err = NewMediaFile(name); err != nil {
			t.Fatal(err)
		}
	}

	results := make([]IndexResult, numCopies)
	start := make(chan struct{})

	var wg sync.WaitGroup

	for i := range mediaFiles {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i] = ind.UserMediaFile(mediaFiles[i], indexOpt, "", "", entity.OwnerUnknown)
		}(i)
	}

	close(start)
	wg.Wait()

	added, duplicates := 0, 0

	for _, result := range results {
		switch result.Status {
		case IndexAdded:
			added++
		case IndexDuplicate:
			duplicates++
		default:
			t.Fatalf("unexpected index result %s (%v)", result.Status, result.Err)
		}
	}

	assert.Equal(t, 1, added)
	assert.Equal(t, numCopies-1, duplicates)

	var photoCount, fileCount, duplicateCount int64

	assert.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Count(&photoCount).Error)
	assert.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Count(&fileCount).Error)
	assert.NoError(t, entity.UnscopedDb().Model(&entity.Duplicate{}).Count(&duplicateCount).Error)

	assert.EqualValues(t, basePhotos+1, photoCount)
	assert.EqualValues(t, baseFiles+1, fileCount)
	assert.EqualValues(t, baseDuplicates+numCopies-1, duplicateCount)
}

func TestIndexResult_Archived(t *testing.T) {
	t.Run("True", func(t *testing.T) {
		r := &IndexResult{IndexArchived, nil, 5, "", 5, ""}
		assert.True(t, r.Archived())
	})
	t.Run("False", func(t *testing.T) {
		r := &IndexResult{IndexAdded, nil, 5, "", 5, ""}
		assert.False(t, r.Archived())
	})
}

func TestIndexResult_Skipped(t *testing.T) {
	t.Run("True", func(t *testing.T) {
		r := &IndexResult{IndexSkipped, nil, 5, "", 5, ""}
		assert.True(t, r.Skipped())
	})
	t.Run("False", func(t *testing.T) {
		r := &IndexResult{IndexAdded, nil, 5, "", 5, ""}
		assert.False(t, r.Skipped())
	})
}

// TestIndex_IndexedFileOriginalName verifies that files placed directly in
// originals/ and indexed (never imported) are not assigned an OriginalName,
// so the displayed card name keeps following the current file name after a
// rename and re-index.
func TestIndex_IndexedFileOriginalName(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	// The package-wide test config points all test configs at one shared database;
	// the database and storage must be isolated so the flash.jpg content does not
	// collide by hash with a row another test indexed with an explicit original name.
	useTestDb(t, "index-original-name")

	cfg := config.NewMinimalTestConfigWithDb("index-original-name", filepath.Join(t.TempDir(), "storage"))

	// MediaFile.Root() and the ExifTool cache resolve against the package-level
	// config, so it must point to the test config for this run.
	oldCfg := Config()
	SetConfig(cfg)

	t.Cleanup(func() {
		SetConfig(oldCfg)
		_ = cfg.CloseDb()
		oldCfg.RegisterDb()
	})

	convert := NewConvert(cfg)
	ind := NewIndex(cfg, convert, NewFiles(), NewPhotos())
	opt := IndexOptionsSingle(cfg)

	srcFile, err := NewMediaFile("testdata/flash.jpg")
	require.NoError(t, err)

	first := filepath.Join(cfg.OriginalsPath(), "indexed-original-name", "indexed-photo.jpg")
	require.NoError(t, srcFile.Copy(first, false))

	mf1, err := NewMediaFile(first)
	require.NoError(t, err)
	hash := mf1.Hash()

	// The ExifTool JSON cache is keyed by content hash and records the current
	// file name; index_main.go creates it before indexing the media file.
	require.NoError(t, mf1.CreateExifToolJson(convert))

	// Plain index: callers pass an empty originalName for indexed files.
	res1 := ind.MediaFile(mf1, opt, "", "")
	require.True(t, res1.Success())

	var file1 entity.File
	require.NoError(t, entity.UnscopedDb().First(&file1, "file_hash = ?", hash).Error)
	assert.Empty(t, file1.OriginalName, "freshly indexed file must not carry an OriginalName")

	// Rename the file in originals/. The content (and therefore the hash and
	// the cached ExifTool JSON, which still records the old name) is unchanged,
	// which is what previously leaked a stale name into OriginalName.
	renamed := filepath.Join(cfg.OriginalsPath(), "indexed-original-name", "renamed-photo.jpg")
	require.NoError(t, fs.Move(first, renamed, false))

	mf2, err := NewMediaFile(renamed)
	require.NoError(t, err)
	require.NoError(t, mf2.CreateExifToolJson(convert))

	res2 := ind.MediaFile(mf2, opt, "", "")
	require.True(t, res2.Success())

	var file2 entity.File
	require.NoError(t, entity.UnscopedDb().First(&file2, "file_hash = ?", hash).Error)
	assert.Equal(t, "indexed-original-name/renamed-photo.jpg", file2.FileName)
	assert.Empty(t, file2.OriginalName, "re-indexed renamed file must not pick up a stale OriginalName")
}

// TestIndex_MediaFile_DualFisheye verifies that an Insta360 .insp original is recognized and
// recorded with the dual-fisheye projection, which also flags the photo as a panorama.
func TestIndex_MediaFile_DualFisheye(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	useTestDb(t, "index-dual-fisheye")

	cfg := config.NewMinimalTestConfigWithDb("index-dual-fisheye", filepath.Join(t.TempDir(), "storage"))

	oldCfg := Config()
	SetConfig(cfg)

	t.Cleanup(func() {
		SetConfig(oldCfg)
		_ = cfg.CloseDb()
		oldCfg.RegisterDb()
	})

	convert := NewConvert(cfg)
	ind := NewIndex(cfg, convert, NewFiles(), NewPhotos())
	opt := IndexOptionsSingle(cfg)
	opt.Convert = false // exercise original detection without the ffmpeg dewarp

	srcFile, err := NewMediaFile("testdata/insta360.insp")
	require.NoError(t, err)

	dst := filepath.Join(cfg.OriginalsPath(), "insta360.insp")
	require.NoError(t, srcFile.Copy(dst, false))

	mf, err := NewMediaFile(dst)
	require.NoError(t, err)
	hash := mf.Hash()

	// The full index flow creates the ExifTool JSON before indexing; it also supplies the JPEG
	// dimensions the panorama flag depends on.
	require.NoError(t, mf.CreateExifToolJson(convert))

	res := ind.MediaFile(mf, opt, "", "")
	require.True(t, res.Success())

	var file entity.File
	require.NoError(t, entity.UnscopedDb().First(&file, "file_hash = ?", hash).Error)
	assert.Equal(t, "dual-fisheye", file.FileProjection)

	var photo entity.Photo
	require.NoError(t, entity.UnscopedDb().First(&photo, "id = ?", file.PhotoID).Error)
	assert.True(t, photo.PhotoPanorama)
}

func TestIndex_MediaFile_ImportFaceTags(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	// indexSidecar indexes the "Cara" sidecar fixture in an isolated database and
	// storage with the given face flags, then returns the file's markers. The
	// isolation mirrors TestIndex_MediaFile_OriginalName so the fixture hash does
	// not collide with rows another test indexed.
	indexSidecar := func(t *testing.T, detectFaces, importFaceTags bool) entity.Markers {
		t.Helper()

		useTestDb(t, "import-face-tags")
		cfg := config.NewMinimalTestConfigWithDb("import-face-tags", filepath.Join(t.TempDir(), "storage"))

		// collectXmpFaces resolves the sidecar via the package-level config.
		oldCfg := Config()
		SetConfig(cfg)
		t.Cleanup(func() {
			SetConfig(oldCfg)
			_ = cfg.CloseDb()
			oldCfg.RegisterDb()
		})

		// Copy the JPEG and its .xmp sidecar into originals so collectXmpFaces
		// finds the "Cara" region next to the primary file.
		dstDir := filepath.Join(cfg.OriginalsPath(), "xmp-faces")
		jpg := filepath.Join(dstDir, "sidecar.jpg")
		src, err := NewMediaFile("testdata/xmp-faces/sidecar.jpg")
		require.NoError(t, err)
		require.NoError(t, src.Copy(jpg, false))
		require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg.xmp", filepath.Join(dstDir, "sidecar.jpg.xmp"), false))

		ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())
		opt := IndexOptionsSingle(cfg)
		opt.DetectFaces = detectFaces
		opt.ImportFaceTags = importFaceTags

		mf, err := NewMediaFile(jpg)
		require.NoError(t, err)

		result := ind.MediaFile(mf, opt, "", "")
		require.True(t, result.Success(), "index must succeed: %v", result.Err)
		require.NotEmpty(t, result.FileUID)

		markers, err := entity.FindMarkers(result.FileUID)
		require.NoError(t, err)
		return markers
	}

	hasXmpName := func(markers entity.Markers, name string) bool {
		for i := range markers {
			if markers[i].MarkerSrc == entity.SrcXmp && markers[i].MarkerName == name {
				return true
			}
		}
		return false
	}

	t.Run("ImportsWhenDetectionDisabled", func(t *testing.T) {
		markers := indexSidecar(t, false, true)
		assert.True(t, hasXmpName(markers, "Cara"), "XMP face tag must import with AI detection off, got %+v", markers)
	})
	t.Run("SkipsWhenToggleOff", func(t *testing.T) {
		markers := indexSidecar(t, false, false)
		assert.False(t, hasXmpName(markers, "Cara"), "no XMP marker may be created when the import toggle is off")
	})
}

// TestIndex_MediaFile_FacesOnlyNothingToUpdate verifies that a faces-only run skips an indexed
// file when neither face detection nor XMP import may run.
func TestIndex_MediaFile_FacesOnlyNothingToUpdate(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	useTestDb(t, "faces-only-nothing")
	cfg := config.NewMinimalTestConfigWithDb("faces-only-nothing", filepath.Join(t.TempDir(), "storage"))
	oldCfg := Config()
	SetConfig(cfg)
	t.Cleanup(func() {
		SetConfig(oldCfg)
		_ = cfg.CloseDb()
		oldCfg.RegisterDb()
	})

	jpg := filepath.Join(cfg.OriginalsPath(), "faces-only", "sidecar.jpg")
	src, err := NewMediaFile("testdata/xmp-faces/sidecar.jpg")
	require.NoError(t, err)
	require.NoError(t, src.Copy(jpg, false))

	ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())

	mf, err := NewMediaFile(jpg)
	require.NoError(t, err)
	result := ind.MediaFile(mf, IndexOptionsSingle(cfg), "", "")
	require.True(t, result.Success(), "initial index must succeed: %v", result.Err)

	opt := IndexOptionsFacesOnly(cfg)
	opt.DetectFaces = false
	opt.ImportFaceTags = false

	mf, err = NewMediaFile(jpg)
	require.NoError(t, err)
	assert.Equal(t, IndexSkipped, ind.MediaFile(mf, opt, "", "").Status)
}

// TestIndex_MediaFile_FacesOnlyRecountsAfterDelete verifies that a faces-only
// re-index recomputes and persists the photo face count when a removed XMP
// region deletes its marker, even though the deletion leaves no unsaved marker.
func TestIndex_MediaFile_FacesOnlyRecountsAfterDelete(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	useTestDb(t, "faces-only-recount")
	cfg := config.NewMinimalTestConfigWithDb("faces-only-recount", filepath.Join(t.TempDir(), "storage"))
	oldCfg := Config()
	SetConfig(cfg)
	t.Cleanup(func() {
		SetConfig(oldCfg)
		_ = cfg.CloseDb()
		oldCfg.RegisterDb()
	})

	dstDir := filepath.Join(cfg.OriginalsPath(), "xmp-faces")
	jpg := filepath.Join(dstDir, "sidecar.jpg")
	xmp := filepath.Join(dstDir, "sidecar.jpg.xmp")
	src, err := NewMediaFile("testdata/xmp-faces/sidecar.jpg")
	require.NoError(t, err)
	require.NoError(t, src.Copy(jpg, false))
	require.NoError(t, fs.Copy("testdata/xmp-faces/sidecar.jpg.xmp", xmp, false))

	ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())

	// Phase 1: import the sidecar's "Cara" region and confirm the face count.
	opt := IndexOptionsSingle(cfg)
	opt.ImportFaceTags = true
	mf, err := NewMediaFile(jpg)
	require.NoError(t, err)
	result := ind.MediaFile(mf, opt, "", "")
	require.True(t, result.Success(), "initial index must succeed: %v", result.Err)
	require.NotEmpty(t, result.PhotoUID)

	markers, err := entity.FindMarkers(result.FileUID)
	require.NoError(t, err)
	require.Len(t, markers, 1, "the sidecar region must import once")

	var before entity.Photo
	require.NoError(t, entity.Db().Where("photo_uid = ?", result.PhotoUID).First(&before).Error)
	require.Equal(t, 1, before.PhotoFaces, "photo face count must reflect the imported marker")

	// Phase 2: empty the sidecar's region list and re-index faces-only. The
	// container still declares that regions are tracked, so the removed region
	// deletes its marker; the count must be recomputed and persisted to 0.
	require.NoError(t, os.WriteFile(xmp, []byte(emptyRegionListXmp), fs.ModeFile)) //nolint:gosec // isolated test path

	facesOpt := IndexOptionsFacesOnly(cfg)
	facesOpt.ImportFaceTags = true
	mf2, err := NewMediaFile(jpg)
	require.NoError(t, err)
	res2 := ind.MediaFile(mf2, facesOpt, "", "")
	require.NotEqual(t, IndexFailed, res2.Status, "faces-only re-index must not fail: %v", res2.Err)

	remaining, err := entity.FindMarkers(result.FileUID)
	require.NoError(t, err)
	assert.Empty(t, remaining, "the removed region's XMP marker must be deleted")

	var after entity.Photo
	require.NoError(t, entity.Db().Where("photo_uid = ?", result.PhotoUID).First(&after).Error)
	assert.Equal(t, 0, after.PhotoFaces, "photo face count must be recomputed after a delete-only faces run")
}

func TestIndex_MediaFile_OriginalNameControlCharacters(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	folder := "originalnamecontrol"
	cfg := newInsta360StackConfig(t, folder, false)
	fileName := filepath.Join(cfg.OriginalsPath(), folder, "20260925_135937_07784010.jpg")
	writeTakenFile(t, cfg, fileName)

	mediaFile, err := NewMediaFile(fileName)
	require.NoError(t, err)

	ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())
	result := ind.UserMediaFile(mediaFile, NewIndexOptions(folder, false, true, true, false, true, cfg), "card/IMG\x1b_1234.jpg", "", entity.OwnerUnknown)
	require.True(t, result.Success(), result.Err)

	var file entity.File
	require.NoError(t, entity.UnscopedDb().First(&file, "file_uid = ?", result.FileUID).Error)
	assert.Equal(t, "card/IMG_1234.jpg", file.OriginalName)

	var photo entity.Photo
	require.NoError(t, entity.UnscopedDb().First(&photo, "photo_uid = ?", result.PhotoUID).Error)
	assert.Equal(t, "card/IMG_1234", photo.OriginalName)
}

// TestIndex_UserMediaFile_Reindex verifies that an unchanged file the files cache does not hold is indexed again, that
// a picture purged automatically is restored through a file that is not its primary, and that a sidecar without a
// picture is skipped.
func TestIndex_UserMediaFile_Reindex(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	useTestDb(t, "index-reindex")

	cfg := config.NewMinimalTestConfigWithDb("index-reindex", filepath.Join(t.TempDir(), "storage"))

	// MediaFile.Root() and the ExifTool cache resolve against the package-level config.
	oldCfg := Config()
	SetConfig(cfg)

	t.Cleanup(func() {
		SetConfig(oldCfg)
		_ = cfg.CloseDb()
		oldCfg.RegisterDb()
		// Cached cameras, lenses and labels hold IDs of the database this test used.
		entity.FlushCaches()
		restoreEmbedder(t)
	})

	convert := NewConvert(cfg)
	ind := NewIndex(cfg, convert, NewFiles(), NewPhotos())

	// The options of an index run without a forced rescan, as the index worker uses them.
	opt := NewIndexOptions("/", false, false, true, false, true, cfg)

	dir := filepath.Join(cfg.OriginalsPath(), "reindex")
	jpgName, xmpName := filepath.Join(dir, "apple-test-2.jpg"), filepath.Join(dir, "apple-test-2.xmp")
	require.NoError(t, fs.Copy("testdata/apple-test-2.jpg", jpgName, false))
	require.NoError(t, fs.Copy("testdata/apple-test-2.xmp", xmpName, false))

	jpg, err := NewMediaFile(jpgName)
	require.NoError(t, err)
	require.NoError(t, jpg.CreateExifToolJson(convert))

	related, err := jpg.RelatedFiles(true)
	require.NoError(t, err)
	require.Len(t, related.Files, 2)

	added := IndexRelated(related, ind, opt)
	require.Equal(t, IndexAdded, added.Status)
	require.NotEmpty(t, added.PhotoUID)

	xmp, err := NewMediaFile(xmpName)
	require.NoError(t, err)

	var xmpFile entity.File
	require.NoError(t, entity.UnscopedDb().First(&xmpFile, "file_name = ?", "reindex/apple-test-2.xmp").Error)
	require.False(t, xmpFile.FilePrimary)
	require.Equal(t, added.PhotoUID, xmpFile.PhotoUID)

	t.Run("CachedFileSkipped", func(t *testing.T) {
		res := ind.MediaFile(jpg, opt, "", "")
		assert.Equal(t, IndexSkipped, res.Status)
	})
	t.Run("UnchangedFileIndexed", func(t *testing.T) {
		// A file the cache does not hold is indexed again, even when it has not changed.
		ind.files.Remove(jpg.RootRelName(), jpg.Root())

		res := ind.MediaFile(jpg, opt, "", "")
		require.NoError(t, res.Err)
		assert.Equal(t, IndexUpdated, res.Status)
		assert.Equal(t, added.PhotoUID, res.PhotoUID)
	})
	t.Run("UnchangedFileIndexedWithRescan", func(t *testing.T) {
		rescan := NewIndexOptions("/", true, false, true, false, true, cfg)

		res := ind.MediaFile(jpg, rescan, "", "")
		require.NoError(t, res.Err)
		assert.Equal(t, IndexUpdated, res.Status)
	})
	t.Run("PurgedPictureRestoredBySidecar", func(t *testing.T) {
		// Set by hand: a purge also deletes the files of a picture, which then count as missing.
		require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", added.PhotoUID).
			UpdateColumns(entity.Values{"photo_quality": -1, "deleted_at": entity.Now()}).Error)

		// The unchanged sidecar is not the primary file of the picture.
		ind.files.Remove(xmp.RootRelName(), xmp.Root())

		res := ind.MediaFile(xmp, opt, "", "")
		require.NoError(t, res.Err)
		assert.Equal(t, IndexUpdated, res.Status)

		var photo entity.Photo
		require.NoError(t, entity.UnscopedDb().First(&photo, "photo_uid = ?", added.PhotoUID).Error)
		assert.False(t, photo.DeletedAt.Valid, "the purged picture must be restored")
	})
	t.Run("SidecarWithoutPictureSkipped", func(t *testing.T) {
		orphanName := filepath.Join(cfg.OriginalsPath(), "reindex-orphan", "orphan.xmp")
		require.NoError(t, fs.Copy("testdata/apple-test-2.xmp", orphanName, false))

		orphan, orphanErr := NewMediaFile(orphanName)
		require.NoError(t, orphanErr)

		res := ind.MediaFile(orphan, opt, "", "")
		assert.Equal(t, IndexSkipped, res.Status)

		var count int64
		require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("file_name = ?", "reindex-orphan/orphan.xmp").Count(&count).Error)
		assert.Zero(t, count)
	})
}
