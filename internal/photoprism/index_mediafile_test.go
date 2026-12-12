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

// TestIndex_MediaFile_JpegFrames verifies new JPEGs and repairs stale animation metadata.
func TestIndex_MediaFile_JpegFrames(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	for _, name := range []string{"Static", "MetadataError", "EmbeddedVideo", "DisabledVideo", "UnreadableVideo", "NoEmbeddedOffset", "NoVisualTrack"} {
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

			if name == "DisabledVideo" {
				require.NoError(t, os.WriteFile(dst+".json", []byte(`[{"ExifToolVersion":13,"MIMEType":"image/jpeg","MotionPhoto":0,"MicroVideo":1,"Duration":2,"VideoFrameRate":24}]`), fs.ModeFile))
			}

			for pass := 0; pass < 2; pass++ {
				mf, err = NewMediaFile(dst)
				require.NoError(t, err)
				require.NoError(t, mf.MetaData().Error)
				switch name {
				case "MetadataError":
					mf.metaData.Error = errors.New("metadata unavailable")
				case "EmbeddedVideo", "UnreadableVideo", "NoEmbeddedOffset", "NoVisualTrack":
					mf.metaData.HasVideoEmbedded = true
					mf.videoOnce.Do(func() {
						mf.videoInfo = video.Info{
							Compatible:  name != "UnreadableVideo",
							VideoOffset: 1024, Frames: 48, FPS: 24, Duration: 2 * time.Second,
							TrackSizes: []video.TrackSize{{Width: 640, Height: 480}},
						}
						switch name {
						case "NoEmbeddedOffset":
							mf.videoInfo.VideoOffset = 0
						case "NoVisualTrack":
							mf.videoInfo.TrackSizes = nil
						}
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
				case "DisabledVideo", "UnreadableVideo", "NoEmbeddedOffset", "NoVisualTrack":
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

// TestIndex_MediaFile_HeicRejectedEmbeddedVideo verifies that a rejected video clears saved HEIC timing.
func TestIndex_MediaFile_HeicRejectedEmbeddedVideo(t *testing.T) {
	useTestDb(t, "heic-embedded-video")
	cfg := config.NewMinimalTestConfigWithDb("heic-embedded-video", t.TempDir())
	cfg.Options().ExifToolBin = "/usr/bin/false"
	oldCfg := Config()
	SetConfig(cfg)
	t.Cleanup(func() {
		SetConfig(oldCfg)
		_ = cfg.CloseDb()
		oldCfg.RegisterDb()
	})

	dst := filepath.Join(cfg.OriginalsPath(), "motion.heic")
	require.NoError(t, fs.Copy("../../assets/samples/iphone_15_pro.heic", dst, false))
	require.NoError(t, os.WriteFile(dst+".json", []byte(`[{"ExifToolVersion":13,"MIMEType":"image/heic","MotionPhoto":1,"Duration":2,"FrameCount":48}]`), fs.ModeFile))

	opt := IndexOptionsSingle(cfg)
	opt.Convert, opt.DetectFaces, opt.ImportFaceTags, opt.GenerateLabels, opt.DetectNsfw = false, false, false, false, false
	ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())

	mf, err := NewMediaFile(dst)
	require.NoError(t, err)
	require.True(t, mf.MetaData().HasVideoEmbedded)
	mf.videoOnce.Do(func() {
		mf.videoInfo = video.Info{
			Compatible: true, VideoOffset: 1024, Duration: 2 * time.Second, FPS: 24, Frames: 48,
			TrackSizes: []video.TrackSize{{Width: 640, Height: 480}},
		}
	})
	res := ind.MediaFile(mf, opt, "", "")
	require.True(t, res.Success(), "%v", res.Err)
	var file entity.File
	require.NoError(t, entity.UnscopedDb().First(&file, "file_uid = ?", res.FileUID).Error)
	require.Equal(t, entity.MediaLive, file.MediaType)
	require.Equal(t, 2*time.Second, file.FileDuration)
	require.Equal(t, float64(24), file.FileFPS)
	require.Equal(t, 48, file.FileFrames)

	opt.Rescan = true
	mf, err = NewMediaFile(dst)
	require.NoError(t, err)
	res = ind.MediaFile(mf, opt, "", "")
	require.True(t, res.Success(), "%v", res.Err)
	require.NoError(t, entity.UnscopedDb().First(&file, file.ID).Error)
	assert.Equal(t, entity.MediaImage, file.MediaType)
	assert.False(t, file.FileVideo)
	assert.False(t, file.IsAnimated())
	assert.Zero(t, file.FileDuration)
	assert.Zero(t, file.FileFPS)
	assert.Zero(t, file.FileFrames)
	var photo entity.Photo
	require.NoError(t, entity.UnscopedDb().First(&photo, file.PhotoID).Error)
	assert.Equal(t, entity.MediaImage, photo.PhotoType)
	assert.False(t, mf.IsAnimatedImage())

	require.NoError(t, os.WriteFile(dst+".json", []byte(`[{"ExifToolVersion":13,"MIMEType":"image/heic","MotionPhoto":1}]`), fs.ModeFile))
	mf, err = NewMediaFile(dst)
	require.NoError(t, err)
	mf.videoOnce.Do(func() {
		mf.videoInfo = video.Info{
			Compatible: true, VideoOffset: 1024, Duration: 2 * time.Second, FPS: 24, Frames: 48,
			TrackSizes: []video.TrackSize{{Width: 640, Height: 480}},
		}
	})
	res = ind.MediaFile(mf, opt, "", "")
	require.True(t, res.Success(), "%v", res.Err)
	require.NoError(t, entity.UnscopedDb().First(&file, file.ID).Error)
	require.Equal(t, entity.MediaLive, file.MediaType)
	require.Equal(t, 2*time.Second, file.FileDuration)
	require.Equal(t, float64(24), file.FileFPS)
	require.Equal(t, 48, file.FileFrames)

	require.NoError(t, os.WriteFile(dst+".json", []byte(`[{"ExifToolVersion":13,"MIMEType":"image/heic","MotionPhoto":0}]`), fs.ModeFile))
	mf, err = NewMediaFile(dst)
	require.NoError(t, err)
	cacheName, err := mf.ExifToolJsonName()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(cacheName), fs.ModeDir))
	require.NoError(t, os.WriteFile(cacheName, []byte(`[{"ExifToolVersion":13,"MIMEType":"image/heic","MicroVideo":1,"Duration":2,"FrameCount":48}]`), fs.ModeFile))
	res = ind.MediaFile(mf, opt, "", "")
	require.True(t, res.Success(), "%v", res.Err)
	require.NoError(t, entity.UnscopedDb().First(&file, file.ID).Error)
	assert.Equal(t, entity.MediaImage, file.MediaType)
	assert.False(t, file.FileVideo)
	assert.False(t, file.IsAnimated())
	assert.Zero(t, file.FileDuration)
	assert.Zero(t, file.FileFPS)
	assert.Zero(t, file.FileFrames)
	require.NoError(t, entity.UnscopedDb().First(&photo, file.PhotoID).Error)
	assert.Equal(t, entity.MediaImage, photo.PhotoType)
	assert.False(t, mf.IsAnimatedImage())

	// A HEIC sequence has its own timing even when Motion Photo is disabled.
	for _, source := range []string{entity.SrcAuto, entity.SrcManual} {
		if source == entity.SrcManual {
			require.NoError(t, entity.UnscopedDb().Model(&photo).Update("type_src", source).Error)
		}
		mf, err = NewMediaFile(dst)
		require.NoError(t, err)
		mf.mimeType = "image/heic-sequence"
		require.True(t, mf.IsAnimatedImage())
		res = ind.MediaFile(mf, opt, "", "")
		require.True(t, res.Success(), "%v", res.Err)
		require.NoError(t, entity.UnscopedDb().First(&file, file.ID).Error)
		assert.Equal(t, 2*time.Second, file.FileDuration)
		assert.Equal(t, 48, file.FileFrames)
		require.NoError(t, entity.UnscopedDb().First(&photo, file.PhotoID).Error)
		assert.Equal(t, entity.MediaAnimated, photo.PhotoType)
		assert.Equal(t, source, photo.TypeSrc)
		assert.Equal(t, 2*time.Second, photo.PhotoDuration)
	}
}
