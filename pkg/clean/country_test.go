package clean

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCountry(t *testing.T) {
	t.Run("LowerCase", func(t *testing.T) {
		assert.Equal(t, "by", Country("by"))
		assert.Equal(t, "zz", Country("zz"))
	})
	t.Run("UpperCase", func(t *testing.T) {
		assert.Equal(t, "by", Country("BY"))
		assert.Equal(t, "de", Country("De"))
	})
	t.Run("ControlCharacters", func(t *testing.T) {
		assert.Equal(t, "de", Country("d\x00e"))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", Country(""))
	})
}
