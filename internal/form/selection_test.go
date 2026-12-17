package form

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSelection_Empty(t *testing.T) {
	t.Run("NotEmptyPhotos", func(t *testing.T) {
		sel := Selection{Photos: []string{"foo", "bar"}, Albums: []string{}, Labels: []string{}, Files: []string{}, Places: []string{}}
		assert.Equal(t, false, sel.Empty())
	})
	t.Run("NotEmptyAlbums", func(t *testing.T) {
		sel := Selection{Photos: []string{}, Albums: []string{"foo", "bar"}, Labels: []string{}, Files: []string{}, Places: []string{}}
		assert.Equal(t, false, sel.Empty())
	})
	t.Run("NotEmptyLabels", func(t *testing.T) {
		sel := Selection{Photos: []string{}, Albums: []string{}, Labels: []string{"foo", "bar"}, Files: []string{}, Places: []string{}}
		assert.Equal(t, false, sel.Empty())
	})
	t.Run("NotEmptyFiles", func(t *testing.T) {
		sel := Selection{Photos: []string{}, Albums: []string{}, Labels: []string{}, Files: []string{"foo", "bar"}, Places: []string{}}
		assert.Equal(t, false, sel.Empty())
	})
	t.Run("NotEmptyPlaces", func(t *testing.T) {
		sel := Selection{Photos: []string{}, Albums: []string{}, Labels: []string{}, Files: []string{}, Places: []string{"foo", "bar"}}
		assert.Equal(t, false, sel.Empty())
	})
	t.Run("NotEmptySubjects", func(t *testing.T) {
		sel := Selection{Photos: []string{}, Albums: []string{}, Labels: []string{}, Files: []string{}, Places: []string{}, Subjects: []string{"jqzkpo13j8ngpgv4", "jqzkq8j10hj39sxp"}}
		assert.Equal(t, false, sel.Empty())
		assert.Equal(t, []string{"jqzkpo13j8ngpgv4", "jqzkq8j10hj39sxp"}, sel.Subjects)
	})
	t.Run("Empty", func(t *testing.T) {
		sel := Selection{Photos: []string{}, Albums: []string{}, Labels: []string{}}
		assert.Equal(t, true, sel.Empty())
	})
}

func TestSelection_Get(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		sel := Selection{Photos: []string{"p123", "p456"}, Albums: []string{"a123"}, Labels: []string{"l123", "l456", "l789"}, Files: []string{"f567", "f111"}, Places: []string{"p568"}, Subjects: []string{"jqzkpo13j8ngpgv4"}}
		assert.Equal(t, []string{"p123", "p456", "a123", "l123", "l456", "l789", "p568", "jqzkpo13j8ngpgv4"}, sel.Get())
	})
}

func TestSelection_String(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		sel := Selection{Photos: []string{"p123", "p456"}, Albums: []string{"a123"}, Labels: []string{"l123", "l456", "l789"}, Files: []string{"f567", "f111"}, Places: []string{"p568"}}
		assert.Equal(t, "p123, p456, a123, l123, l456, l789, p568", sel.String())
	})
}

func TestSelection_Items(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, 0, Selection{}.Items())
	})
	t.Run("AllFields", func(t *testing.T) {
		frm := Selection{
			Files:    []string{"f1", "f2"},
			Photos:   []string{"p1"},
			Albums:   []string{"a1"},
			Labels:   []string{"l1"},
			Places:   []string{"zz"},
			Subjects: []string{"j1"},
		}
		assert.Equal(t, 7, frm.Items())
	})
	t.Run("Duplicates", func(t *testing.T) {
		frm := Selection{Photos: []string{"p1", "p1", "p2"}, Albums: []string{"a1", "a1"}}
		assert.Equal(t, 3, frm.Items())
	})
}

func TestSelection_Unique(t *testing.T) {
	frm := Selection{
		All:      true,
		Files:    []string{"f2", "f1", "f2"},
		Photos:   []string{"p1", "p1"},
		Albums:   []string{"a1"},
		Labels:   nil,
		Places:   []string{"zz", "zz"},
		Subjects: []string{"j1", "j2", "j1"},
	}.Unique()

	assert.True(t, frm.All)
	assert.Equal(t, []string{"f2", "f1"}, frm.Files)
	assert.Equal(t, []string{"p1"}, frm.Photos)
	assert.Equal(t, []string{"a1"}, frm.Albums)
	assert.Empty(t, frm.Labels)
	assert.Equal(t, []string{"zz"}, frm.Places)
	assert.Equal(t, []string{"j1", "j2"}, frm.Subjects)
}

func TestSelection_PhotosOnly(t *testing.T) {
	t.Run("Photos", func(t *testing.T) {
		assert.True(t, Selection{Photos: []string{"ps6sg6be2lvl0y01"}}.PhotosOnly())
		assert.True(t, Selection{All: true, Photos: []string{"ps6sg6be2lvl0y01"}}.PhotosOnly())
	})
	t.Run("Empty", func(t *testing.T) {
		assert.True(t, Selection{}.PhotosOnly())
	})
	t.Run("OtherFields", func(t *testing.T) {
		for name, f := range map[string]Selection{
			"Files":    {Photos: []string{"ps6sg6be2lvl0y01"}, Files: []string{"fs6sg6be2lvl0y01"}},
			"Albums":   {Albums: []string{"as6sg6be2lvl0y01"}},
			"Labels":   {Photos: []string{"ps6sg6be2lvl0y01"}, Labels: []string{"ls6sg6be2lvl0y01"}},
			"Places":   {Places: []string{"zz"}},
			"Subjects": {Photos: []string{"ps6sg6be2lvl0y01"}, Subjects: []string{"js6sg6be2lvl0y01"}},
		} {
			assert.False(t, f.PhotosOnly(), name)
		}
	})
}
