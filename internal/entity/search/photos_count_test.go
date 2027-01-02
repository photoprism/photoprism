package search

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/form"
)

func TestPhotoCount(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		count, err := PhotoCount(form.SearchPhotos{Year: "1990", Month: "4", Public: true})

		require.NoError(t, err)
		assert.Equal(t, 1, count)
	})
	t.Run("UniquePhotos", func(t *testing.T) {
		// The folder holds four matching photos, one of which has several files.
		count, err := PhotoCount(form.SearchPhotos{Filter: `path:"1990/04" public:true`})

		require.NoError(t, err)
		assert.Equal(t, 4, count)
	})
	t.Run("Label", func(t *testing.T) {
		count, err := PhotoCount(form.SearchPhotos{Label: "cow", Public: true})

		require.NoError(t, err)
		assert.Equal(t, 3, count)
	})
	t.Run("AlbumScope", func(t *testing.T) {
		count, err := PhotoCount(form.SearchPhotos{
			Album:  "as6sg6bipogaaba1",
			Filter: `path:"1990/04" public:true`,
		})

		require.NoError(t, err)
		assert.Equal(t, 4, count)
	})
	t.Run("IgnoresOrder", func(t *testing.T) {
		count, err := PhotoCount(form.SearchPhotos{Year: "1990", Month: "4", Public: true, Order: "size"})

		require.NoError(t, err)
		assert.Equal(t, 1, count)
	})
	t.Run("NoMatch", func(t *testing.T) {
		count, err := PhotoCount(form.SearchPhotos{Filter: "\x00", Public: true})

		require.NoError(t, err)
		assert.Equal(t, 0, count)
	})
	t.Run("InvalidFilter", func(t *testing.T) {
		count, err := PhotoCount(form.SearchPhotos{Filter: "xxx:bla", Public: true})

		assert.ErrorContains(t, err, "unknown filter: xxx")
		assert.Equal(t, 0, count)
	})
	t.Run("InvalidQuery", func(t *testing.T) {
		count, err := PhotoCount(form.SearchPhotos{Query: "xxx:bla", Public: true})

		assert.ErrorContains(t, err, "unknown filter: xxx")
		assert.Equal(t, 0, count)
	})
}
