package activity

import (
	"maps"
	"time"

	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// gapActions is the number of different actions that a gap names.
const gapActions = 50

// gap describes lost entries until they are recorded as one entry.
type gap struct {
	First   time.Time         `json:"first"`
	Last    time.Time         `json:"last"`
	Count   uint64            `json:"count"`
	Actions map[string]uint64 `json:"actions"` // Number of lost entries by channel and action.
}

// add returns the gap with a lost entry added.
func (g gap) add(it *item) gap {
	return g.merge(gap{
		First:   it.event.EventTime,
		Last:    it.event.EventTime,
		Count:   1,
		Actions: map[string]uint64{it.event.Channel + "/" + it.event.Action: 1},
	})
}

// merge returns the gap with the lost entries of another one added.
func (g gap) merge(other gap) gap {
	if g.Count == 0 {
		return other
	} else if other.Count == 0 {
		return g
	}

	if other.First.Before(g.First) {
		g.First = other.First
	}

	if other.Last.After(g.Last) {
		g.Last = other.Last
	}

	g.Count += other.Count
	if g.Actions = maps.Clone(g.Actions); g.Actions == nil {
		g.Actions = make(map[string]uint64, len(other.Actions))
	}

	for name, n := range other.Actions {
		if _, ok := g.Actions[name]; ok || len(g.Actions) < gapActions {
			g.Actions[name] += n
		}
	}

	return g
}

// item returns the entry that records the gap.
func (g gap) item() *item {
	return newItem(Entry{
		Actor:    Actor{Source: SourceSystem},
		Channel:  ChannelAudit,
		Action:   ActionGap,
		Outcome:  status.Failed,
		Severity: level.Warning,
		Data: map[string]any{
			"first":   g.First.UTC().Format(time.RFC3339),
			"last":    g.Last.UTC().Format(time.RFC3339),
			"count":   g.Count,
			"actions": g.Actions,
		},
	})
}

// takeGap returns the lost entries that were not recorded yet, and resets them.
func (r *recorder) takeGap() gap {
	r.mu.Lock()
	defer r.mu.Unlock()

	g := r.gap
	r.gap = gap{}

	return g
}

// addGap adds lost entries that have to be recorded.
func (r *recorder) addGap(g gap) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.gap = g.merge(r.gap)
}

// hasGap reports whether there are lost entries that were not recorded yet.
func (r *recorder) hasGap() bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.gap.Count > 0
}
