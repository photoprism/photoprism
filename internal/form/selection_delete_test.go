package form

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeleteSelection_Hidden(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		hidden, err := DeleteSelection{}.Hidden()
		require.NoError(t, err)
		assert.False(t, hidden)
	})
	t.Run("Archived", func(t *testing.T) {
		hidden, err := DeleteSelection{State: StateArchived}.Hidden()
		require.NoError(t, err)
		assert.False(t, hidden)
	})
	t.Run("Hidden", func(t *testing.T) {
		hidden, err := DeleteSelection{State: " Hidden "}.Hidden()
		require.NoError(t, err)
		assert.True(t, hidden)
	})
	t.Run("Unknown", func(t *testing.T) {
		hidden, err := DeleteSelection{State: "removed"}.Hidden()
		assert.Error(t, err)
		assert.False(t, hidden)
	})
	t.Run("JSON", func(t *testing.T) {
		var f DeleteSelection
		require.NoError(t, json.Unmarshal([]byte(`{"photos": ["ps6sg6be2lvl0y01"], "state": "hidden"}`), &f))
		assert.Equal(t, []string{"ps6sg6be2lvl0y01"}, f.Photos)
		assert.Equal(t, StateHidden, f.State)
	})
}
