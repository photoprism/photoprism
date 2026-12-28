package activity

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
)

const day = 24 * time.Hour

// startRetention switches recording on and writes one entry per age, which is the time before now.
func startRetention(t *testing.T, now time.Time, ages ...time.Duration) {
	t.Helper()
	startChain(t, 0)

	current.Load().opt.Retention = 100 * day

	for i, age := range ages {
		e := testEntry(fmt.Sprint(i + 1))
		e.Time = now.Add(-age)
		Record(e)
	}
}

// firstID returns the ID of the oldest entry.
func firstID(t *testing.T) uint {
	t.Helper()

	found := findEvents(t)

	require.NotEmpty(t, found)

	return found[0].ID
}

func TestPurge(t *testing.T) {
	now := time.Now()

	t.Run("Success", func(t *testing.T) {
		startRetention(t, now, 104*day, 103*day, 102*day, 99*day, 1*day)
		hook := captureLog(t)

		removed, err := Purge(context.Background(), now)

		require.NoError(t, err)
		assert.EqualValues(t, 3, removed)
		assert.EqualValues(t, 4, firstID(t))
		assert.Empty(t, findTargets(t, 3))
		assert.Len(t, findTargets(t, 4), 1)
		assert.Len(t, logMessages(hook, "removed 3 entries"), 1)

		found := findEvents(t)
		checkpoint := found[len(found)-1]

		assert.Equal(t, "checkpoint", checkpoint.Action)
		assert.Contains(t, checkpoint.Data, `"count":3`)
		assert.Contains(t, checkpoint.Data, `"retention":100`)
		assert.Contains(t, checkpoint.Data, `"hash":"`+found[0].PrevHash+`"`)
		assert.Equal(t, Result{Checked: 3}, verifyChain(t))

		// Nothing is written if there is nothing to remove.
		removed, err = Purge(context.Background(), now)

		require.NoError(t, err)
		assert.Zero(t, removed)
		assert.Len(t, findEvents(t), 3)

		// The entries after the removed ones are still checked.
		deleteEvents(t, 4, 4)
		assert.Equal(t, []Break{{4, 4, ReasonMissing}}, verifyChain(t).New)
	})
	t.Run("Limit", func(t *testing.T) {
		// Entries of seven days are removed per call.
		startRetention(t, now, 130*day, 129*day, 124*day, 123*day+time.Hour, 123*day-time.Hour, 118*day, 110*day, 99*day)

		var first []uint

		for range 5 {
			_, err := Purge(context.Background(), now)

			require.NoError(t, err)
			assert.Empty(t, verifyChain(t).New)
			first = append(first, firstID(t))
		}

		assert.Equal(t, []uint{5, 7, 8, 8, 8}, first)
	})
	t.Run("ClockAhead", func(t *testing.T) {
		var ages []time.Duration

		for i := range 60 {
			ages = append(ages, time.Duration(60-i)*day)
		}

		startRetention(t, now, ages...)
		hook := captureLog(t)

		// An entry that was written with the wrong clock does not lift the limit.
		wrong := now.AddDate(10, 0, 0)
		start := testEntry("start")
		start.Time = wrong
		Record(start)

		for i := range 3 {
			removed, err := Purge(context.Background(), wrong)

			require.NoError(t, err)
			assert.EqualValues(t, 7, removed)
			assert.EqualValues(t, 7*(i+1)+1, firstID(t))
			assert.Len(t, logMessages(hook, "removed 7 entries"), i+1)
			assert.Empty(t, verifyChain(t).New)
		}

		// With the correct clock, nothing more is removed.
		removed, err := Purge(context.Background(), now)

		require.NoError(t, err)
		assert.Zero(t, removed)
	})
	t.Run("ClockBehind", func(t *testing.T) {
		startRetention(t, now, 104*day, 1*day)

		removed, err := Purge(context.Background(), now.AddDate(-30, 0, 0))

		require.NoError(t, err)
		assert.Zero(t, removed)
	})
	t.Run("TimesNotInOrder", func(t *testing.T) {
		// Entries with a time in the future, or long ago, do not prevent that older ones are removed.
		startRetention(t, now, 104*day, -3650*day, 103*day, 20000*day, 102*day, 1*day, 104*day)

		for range 3 {
			_, err := Purge(context.Background(), now)

			require.NoError(t, err)
			assert.Empty(t, verifyChain(t).New)
		}

		assert.EqualValues(t, 6, firstID(t))
	})
	t.Run("FirstInFuture", func(t *testing.T) {
		startRetention(t, now, -3650*day, 104*day, 1*day)

		_, err := Purge(context.Background(), now)

		require.NoError(t, err)
		assert.EqualValues(t, 3, firstID(t))
	})
	t.Run("Interrupted", func(t *testing.T) {
		ages := make([]time.Duration, 0, 12)

		for range 10 {
			ages = append(ages, 102*day)
		}

		startRetention(t, now, append(ages, 1*day)...)

		r := current.Load()
		p, err := findExpired(context.Background(), entity.UnscopedDb(), testSigner("test"), &auditTrail{}, now, r.opt.Retention)

		require.NoError(t, err)
		require.NoError(t, r.write([]*item{p.item(r.opt.Retention)}))
		assert.Empty(t, verifyChain(t).New, "nothing was removed yet")

		_, err = removeEvents(context.Background(), entity.UnscopedDb(), 4)

		require.NoError(t, err)
		assert.Empty(t, verifyChain(t).New, "a part was removed")

		// The next purge removes the rest.
		removed, err := Purge(context.Background(), now)

		require.NoError(t, err)
		assert.EqualValues(t, 6, removed)
		assert.EqualValues(t, 11, firstID(t))
		assert.Equal(t, Result{Checked: 2}, verifyChain(t))
	})
	t.Run("Break", func(t *testing.T) {
		// A recorded break does not stop the retention, and the integrity recovers once it is gone.
		startRetention(t, now, 120*day, 119*day, 118*day)
		updateEvent(t, 2, "path", "changed")

		_, err := Check(context.Background())

		require.NoError(t, err)
		assert.False(t, CurrentStatus().Integrity)

		later := now.Add(150 * day)

		for i := range 40 {
			e := testEntry("later")
			e.Time = now.Add(time.Duration(i) * 5 * day)
			Record(e)
		}

		for range 60 {
			_, err = Purge(context.Background(), later)

			require.NoError(t, err)

			if CurrentStatus().Integrity {
				break
			}

			assert.Empty(t, verifyChain(t).New)
		}

		assert.True(t, CurrentStatus().Integrity)
		assert.Zero(t, CurrentStatus().Breaks)
		assert.Greater(t, firstID(t), uint(4))
		assert.Empty(t, verifyChain(t).New)
	})
	t.Run("BreakInServer", func(t *testing.T) {
		// The status of a break that was just found is not cleared.
		startRetention(t, now, 104*day, 3*day, 2*day, 1*day)
		updateEvent(t, 3, "path", "changed")
		startWriter(t)

		_, err := Purge(context.Background(), now)

		require.NoError(t, err)
		assert.EqualValues(t, 2, firstID(t))
		assert.False(t, CurrentStatus().Integrity)
		assert.EqualValues(t, 1, CurrentStatus().Breaks)
		assert.Equal(t, []Break{{3, 3, ReasonChanged}}, verifyChain(t).Recorded)
	})
	t.Run("BreakDuringPurge", func(t *testing.T) {
		// A break that is recorded together with the checkpoint is not cleared.
		startRetention(t, now, 104*day, 3*day, 2*day, 1*day)

		n := 0

		replaceWriteBatch(t, func(r *recorder, batch []*item) (int, error) {
			if n++; n == 1 {
				setHead(t, 2)
			}

			return commitBatch(r, batch)
		})

		_, err := Purge(context.Background(), now)

		require.NoError(t, err)
		assert.EqualValues(t, 1, CurrentStatus().Breaks)
		assert.False(t, CurrentStatus().Integrity)
	})
	t.Run("ChangedTime", func(t *testing.T) {
		// Entries that seem to be old are recorded as changed, and kept as long as those after them.
		startRetention(t, now, 104*day, 3*day, 2*day, 1*day)
		updateEvent(t, 2, "event_time", now.Add(-103*day))
		updateEvent(t, 3, "event_time", now.Add(-103*day))

		_, err := Purge(context.Background(), now)

		require.NoError(t, err)
		assert.EqualValues(t, 2, firstID(t))
		assert.Equal(t, []Break{{2, 3, ReasonChanged}}, verifyChain(t).Recorded)
	})
	t.Run("ChangedSinceCheck", func(t *testing.T) {
		startRetention(t, now, 104*day, 103*day, 102*day, 1*day)

		db, signer := entity.UnscopedDb(), testSigner("test")
		find := func(trail *auditTrail) (purgeRange, error) {
			return findExpired(context.Background(), db, signer, trail, now, 100*day)
		}

		p, err := find(&auditTrail{})

		require.NoError(t, err)
		assert.EqualValues(t, 3, p.Last)
		updateEvent(t, 2, "path", "changed")

		_, err = find(&auditTrail{})

		require.ErrorIs(t, err, errChanged)

		// A recorded break does not end the range.
		p, err = find(&auditTrail{breaks: []recordedBreak{{Break: Break{2, 2, ReasonChanged}}}})

		require.NoError(t, err)
		assert.EqualValues(t, 3, p.Last)
		deleteEvents(t, 2, 2)

		_, err = find(&auditTrail{})

		require.ErrorIs(t, err, errChanged)
	})
	t.Run("LastWasChanged", func(t *testing.T) {
		// The entry after a removed one whose hash was changed is not reported as another break.
		startRetention(t, now, 104*day, 103*day, 1*day)
		updateEvent(t, 1, "row_hash", "00")

		for range 2 {
			_, err := Purge(context.Background(), now)

			require.NoError(t, err)
			assert.Empty(t, verifyChain(t).New)
		}

		assert.EqualValues(t, 3, firstID(t))
		assert.Len(t, verifyChain(t).Recorded, 1)
	})
	t.Run("Kept", func(t *testing.T) {
		startRetention(t, now, 1000*day)

		for _, retention := range []time.Duration{0, -1} {
			current.Load().opt.Retention = retention

			removed, err := Purge(context.Background(), now)

			require.NoError(t, err)
			assert.Zero(t, removed)
		}

		assert.EqualValues(t, 1, firstID(t))
	})
	t.Run("NotWritten", func(t *testing.T) {
		// Nothing is removed unless the entry that names the last one was written.
		startRetention(t, now, 104*day, 1*day)
		replaceWriteBatch(t, func(*recorder, []*item) (int, error) { return 0, errLost })

		removed, err := Purge(context.Background(), now)

		require.Error(t, err)
		assert.Zero(t, removed)
		assert.EqualValues(t, 1, firstID(t))
	})
	t.Run("Off", func(t *testing.T) {
		resetLog(t)

		_, err := Purge(context.Background(), now)

		assert.Error(t, err)
	})
	t.Run("Canceled", func(t *testing.T) {
		startRetention(t, now, 104*day)

		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := Purge(ctx, now)

		assert.ErrorIs(t, err, context.Canceled)
	})
}

// TestPurge_Concurrent checks that entries can be written and checked while old ones are removed.
func TestPurge_Concurrent(t *testing.T) {
	now := time.Now()

	startRetention(t, now, 200*day)

	r := current.Load()

	for i := range 20 {
		var batch []*item

		for range batchSize {
			e := testEntry("old")
			e.Time = now.Add(-time.Duration(200-4*i) * day)
			batch = append(batch, newItem(e))
		}

		require.NoError(t, r.write(batch))
	}

	var wg sync.WaitGroup

	wg.Go(func() {
		for range 15 {
			_, err := Purge(context.Background(), now)
			assert.NoError(t, err)
		}
	})
	wg.Go(func() {
		for range 100 {
			Record(testEntry("new"))
		}
	})
	wg.Go(func() {
		for range 10 {
			result, err := Verify(context.Background())
			assert.NoError(t, err)
			assert.Empty(t, result.New)
		}
	})
	wg.Wait()

	assert.Zero(t, CurrentStatus().Failures)
	assert.Greater(t, firstID(t), uint(1900))
	assert.Empty(t, verifyChain(t).New)
}

func TestRetentionDays(t *testing.T) {
	assert.Equal(t, 183, retentionDays(183*day))
	assert.Equal(t, -1, retentionDays(-1))
	assert.Equal(t, -1, retentionDays(0))
}
