package query

import (
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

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

// TestSelectedFiles_Duplicates checks that an album listed many times in a selection is resolved once.
func TestSelectedFiles_Duplicates(t *testing.T) {
	entity.WaitForAsyncJobs()

	// countStatements returns the number of database statements fn runs.
	countStatements := func(t *testing.T, fn func()) int {
		var n atomic.Int64
		name := "test:count_" + rnd.Base36(8)
		count := func(*gorm.DB) { n.Add(1) }
		require.NoError(t, entity.Db().Callback().Query().Before("gorm:query").Register(name, count))
		require.NoError(t, entity.Db().Callback().Row().Before("gorm:row").Register(name, count))
		defer func() {
			_ = entity.Db().Callback().Query().Remove(name)
			_ = entity.Db().Callback().Row().Remove(name)
		}()
		fn()
		return int(n.Load())
	}

	repeat := func(uid string, n int) []string {
		uids := make([]string, n)
		for i := range uids {
			uids[i] = uid
		}
		return uids
	}

	// Load the album into the cache, so both runs below start alike.
	_, err := SelectedFiles(form.Selection{Albums: []string{"as6sg6bipogaaba1"}}, DownloadSelection(true, false, true))
	require.NoError(t, err)

	// A smart album listed many times is resolved once.
	var once, repeated entity.Files
	onceCount := countStatements(t, func() {
		var err error
		once, err = SelectedFiles(form.Selection{Albums: []string{"as6sg6bipogaaba1"}}, DownloadSelection(true, false, true))
		require.NoError(t, err)
	})
	repeatedCount := countStatements(t, func() {
		var err error
		repeated, err = SelectedFiles(form.Selection{Albums: repeat("as6sg6bipogaaba1", 50)}, DownloadSelection(true, false, true))
		require.NoError(t, err)
	})

	assert.NotEmpty(t, once)
	assert.Equal(t, len(once), len(repeated))
	assert.Equal(t, onceCount, repeatedCount)

	// The same holds for photo selections.
	onceCount = countStatements(t, func() {
		_, err := SelectedPhotos(form.Selection{Albums: []string{"as6sg6bipogaaba1"}})
		require.NoError(t, err)
	})
	repeatedCount = countStatements(t, func() {
		_, err := SelectedPhotos(form.Selection{Albums: repeat("as6sg6bipogaaba1", 50)})
		require.NoError(t, err)
	})
	assert.Equal(t, onceCount, repeatedCount)
}
