package audit

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/event/activity"
)

// gapAt returns a gap with an entry that was lost the given number of minutes after nine.
func gapAt(minutes int) gap {
	e := testEntry("gap")
	e.Time = time.Date(2026, 12, 28, 9, minutes, 0, 0, time.UTC)

	return newGap(newItem(e))
}

func TestGap_Merge(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		a, b := gapAt(5), gapAt(0)
		g := a.merge(b).merge(gapAt(7))

		assert.Equal(t, gap{IDs: a.IDs, First: b.First, Last: a.Last.Add(2 * time.Minute), Count: 3,
			Actions: map[string]uint64{"upload/upload": 3}}, g)
		assert.EqualValues(t, 1, a.Actions["upload/upload"], "the merged gaps are not modified")
		assert.EqualValues(t, 2, gap{Count: 1}.merge(a).Count)
		assert.NotEqual(t, a.IDs, b.IDs)
	})
	t.Run("Limit", func(t *testing.T) {
		g := gapAt(0)

		for i := range 2 * gapActions {
			it := newItem(testEntry("gap"))
			it.event.Action = fmt.Sprint(i)
			g = g.merge(newGap(it)).merge(gapAt(0))
		}

		assert.EqualValues(t, 4*gapActions+1, g.Count)
		assert.Len(t, g.Actions, gapActions)
		assert.EqualValues(t, 2*gapActions+1, g.Actions["upload/upload"])
	})
}

func TestGapItem(t *testing.T) {
	assert.Nil(t, gapItem(nil))

	a, b := gapAt(0), gapAt(1)
	it := gapItem([]gap{a, b})

	assert.Equal(t, "audit", it.event.Channel)
	assert.Equal(t, "gap", it.event.Action)
	assert.Equal(t, "failed", it.event.Outcome)
	assert.JSONEq(t, `{"ids":["`+a.IDs[0]+`","`+b.IDs[0]+`"],"first":"2026-12-28T09:00:00Z","last":"2026-12-28T09:01:00Z","count":2,"actions":{"upload/upload":2}}`, string(it.event.Data))
}

func TestAddGaps(t *testing.T) {
	a, b := gapAt(0), gapAt(1)

	assert.Equal(t, []gap{a, b}, addGaps([]gap{a}, []gap{a, b}), "a gap is added once")
	assert.Equal(t, []gap{b}, withoutGaps([]gap{a, b}, map[string]bool{a.IDs[0]: true}))

	var gaps []gap

	for i := range maxGaps + 5 {
		gaps = addGaps(gaps, []gap{gapAt(i)})
	}

	require.Len(t, gaps, maxGaps)
	assert.EqualValues(t, 6, gaps[maxGaps-1].Count)
	assert.Len(t, gaps[maxGaps-1].IDs, 6, "a gap that others were added to is known by all IDs")

	recorded := make(map[string]bool)

	for _, id := range gapIDs(gaps) {
		recorded[id] = true
	}

	assert.Empty(t, withoutGaps(gaps, recorded))
	delete(recorded, gaps[maxGaps-1].IDs[2])
	assert.Len(t, withoutGaps(gaps, recorded), 1)

	for i := range 2 * maxGapIDs {
		gaps = addGaps(gaps, []gap{gapAt(i)})
	}

	assert.Len(t, gaps[maxGaps-1].IDs, maxGapIDs)

	data, err := activity.EncodeJSON(map[string]any{"ids": gapIDs(gaps), "count": 125, "first": "2026-12-28T09:00:00Z",
		"last": "2026-12-28T10:39:00Z", "actions": map[string]int{"upload/upload": 125}})

	require.NoError(t, err)
	assert.Equal(t, string(data), string(gapItem(gaps).event.Data), "all IDs fit")
}

func TestJoinGaps(t *testing.T) {
	var gaps []gap

	for i := range maxGaps {
		gaps = append(gaps, gapAt(i))
	}

	other := gapAt(0)

	// Without the limit, a gap that was already recorded can still be left out.
	assert.Len(t, joinGaps(gaps, []gap{gaps[3], other}), maxGaps+1)
	assert.Len(t, withoutGaps(joinGaps(gaps, []gap{other}), map[string]bool{other.IDs[0]: true}), maxGaps)
}

// TestRecorder_SealGaps checks that nothing is added to a gap that may have been recorded.
func TestRecorder_SealGaps(t *testing.T) {
	r, it := newRecorder(testOptions(t)), newItem(testEntry("lost"))

	r.addLost(it)
	r.addLost(it)

	sealed := r.sealGaps()

	require.Len(t, sealed, 1)
	assert.EqualValues(t, 2, sealed[0].Count)

	r.addLost(it)
	r.addLost(it)
	assert.Len(t, r.gaps, 2)
	r.removeGaps(map[string]bool{sealed[0].IDs[0]: true})
	require.Len(t, r.gaps, 1)
	assert.EqualValues(t, 2, r.gaps[0].Count)
	assert.True(t, r.hasGap())
	r.addLost(it)
	require.Len(t, r.gaps, 1)
	assert.EqualValues(t, 3, r.gaps[0].Count)
	r.removeGaps(map[string]bool{r.gaps[0].IDs[0]: true})
	assert.False(t, r.hasGap())
}
