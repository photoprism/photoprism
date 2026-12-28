package activity

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestGap(t *testing.T) {
	first := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	at := func(minutes int) *item {
		e := testEntry("gap")
		e.Time = first.Add(time.Duration(minutes) * time.Minute)

		return newItem(e)
	}

	t.Run("Add", func(t *testing.T) {
		g := gap{}.add(at(5)).add(at(0)).add(at(7))

		assert.Equal(t, gap{First: first, Last: first.Add(7 * time.Minute), Count: 3,
			Actions: map[string]uint64{"upload/upload": 3}}, g)
	})
	t.Run("Merge", func(t *testing.T) {
		g := gap{}.add(at(5))

		assert.Equal(t, g, g.merge(gap{}))
		assert.Equal(t, g, gap{}.merge(g))
		assert.EqualValues(t, 2, g.merge(g).Count)
		assert.EqualValues(t, 1, g.Actions["upload/upload"], "the merged gaps are not modified")
		assert.EqualValues(t, 2, gap{Count: 1}.merge(g).Count)
	})
	t.Run("Limit", func(t *testing.T) {
		g := gap{}

		for i := range 2 * gapActions {
			it := at(0)
			it.event.Action = fmt.Sprint(i)
			g = g.add(it).add(at(0))
		}

		assert.EqualValues(t, 4*gapActions, g.Count)
		assert.Len(t, g.Actions, gapActions)
		assert.EqualValues(t, 2*gapActions, g.Actions["upload/upload"])
	})
	t.Run("Item", func(t *testing.T) {
		it := gap{}.add(at(0)).add(at(1)).item()

		assert.Equal(t, "audit", it.event.Channel)
		assert.Equal(t, "gap", it.event.Action)
		assert.Equal(t, "failed", it.event.Outcome)
		assert.JSONEq(t, `{"first":"2026-12-28T09:00:00Z","last":"2026-12-28T09:01:00Z","count":2,"actions":{"upload/upload":2}}`, it.event.Data)
	})
}
