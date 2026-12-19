package search

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/media"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// createSearchTestPhoto adds the picture with a valid primary file to the search index, and removes both when
// the test ends.
func createSearchTestPhoto(t *testing.T, photo entity.Photo) entity.Photo {
	t.Helper()

	photo.PhotoUID = rnd.GenerateUID(entity.PhotoUID)

	require.NoError(t, entity.Db().Create(&photo).Error)

	file := entity.File{
		PhotoID:     photo.ID,
		PhotoUID:    photo.PhotoUID,
		FileUID:     rnd.GenerateUID(entity.FileUID),
		FileName:    photo.PhotoPath + "/" + photo.PhotoUID + ".jpg",
		FileRoot:    entity.RootOriginals,
		FileHash:    rnd.UUIDv7(),
		FileType:    "jpg",
		MediaType:   media.Image.String(),
		FilePrimary: true,
	}

	require.NoError(t, entity.Db().Create(&file).Error)

	entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID}.RegenerateIndex()

	t.Cleanup(func() {
		entity.UnscopedDb().Where("photo_id = ?", photo.ID).Delete(&entity.File{})
		entity.UnscopedDb().Where("id = ?", photo.ID).Delete(&entity.Photo{})
	})

	return photo
}

// TestPhotos_ReviewQuality checks that the photo and the map search list only pictures with quality 0 to 2
// as in review.
func TestPhotos_ReviewQuality(t *testing.T) {
	sess := entity.SessionFixtures.Pointer("alice")
	photos := map[int]entity.Photo{}
	uids := make([]string, 0, 5)

	for _, quality := range []int{-1, 0, 1, 2, 3} {
		photos[quality] = createSearchTestPhoto(t, entity.Photo{
			PhotoName:    "20221119_120000_REVIEW",
			PhotoPath:    "review",
			PhotoType:    entity.MediaImage,
			PhotoQuality: quality,
			PhotoLat:     52.52,
			PhotoLng:     13.40,
			TakenAt:      entity.Now(),
			TakenAtLocal: entity.Now(),
			TakenSrc:     entity.SrcMeta,
		})
		uids = append(uids, photos[quality].PhotoUID)
	}

	query := "uid:" + strings.Join(uids, "|")

	// expect checks that the search results include the pictures with quality 0 to 2 and no others.
	expect := func(t *testing.T, found []string) {
		for quality, photo := range photos {
			assert.Equal(t, quality >= 0 && quality < reviewedQuality, slices.Contains(found, photo.PhotoUID), "quality %d", quality)
		}
	}

	t.Run("Photos", func(t *testing.T) {
		results, _, err := UserPhotos(form.SearchPhotos{Query: query, Review: true, Merged: true, Count: 100}, sess)
		require.NoError(t, err)

		found := make([]string, 0, len(results))

		for _, r := range results {
			found = append(found, r.PhotoUID)
		}

		expect(t, found)
	})
	t.Run("Geo", func(t *testing.T) {
		results, err := UserPhotosGeo(form.SearchPhotosGeo{Query: query, Review: true, Count: 100}, sess)
		require.NoError(t, err)

		found := make([]string, 0, len(results))

		for _, r := range results {
			found = append(found, r.PhotoUID)
		}

		expect(t, found)
	})
	t.Run("Hidden", func(t *testing.T) {
		results, _, err := UserPhotos(form.SearchPhotos{Query: query, Hidden: true, Merged: true, Count: 100}, sess)
		require.NoError(t, err)
		require.Len(t, results, 1)
		assert.Equal(t, photos[-1].PhotoUID, results[0].PhotoUID)
	})
}

func TestPhotosQueryReview(t *testing.T) {
	var f0 form.SearchPhotos

	f0.Query = "review:true"
	f0.Merged = true

	// Parse query string and filter.
	if err := f0.ParseQueryString(); err != nil {
		t.Fatal(err)
	}

	photos0, _, err := Photos(f0)

	if err != nil {
		t.Fatal(err)
	}
	assert.GreaterOrEqual(t, len(photos0), 15)

	t.Run("FalseGreaterThanYes", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:yes"
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}
		assert.Len(t, photos, len(photos0))
		f.Query = "review:false"
		f.Merged = true

		photos2, _, err2 := Photos(f)

		if err2 != nil {
			t.Fatal(err2)
		}
		assert.Greater(t, len(photos2), len(photos))
	})
	t.Run("StartsWithPercent", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"%gold\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}
		assert.Len(t, photos, len(photos0))
	})
	t.Run("CenterPercent", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"I love % dog\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}
		assert.Len(t, photos, len(photos0))
	})
	t.Run("EndsWithPercent", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"sale%\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}
		assert.Len(t, photos, len(photos0))
	})
	t.Run("StartsWithAmpersand", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"&IlikeFood\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
	t.Run("CenterAmpersand", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"Pets & Dogs\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}
		assert.Len(t, photos, len(photos0))
	})
	t.Run("EndsWithAmpersand", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"Light&\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
	t.Run("StartsWithSingleQuote", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"'Family\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}
		assert.Len(t, photos, len(photos0))
	})
	t.Run("CenterSingleQuote", func(t *testing.T) {
		var f form.SearchPhotos

		// Note: If the string in review starts with f/F, the txt package will assume it means false,
		f.Query = "review:\"Mother's Day\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
	t.Run("EndsWithSingleQuote", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"Ice Cream'\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
	t.Run("StartsWithAsterisk", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"*Forrest\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
	t.Run("CenterAsterisk", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"My*Kids\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
	t.Run("EndsWithAsterisk", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"Yoga***\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
	t.Run("StartsWithPipe", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"|Banana\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
	t.Run("CenterPipe", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"Red|Green\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
	t.Run("EndsWithPipe", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"Blue|\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
	t.Run("StartsWithNumber", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"345 Shirt\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
	t.Run("CenterNumber", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"Color555 Blue\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
	t.Run("EndsWithNumber", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"Route 66\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
	t.Run("AndSearch", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"Route 66 & Father's Day\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
	t.Run("OrSearch", func(t *testing.T) {
		var f form.SearchPhotos

		f.Query = "review:\"Route %66 | *Father's Day\""
		f.Merged = true

		photos, _, err := Photos(f)

		if err != nil {
			t.Fatal(err)
		}

		assert.Len(t, photos, len(photos0))
	})
}
