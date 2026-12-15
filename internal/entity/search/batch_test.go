package search

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestBatchPhotos(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		uids := []string{"ps6sg6be2lvl0yh7", "ps6sg6be2lvl0yh8"}

		photos, count, err := BatchPhotos(uids, nil)

		assert.Equal(t, 2, count)
		assert.Len(t, photos, 2)

		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Selection", func(t *testing.T) {
		sess := entity.SessionFixtures.Pointer("alice")
		require.NotNil(t, sess)

		// Entries that are not photo UIDs are refused.
		for _, uids := range [][]string{
			{""},
			{"null"},
			{"0"},
			{"550e8400-e29b-41d4-a716-446655440000"},
			{"ps6sg6be2lvl0yh7", "2cad9168fa6acc5c5c2965ddf6ec465ca42fd818"},
			{"|"},
			{"ps6sg6be2lvl0yh7|ps6sg6be2lvl0yh8"},
			{"ps6sg6be2lvl0yh7", "fs6sg6bw45bnlqdw"},
		} {
			photos, count, err := BatchPhotos(uids, sess)
			assert.ErrorIs(t, err, ErrInvalidId, "%q", uids)
			assert.Empty(t, photos, "%q", uids)
			assert.Zero(t, count, "%q", uids)
		}

		// A selection holds at most form.MaxSelectionItems different photo UIDs.
		many := make([]string, form.MaxSelectionItems+1)
		for i := range many {
			many[i] = rnd.GenerateUID(entity.PhotoUID)
		}
		_, _, err := BatchPhotos(many, sess)
		assert.ErrorIs(t, err, form.ErrTooManyItems)
		photos, _, err := BatchPhotos(append(many[:form.MaxSelectionItems:form.MaxSelectionItems], " "+strings.ToUpper(many[0])), sess)
		assert.NoError(t, err)
		assert.Empty(t, photos)

		// An empty selection selects nothing.
		photos, count, err := BatchPhotos(nil, sess)
		assert.NoError(t, err)
		assert.Empty(t, photos)
		assert.Zero(t, count)

		// Photo UIDs select their pictures, written as the search accepts them.
		for _, uids := range [][]string{{"ps6sg6be2lvl0yh7"}, {" PS6SG6BE2LVL0YH7 "}} {
			photos, _, err = BatchPhotos(uids, sess)
			require.NoError(t, err, "%q", uids)
			require.Len(t, photos, 1, "%q", uids)
			assert.Equal(t, "ps6sg6be2lvl0yh7", photos[0].PhotoUID)
		}
	})
}
