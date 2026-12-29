package audit

import (
	"maps"
	"slices"
	"time"

	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

const (
	// gapActions is the number of different actions that a gap names.
	gapActions = 50
	// maxGaps is the number of gaps that the head file holds, further ones are added to the last one.
	maxGaps = 20
	// maxGapIDs is the number of IDs that a gap keeps when others are added to it.
	maxGapIDs = 50
)

// gap describes lost entries until they are recorded. The entry that records it names its IDs, so that it is recorded
// once, also if the process ends before the gap is removed from the head file.
type gap struct {
	IDs     []string          `json:"ids"`
	First   time.Time         `json:"first"`
	Last    time.Time         `json:"last"`
	Count   uint64            `json:"count"`
	Actions map[string]uint64 `json:"actions"` // Number of lost entries by channel and action.
}

// newGap returns a gap with a lost entry.
func newGap(it *item) gap {
	return gap{
		IDs:     []string{rnd.Base36(12)},
		First:   it.event.EventTime,
		Last:    it.event.EventTime,
		Count:   1,
		Actions: map[string]uint64{it.event.Channel + "/" + it.event.Action: 1},
	}
}

// merge returns the gap with the lost entries of another one added. It keeps its IDs.
func (g gap) merge(other gap) gap {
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

// gapItem returns the entry that records the gaps, or nil if there are none.
func gapItem(gaps []gap) *item {
	if len(gaps) == 0 {
		return nil
	}

	total := gaps[0]

	for _, g := range gaps[1:] {
		total = total.merge(g)
	}

	return newItem(activity.Entry{
		Actor:    activity.Actor{Source: activity.SourceSystem},
		Channel:  activity.ChannelAudit,
		Action:   activity.ActionGap,
		Outcome:  status.Failed,
		Severity: level.Warning,
		Data: map[string]any{
			"ids":     gapIDs(gaps),
			"first":   total.First.UTC().Format(time.RFC3339),
			"last":    total.Last.UTC().Format(time.RFC3339),
			"count":   total.Count,
			"actions": total.Actions,
		},
	})
}

// gapIDs returns the IDs of the gaps.
func gapIDs(gaps []gap) (ids []string) {
	for _, g := range gaps {
		ids = append(ids, g.IDs...)
	}

	return ids
}

// joinGaps returns the gaps and the others that are not among them.
func joinGaps(gaps, others []gap) []gap {
	known := make(map[string]bool)

	for _, id := range gapIDs(gaps) {
		known[id] = true
	}

	return slices.Concat(gaps, withoutGaps(others, known))
}

// addGaps returns joined gaps, limited to maxGaps by adding further ones to the last one, which gets their IDs as well.
func addGaps(gaps, others []gap) []gap {
	result := joinGaps(gaps, others)

	for len(result) > maxGaps {
		merged := result[maxGaps-1].merge(result[maxGaps])
		merged.IDs = slices.Concat(result[maxGaps-1].IDs, result[maxGaps].IDs)
		merged.IDs = merged.IDs[max(len(merged.IDs)-maxGapIDs, 0):]
		result = slices.Concat(result[:maxGaps-1], []gap{merged}, result[maxGaps+1:])
	}

	return result
}

// withoutGaps returns the gaps that have an ID which is not in the set.
func withoutGaps(gaps []gap, recorded map[string]bool) []gap {
	return slices.DeleteFunc(slices.Clone(gaps), func(g gap) bool {
		return !slices.ContainsFunc(g.IDs, func(id string) bool { return !recorded[id] })
	})
}

// addLost adds a lost entry to the last gap, or to a new one if the last one may have been recorded or saved already.
func (r *recorder) addLost(it *item) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if g, n := newGap(it), len(r.gaps); n > 0 && r.gapOpen {
		r.gaps[n-1] = r.gaps[n-1].merge(g)
	} else {
		r.gaps = addGaps(r.gaps, []gap{g})
		r.gapOpen = true
	}
}

// sealGaps returns the gaps of this process, to which no more entries are added.
func (r *recorder) sealGaps() []gap {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.gapOpen = false

	return slices.Clone(r.gaps)
}

// removeGaps removes the gaps that were recorded or saved.
func (r *recorder) removeGaps(done map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.gaps = withoutGaps(r.gaps, done); len(r.gaps) == 0 {
		r.gapOpen = false
	}
}

// hasGap reports whether there are lost entries that were neither recorded nor saved in the head file yet.
func (r *recorder) hasGap() bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	return len(r.gaps) > 0
}

// setGapSaved sets whether the head file holds lost entries that were not recorded yet.
func (r *recorder) setGapSaved(saved bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.gapSaved = saved
}
