package mutex

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUses(t *testing.T) {
	f := &Uses{counts: map[string]int{}}
	t.Run("Single", func(t *testing.T) {
		assert.False(t, f.Active("a.zip"))
		done := f.Start("a.zip")
		assert.True(t, f.Active("a.zip"))
		done()
		done()
		assert.False(t, f.Active("a.zip"))
		assert.Empty(t, f.counts)
	})
	t.Run("Concurrent", func(t *testing.T) {
		done1 := f.Start("b.zip")
		done2 := f.Start("b.zip")
		done1()
		assert.True(t, f.Active("b.zip"))
		assert.Equal(t, 1, f.Count())
		done2()
		assert.False(t, f.Active("b.zip"))
		assert.Zero(t, f.Count())
		assert.False(t, f.Active("c.zip"))
	})
}
