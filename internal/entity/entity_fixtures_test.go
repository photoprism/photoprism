package entity

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestResetTestFixtures checks that default items are created again while they are still in a cache.
func TestResetTestFixtures(t *testing.T) {
	CreateUnknownCamera()
	CreateUnknownLens()
	ResetTestFixtures()

	for _, model := range []any{&Camera{ID: UnknownCamera.ID}, &Lens{ID: UnknownLens.ID}} {
		var count int64
		require.NoError(t, UnscopedDb().Model(model).Where(model).Count(&count).Error)
		assert.EqualValues(t, 1, count)
	}
}
