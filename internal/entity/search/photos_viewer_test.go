package search

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search/viewer"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestPhoto_ViewerResult(t *testing.T) {
	uid := rnd.GenerateUID(entity.PhotoUID)
	imgHash := "img-hash"
	videoHash := "video-hash"
	taken := time.Date(2024, 5, 1, 15, 4, 5, 0, time.UTC)

	photo := Photo{
		PhotoUID:      uid,
		PhotoType:     entity.MediaVideo,
		PhotoTitle:    "Sunset",
		PhotoCaption:  "Golden hour",
		PhotoLat:      12.34,
		PhotoLng:      56.78,
		TakenAtLocal:  taken,
		TimeZone:      "UTC",
		PhotoFavorite: true,
		PhotoDuration: 5 * time.Second,
		FileHash:      imgHash,
		FileWidth:     800,
		FileHeight:    600,
		OriginalName:  "camera/sunset.mov",
		Files: []entity.File{
			{
				FileVideo:      true,
				MediaType:      entity.MediaVideo,
				FileHash:       videoHash,
				FileCodec:      "avc1",
				FileMime:       header.ContentTypeMp4AvcMain,
				FileWidth:      1920,
				FileHeight:     1080,
				FileProjection: "equirectangular",
			},
		},
	}

	result := photo.ViewerResult("/content", "/api/v1", "preview-token", "download-token")

	assert.Equal(t, uid, result.UID)
	assert.Equal(t, entity.MediaVideo, result.Type)
	assert.Equal(t, "Sunset", result.Title)
	assert.Equal(t, "Golden hour", result.Caption)
	assert.Equal(t, 12.34, result.Lat)
	assert.Equal(t, 56.78, result.Lng)
	assert.Equal(t, taken, result.TakenAtLocal)
	assert.Equal(t, "UTC", result.TimeZone)
	assert.True(t, result.Favorite)
	assert.True(t, result.Playable)
	assert.Equal(t, 5*time.Second, result.Duration)
	assert.Equal(t, videoHash, result.Hash)
	assert.Equal(t, imgHash, result.PreviewHash)
	assert.Equal(t, "avc1", result.Codec)
	assert.Equal(t, header.ContentTypeMp4AvcMain, result.Mime)
	assert.Equal(t, 1920, result.Width)
	assert.Equal(t, 1080, result.Height)
	assert.Equal(t, "equirectangular", result.Projection)
	if assert.NotNil(t, result.Thumbs) {
		assert.NotNil(t, result.Thumbs.Fit720)
	}
	assert.Equal(t, "/api/v1/dl/img-hash?t=download-token", result.DownloadUrl)
	assert.Equal(t, "sunset.mov", result.OriginalName)
	assert.Empty(t, photo.ViewerResult("/content", "/api/v1", "preview-token", "").OriginalName)
}

// TestPhoto_ViewerResult_FisheyeRaw checks that the frame, projection, and thumbnails agree.
func TestPhoto_ViewerResult_FisheyeRaw(t *testing.T) {
	photo := Photo{
		PhotoUID:       rnd.GenerateUID(entity.PhotoUID),
		PhotoType:      entity.MediaRaw,
		PhotoPanorama:  true,
		FileHash:       "primary-jpeg",
		FileMime:       "image/jpeg",
		FileCodec:      "jpeg",
		FileWidth:      5760,
		FileHeight:     2880,
		FileProjection: "equirectangular",
		FilePrimary:    true,
		Files: []entity.File{
			{MediaType: entity.MediaImage, FileHash: "primary-jpeg", FileMime: "image/jpeg", FileCodec: "jpeg", FileWidth: 5760, FileHeight: 2880, FileProjection: "equirectangular", FilePrimary: true},
			{MediaType: entity.MediaRaw, FileHash: "fisheye-dng", FileMime: "image/x-raw", FileCodec: "raw", FileWidth: 3264, FileHeight: 6528, FileProjection: "dual-fisheye"},
		},
	}

	result := photo.ViewerResult("/content", "/api/v1", "preview-token", "download-token")

	assert.Equal(t, entity.MediaRaw, result.Type)
	assert.True(t, result.Panorama)
	assert.False(t, result.Playable)
	assert.Equal(t, "equirectangular", result.Projection)
	assert.Equal(t, 5760, result.Width)
	assert.Equal(t, 2880, result.Height)
	assert.Equal(t, float64(2), float64(result.Width)/float64(result.Height))
	assert.Equal(t, "primary-jpeg", result.Hash)
	assert.Equal(t, "jpeg", result.Codec)
	assert.Equal(t, "image/jpeg", result.Mime)
	if assert.NotNil(t, result.Thumbs) && assert.NotNil(t, result.Thumbs.Fit720) {
		assert.Equal(t, 720, result.Thumbs.Fit720.W)
		assert.Equal(t, 360, result.Thumbs.Fit720.H)
		assert.Equal(t, "/content/t/primary-jpeg/preview-token/fit_720", result.Thumbs.Fit720.Src)
	}
	assert.Equal(t, "/api/v1/dl/primary-jpeg?t=download-token", result.DownloadUrl)
}

func TestPhotoResults_ViewerFormatting(t *testing.T) {
	uid1 := rnd.GenerateUID(entity.PhotoUID)
	uid2 := rnd.GenerateUID(entity.PhotoUID)

	photos := PhotoResults{
		{PhotoUID: uid1},
		{PhotoUID: uid2},
	}

	results := photos.ViewerResults("/content", "/api", "preview", "download")
	assert.Len(t, results, 2)
	assert.Equal(t, uid1, results[0].UID)
	assert.Equal(t, uid2, results[1].UID)

	data, err := photos.ViewerJSON("/content", "/api", "preview", "download")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var parsed viewer.Results
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("failed to unmarshal viewer json: %v", err)
	}

	assert.Len(t, parsed, 2)
	assert.Equal(t, uid1, parsed[0].UID)
	assert.Equal(t, uid2, parsed[1].UID)
}

func TestGeoResult_ViewerResult(t *testing.T) {
	uid := rnd.GenerateUID(entity.PhotoUID)
	taken := time.Date(2023, 3, 14, 9, 26, 53, 0, time.UTC)

	geo := GeoResult{
		PhotoUID:      uid,
		PhotoType:     entity.MediaImage,
		PhotoTitle:    "Mountains",
		PhotoCaption:  "Snow peaks",
		PhotoLat:      -12.34,
		PhotoLng:      78.9,
		TakenAtLocal:  taken,
		TimeZone:      "Europe/Berlin",
		PhotoFavorite: false,
		PhotoDuration: 0,
		FileHash:      "img-hash",
		OriginalName:  "camera/mountains.jpg",
		FileCodec:     "jpeg",
		FileMime:      header.ContentTypeJpeg,
		FileWidth:     1024,
		FileHeight:    768,
	}

	result := geo.ViewerResult("/content", "/api", "preview", "download")

	assert.Equal(t, uid, result.UID)
	assert.Equal(t, "mountains.jpg", result.OriginalName)
	assert.Empty(t, geo.ViewerResult("/content", "/api", "preview", "").OriginalName)
	assert.Equal(t, geo.FileHash, result.PreviewHash)
	assert.Equal(t, entity.MediaImage, result.Type)
	assert.Equal(t, "Mountains", result.Title)
	assert.Equal(t, "Snow peaks", result.Caption)
	assert.Equal(t, -12.34, result.Lat)
	assert.Equal(t, 78.9, result.Lng)
	assert.Equal(t, taken, result.TakenAtLocal)
	assert.Equal(t, "Europe/Berlin", result.TimeZone)
	assert.False(t, result.Favorite)
	assert.False(t, result.Playable)
	assert.Equal(t, "img-hash", result.Hash)
	assert.Equal(t, "jpeg", result.Codec)
	assert.Equal(t, header.ContentTypeJpeg, result.Mime)
	assert.Equal(t, 1024, result.Width)
	assert.Equal(t, 768, result.Height)
	if assert.NotNil(t, result.Thumbs) {
		assert.NotNil(t, result.Thumbs.Fit720)
	}
	assert.Equal(t, "/api/dl/img-hash?t=download", result.DownloadUrl)
}

func TestGeoResults_ViewerJSON(t *testing.T) {
	uid1 := rnd.GenerateUID(entity.PhotoUID)
	uid2 := rnd.GenerateUID(entity.PhotoUID)

	items := GeoResults{
		{PhotoUID: uid1, FileHash: "hash1"},
		{PhotoUID: uid2, FileHash: "hash2"},
	}

	data, err := items.ViewerJSON("/content", "/api", "preview", "download")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var parsed viewer.Results
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("failed to unmarshal viewer json: %v", err)
	}

	assert.Len(t, parsed, 2)
	assert.Equal(t, uid1, parsed[0].UID)
	assert.Equal(t, uid2, parsed[1].UID)
}

func TestPhotosViewerResults(t *testing.T) {
	fixture := entity.PhotoFixtures.Get("19800101_000002_D640C559")
	form := form.SearchPhotos{
		UID:     fixture.PhotoUID,
		Count:   1,
		Primary: true,
	}

	results, count, err := PhotosViewerResults(form, "/content", "/api", "preview", "download")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assert.Greater(t, count, 0)
	if assert.NotEmpty(t, results) {
		assert.Equal(t, fixture.PhotoUID, results[0].UID)
		assert.NotNil(t, results[0].Thumbs)
		assert.NotEmpty(t, results[0].PreviewHash)
		assert.Equal(t, "exampleFileNameOriginal.jpg", results[0].OriginalName)
	}

	results, _, err = PhotosViewerResults(form, "/content", "/api", "preview", "")
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Empty(t, results[0].OriginalName)
}

// TestPhotosColsView checks that only the viewer selects the additional file metadata.
func TestPhotosColsView(t *testing.T) {
	for _, column := range []string{
		"files.file_root", "files.file_type", "files.file_sidecar", "files.file_missing",
		"files.file_duration", "files.file_frames", "files.file_name", "files.original_name",
	} {
		assert.NotContains(t, strings.Split(GeoCols, ", "), column)
		assert.Contains(t, strings.Split(PhotosColsView, ", "), column)
	}
}

// TestViewerFileName checks basename selection with uploaded and indexed paths.
func TestViewerFileName(t *testing.T) {
	for _, tc := range []struct{ name, original, indexed, want string }{
		{"Original", "camera/upload.jpg", "2024/indexed.jpg", "upload.jpg"},
		{"Indexed", "", "2024/indexed.jpg", "indexed.jpg"},
		{"Empty", "", "", ""},
		{"Windows", `C:\photos\upload.jpg`, "", "upload.jpg"},
		{"Traversal", "../../private/upload.jpg", "", "upload.jpg"},
		{"ParentComponent", "camera/..", "2024/indexed.jpg", "indexed.jpg"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, viewerFileName(tc.original, tc.indexed))
		})
	}
}

// TestViewerOriginalName checks that viewer basenames prefer the relevant original file.
func TestViewerOriginalName(t *testing.T) {
	photo := Photo{
		PhotoType:    entity.MediaLive,
		FileName:     "previews/IMG_0003.heic.jpg",
		OriginalName: "",
		Files: []entity.File{
			{FileRoot: entity.RootOriginals, FileName: "private/clip.mov", MediaType: entity.MediaVideo},
			{FileRoot: entity.RootOriginals, FileName: "camera/still.heic", OriginalName: `Phone\IMG_0003.heic`, MediaType: entity.MediaImage},
		},
	}
	t.Run("LiveOriginal", func(t *testing.T) {
		assert.Equal(t, "IMG_0003.heic", photo.viewerOriginalName())
	})
	t.Run("UnavailableOriginal", func(t *testing.T) {
		original := photo.Files[1]
		for _, f := range []entity.File{
			{FileRoot: entity.RootSidecar},
			{FileRoot: entity.RootOriginals, FileSidecar: true},
			{FileRoot: entity.RootOriginals, FileMissing: true},
		} {
			photo.Files[1] = original
			photo.Files[1].FileRoot = f.FileRoot
			photo.Files[1].FileSidecar = f.FileSidecar
			photo.Files[1].FileMissing = f.FileMissing
			assert.Equal(t, "IMG_0003.heic.jpg", photo.viewerOriginalName(), f)
		}
		photo.Files[1] = original
	})
	t.Run("AnimatedFrames", func(t *testing.T) {
		animated := Photo{PhotoType: entity.MediaAnimated, FileName: "preview.jpg", Files: []entity.File{
			{FileRoot: entity.RootOriginals, MediaType: entity.MediaImage, FileName: "other.png", FileFrames: 1},
			{FileRoot: entity.RootOriginals, MediaType: entity.MediaImage, FileName: "camera/loop.png", FileFrames: 2},
		}}
		assert.Equal(t, "loop.png", animated.viewerOriginalName())
	})
}
