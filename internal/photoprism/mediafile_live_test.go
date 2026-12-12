package photoprism

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/meta"
	"github.com/photoprism/photoprism/pkg/fs"
)

// TestMatchingLivePhotoMetadata verifies the evidence required to identify a capture.
func TestMatchingLivePhotoMetadata(t *testing.T) {
	date := time.Date(2026, 4, 5, 16, 30, 0, 0, time.UTC)
	image := meta.Data{TakenAt: date, CameraMake: "Apple", CameraModel: "iPhone 14", CameraSerial: "123"}
	for _, tc := range []struct {
		name  string
		movie meta.Data
		match bool
	}{
		{"SameCamera", meta.Data{TakenAt: date.Add(2 * time.Second), CameraModel: " iphone 14 "}, true},
		{"MissingDate", meta.Data{CameraModel: "iPhone 14"}, false},
		{"DifferentDate", meta.Data{TakenAt: date.AddDate(0, 0, 1), CameraModel: "iPhone 14"}, false},
		{"MissingCamera", meta.Data{TakenAt: date}, false},
		{"DifferentModel", meta.Data{TakenAt: date, CameraModel: "iPhone 15"}, false},
		{"DifferentMake", meta.Data{TakenAt: date, CameraMake: "Other", CameraModel: "iPhone 14"}, false},
		{"DifferentSerial", meta.Data{TakenAt: date, CameraModel: "iPhone 14", CameraSerial: "456"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.match, matchingLivePhotoMetadata(image, tc.movie, config.LivePhotoPairMetadata))
		})
	}
	t.Run("AssetIdentifiers", func(t *testing.T) {
		image.LivePhotoID = "11223344-5566-4788-99AA-BBCCDDEEFF00"
		movie := meta.Data{TakenAt: date.AddDate(0, 0, 1), LivePhotoID: "11223344-5566-4788-99aa-bbccddeeff00"}
		assert.True(t, matchingLivePhotoMetadata(image, movie, config.LivePhotoPairApple))
		assert.True(t, matchingLivePhotoMetadata(image, movie, config.LivePhotoPairMetadata))
		movie.LivePhotoID = "11223344-5566-4788-99AA-BBCCDDEEFF01"
		movie.CameraModel = image.CameraModel
		assert.False(t, matchingLivePhotoMetadata(image, movie, config.LivePhotoPairApple))
		assert.False(t, matchingLivePhotoMetadata(image, movie, config.LivePhotoPairMetadata))
	})
}

// TestIndex_MediaFile_LivePhotoPairing checks how the configured pairing mode classifies the same files.
func TestIndex_MediaFile_LivePhotoPairing(t *testing.T) {
	useTestDb(t, "strict-live-photo")
	cfg := config.NewMinimalTestConfigWithDb("strict-live-photo", t.TempDir())
	oldCfg := Config()
	SetConfig(cfg)
	t.Cleanup(func() {
		SetConfig(oldCfg)
		_ = cfg.CloseDb()
		oldCfg.RegisterDb()
	})

	// Synthetic ExifTool output allows the test to run without executing ExifTool.
	cfg.Options().ExifToolBin = "/usr/bin/false"
	imageName := filepath.Join(cfg.OriginalsPath(), "capture.jpg")
	movieName := filepath.Join(cfg.OriginalsPath(), "capture.mov")
	require.NoError(t, fs.Copy("testdata/apple-test-2.jpg", imageName, false))
	require.NoError(t, fs.Copy("../../pkg/media/video/testdata/quicktime-hvc1.mov", movieName, false))

	// cache writes ExifTool metadata under the hash of the corresponding file.
	cache := func(fileName, date string, duration float64, extra string) {
		f, err := NewMediaFile(fileName)
		require.NoError(t, err)
		cacheName, err := f.ExifToolJsonName()
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(filepath.Dir(cacheName), fs.ModeDir))
		content := fmt.Sprintf(`[{"ExifToolVersion":13,"DateTimeOriginal":%q,"Model":"iPhone 14","Duration":%g%s}]`, date, duration, extra)
		require.NoError(t, os.WriteFile(cacheName, []byte(content), fs.ModeFile))
	}

	cache(imageName, "2026:04:05 16:30:00Z", 0, `,"MediaGroupUUID":"11223344-5566-4788-99AA-BBCCDDEEFF00"`)
	cache(movieName, "2026:04:06 16:30:00Z", 2, "")

	opt := IndexOptionsSingle(cfg)
	opt.Convert, opt.DetectFaces, opt.ImportFaceTags, opt.GenerateLabels, opt.DetectNsfw = false, false, false, false, false
	ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())

	// check indexes a fresh MediaFile instance and checks the saved photo type.
	check := func(want, stackUID string) entity.Photo {
		movie, err := NewMediaFile(movieName)
		require.NoError(t, err)
		res := ind.MediaFile(movie, opt, "", stackUID)
		require.True(t, res.Success(), "%v", res.Err)
		var photo entity.Photo
		require.NoError(t, entity.UnscopedDb().First(&photo, "photo_uid = ?", res.PhotoUID).Error)
		assert.Equal(t, want, photo.PhotoType)
		return photo
	}

	cfg.Options().LivePhotoPairing = config.LivePhotoPairLegacy
	assert.Equal(t, 2*time.Second, check(entity.MediaLive, "").PhotoDuration)

	cfg.Options().LivePhotoPairing = config.LivePhotoPairApple
	opt.Rescan = true
	check(entity.MediaVideo, "")

	cache(movieName, "2026:04:05 16:29:59Z", 2, "")
	check(entity.MediaVideo, "")

	cfg.Options().LivePhotoPairing = config.LivePhotoPairMetadata
	check(entity.MediaLive, "")

	cache(movieName, "2026:04:05 16:29:59Z", 2, `,"ContentIdentifier":"11223344-5566-4788-99AA-BBCCDDEEFF01"`)
	check(entity.MediaVideo, "")

	cfg.Options().LivePhotoPairing = config.LivePhotoPairApple
	firstMovie, err := NewMediaFile(movieName)
	require.NoError(t, err)
	duration := firstMovie.VideoInfo().Duration
	require.Positive(t, duration)

	// checkDuration verifies that both records use the probed MOV duration.
	checkDuration := func(cachedDuration float64) {
		t.Helper()
		cache(movieName, "2026:04:06 16:29:59Z", cachedDuration, `,"ContentIdentifier":"11223344-5566-4788-99AA-BBCCDDEEFF00"`)
		photo := check(entity.MediaLive, "")
		var movieFile entity.File
		require.NoError(t, entity.UnscopedDb().First(&movieFile, "photo_uid = ? AND file_name = ?", photo.PhotoUID, "capture.mov").Error)
		assert.Equal(t, duration.Round(10*time.Millisecond), movieFile.FileDuration)
		assert.Equal(t, duration, photo.PhotoDuration)
	}

	// An incremental update must replace the old, longer duration.
	changed := firstMovie.ModTime().Add(2 * time.Second)
	require.NoError(t, os.Chtimes(movieName, changed, changed))
	opt.Rescan = false
	checkDuration(2)

	// A forced rescan also restores timing if both stored values are missing.
	require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("file_name = ?", "capture.mov").Update("file_duration", 0).Error)
	opt.Rescan = true
	checkDuration(0)

	image, err := NewMediaFile(imageName)
	require.NoError(t, err)
	assert.True(t, image.IsLive(0))

	// Add a second capture to the stack, with a different basename and matching asset metadata.
	stack := check(entity.MediaLive, "")
	otherImage := filepath.Join(cfg.OriginalsPath(), "other.jpg")
	otherMovie := filepath.Join(cfg.OriginalsPath(), "other.mov")
	require.NoError(t, fs.Copy("testdata/flash.jpg", otherImage, false))
	require.NoError(t, fs.Copy("../../pkg/media/video/testdata/magicyuv.mov", otherMovie, false))
	cache(otherImage, "2026:04:05 16:30:00Z", 0, `,"MediaGroupUUID":"11223344-5566-4788-99AA-BBCCDDEEFF02"`)
	cache(otherMovie, "2026:04:05 16:30:00Z", 1, `,"ContentIdentifier":"11223344-5566-4788-99AA-BBCCDDEEFF02"`)
	other, err := NewMediaFile(otherMovie)
	require.NoError(t, err)
	require.True(t, other.IsLive(0))
	otherResult := ind.MediaFile(other, opt, "", stack.PhotoUID)
	require.True(t, otherResult.Success(), "%v", otherResult.Err)
	require.Equal(t, stack.PhotoUID, otherResult.PhotoUID)
	var companion entity.File
	require.NoError(t, entity.UnscopedDb().First(&companion, "file_uid = ?", otherResult.FileUID).Error)

	// Rescanning the shorter MOV must keep the longer capture's duration.
	require.Less(t, other.VideoInfo().Duration, duration)
	otherResult = ind.MediaFile(other, opt, "", "")
	require.True(t, otherResult.Success(), "%v", otherResult.Err)
	require.NoError(t, entity.UnscopedDb().First(&stack, stack.ID).Error)
	assert.Equal(t, duration, stack.PhotoDuration)

	// Rescanning an HEIC-led group must preserve another valid pair after the HEIC resets the stack type.
	badImageName := filepath.Join(cfg.OriginalsPath(), "rejected.heic")
	badMovieName := filepath.Join(cfg.OriginalsPath(), "rejected.mov")
	require.NoError(t, fs.Copy("../../assets/samples/iphone_15_pro.heic", badImageName, false))
	// An empty QuickTime free box gives this capture a distinct file hash.
	clip, err := os.ReadFile("../../pkg/media/video/testdata/quicktime-hvc1.mov")
	require.NoError(t, err)
	require.NoError(t, fs.WriteFile(badMovieName, append(clip, "\x00\x00\x00\x08free"...), fs.ModeFile))
	validID := "11223344-5566-4788-99AA-BBCCDDEEFF03"
	cache(badImageName, "2026:04:05 16:30:00Z", 0, `,"MIMEType":"image/heic","MediaGroupUUID":"`+validID+`"`)
	cache(badMovieName, "2026:04:05 16:30:00Z", 2, `,"ContentIdentifier":"`+validID+`"`)
	badImage, err := NewMediaFile(badImageName)
	require.NoError(t, err)
	badImageResult := ind.MediaFile(badImage, opt, "", stack.PhotoUID)
	require.True(t, badImageResult.Success(), "%v", badImageResult.Err)
	badMovie, err := NewMediaFile(badMovieName)
	require.NoError(t, err)
	require.True(t, badMovie.IsLive(0))
	badMovieResult := ind.MediaFile(badMovie, opt, "", stack.PhotoUID)
	require.True(t, badMovieResult.Success(), "%v", badMovieResult.Err)

	cache(badMovieName, "2026:04:05 16:30:00Z", 2, `,"ContentIdentifier":"11223344-5566-4788-99AA-BBCCDDEEFF04"`)
	badImage, err = NewMediaFile(badImageName)
	require.NoError(t, err)
	badMovie, err = NewMediaFile(badMovieName)
	require.NoError(t, err)
	require.False(t, badMovie.IsLive(0))
	rescan := IndexRelated(RelatedFiles{Main: badImage, Files: MediaFiles{badMovie}}, ind, opt)
	require.True(t, rescan.Success(), "%v", rescan.Err)
	var afterRescan entity.Photo
	require.NoError(t, entity.UnscopedDb().First(&afterRescan, "photo_uid = ?", stack.PhotoUID).Error)
	require.Equal(t, entity.MediaLive, afterRescan.PhotoType)

	// A separate still image can be indexed last in the same stack.
	stillName := filepath.Join(cfg.OriginalsPath(), "still.jpg")
	require.NoError(t, fs.Copy("../../assets/samples/limes.jpg", stillName, false))
	still, err := NewMediaFile(stillName)
	require.NoError(t, err)
	stillResult := ind.MediaFile(still, opt, "", stack.PhotoUID)
	require.True(t, stillResult.Success(), "%v", stillResult.Err)
	still, err = NewMediaFile(stillName)
	require.NoError(t, err)
	stillResult = ind.MediaFile(still, opt, "", "")
	require.True(t, stillResult.Success(), "%v", stillResult.Err)
	require.NoError(t, entity.UnscopedDb().First(&afterRescan, "photo_uid = ?", stack.PhotoUID).Error)
	assert.Equal(t, entity.MediaLive, afterRescan.PhotoType)
	assert.Positive(t, afterRescan.PhotoDuration)

	// A RAW file indexed last restores duration from the MOV when its saved duration is missing.
	require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("photo_uid = ? AND file_name IN ?", stack.PhotoUID, []string{"capture.mov", "other.mov"}).Update("file_duration", 0).Error)
	other, err = NewMediaFile(otherMovie)
	require.NoError(t, err)
	wantDuration := max(firstMovie.VideoInfo().Duration, other.VideoInfo().Duration)
	require.Positive(t, wantDuration)
	rawName := filepath.Join(cfg.OriginalsPath(), "still.dng")
	require.NoError(t, fs.Copy("../../assets/samples/canon_eos_6d.dng", rawName, false))
	raw, err := NewMediaFile(rawName)
	require.NoError(t, err)
	rawResult := ind.MediaFile(raw, opt, "", stack.PhotoUID)
	require.True(t, rawResult.Success(), "%v", rawResult.Err)
	raw, err = NewMediaFile(rawName)
	require.NoError(t, err)
	rawResult = ind.MediaFile(raw, opt, "", "")
	require.True(t, rawResult.Success(), "%v", rawResult.Err)
	require.NoError(t, entity.UnscopedDb().First(&afterRescan, "photo_uid = ?", stack.PhotoUID).Error)
	assert.Equal(t, entity.MediaLive, afterRescan.PhotoType)
	assert.Equal(t, wantDuration, afterRescan.PhotoDuration)

	// Reject the first pair and preserve the stack type in both rescan paths.
	cache(movieName, "2026:04:06 16:29:59Z", 2, `,"ContentIdentifier":"11223344-5566-4788-99AA-BBCCDDEEFF01"`)
	check(entity.MediaLive, "")
	check(entity.MediaLive, stack.PhotoUID)

	require.NoError(t, companion.Updates(entity.Values{"FileMissing": true}))
	check(entity.MediaVideo, stack.PhotoUID)

	require.NoError(t, companion.Updates(entity.Values{"FileMissing": false}))
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("id = ?", stack.ID).Update("photo_type", entity.MediaLive).Error)
	require.NoError(t, entity.UnscopedDb().Model(&companion).Update("deleted_at", entity.Now()).Error)
	check(entity.MediaVideo, stack.PhotoUID)

	cfg.Options().LivePhotoPairing = config.LivePhotoPairOff
	assert.False(t, image.IsLive(0))
	check(entity.MediaVideo, "")

	// Legacy mode does not pair long or unknown-duration videos during an image rescan.
	cfg.Options().LivePhotoPairing = config.LivePhotoPairLegacy
	require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("file_uid = ?", badMovieResult.FileUID).Update("file_duration", 10*time.Second).Error)
	require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("photo_uid = ? AND file_name = ?", stack.PhotoUID, "capture.mov").Update("file_duration", 0).Error)
	still, err = NewMediaFile(stillName)
	require.NoError(t, err)
	stillResult = ind.MediaFile(still, opt, "", "")
	require.True(t, stillResult.Success(), "%v", stillResult.Err)
	require.NoError(t, entity.UnscopedDb().First(&afterRescan, "photo_uid = ?", stack.PhotoUID).Error)
	assert.NotEqual(t, entity.MediaLive, afterRescan.PhotoType)
	cfg.Options().LivePhotoPairing = config.LivePhotoPairOff

	motionName := filepath.Join(cfg.OriginalsPath(), "motion.jpg")
	require.NoError(t, fs.Copy("../../assets/samples/samsung-motion-photo.jpg", motionName, false))
	cache(motionName, "", 0, `,"MIMEType":"image/jpeg","MotionPhoto":1`)
	motion, err := NewMediaFile(motionName)
	require.NoError(t, err)
	assert.True(t, motion.IsLive(0))

	cache(motionName, "", 0, `,"MIMEType":"image/jpeg","MotionPhoto":0,"MicroVideo":1`)
	motion, err = NewMediaFile(motionName)
	require.NoError(t, err)
	assert.False(t, motion.IsLive(0))

	// Recover an embedded video's duration when its file record has none.
	cache(motionName, "", 0, `,"MIMEType":"image/jpeg","MotionPhoto":1`)
	motion, err = NewMediaFile(motionName)
	require.NoError(t, err)
	info := motion.VideoInfo()
	require.True(t, isMotionPhotoVideo(info))
	motionFile := entity.File{PhotoID: stack.ID, PhotoUID: stack.PhotoUID, FileRoot: entity.RootOriginals, FileName: "motion.jpg", FileVideo: true, MediaType: entity.MediaLive}
	require.NoError(t, motionFile.Create())

	// checkStill rescans only the still and checks the saved state of the stack.
	checkStill := func(wantType string, wantDuration time.Duration) {
		t.Helper()
		still, err := NewMediaFile(stillName)
		require.NoError(t, err)
		result := ind.MediaFile(still, opt, "", "")
		require.True(t, result.Success(), "%v", result.Err)
		var saved entity.Photo
		require.NoError(t, entity.UnscopedDb().First(&saved, stack.ID).Error)
		assert.Equal(t, wantType, saved.PhotoType)
		assert.Equal(t, wantDuration, saved.PhotoDuration)
	}
	checkStill(entity.MediaLive, info.Duration)

	// A partial rescan may need to rebuild the other image's metadata cache.
	cacheName, err := motion.ExifToolJsonName()
	require.NoError(t, err)
	require.NoError(t, os.Remove(cacheName))
	useExifToolStub(t, cfg, `echo '[{"ExifToolVersion":13,"MIMEType":"image/jpeg","MotionPhoto":1}]'`)
	checkStill(entity.MediaLive, info.Duration)
	assert.True(t, exifToolCacheValid(cacheName))

	// A rescan can run before cleanup marks a missing image.
	require.NoError(t, motionFile.Updates(entity.Values{"FileDuration": 2 * time.Second}))
	cache(motionName, "", 0, `,"MIMEType":"image/jpeg","MotionPhoto":0,"MicroVideo":1`)
	checkStill(entity.MediaImage, 0)
	cache(motionName, "", 0, `,"MIMEType":"image/jpeg","MotionPhoto":1`)
	checkStill(entity.MediaLive, info.Duration)
	require.NoError(t, os.Remove(motionName))
	checkStill(entity.MediaImage, 0)

	// An unpaired MOV must not set the duration of an embedded clip in either order.
	cache(movieName, "2026:04:06 16:29:59Z", 2, `,"ContentIdentifier":"11223344-5566-4788-99AA-BBCCDDEEFF00"`)
	check(entity.MediaVideo, "")
	shortName := filepath.Join(cfg.OriginalsPath(), "short.jpg")
	require.NoError(t, fs.Copy("../../pkg/media/video/testdata/image-isom-avc1.jpg", shortName, false))
	cache(shortName, "", 0, `,"MIMEType":"image/jpeg","MotionPhoto":1`)
	short, err := NewMediaFile(shortName)
	require.NoError(t, err)
	require.True(t, isMotionPhotoVideo(short.VideoInfo()))
	require.Less(t, short.VideoInfo().Duration, duration)
	result := ind.MediaFile(short, opt, "", stack.PhotoUID)
	require.True(t, result.Success(), "%v", result.Err)
	require.Equal(t, stack.PhotoUID, result.PhotoUID)
	require.NoError(t, entity.UnscopedDb().First(&afterRescan, stack.ID).Error)
	assert.Equal(t, short.VideoInfo().Duration, afterRescan.PhotoDuration)

	// Rescanning an embedded clip last must preserve a longer paired MOV.
	cfg.Options().LivePhotoPairing = config.LivePhotoPairApple
	result = ind.MediaFile(short, opt, "", "")
	require.True(t, result.Success(), "%v", result.Err)
	require.NoError(t, entity.UnscopedDb().First(&afterRescan, stack.ID).Error)
	assert.Equal(t, entity.MediaLive, afterRescan.PhotoType)
	assert.Equal(t, entity.SrcFile, afterRescan.TypeSrc)
	assert.Equal(t, duration, afterRescan.PhotoDuration)

	// With pairing off, both scan orders use the exact embedded duration.
	cfg.Options().LivePhotoPairing = config.LivePhotoPairOff
	result = ind.MediaFile(short, opt, "", "")
	require.True(t, result.Success(), "%v", result.Err)
	require.NoError(t, entity.UnscopedDb().First(&afterRescan, stack.ID).Error)
	assert.Equal(t, short.VideoInfo().Duration, afterRescan.PhotoDuration)
	assert.Equal(t, short.VideoInfo().Duration, check(entity.MediaLive, stack.PhotoUID).PhotoDuration)
	checkStill(entity.MediaLive, short.VideoInfo().Duration)
}
