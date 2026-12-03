package entity

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPhotoKeywordMap_Get(t *testing.T) {
	t.Run("GetExistingPhotoKeyword", func(t *testing.T) {
		r := PhotoKeywordFixtures.Get("1")
		assert.EqualValues(t, 1000004, r.PhotoID)
		assert.EqualValues(t, 1000000, r.KeywordID)
		assert.IsType(t, PhotoKeyword{}, r)
	})
	t.Run("GetNotExistingPhotoKeyword", func(t *testing.T) {
		r := PhotoKeywordFixtures.Get("XXX")
		assert.Equal(t, PhotoKeyword{}, r)
		assert.IsType(t, PhotoKeyword{}, r)
	})
}

func TestPhotoKeywordMap_Pointer(t *testing.T) {
	t.Run("GetExistingPhotoKeywordPointer", func(t *testing.T) {
		r := PhotoKeywordFixtures.Pointer("1")
		assert.EqualValues(t, 1000004, r.PhotoID)
		assert.EqualValues(t, 1000000, r.KeywordID)
		assert.IsType(t, &PhotoKeyword{}, r)
	})
	t.Run("GetNotExistingPhotoKeywordPointer", func(t *testing.T) {
		r := PhotoKeywordFixtures.Pointer("XXX")
		assert.Equal(t, &PhotoKeyword{}, r)
		assert.IsType(t, &PhotoKeyword{}, r)
	})
}
