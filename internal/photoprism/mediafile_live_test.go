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
	check(entity.MediaLive, "")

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
	cache(movieName, "2026:04:06 16:29:59Z", 2, `,"ContentIdentifier":"11223344-5566-4788-99AA-BBCCDDEEFF00"`)
	check(entity.MediaLive, "")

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

	// Rescanning an HEIC-led group must preserve another valid pair after the HEIC resets the stack type.
	badImageName := filepath.Join(cfg.OriginalsPath(), "rejected.heic")
	badMovieName := filepath.Join(cfg.OriginalsPath(), "rejected.mov")
	require.NoError(t, fs.Copy("../../assets/samples/iphone_15_pro.heic", badImageName, false))
	require.NoError(t, fs.Copy("../../pkg/media/video/testdata/quicktime-hvc1.mov", badMovieName, false))
	f, err := os.OpenFile(badMovieName, os.O_APPEND|os.O_WRONLY, 0)
	require.NoError(t, err)
	_, err = f.Write([]byte("distinct capture"))
	require.NoError(t, err)
	require.NoError(t, f.Close())
	validID := "11223344-5566-4788-99AA-BBCCDDEEFF03"
	cache(badImageName, "2026:04:05 16:30:00Z", 0, `,"MIMEType":"image/heic","MediaGroupUUID":"`+validID+`"`)
	cache(badMovieName, "2026:04:05 16:30:00Z", 2, `,"ContentIdentifier":"`+validID+`"`)
	badImage, err := NewMediaFile(badImageName)
	require.NoError(t, err)
	badImageResult := ind.MediaFile(badImage, opt, "", stack.PhotoUID)
	require.True(t, badImageResult.Success(), "%v", badImageResult.Err)
	badMovie, err := NewMediaFile(badMovieName)
	require.NoError(t, err)
	badMovieResult := ind.MediaFile(badMovie, opt, "", stack.PhotoUID)
	require.True(t, badMovieResult.Success(), "%v", badMovieResult.Err)

	cache(badMovieName, "2026:04:05 16:30:00Z", 2, `,"ContentIdentifier":"11223344-5566-4788-99AA-BBCCDDEEFF04"`)
	badImage, err = NewMediaFile(badImageName)
	require.NoError(t, err)
	badMovie, err = NewMediaFile(badMovieName)
	require.NoError(t, err)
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
	firstMovie, err := NewMediaFile(movieName)
	require.NoError(t, err)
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
	found, duration := otherLiveFiles(&stack, 0)
	assert.True(t, found)
	assert.Equal(t, info.Duration, duration)
	still, err = NewMediaFile(stillName)
	require.NoError(t, err)
	stillResult = ind.MediaFile(still, opt, "", "")
	require.True(t, stillResult.Success(), "%v", stillResult.Err)
	require.NoError(t, entity.UnscopedDb().First(&afterRescan, "photo_uid = ?", stack.PhotoUID).Error)
	assert.Equal(t, entity.MediaLive, afterRescan.PhotoType)
	assert.Equal(t, info.Duration, afterRescan.PhotoDuration)
}
