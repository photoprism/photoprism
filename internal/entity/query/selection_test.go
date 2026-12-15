package query

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/search"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestValidateSelection(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		assert.NoError(t, ValidateSelection(form.Selection{}))
		assert.NoError(t, ValidateSelection(form.Selection{
			Photos:   []string{rnd.GenerateUID(entity.PhotoUID)},
			Files:    []string{rnd.GenerateUID(entity.FileUID), rnd.GenerateUID(entity.FolderUID)},
			Albums:   []string{rnd.GenerateUID(entity.AlbumUID)},
			Labels:   []string{rnd.GenerateUID(entity.LabelUID)},
			Places:   []string{"zz", "de:HFqPHxa2Hsol"},
			Subjects: []string{rnd.GenerateUID(entity.SubjectUID)},
		}))
	})
	t.Run("Invalid", func(t *testing.T) {
		photo := rnd.GenerateUID(entity.PhotoUID)

		for name, frm := range map[string]form.Selection{
			"EmptyPhoto":   {Photos: []string{""}},
			"NullPhoto":    {Photos: []string{"null"}},
			"FileAsPhoto":  {Photos: []string{rnd.GenerateUID(entity.FileUID)}},
			"PhotoAsFile":  {Files: []string{photo}},
			"PhotoAsAlbum": {Albums: []string{photo}},
			"PhotoAsLabel": {Labels: []string{photo}},
			"EmptySubject": {Subjects: []string{""}},
			"ZeroSubject":  {Photos: []string{photo}, Subjects: []string{"0"}},
			"EmptyPlace":   {Places: []string{" "}},
			"JoinedPhotos": {Photos: []string{photo + "|" + photo}},
		} {
			assert.ErrorIs(t, ValidateSelection(frm), search.ErrInvalidId, name)
		}
	})
}

func TestIsUID(t *testing.T) {
	assert.True(t, isUID(rnd.GenerateUID(entity.FolderUID), []byte{entity.FileUID, entity.FolderUID}))
	assert.False(t, isUID(rnd.GenerateUID(entity.PhotoUID), []byte{entity.FileUID, entity.FolderUID}))
	assert.False(t, isUID("", []byte{entity.FileUID}))
	assert.False(t, isUID(rnd.GenerateUID(entity.FileUID), nil))
}
