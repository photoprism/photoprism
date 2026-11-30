package workers

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/entity/sortby"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/internal/mutex"
)

// setVisionPageSize sets the number of search results the vision workers read per query for the duration of a test.
func setVisionPageSize(t *testing.T, size int) {
	t.Helper()

	prev := visionPageSize
	visionPageSize = size
	t.Cleanup(func() { visionPageSize = prev })
}

// visionPictureUIDs returns the photo UIDs of the pictures in their order.
func visionPictureUIDs(pictures []visionPicture) (uids []string) {
	for _, picture := range pictures {
		uids = append(uids, picture.UID)
	}

	return uids
}

func TestFindVisionPictures(t *testing.T) {
	all, err := findVisionPictures(form.SearchPhotos{}, 0)
	require.NoError(t, err)
	require.Greater(t, len(all), 10)

	t.Run("Pages", func(t *testing.T) {
		setVisionPageSize(t, 3)

		pictures, findErr := findVisionPictures(form.SearchPhotos{}, 0)
		require.NoError(t, findErr)
		assert.Equal(t, visionPictureUIDs(all), visionPictureUIDs(pictures))
	})
	t.Run("Count", func(t *testing.T) {
		setVisionPageSize(t, 3)

		pictures, findErr := findVisionPictures(form.SearchPhotos{}, 7)
		require.NoError(t, findErr)
		assert.Equal(t, visionPictureUIDs(all[:7]), visionPictureUIDs(pictures))
	})
	t.Run("CountAboveMatches", func(t *testing.T) {
		pictures, findErr := findVisionPictures(form.SearchPhotos{}, len(all)+100)
		require.NoError(t, findErr)
		assert.Len(t, pictures, len(all))
	})
	t.Run("Filter", func(t *testing.T) {
		photo := entity.PhotoFixtures.Get("Photo02")

		pictures, findErr := findVisionPictures(form.SearchPhotos{Query: "uid:" + photo.PhotoUID}, 0)
		require.NoError(t, findErr)
		require.Len(t, pictures, 1)
		assert.Equal(t, photo.PhotoUID, pictures[0].UID)
		assert.NotEmpty(t, pictures[0].FileName)
		assert.NotEmpty(t, pictures[0].FileRoot)
	})
	t.Run("Duplicates", func(t *testing.T) {
		// A filter that includes other files than the primary one returns several results per picture,
		// so with one result per page, some pages only repeat a picture.
		frm := form.SearchPhotos{Query: "primary:false"}
		unique, findErr := findVisionPictures(frm, 0)
		require.NoError(t, findErr)

		setVisionPageSize(t, 1)

		pictures, findErr := findVisionPictures(frm, 0)
		require.NoError(t, findErr)

		// The fixtures include pictures with several files, so the search returns more rows than pictures.
		rows, _, searchErr := search.Photos(form.SearchPhotos{Query: frm.Query, Primary: true, Order: sortby.Added})
		require.NoError(t, searchErr)
		require.Greater(t, len(rows), len(unique))

		uids := visionPictureUIDs(pictures)
		assert.Equal(t, visionPictureUIDs(unique), uids)
		assert.Len(t, slices.Compact(slices.Sorted(slices.Values(uids))), len(uids))
		assert.Subset(t, uids, visionPictureUIDs(all))
	})
	t.Run("UidFilter", func(t *testing.T) {
		uids := []string{entity.PhotoFixtures.Get("Photo02").PhotoUID, entity.PhotoFixtures.Get("VisionResetTarget").PhotoUID}

		// A search by UID alone returns all matches regardless of the limit and offset, so a full page repeats.
		for _, size := range []int{1, len(uids)} {
			setVisionPageSize(t, size)

			pictures, findErr := findVisionPictures(form.SearchPhotos{Query: "uid:" + strings.Join(uids, "|")}, 0)
			require.NoError(t, findErr)
			assert.ElementsMatch(t, uids, visionPictureUIDs(pictures))
		}
	})
	t.Run("NoMatch", func(t *testing.T) {
		pictures, findErr := findVisionPictures(form.SearchPhotos{Query: "uid:pt3cs9f5kvfxxxxx"}, 0)
		require.NoError(t, findErr)
		assert.Empty(t, pictures)
	})
	t.Run("Canceled", func(t *testing.T) {
		require.NoError(t, mutex.VisionWorker.Start())
		t.Cleanup(mutex.VisionWorker.Stop)
		mutex.VisionWorker.Cancel()

		pictures, findErr := findVisionPictures(form.SearchPhotos{}, 0)
		require.EqualError(t, findErr, "vision: worker canceled")
		assert.Empty(t, pictures)
	})
	t.Run("InvalidFilter", func(t *testing.T) {
		pictures, findErr := findVisionPictures(form.SearchPhotos{Query: "before:invalid"}, 0)
		assert.Error(t, findErr)
		assert.Empty(t, pictures)
	})
}

func TestVisionSearchPageSize(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		assert.Equal(t, 10000, visionSearchPageSize())
	})
	t.Run("Custom", func(t *testing.T) {
		setVisionPageSize(t, 3)
		assert.Equal(t, 3, visionSearchPageSize())
	})
	t.Run("Zero", func(t *testing.T) {
		setVisionPageSize(t, 0)
		assert.Equal(t, search.MaxResults, visionSearchPageSize())
	})
	t.Run("AboveMaxResults", func(t *testing.T) {
		// A larger page would come back short, as the search returns at most search.MaxResults results.
		setVisionPageSize(t, search.MaxResults+1)
		assert.Equal(t, search.MaxResults, visionSearchPageSize())
	})
}

// visionFileFilter returns a search filter that matches the primary files of the pictures without a UID filter,
// which would return all of them on every page.
func visionFileFilter(t *testing.T, uids []string) string {
	t.Helper()

	names := make([]string, 0, len(uids))

	for _, uid := range uids {
		photo := entity.FindPhoto(entity.Photo{PhotoUID: uid})
		require.NotNil(t, photo)
		file, err := photo.PrimaryFile()
		require.NoError(t, err)
		names = append(names, file.FileName)
	}

	return fmt.Sprintf("filename:%q", strings.Join(names, "|"))
}
