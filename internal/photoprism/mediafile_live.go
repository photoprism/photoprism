package photoprism

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/meta"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/media/video"
)

// matchesLivePhotoFile checks the name and independent capture metadata of a possible Live Photo companion.
func (m *MediaFile) matchesLivePhotoFile(fileName, mode string) bool {
	// Finder candidates can include generated previews such as IMG_1234.mov.jpg.
	stem := strings.TrimSuffix(m.FileName(), filepath.Ext(m.FileName()))
	otherStem := strings.TrimSuffix(fileName, filepath.Ext(fileName))
	if !strings.EqualFold(stem, otherStem) {
		return false
	}

	other, err := NewMediaFile(fileName)
	if err != nil || other.Empty() || m.Empty() || other.CheckType() != nil || m.CheckType() != nil {
		return false
	}

	image, movie := m, other
	if m.IsMov() {
		image, movie = other, m
	}

	info := movie.VideoInfo()
	if info.VideoOffset != 0 || info.Duration <= 0 || info.Duration > media.LiveMaxDuration || len(info.TrackSizes) == 0 {
		return false
	}

	convert := NewConvert(Config())
	return matchingLivePhotoMetadata(image.livePhotoMetadata(convert), movie.livePhotoMetadata(convert), mode)
}

// isMotionPhotoVideo reports whether probing found a visual track in an embedded video.
func isMotionPhotoVideo(info video.Info) bool {
	return info.Compatible && info.VideoOffset > 0 && info.Duration > 0 && len(info.TrackSizes) > 0
}

// livePhotoMetadata reads embedded metadata without merging sidecars shared by files of the same name.
func (m *MediaFile) livePhotoMetadata(convert *Convert) meta.Data {
	if cacheName, err := convert.ToJson(m, false); err == nil && cacheName != "" {
		if data, err := meta.JSON(cacheName, ""); err == nil {
			return data
		}
	}

	return meta.Data{}
}

// matchingLivePhotoMetadata compares Apple's capture identifiers or checks the optional metadata fallback.
func matchingLivePhotoMetadata(image, movie meta.Data, mode string) bool {
	imageID, movieID := strings.TrimSpace(image.LivePhotoID), strings.TrimSpace(movie.LivePhotoID)
	if imageID == "" {
		imageID = strings.TrimSpace(image.MediaGroupUUID)
	}
	if imageID != "" && movieID != "" {
		return strings.EqualFold(imageID, movieID)
	}
	if mode != config.LivePhotoPairMetadata ||
		image.TakenAt.IsZero() || movie.TakenAt.IsZero() || image.TakenAt.Sub(movie.TakenAt).Abs() > media.LiveMaxDuration {
		return false
	}

	imageModel, movieModel := strings.TrimSpace(image.CameraModel), strings.TrimSpace(movie.CameraModel)
	if imageModel == "" || movieModel == "" || !strings.EqualFold(imageModel, movieModel) {
		return false
	}

	for _, pair := range [][2]string{
		{image.CameraMake, movie.CameraMake},
		{image.CameraSerial, movie.CameraSerial},
	} {
		a, b := strings.TrimSpace(pair[0]), strings.TrimSpace(pair[1])
		if a != "" && b != "" && !strings.EqualFold(a, b) {
			return false
		}
	}

	return true
}

// otherLiveDuration returns the longest verified duration of another live capture in the stack.
func (ind *Index) otherLiveDuration(photo *entity.Photo, fileID uint) (duration time.Duration) {
	if !photo.HasID() {
		return 0
	}

	legacy := Config().LivePhotoPairing() == config.LivePhotoPairLegacy
	for _, file := range photo.AllFiles() {
		if file.ID == fileID || file.FileMissing || file.DeletedAt.Valid || !file.FileVideo {
			continue
		}

		other, err := NewMediaFile(FileName(file.FileRoot, file.FileName))
		if err != nil {
			continue
		}

		// Cleanup can run after the rescan, so check the current file before restoring its timing.
		fileDuration := file.FileDuration
		switch {
		case file.MediaType == entity.MediaLive:
			// A partial rescan may not visit the directory with this image.
			if jsonErr := other.CreateExifToolJson(ind.convert); jsonErr != nil {
				log.Warnf("index: %s", clean.Error(jsonErr))
			}
			if !other.MetaData().HasVideoEmbedded {
				continue
			}
			info := other.VideoInfo()
			if !isMotionPhotoVideo(info) {
				continue
			}
			fileDuration = info.Duration
		case other.IsMov() && (!legacy || fileDuration > 0) && other.IsLive(fileDuration):
			if !legacy {
				fileDuration = other.VideoInfo().Duration
			}
		default:
			continue
		}

		duration = max(duration, fileDuration)
	}

	return duration
}
