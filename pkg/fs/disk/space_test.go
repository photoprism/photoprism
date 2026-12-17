package disk

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSpace(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		free, total, err := Space(t.TempDir())
		assert.NoError(t, err)
		assert.Positive(t, total)
		assert.LessOrEqual(t, free, total)
	})
	t.Run("Missing", func(t *testing.T) {
		_, _, err := Space(filepath.Join(t.TempDir(), "missing"))
		assert.Error(t, err)
	})
}
