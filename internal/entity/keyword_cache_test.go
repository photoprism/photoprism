package entity

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFindKeyword(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		FlushKeywordCache()

		keywordName := fmt.Sprintf("keyword-cache-%d", time.Now().UnixNano())
		keyword := NewKeyword(keywordName)

		require.NoError(t, keyword.Save())

		uncached, err := FindKeyword(keyword.Keyword, false)
		assert.NoError(t, err)
		assert.Equal(t, keyword.Keyword, uncached.Keyword)
		assert.Equal(t, keyword.ID, uncached.ID)

		cached, err := FindKeyword(keyword.Keyword, true)
		assert.NoError(t, err)
		assert.Equal(t, keyword.Keyword, cached.Keyword)
		assert.Equal(t, keyword.ID, cached.ID)
	})
	t.Run("NotFound", func(t *testing.T) {
		FlushKeywordCache()

		missingName := fmt.Sprintf("missing-keyword-%d", time.Now().UnixNano())
		result, err := FindKeyword(missingName, true)
		assert.Error(t, err)
		assert.NotNil(t, result)

		result, err = FindKeyword(missingName, false)
		assert.Error(t, err)
		assert.NotNil(t, result)
	})
	t.Run("EmptyName", func(t *testing.T) {
		FlushKeywordCache()

		result, err := FindKeyword("", true)
		assert.Error(t, err)
		assert.NotNil(t, result)
	})
}
