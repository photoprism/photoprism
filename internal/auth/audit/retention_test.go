package audit

import (
	"context"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/dsn"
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
		activity.Record(e)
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
		assert.Contains(t, string(checkpoint.Data), `"count":3`)
		assert.Contains(t, string(checkpoint.Data), `"retention":100`)
		assert.Contains(t, string(checkpoint.Data), `"hash":"`+found[0].PrevHash+`"`)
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
		activity.Record(start)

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
			activity.Record(e)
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
			activity.Record(testEntry("new"))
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

// TestDaily checks that repeated calls remove entries only once a day.
func TestDaily(t *testing.T) {
	now := time.Now()

	// purgeAt removes entries like a purge at the specified time.
	purgeAt := func(t *testing.T, at time.Time) {
		t.Helper()

		r := current.Load()
		p, err := findExpired(context.Background(), entity.UnscopedDb(), testSigner("test"), &auditTrail{}, now, r.opt.Retention)

		require.NoError(t, err)

		it := p.item(r.opt.Retention)
		it.event.EventTime = at.UTC().Truncate(time.Second)

		require.NoError(t, r.write([]*item{it}))
		_, err = removeEvents(context.Background(), entity.UnscopedDb(), p.Last)
		require.NoError(t, err)
	}

	t.Run("Restarts", func(t *testing.T) {
		startRetention(t, now, 130*day, 120*day, 110*day, 1*day)

		for range 5 {
			require.NoError(t, Daily(context.Background()))
			assert.EqualValues(t, 2, firstID(t))
		}

		assert.True(t, CurrentStatus().Checked)
		assert.Equal(t, Result{Checked: 4}, verifyChain(t))
	})
	t.Run("Disabled", func(t *testing.T) {
		startRetention(t, now, 130*day, 120*day, 110*day, 1*day)

		opt := current.Load().opt
		opt.Disabled = true
		Configure(opt)

		// The entry about the removal keeps the remaining ones verifiable.
		for range 3 {
			require.NoError(t, Daily(context.Background()))
			assert.Equal(t, []string{"upload", "upload", "upload", "checkpoint"}, findActions(t))
		}

		assert.Equal(t, Result{Checked: 4}, verifyChain(t))

		// Without expired entries, or if the remaining ones are about the log itself, nothing is checked or written.
		startRetention(t, now, 99*day, 1*day)
		opt.KeysPath = current.Load().opt.KeysPath
		Configure(opt)
		updateEvent(t, 1, "path", "changed")
		require.NoError(t, Daily(context.Background()))
		assert.Len(t, findEvents(t), 2)

		startRetention(t, now)
		it := systemItem(activity.ActionStart, nil)
		it.event.EventTime = now.Add(-120 * day).UTC().Truncate(time.Second)
		require.NoError(t, current.Load().write([]*item{it}))
		opt.KeysPath = current.Load().opt.KeysPath
		Configure(opt)
		require.NoError(t, Daily(context.Background()))
		assert.Equal(t, []string{"start"}, findActions(t))

		// All entries are kept.
		startRetention(t, now, 130*day)
		opt.KeysPath, opt.Retention = current.Load().opt.KeysPath, -1
		Configure(opt)
		updateEvent(t, 1, "path", "changed")
		require.NoError(t, Daily(context.Background()))
		assert.Len(t, findEvents(t), 1)
	})
	t.Run("NextDay", func(t *testing.T) {
		startRetention(t, now, 130*day, 120*day, 110*day, 1*day)
		purgeAt(t, now.Add(-purgeInterval-time.Minute))
		require.NoError(t, Daily(context.Background()))
		assert.EqualValues(t, 3, firstID(t))
	})
	t.Run("TooEarly", func(t *testing.T) {
		startRetention(t, now, 130*day, 120*day, 110*day, 1*day)
		purgeAt(t, now.Add(-purgeInterval+time.Minute))
		require.NoError(t, Daily(context.Background()))
		assert.EqualValues(t, 2, firstID(t))
	})
	t.Run("WrongClock", func(t *testing.T) {
		// A removal with a time far ahead does not stop the retention.
		startRetention(t, now, 130*day, 120*day, 110*day, 1*day)
		purgeAt(t, now.AddDate(10, 0, 0))
		require.NoError(t, Daily(context.Background()))
		assert.EqualValues(t, 3, firstID(t))
	})
	t.Run("Interrupted", func(t *testing.T) {
		// What an interrupted run has left behind is removed in any case.
		startRetention(t, now, 130*day, 129*day, 110*day, 1*day)

		r := current.Load()
		p, err := findExpired(context.Background(), entity.UnscopedDb(), testSigner("test"), &auditTrail{}, now, r.opt.Retention)

		require.NoError(t, err)
		require.NoError(t, r.write([]*item{p.item(r.opt.Retention)}))
		assert.EqualValues(t, 1, firstID(t))
		hook := captureLog(t)
		require.NoError(t, Daily(context.Background()))
		assert.EqualValues(t, 3, firstID(t))
		assert.Len(t, logMessages(hook, "removed 2 entries up to id 2"), 1)
	})
	t.Run("InterruptedBreak", func(t *testing.T) {
		// The integrity recovers if the last break is among the entries that were left behind.
		startRetention(t, now, 130*day, 129*day)

		r := current.Load()
		b := Break{First: 1, Last: 1, Reason: ReasonChanged}.item(activity.ActionBreak, nil)
		b.event.EventTime = now.Add(-128 * day).UTC().Truncate(time.Second)

		require.NoError(t, r.write([]*item{b}))
		require.NoError(t, r.write([]*item{(purgeRange{First: 1, Last: 3, Hash: findEvents(t)[2].RowHash, Count: 3}).item(r.opt.Retention)}))
		require.NoError(t, Daily(context.Background()))
		assert.EqualValues(t, 4, firstID(t))
		assert.True(t, CurrentStatus().Integrity)
		assert.Zero(t, CurrentStatus().Breaks)
	})
	t.Run("AlreadyRunning", func(t *testing.T) {
		startRetention(t, now, 130*day)

		r := current.Load()
		r.checkMu.Lock()
		defer r.checkMu.Unlock()

		require.NoError(t, Daily(context.Background()))
		assert.False(t, CurrentStatus().Checked)
		assert.EqualValues(t, 1, firstID(t))
	})
	t.Run("Failed", func(t *testing.T) {
		startRetention(t, now, 130*day)
		hook := captureLog(t)
		current.Load().opt.Signer = nil
		current.Load().signer = nil

		require.Error(t, Daily(context.Background()))
		assert.Len(t, logMessages(hook, "daily check failed"), 1)
	})
	t.Run("Closed", func(t *testing.T) {
		// A check stops when the server stops, without a warning.
		startRetention(t, now, 130*day)
		hook := captureLog(t)
		current.Load().cancel()

		require.ErrorIs(t, Daily(context.Background()), context.Canceled)
		assert.Empty(t, logMessages(hook, "daily check failed"))
		assert.EqualValues(t, 1, firstID(t))
	})
	t.Run("Off", func(t *testing.T) {
		resetLog(t)
		require.Error(t, Daily(context.Background()))
	})
}

// beforeRead calls f once before the entries from the ID first are read.
func beforeRead(t *testing.T, first uint, f func()) {
	t.Helper()

	var called atomic.Bool

	db := entity.UnscopedDb()

	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:read", func(tx *gorm.DB) {
		if where, ok := tx.Statement.Clauses["WHERE"].Expression.(clause.Where); ok && len(where.Exprs) == 1 {
			if e, isExpr := where.Exprs[0].(clause.Expr); isExpr && e.SQL == "id >= ?" && e.Vars[0] == first && called.CompareAndSwap(false, true) {
				f()
			}
		}
	}))
	t.Cleanup(func() { require.NoError(t, db.Callback().Query().Remove("test:read")) })
}

// TestPurge_OtherProcess checks that only one of two servers that share a database selects the entries to remove.
func TestPurge_OtherProcess(t *testing.T) {
	now := time.Now()

	// other removes the first entry like another server, which keeps the entries for longer.
	other := func(t *testing.T, opt Options) {
		t.Helper()

		opt.Retention = 125 * day
		removed, err := newRecorder(opt).purge(context.Background(), now, purgeInterval)

		require.NoError(t, err)
		assert.EqualValues(t, 1, removed)
	}

	// purge removes entries while the other server does the same before the checkpoint is written.
	purge := func(t *testing.T) {
		t.Helper()

		removed, err := Purge(context.Background(), now)

		require.NoError(t, err)
		assert.Zero(t, removed)
		assert.EqualValues(t, 2, firstID(t))
		assert.Equal(t, []string{"upload", "upload", "upload", "checkpoint"}, findActions(t))
		assert.Equal(t, Result{Checked: 4}, verifyChain(t))
		assert.True(t, CurrentStatus().Recording)
	}

	t.Run("BeforeWrite", func(t *testing.T) {
		startRetention(t, now, 130*day, 124*day, 123*day-time.Hour, 1*day)

		opt, n := current.Load().opt, 0

		replaceWriteBatch(t, func(r *recorder, batch []*item) (int, error) {
			if n++; n == 1 {
				other(t, opt)
			}

			return commitBatch(r, batch)
		})

		purge(t)
		assert.Positive(t, n)
	})
	t.Run("BeforeSelection", func(t *testing.T) {
		// The entries are gone when they are read again after the check.
		startRetention(t, now, 130*day, 124*day, 123*day-time.Hour, 1*day)

		opt, n := current.Load().opt, 0

		// The check reads the entries from ID 0, and the selection those after the last one that was removed.
		beforeRead(t, 1, func() { n++; other(t, opt) })
		purge(t)
		assert.Positive(t, n)
	})
}

// TestRemoveEvents_Skipped checks that a purge ends if the database does not remove entries, but reports no error.
func TestRemoveEvents_Skipped(t *testing.T) {
	now := time.Now()

	startRetention(t, now, 130*day, 129*day, 1*day)

	db := entity.UnscopedDb()

	require.NoError(t, db.Callback().Delete().Before("gorm:delete").Register("test:skip", func(tx *gorm.DB) { tx.DryRun = true }))
	t.Cleanup(func() { require.NoError(t, db.Callback().Delete().Remove("test:skip")) })

	hook := captureLog(t)

	require.ErrorIs(t, Daily(context.Background()), errNotRemoved)
	assert.Empty(t, logMessages(hook, "entries up to id"))
	assert.EqualValues(t, 1, firstID(t))
	assert.Empty(t, verifyChain(t).New)
}

// TestRemoveEvents_NegativeID checks that a row the check does not read is removed with the expired ones.
func TestRemoveEvents_NegativeID(t *testing.T) {
	now := time.Now()

	startRetention(t, now, 130*day, 1*day)

	db := entity.UnscopedDb()

	if dsn.DialectFromDriver(db.Name()) == dsn.DialectMySQL {
		t.Skip("the ID column is unsigned on MariaDB")
	}

	require.NoError(t, db.Exec("INSERT INTO audit_events (id, channel, action) VALUES (-1, 'upload', 'upload')").Error)
	require.NoError(t, Daily(context.Background()))

	var n int64
	require.NoError(t, db.Model(&entity.AuditEvent{}).Where("id < 2").Count(&n).Error)
	assert.Zero(t, n)
}

// TestCommitBatch_Obsolete checks that only the entry that must not be written is left out.
func TestCommitBatch_Obsolete(t *testing.T) {
	startChain(t, 1)

	r := current.Load()
	kept, obsolete := newItem(testEntry("kept")), newItem(testEntry("obsolete"))
	obsolete.obsolete = func(*gorm.DB) bool { return true }

	require.NoError(t, r.write([]*item{obsolete, kept}))
	assert.True(t, r.isStored(kept))
	assert.False(t, r.isStored(obsolete))
	require.NoError(t, r.write([]*item{obsolete}))

	found := findEvents(t)
	require.Len(t, found, 2)
	assert.Equal(t, "kept", found[1].Path)
	assert.Equal(t, Result{Checked: 2}, verifyChain(t))
	assert.Zero(t, CurrentStatus().Failures)
}

func TestAuditTrail_PurgedWithin(t *testing.T) {
	now := time.Now()

	for age, expected := range map[time.Duration]bool{
		0: true, 19 * time.Hour: true, 20 * time.Hour: false, 21 * time.Hour: false,
		-time.Hour: true, -23 * time.Hour: true, -25 * time.Hour: false, -3650 * day: false,
	} {
		trail := auditTrail{purgeID: 1, purged: now.Add(-age)}
		assert.Equal(t, expected, trail.purgedWithin(now, purgeInterval), "%s", age)
		assert.False(t, trail.purgedWithin(now, 0), "%s", age)
	}

	assert.False(t, (&auditTrail{}).purgedWithin(now, purgeInterval))
}

func TestValidRetentionDays(t *testing.T) {
	for days, expected := range map[int]int{
		-1: -1, 1: 1, 7: 7, 183: 183, 36500: 36500,
		0: DefaultRetentionDays, -2: DefaultRetentionDays, -183: DefaultRetentionDays, math.MinInt: DefaultRetentionDays,
		36501: 36500, 213504: 36500, math.MaxInt: 36500,
	} {
		assert.Equal(t, expected, ValidRetentionDays(days), "%d days", days)
	}
}

func TestRetentionPeriod(t *testing.T) {
	assert.Equal(t, 183*day, RetentionPeriod(0))
	assert.Equal(t, day, RetentionPeriod(1))
	assert.Equal(t, 36500*day, RetentionPeriod(math.MaxInt))
	assert.Equal(t, -1, retentionDays(RetentionPeriod(-1)))
}

func TestRetentionDays(t *testing.T) {
	assert.Equal(t, 183, retentionDays(183*day))
	assert.Equal(t, -1, retentionDays(-1))
	assert.Equal(t, -1, retentionDays(0))
}
