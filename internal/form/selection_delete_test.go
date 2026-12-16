package form

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeleteSelection_DeleteState(t *testing.T) {
	t.Run("Known", func(t *testing.T) {
		for in, want := range map[string]string{
			"":           StateArchived,
			" ":          StateArchived,
			"archived":   StateArchived,
			"Archived":   StateArchived,
			"hidden":     StateHidden,
			" Hidden ":   StateHidden,
			"any":        StateAny,
			"ANY":        StateAny,
			"\tany\n":    StateAny,
			" Archived ": StateArchived,
		} {
			state, err := DeleteSelection{State: in}.DeleteState()
			require.NoError(t, err, in)
			assert.Equal(t, want, state, in)
		}
	})
	t.Run("Unknown", func(t *testing.T) {
		for _, in := range []string{"removed", "*", "all", "an y", "anything", "archive", "hide"} {
			state, err := DeleteSelection{State: in}.DeleteState()
			assert.Error(t, err, in)
			assert.Empty(t, state, in)
		}
	})
	t.Run("JSON", func(t *testing.T) {
		var f DeleteSelection
		require.NoError(t, json.Unmarshal([]byte(`{"photos": ["ps6sg6be2lvl0y01"], "state": "hidden"}`), &f))
		assert.Equal(t, []string{"ps6sg6be2lvl0y01"}, f.Photos)
		assert.Equal(t, StateHidden, f.State)
		require.NoError(t, json.Unmarshal([]byte(`{"photos": ["ps6sg6be2lvl0y01"], "state": "any"}`), &f))
		state, err := f.DeleteState()
		require.NoError(t, err)
		assert.Equal(t, StateAny, state)
	})
}
