package query

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TODO test non empty case
func TestErrors(t *testing.T) {
	t.Run("NotExisting", func(t *testing.T) {
		errors, err := Errors(1000, 0, "notexistingErrorString")
		if err != nil {
			t.Fatal(err)
		}
		assert.Empty(t, errors)
	})
	t.Run("Error", func(t *testing.T) {
		errors, err := Errors(1000, 0, "errors")
		if err != nil {
			t.Fatal(err)
		}
		assert.Empty(t, errors)
	})
	t.Run("Warning", func(t *testing.T) {
		errors, err := Errors(1000, 0, "warnings")
		if err != nil {
			t.Fatal(err)
		}
		assert.Empty(t, errors)
	})

}

func TestDeleteErrors(t *testing.T) {
	t.Run("OneError", func(t *testing.T) {
		expected := "OneError Testing Message"
		if err := Db().Create(&entity.Error{ID: 999999, ErrorTime: time.Now(), ErrorLevel: "debug", ErrorMessage: expected}).Error; err != nil {
			t.Fatal(err)
		}

		err := DeleteErrors()
		assert.Empty(t, err)

		errors, err := Errors(1000, 0, "debug")
		if err != nil {
			t.Fatal(err)
		}
		assert.Empty(t, errors)
	})

}

func TestErrors_Literal(t *testing.T) {
	base := "zzl" + rnd.Base36(5)

	for _, msg := range []string{"message " + base + "_a", "message " + base + "Xa"} {
		m := &entity.Error{ErrorTime: time.Now().UTC(), ErrorLevel: "error", ErrorMessage: msg}
		require.NoError(t, entity.Db().Create(m).Error)
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(m).Error })
	}

	results, err := Errors(100, 0, base+"_a")
	require.NoError(t, err)

	if assert.Len(t, results, 1) {
		assert.Equal(t, "message "+base+"_a", results[0].ErrorMessage)
	}
}

func TestErrors_SearchInput(t *testing.T) {
	base := "zzs" + rnd.Base36(6)

	m := &entity.Error{ErrorTime: time.Now().UTC(), ErrorLevel: "warning", ErrorMessage: "message " + base}
	require.NoError(t, entity.Db().Create(m).Error)
	t.Cleanup(func() { _ = entity.UnscopedDb().Delete(m).Error })

	// A second entry, so an unfiltered list cannot pass for a match.
	decoy := &entity.Error{ErrorTime: time.Now().UTC(), ErrorLevel: "error", ErrorMessage: "decoy " + rnd.Base36(6)}
	require.NoError(t, entity.Db().Create(decoy).Error)
	t.Cleanup(func() { _ = entity.UnscopedDb().Delete(decoy).Error })

	t.Run("Empty", func(t *testing.T) {
		results, err := Errors(5, 0, "")
		require.NoError(t, err)
		assert.NotEmpty(t, results)
	})
	t.Run("Text", func(t *testing.T) {
		results, err := Errors(10, 0, " "+base+" ")
		require.NoError(t, err)
		require.Len(t, results, 1)
		assert.Equal(t, m.ID, results[0].ID)
	})
	t.Run("Level", func(t *testing.T) {
		results, err := Errors(1000, 0, "warnings")
		require.NoError(t, err)
		require.NotEmpty(t, results)

		for _, r := range results {
			assert.Equal(t, "warning", r.ErrorLevel)
		}
	})
	t.Run("RemovedBytesKeepTheRest", func(t *testing.T) {
		results, err := Errors(10, 0, base+"\xff")
		require.NoError(t, err)
		require.Len(t, results, 1)
		assert.Equal(t, m.ID, results[0].ID)
	})
	t.Run("LeadingWhitespace", func(t *testing.T) {
		results, err := Errors(10, 0, strings.Repeat(" ", 4097)+base)
		require.NoError(t, err)
		require.Len(t, results, 1)
		assert.Equal(t, m.ID, results[0].ID)
	})
	t.Run("NothingUsableLeft", func(t *testing.T) {
		for _, search := range []string{"\x00\x00\x00", "\xff\xfe\xfd", " \x00 ", "\x00%*/"} {
			results, err := Errors(10, 0, search)
			require.NoError(t, err, "search %q", search)
			assert.Empty(t, results, "search %q", search)
		}
	})
}
