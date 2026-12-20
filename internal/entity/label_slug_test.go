package entity

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestAcceptLabelSlugMatch(t *testing.T) {
	t.Run("Nil", func(t *testing.T) {
		assert.False(t, acceptLabelSlugMatch(nil, "Cat"))
	})
	t.Run("EmptyQuery", func(t *testing.T) {
		candidate := &Label{LabelName: "Cat", LabelSlug: "cat", CustomSlug: "cat"}
		assert.False(t, acceptLabelSlugMatch(candidate, ""))
	})
	t.Run("SameName", func(t *testing.T) {
		candidate := &Label{LabelName: "Cat", LabelSlug: "cat", CustomSlug: "cat"}
		assert.True(t, acceptLabelSlugMatch(candidate, "cat"))
	})
	t.Run("RenamedAwayFromQueriedName", func(t *testing.T) {
		candidate := &Label{LabelName: "Katze", LabelSlug: "cat", CustomSlug: "katze"}
		assert.True(t, acceptLabelSlugMatch(candidate, "Cat"))
	})
	t.Run("HomophoneNotRenamed", func(t *testing.T) {
		// First-created homophone has LabelSlug == CustomSlug; a query for
		// a different name that slugifies the same must not be accepted.
		candidate := &Label{LabelName: "问", LabelSlug: "wen", CustomSlug: "wen"}
		assert.False(t, acceptLabelSlugMatch(candidate, "吻"))
	})
	t.Run("DifferentNameAndDifferentSlug", func(t *testing.T) {
		candidate := &Label{LabelName: "Other", LabelSlug: "other", CustomSlug: "other"}
		assert.False(t, acceptLabelSlugMatch(candidate, "Cat"))
	})
}

func TestLabelNameAvailable(t *testing.T) {
	t.Run("Available", func(t *testing.T) {
		assert.NoError(t, labelNameAvailable("Available "+rnd.GenerateUID('l'), 0))
	})
	t.Run("Taken", func(t *testing.T) {
		label := renameTestLabel(t, "Taken "+rnd.GenerateUID('l'))
		assert.ErrorIs(t, labelNameAvailable(label.LabelName, 0), ErrLabelExists)
		assert.ErrorIs(t, labelNameAvailable(strings.ToUpper(label.LabelName), 0), ErrLabelExists)
	})
	t.Run("SameLabel", func(t *testing.T) {
		label := renameTestLabel(t, "Same "+rnd.GenerateUID('l'))
		assert.NoError(t, labelNameAvailable(strings.ToUpper(label.LabelName), label.ID))
	})
	t.Run("Deleted", func(t *testing.T) {
		label := renameTestLabel(t, "Deleted "+rnd.GenerateUID('l'))
		require.NoError(t, label.Delete())
		assert.NoError(t, labelNameAvailable(label.LabelName, 0))
	})
	t.Run("AccentDiffers", func(t *testing.T) {
		suffix := rnd.GenerateUID('l')
		renameTestLabel(t, "Café "+suffix)
		assert.NoError(t, labelNameAvailable("Cafe "+suffix, 0))
	})
	t.Run("NonASCIICase", func(t *testing.T) {
		label := renameTestLabel(t, "Café "+rnd.GenerateUID('l'))
		assert.ErrorIs(t, labelNameAvailable(strings.ToUpper(label.LabelName), 0), ErrLabelExists)
	})
	t.Run("InvalidName", func(t *testing.T) {
		assert.ErrorIs(t, labelNameAvailable(" ", 0), ErrInvalidName)
	})
}

func TestFindLabelByExactName(t *testing.T) {
	t.Run("Active", func(t *testing.T) {
		label := renameTestLabel(t, "Exact "+rnd.GenerateUID('l'))
		found := findLabelByExactName(label.LabelName)
		require.NotNil(t, found)
		assert.Equal(t, label.ID, found.ID)
	})
	t.Run("Deleted", func(t *testing.T) {
		label := renameTestLabel(t, "Exact Deleted "+rnd.GenerateUID('l'))
		require.NoError(t, label.Delete())
		found := findLabelByExactName(label.LabelName)
		require.NotNil(t, found)
		assert.Equal(t, label.ID, found.ID)
		assert.True(t, found.Deleted())
	})
	t.Run("Missing", func(t *testing.T) {
		assert.Nil(t, findLabelByExactName("Missing "+rnd.GenerateUID('l')))
		assert.Nil(t, findLabelByExactName(""))
	})
}

func TestFindActiveLabelByName(t *testing.T) {
	t.Run("Found", func(t *testing.T) {
		label := renameTestLabel(t, "Active "+rnd.GenerateUID('l'))
		found, err := findActiveLabelByName(strings.ToUpper(label.LabelName), 0)
		require.NoError(t, err)
		require.NotNil(t, found)
		assert.Equal(t, label.ID, found.ID)
	})
	t.Run("Excluded", func(t *testing.T) {
		label := renameTestLabel(t, "Active Excluded "+rnd.GenerateUID('l'))
		found, err := findActiveLabelByName(label.LabelName, label.ID)
		require.NoError(t, err)
		assert.Nil(t, found)
	})
	t.Run("Deleted", func(t *testing.T) {
		label := renameTestLabel(t, "Active Deleted "+rnd.GenerateUID('l'))
		require.NoError(t, label.Delete())
		found, err := findActiveLabelByName(label.LabelName, 0)
		require.NoError(t, err)
		assert.Nil(t, found)
	})
	t.Run("InvalidName", func(t *testing.T) {
		found, err := findActiveLabelByName(" ", 0)
		assert.ErrorIs(t, err, ErrInvalidName)
		assert.Nil(t, found)
	})
}
