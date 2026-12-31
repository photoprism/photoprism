package entity

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/rnd"
)

// createKeywordPhoto creates a photo with a manual title, which is removed with its keywords after the test.
func createKeywordPhoto(t *testing.T, title string) *Photo {
	t.Helper()

	m := &Photo{PhotoUID: rnd.GenerateUID(PhotoUID), PhotoTitle: title, TitleSrc: SrcManual}
	createShapePhoto(t, m)
	t.Cleanup(func() {
		_ = UnscopedDb().Where("photo_id = ?", m.ID).Delete(&PhotoKeyword{}).Error
	})

	return m
}

// photoKeywordIDs returns the IDs of the stored keywords of a photo.
func photoKeywordIDs(t *testing.T, photoId uint) (ids []uint) {
	t.Helper()
	require.NoError(t, UnscopedDb().Model(&PhotoKeyword{}).Where("photo_id = ?", photoId).Pluck("keyword_id", &ids).Error)
	return ids
}

func TestNewPhotoKeyword(t *testing.T) {
	t.Run("NewKeyword", func(t *testing.T) {
		m := NewPhotoKeyword(uint(3), uint(8))
		assert.Equal(t, uint(3), m.PhotoID)
		assert.Equal(t, uint(8), m.KeywordID)
	})
}

func TestPhotoKeyword_TableName(t *testing.T) {
	photoKeyword := &PhotoKeyword{}
	tableName := photoKeyword.TableName()

	assert.Equal(t, "photos_keywords", tableName)
}

func TestPhotoKeyword_Delete(t *testing.T) {
	photo := createKeywordPhoto(t, "")
	keyword := NewKeyword(fmt.Sprintf("photo-keyword-delete-%d", time.Now().UnixNano()))
	require.NoError(t, keyword.Save())

	relation := NewPhotoKeyword(photo.ID, keyword.ID)
	require.NoError(t, relation.Create())
	assert.Equal(t, []uint{keyword.ID}, photoKeywordIDs(t, photo.ID))

	require.NoError(t, relation.Delete())
	assert.Empty(t, photoKeywordIDs(t, photo.ID))
}

// setPhotoKeywords assigns the keywords and checks that a change is reported if the stored rows differ.
func setPhotoKeywords(t *testing.T, photoId uint, ids []uint) {
	t.Helper()
	before := photoKeywordIDs(t, photoId)
	changed, err := SetPhotoKeywords(photoId, ids)
	require.NoError(t, err)

	after := photoKeywordIDs(t, photoId)
	slices.Sort(before)
	slices.Sort(after)
	assert.Equal(t, !slices.Equal(before, after), changed)
}

func TestSetPhotoKeywords(t *testing.T) {
	const a, b, c = 900000301, 900000302, 900000303

	t.Run("Success", func(t *testing.T) {
		photo, other := createKeywordPhoto(t, ""), createKeywordPhoto(t, "")
		setPhotoKeywords(t, other.ID, []uint{a, b})
		setPhotoKeywords(t, photo.ID, []uint{a, b})
		assert.ElementsMatch(t, []uint{a, b}, photoKeywordIDs(t, photo.ID))
		setPhotoKeywords(t, photo.ID, []uint{b, c})
		assert.ElementsMatch(t, []uint{b, c}, photoKeywordIDs(t, photo.ID))
		setPhotoKeywords(t, photo.ID, []uint{a})
		assert.ElementsMatch(t, []uint{a}, photoKeywordIDs(t, photo.ID))
		assert.ElementsMatch(t, []uint{a, b}, photoKeywordIDs(t, other.ID))
	})
	t.Run("Empty", func(t *testing.T) {
		photo := createKeywordPhoto(t, "")
		setPhotoKeywords(t, photo.ID, []uint{a, b})
		setPhotoKeywords(t, photo.ID, nil)
		assert.Empty(t, photoKeywordIDs(t, photo.ID))
	})
	t.Run("Duplicates", func(t *testing.T) {
		photo := createKeywordPhoto(t, "")
		setPhotoKeywords(t, photo.ID, []uint{a, a, b})
		assert.ElementsMatch(t, []uint{a, b}, photoKeywordIDs(t, photo.ID))
	})
	t.Run("Simultaneous", func(t *testing.T) {
		photo := createKeywordPhoto(t, "")
		errs := make(chan error, 8)

		for range cap(errs) {
			go func() {
				_, err := SetPhotoKeywords(photo.ID, []uint{a, b, c})
				errs <- err
			}()
		}

		for range cap(errs) {
			assert.NoError(t, <-errs)
		}

		assert.ElementsMatch(t, []uint{a, b, c}, photoKeywordIDs(t, photo.ID))
	})
	t.Run("Statements", func(t *testing.T) {
		photo := createKeywordPhoto(t, "")

		for _, tt := range []struct {
			ids   []uint
			count int
		}{
			{[]uint{a, b}, 2},
			{[]uint{b, a}, 1},
			{[]uint{a}, 2},
			{[]uint{b, c}, 3},
			{nil, 2},
			{nil, 1},
		} {
			statements := countedStatements(t, func() { _, err := SetPhotoKeywords(photo.ID, tt.ids); require.NoError(t, err) })
			statements = keywordStatements(statements)
			require.Len(t, statements, tt.count, "%v %q", tt.ids, statements)

			// Rows are removed before others are added.
			if tt.count == 3 {
				assert.True(t, strings.HasPrefix(statements[1], "DELETE"), "%q", statements)
			}
		}
	})
	t.Run("RetryDeadlock", func(t *testing.T) {
		photo := createKeywordPhoto(t, "")
		setPhotoKeywords(t, photo.ID, []uint{a})
		created := failFirstWrite(t, "create", PhotoKeyword{}.TableName())
		deleted := failFirstWrite(t, "delete", PhotoKeyword{}.TableName())
		setPhotoKeywords(t, photo.ID, []uint{b})
		assert.Equal(t, 2, *created)
		assert.Equal(t, 2, *deleted)
		assert.Equal(t, []uint{b}, photoKeywordIDs(t, photo.ID))
	})
	t.Run("Batches", func(t *testing.T) {
		photo := createKeywordPhoto(t, "")
		ids := make([]uint, BatchSize()+1)

		for i := range ids {
			ids[i] = a + uint(i) //nolint:gosec // Small test values.
		}

		statements := countedStatements(t, func() { _, err := SetPhotoKeywords(photo.ID, ids); require.NoError(t, err) })
		assert.Len(t, keywordStatements(statements), 3)
		assert.ElementsMatch(t, ids, photoKeywordIDs(t, photo.ID))
		statements = countedStatements(t, func() { _, err := SetPhotoKeywords(photo.ID, nil); require.NoError(t, err) })
		assert.Len(t, keywordStatements(statements), 3)
		assert.Empty(t, photoKeywordIDs(t, photo.ID))
	})
	t.Run("InvalidPhoto", func(t *testing.T) {
		changed, err := SetPhotoKeywords(0, []uint{a})
		assert.Error(t, err)
		assert.False(t, changed)
		assert.Empty(t, photoKeywordIDs(t, 0))
	})
}

// keywordStatements returns the statements that use the photos_keywords table.
func keywordStatements(statements []string) (result []string) {
	for _, s := range statements {
		if strings.Contains(s, PhotoKeyword{}.TableName()) {
			result = append(result, s)
		}
	}

	return result
}

// TestPhoto_IndexKeywords checks that the stored keywords follow the photo, however rows have been removed before.
func TestPhoto_IndexKeywords(t *testing.T) {
	index := func(t *testing.T, m *Photo, expected ...string) {
		t.Helper()
		// Saved twice, so that every lookup has been repeated.
		require.NoError(t, m.IndexKeywords())
		require.NoError(t, m.IndexKeywords())
		assert.ElementsMatch(t, expected, photoKeywordWords(t, m.ID))
	}

	t.Run("Title", func(t *testing.T) {
		m := createKeywordPhoto(t, "Glockenspiel Quarbelone")
		index(t, m, "glockenspiel", "quarbelone")
		m.PhotoTitle = "Glockenspiel Quarbeltwo"
		index(t, m, "glockenspiel", "quarbeltwo")
		m.PhotoTitle = "Zzqxquarbel"
		index(t, m, "zzqxquarbel")
		m.PhotoTitle = "Glockenspiel Quarbelone"
		index(t, m, "glockenspiel", "quarbelone")
	})
	t.Run("Caption", func(t *testing.T) {
		m := createKeywordPhoto(t, "")
		m.PhotoCaption = "Glockenspiel"
		index(t, m, "glockenspiel")
		m.PhotoCaption = "Zzqxquarbel"
		index(t, m, "zzqxquarbel")
		m.PhotoCaption = "Glockenspiel"
		index(t, m, "glockenspiel")
	})
	t.Run("Details", func(t *testing.T) {
		m := createKeywordPhoto(t, "")
		m.GetDetails().Keywords = "glockenspiel, quarbelone"
		index(t, m, "glockenspiel", "quarbelone")
		m.GetDetails().Keywords = "quarbelone"
		index(t, m, "quarbelone")
		m.GetDetails().Keywords = "glockenspiel, quarbelone"
		index(t, m, "glockenspiel", "quarbelone")
	})
	t.Run("NoKeywords", func(t *testing.T) {
		m := createKeywordPhoto(t, "Glockenspiel")
		index(t, m, "glockenspiel")
		m.PhotoTitle = ""
		index(t, m)
		m.PhotoTitle = "Glockenspiel"
		index(t, m, "glockenspiel")
	})
	t.Run("RemovedByOtherProcess", func(t *testing.T) {
		m := createKeywordPhoto(t, "Glockenspiel")
		index(t, m, "glockenspiel")
		require.NoError(t, UnscopedDb().Exec("DELETE FROM photos_keywords WHERE photo_id = ?", m.ID).Error)
		index(t, m, "glockenspiel")
	})
	t.Run("DeletePermanently", func(t *testing.T) {
		m := createKeywordPhoto(t, "Glockenspiel")
		index(t, m, "glockenspiel")
		_, err := m.DeletePermanently()
		require.NoError(t, err)
		assert.Empty(t, photoKeywordIDs(t, m.ID))
		index(t, m, "glockenspiel")
	})
	t.Run("Merge", func(t *testing.T) {
		m, merge := createKeywordPhoto(t, "Quarbelone"), createKeywordPhoto(t, "Quarbelone Glockenspiel")

		for _, photo := range []*Photo{m, merge} {
			photo.PhotoPath, photo.PhotoName = "keywords", m.PhotoUID
			require.NoError(t, photo.Updates(Values{"PhotoPath": photo.PhotoPath, "PhotoName": photo.PhotoName}))
		}

		index(t, m, "quarbelone")
		index(t, merge, "quarbelone", "glockenspiel")

		original, merged, err := merge.Merge(false, false)
		require.NoError(t, err)
		require.Equal(t, m.ID, original.ID)
		require.Len(t, merged, 1)
		assert.ElementsMatch(t, []string{"quarbelone", "glockenspiel"}, photoKeywordWords(t, m.ID))

		index(t, m, "quarbelone")
		m.PhotoTitle = "Quarbelone Glockenspiel"
		index(t, m, "quarbelone", "glockenspiel")

		// A picture that is found again gets its keywords back.
		index(t, merge, "quarbelone", "glockenspiel")
	})
	t.Run("SameKeyword", func(t *testing.T) {
		// Words that differ only after the maximum keyword length share a keyword.
		word := strings.Repeat("quarbel", 10)
		m := createKeywordPhoto(t, word+"one "+word+"two")
		require.NoError(t, m.IndexKeywords())
		assert.Len(t, photoKeywordIDs(t, m.ID), 1)
	})
	t.Run("InvalidPhoto", func(t *testing.T) {
		m := &Photo{PhotoTitle: "Glockenspiel"}
		assert.Error(t, m.IndexKeywords())
		assert.Empty(t, photoKeywordIDs(t, 0))
	})
}

func TestPhoto_updateKeywords(t *testing.T) {
	m := createKeywordPhoto(t, "Quarbeltext")

	for _, expected := range []bool{true, false} {
		changed, err := m.updateKeywords()
		require.NoError(t, err)
		assert.Equal(t, expected, changed)
	}

	changed, err := (&Photo{}).updateKeywords()
	assert.Error(t, err)
	assert.False(t, changed)
}
