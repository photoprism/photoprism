package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/fs"
)

// startChain switches recording on and writes n entries.
func startChain(t *testing.T, n int) Options {
	t.Helper()
	resetLog(t)
	captureLog(t)

	opt := testOptions(t)
	Configure(opt)

	for i := range n {
		activity.Record(testEntry(fmt.Sprint(i + 1)))
	}

	return opt
}

// verifyChain returns the result of a check that must be possible.
func verifyChain(t *testing.T) Result {
	t.Helper()

	result, err := Verify(context.Background())

	require.NoError(t, err)

	return result
}

// updateEvent changes a column of an entry in the database.
func updateEvent(t *testing.T, id uint, column string, value any) {
	t.Helper()
	require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEvent{}).Where("id = ?", id).UpdateColumn(column, value).Error)
}

// deleteEvents removes entries with their targets.
func deleteEvents(t *testing.T, first, last uint) {
	t.Helper()
	require.NoError(t, entity.UnscopedDb().Where("event_id BETWEEN ? AND ?", first, last).Delete(&entity.AuditEventTarget{}).Error)
	require.NoError(t, entity.UnscopedDb().Where("id BETWEEN ? AND ?", first, last).Delete(&entity.AuditEvent{}).Error)
}

// setHead changes the head row so that it names an existing entry.
func setHead(t *testing.T, id uint) {
	t.Helper()

	var e entity.AuditEvent

	require.NoError(t, entity.UnscopedDb().Where("id = ?", id).Take(&e).Error)
	require.NoError(t, updateHead(entity.UnscopedDb(), headFile{ID: e.ID, Hash: e.RowHash, KeyID: e.KeyID}))
}

func TestVerify(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		startChain(t, 20)
		assert.Equal(t, Result{Checked: 20}, verifyChain(t))
	})
	t.Run("TargetsWithoutChanges", func(t *testing.T) {
		startChain(t, 1)

		e := testEntry("zip")
		e.Targets = []activity.Target{{UID: "ps6sg6be2lvl0yh7"}, {UID: "ps6sg6be2lvl0yh8"}}

		activity.Record(e)
		assert.Equal(t, Result{Checked: 2}, verifyChain(t))
		deleteEvents(t, 2, 2)
		assert.Len(t, verifyChain(t).New, 1)
	})
	t.Run("Empty", func(t *testing.T) {
		startChain(t, 0)
		assert.Equal(t, Result{}, verifyChain(t))
	})
	t.Run("ManyEntries", func(t *testing.T) {
		startChain(t, 0)

		var batch []*item

		for i := range 2*verifyRows + 1 {
			batch = append(batch, newItem(testEntry(fmt.Sprint(i))))
		}

		for len(batch) > 0 {
			n := min(len(batch), batchSize)
			require.NoError(t, current.Load().write(batch[:n]))
			batch = batch[n:]
		}

		assert.Equal(t, Result{Checked: 2*verifyRows + 1}, verifyChain(t))
		deleteEvents(t, verifyRows, verifyRows+1)
		assert.Equal(t, []Break{{verifyRows, verifyRows + 1, ReasonMissing}}, verifyChain(t).New)
	})
	t.Run("ChangedColumn", func(t *testing.T) {
		startChain(t, 9)
		updateEvent(t, 5, "path", "changed")
		assert.Equal(t, []Break{{5, 5, ReasonChanged}}, verifyChain(t).New)
	})
	t.Run("ChangedTime", func(t *testing.T) {
		startChain(t, 9)
		updateEvent(t, 5, "event_time", entity.Now().Add(-time.Hour))
		assert.Equal(t, []Break{{5, 5, ReasonChanged}}, verifyChain(t).New)
	})
	t.Run("ChangedHash", func(t *testing.T) {
		// Only the entry itself is reported, not the one that follows it.
		startChain(t, 9)
		updateEvent(t, 5, "row_hash", "00")
		assert.Equal(t, []Break{{5, 5, ReasonChanged}}, verifyChain(t).New)
	})
	t.Run("ChangedTarget", func(t *testing.T) {
		startChain(t, 9)
		require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEventTarget{}).Where("event_id = 5").UpdateColumn("target_uid", "ps6sg6be2lvl0yh8").Error)
		assert.Equal(t, []Break{{5, 5, ReasonChanged}}, verifyChain(t).New)
	})
	t.Run("ChangedValue", func(t *testing.T) {
		startChain(t, 9)
		require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEventTarget{}).Where("event_id = 5").UpdateColumn("changes", []byte(`{"Title":{"new":"x","old":"y"}}`)).Error)
		assert.Equal(t, []Break{{5, 5, ReasonChanged}}, verifyChain(t).New)
	})
	t.Run("EmptyData", func(t *testing.T) {
		// An entry without details has no value.
		startChain(t, 9)
		require.Nil(t, findEvents(t)[4].Data)

		var n int64

		require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEvent{}).Where("data IS NULL").Count(&n).Error)
		assert.EqualValues(t, 9, n)
		updateEvent(t, 5, "data", []byte{})
		require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEvent{}).Where("data IS NULL").Count(&n).Error)
		assert.EqualValues(t, 8, n)
		assert.Empty(t, findEvents(t)[4].Data)
		assert.Equal(t, Result{Checked: 9}, verifyChain(t))
	})
	t.Run("InvalidData", func(t *testing.T) {
		// SQLite also stores a text in the column, and returns it as such.
		for _, value := range []any{[]byte(`{"count":`), `{"count":`} {
			startChain(t, 9)
			updateEvent(t, 5, "data", value)
			assert.Equal(t, `{"count":`, string(findEvents(t)[4].Data))
			assert.Equal(t, []Break{{5, 5, ReasonChanged}}, verifyChain(t).New)
		}
	})
	t.Run("TextData", func(t *testing.T) {
		// The type in which SQLite has stored a value does not matter.
		resetLog(t)
		Configure(testOptions(t))

		e := testEntry("text")
		e.Data = map[string]any{"count": 1}
		activity.Record(e)
		updateEvent(t, 1, "data", `{"count":1}`)
		require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEventTarget{}).Where("event_id = 1").
			UpdateColumn("changes", `{"Title":{"new":"after-value","old":"before-value"}}`).Error)
		assert.Equal(t, Result{Checked: 1}, verifyChain(t))
		assert.JSONEq(t, `{"Title":{"new":"after-value","old":"before-value"}}`, string(findTargets(t, 1)[0].Changes))
	})
	t.Run("RemovedTarget", func(t *testing.T) {
		startChain(t, 9)
		require.NoError(t, entity.UnscopedDb().Where("event_id = 5").Delete(&entity.AuditEventTarget{}).Error)
		assert.Equal(t, []Break{{5, 5, ReasonChanged}}, verifyChain(t).New)
	})
	t.Run("AddedTarget", func(t *testing.T) {
		startChain(t, 9)
		require.NoError(t, entity.UnscopedDb().Create(&entity.AuditEventTarget{EventID: 5, TargetUID: "a"}).Error)
		assert.Equal(t, []Break{{5, 5, ReasonChanged}}, verifyChain(t).New)
	})
	t.Run("RemovedEntries", func(t *testing.T) {
		startChain(t, 9)
		deleteEvents(t, 4, 6)
		assert.Equal(t, []Break{{4, 6, ReasonMissing}}, verifyChain(t).New)
	})
	t.Run("RemovedFirst", func(t *testing.T) {
		startChain(t, 9)
		deleteEvents(t, 1, 2)
		assert.Equal(t, []Break{{1, 2, ReasonMissing}}, verifyChain(t).New)
	})
	t.Run("SwappedEntries", func(t *testing.T) {
		startChain(t, 9)
		updateEvent(t, 4, "id", 1000)
		updateEvent(t, 5, "id", 4)
		updateEvent(t, 1000, "id", 5)
		assert.Equal(t, []Break{{4, 5, ReasonChanged}}, verifyChain(t).New)
	})
	t.Run("OtherChain", func(t *testing.T) {
		// An entry with a valid signature that does not follow the one before it.
		startChain(t, 9)

		it := newItem(testEntry("5"))
		e := signItems(testSigner("test"), []*item{it}, 4, "other")[0]

		require.NoError(t, entity.UnscopedDb().Save(&e).Error)

		// The next one does not follow it either.
		assert.Equal(t, []Break{{5, 6, ReasonOrder}}, verifyChain(t).New)
	})
	t.Run("OtherKey", func(t *testing.T) {
		startChain(t, 9)

		var e entity.AuditEvent

		require.NoError(t, entity.UnscopedDb().Where("id = 5").Take(&e).Error)
		e.KeyID = testSigner("other").KeyID()
		e.RowHash = rowHash(testSigner("other"), e, findTargets(t, 5))
		require.NoError(t, entity.UnscopedDb().Save(&e).Error)
		assert.Equal(t, []Break{{5, 5, ReasonKey}}, verifyChain(t).New)
	})
	t.Run("SeveralBreaks", func(t *testing.T) {
		startChain(t, 20)
		updateEvent(t, 3, "user_name", "bob")
		updateEvent(t, 4, "user_name", "bob")
		deleteEvents(t, 10, 10)
		updateEvent(t, 15, "outcome", "denied")
		deleteEvents(t, 19, 20)
		assert.Equal(t, []Break{{3, 4, ReasonChanged}, {10, 10, ReasonMissing}, {15, 15, ReasonChanged}, {19, 20, ReasonTail}}, verifyChain(t).New)
	})
	t.Run("OutdatedHeadFile", func(t *testing.T) {
		// The process ended after the commit, before the file was updated.
		opt := startChain(t, 5)
		content, err := os.ReadFile(headFileName(opt.KeysPath))

		require.NoError(t, err)
		activity.Record(testEntry("6"))
		require.NoError(t, os.WriteFile(headFileName(opt.KeysPath), content, fs.ModeFile)) //nolint:gosec // test folder
		assert.Empty(t, verifyChain(t).New)
		activity.Record(testEntry("7"))
		assert.Equal(t, Result{Checked: 7}, verifyChain(t))
	})
	t.Run("NoDatabase", func(t *testing.T) {
		if entity.DbDialect() != dsn.DialectSQLite {
			t.Skip("the provider is restored only on SQLite")
		}

		startChain(t, 5)

		restored := &entity.DbConn{Driver: dsn.DriverSQLite3, Dsn: dsn.SQLiteTestDSN(testDbFile)}
		closed := &entity.DbConn{Driver: dsn.DriverSQLite3, Dsn: dsn.SQLiteTestDSN(filepath.Join(t.TempDir(), "closed.db"))}

		require.NoError(t, entity.CloseDb(closed.Db()))
		entity.SetDbProvider(closed)
		t.Cleanup(func() { entity.SetDbProvider(restored) })

		_, err := Check(context.Background())

		require.Error(t, err)
		assert.False(t, CurrentStatus().Checked)

		entity.SetDbProvider(restored)
		assert.Len(t, findEvents(t), 5, "a failed check is not a break")
	})
	t.Run("Canceled", func(t *testing.T) {
		startChain(t, 5)

		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := Verify(ctx)

		assert.ErrorIs(t, err, context.Canceled)
	})
	t.Run("Off", func(t *testing.T) {
		resetLog(t)

		_, err := Verify(context.Background())

		require.Error(t, err)

		_, err = Check(context.Background())

		assert.Error(t, err)
	})
	t.Run("WrongKey", func(t *testing.T) {
		opt := startChain(t, 5)

		current.Store(nil)
		opt.Signer = func(bool) (Signer, error) { return testSigner("other"), nil }
		Configure(opt)

		// The entries cannot be checked, which is not a break.
		_, err := Verify(context.Background())

		require.ErrorContains(t, err, "signed with key")

		activity.Record(testEntry("refused"))
		assert.False(t, CurrentStatus().Recording)
		assert.Len(t, findEvents(t), 5)
	})
	t.Run("MissingKey", func(t *testing.T) {
		opt := startChain(t, 5)

		current.Store(nil)
		opt.Signer = func(bool) (Signer, error) { return nil, os.ErrNotExist }
		Configure(opt)

		_, err := Verify(context.Background())

		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("MissingKeyNoEntries", func(t *testing.T) {
		// Without the key, it is not known why the entries that the head file names are gone.
		opt := startChain(t, 5)
		require.NoError(t, createTables())

		current.Store(nil)
		opt.Signer = func(bool) (Signer, error) { return nil, os.ErrNotExist }
		Configure(opt)

		_, err := Verify(context.Background())

		assert.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("MissingKeyEmpty", func(t *testing.T) {
		resetLog(t)
		Configure(Options{Signer: func(bool) (Signer, error) { return nil, os.ErrNotExist }, KeysPath: testKeysPath(t)})
		assert.Equal(t, Result{}, verifyChain(t))
	})
	t.Run("Unclean", func(t *testing.T) {
		startChain(t, 0)

		for _, action := range []activity.Action{activity.ActionStart, activity.ActionStop, activity.ActionStart, activity.ActionStart, activity.ActionStop, activity.ActionStart} {
			activity.Record(activity.Entry{Channel: activity.ChannelAudit, Action: action})
		}

		assert.Equal(t, Result{Checked: 6, Unclean: 1}, verifyChain(t))
	})
}

// TestCheck_Tail checks that the loss of the last entries is noticed, also once others were written.
func TestCheck_Tail(t *testing.T) {
	for _, tc := range []struct {
		name string
		loss func(t *testing.T)
		want Break
	}{
		{"Rows", func(t *testing.T) { deleteEvents(t, 8, 10) }, Break{8, 10, ReasonTail}},
		{"RowsAndHeadRow", func(t *testing.T) { deleteEvents(t, 8, 10); setHead(t, 7) }, Break{8, 10, ReasonTail}},
		{"Everything", func(t *testing.T) { require.NoError(t, createTables()) }, Break{1, 10, ReasonTail}},
		{"HeadRowReset", func(t *testing.T) { setHead(t, 3) }, Break{0, 0, ReasonHead}},
		{"HeadRowRemoved", func(t *testing.T) {
			require.NoError(t, entity.UnscopedDb().Where("1 = 1").Delete(&entity.AuditEventHead{}).Error)
		}, Break{0, 0, ReasonHead}},
		{"HeadFileRemoved", func(t *testing.T) {
			require.NoError(t, os.Remove(headFileName(current.Load().opt.KeysPath)))
		}, Break{0, 0, ReasonHead}},
		{"HeadFileDamaged", func(t *testing.T) {
			require.NoError(t, os.WriteFile(headFileName(current.Load().opt.KeysPath), []byte("{}"), fs.ModeFile))
		}, Break{0, 0, ReasonHead}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			startChain(t, 10)
			tc.loss(t)

			before := verifyChain(t)

			assert.Equal(t, []Break{tc.want}, before.New)
			assert.Empty(t, before.Recorded)

			// The next writer records the loss before its own entry, and does not use an ID twice.
			activity.Record(testEntry("next"))

			after := verifyChain(t)

			assert.Empty(t, after.New)
			assert.Equal(t, []Break{tc.want}, after.Recorded)
			assert.False(t, CurrentStatus().Integrity)

			found := findEvents(t)
			last := found[len(found)-1]

			assert.Equal(t, "next", last.Path)
			assert.EqualValues(t, 12, last.ID)

			// Nothing is added by later writes and checks.
			activity.Record(testEntry("next"))

			result, err := Check(context.Background())

			require.NoError(t, err)
			assert.Equal(t, after.Recorded, result.Recorded)
			assert.Empty(t, result.New)
			assert.Len(t, findEvents(t), len(found)+1)
		})
		t.Run(tc.name+"Check", func(t *testing.T) {
			// A check records the loss without another entry.
			startChain(t, 10)
			tc.loss(t)

			result, err := Check(context.Background())

			require.NoError(t, err)
			assert.Equal(t, []Break{tc.want}, result.New)
			assert.Equal(t, []Break{tc.want}, verifyChain(t).Recorded)
			assert.Empty(t, verifyChain(t).New)
			assert.EqualValues(t, 1, CurrentStatus().Breaks)
		})
	}
}

// TestCheck checks that a break is recorded once.
func TestCheck(t *testing.T) {
	startChain(t, 20)

	result, err := Check(context.Background())

	require.NoError(t, err)
	assert.Empty(t, result.New)

	s := CurrentStatus()

	assert.True(t, s.Checked)
	assert.True(t, s.Integrity)
	assert.False(t, s.LastCheck.IsZero())
	assert.EqualValues(t, 20, s.Entries)
	assert.Equal(t, -1, s.Retention)

	updateEvent(t, 5, "path", "changed")
	deleteEvents(t, 9, 10)

	result, err = Check(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []Break{{5, 5, ReasonChanged}, {9, 10, ReasonMissing}}, result.New)
	assert.EqualValues(t, 2, CurrentStatus().Breaks)
	assert.False(t, CurrentStatus().Integrity)
	assert.True(t, CurrentStatus().Recording, "a break does not affect recording")
	assert.Len(t, findEvents(t), 20)

	result, err = Check(context.Background())

	require.NoError(t, err)
	assert.Empty(t, result.New)
	assert.Equal(t, []Break{{5, 5, ReasonChanged}, {9, 10, ReasonMissing}}, result.Recorded)
	assert.EqualValues(t, 2, CurrentStatus().Breaks)

	// A new break next to recorded ones is reported on its own.
	updateEvent(t, 6, "path", "changed")

	result, err = Check(context.Background())

	require.NoError(t, err)
	assert.Equal(t, []Break{{6, 6, ReasonChanged}}, result.New)
	assert.Len(t, result.Recorded, 2)

	// Only entries with a valid signature name a known range.
	updateEvent(t, 12, "path", "changed")
	require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEvent{}).Where("channel = 'audit'").UpdateColumn("data", `{"first":1,"last":20,"reason":"changed"}`).Error)
	assert.Contains(t, verifyChain(t).New, Break{5, 6, ReasonChanged})
}

// TestVerify_Columns checks that only the columns of the model are read.
func TestVerify_Columns(t *testing.T) {
	db := entity.UnscopedDb()

	// addColumn adds a column with the values of another one.
	addColumn := func(t *testing.T, name, from, dataType string) {
		t.Helper()
		t.Cleanup(func() { require.NoError(t, createTables()) })
		require.NoError(t, db.Exec("ALTER TABLE audit_events ADD COLUMN ? "+dataType, clause.Column{Name: name}).Error)
		require.NoError(t, db.Exec("UPDATE audit_events SET ? = ?", clause.Column{Name: name}, clause.Column{Name: from}).Error)
	}

	t.Run("Text", func(t *testing.T) {
		startChain(t, 3)
		addColumn(t, "UserName", "user_name", "varchar(200)")
		updateEvent(t, 2, "user_name", "bob")
		assert.Equal(t, []Break{{2, 2, ReasonChanged}}, verifyChain(t).New)
	})
	t.Run("Channel", func(t *testing.T) {
		// A recorded break is found also if its entry was changed so that a query for it does not match.
		startChain(t, 5)
		setHead(t, 3)
		activity.Record(testEntry("6"))
		require.Len(t, verifyChain(t).Recorded, 1)
		addColumn(t, "Channel2", "channel", "varchar(32)")
		updateEvent(t, 6, "channel", "other")
		assert.Equal(t, []Break{{6, 6, ReasonChanged}}, verifyChain(t).New)
	})
}

// TestVerify_Added checks that entries are noticed that were added where others are known to be missing.
func TestVerify_Added(t *testing.T) {
	add := func(t *testing.T, id uint) {
		t.Helper()
		require.NoError(t, entity.UnscopedDb().Create(&entity.AuditEvent{ID: id, EventTime: entity.Now(), Channel: "delete"}).Error)
	}

	t.Run("Zero", func(t *testing.T) {
		startChain(t, 3)
		add(t, 0)

		result, err := Check(context.Background())

		require.NoError(t, err)
		assert.Equal(t, []Break{{0, 0, ReasonKey}}, result.New)
		assert.Empty(t, verifyChain(t).New, "it is recorded once")
	})
	t.Run("Removed", func(t *testing.T) {
		now := time.Now()

		startRetention(t, now, 104*day, 103*day, 1*day)

		_, err := Purge(context.Background(), now)

		require.NoError(t, err)
		require.EqualValues(t, 3, firstID(t))
		add(t, 1)
		assert.Equal(t, []Break{{1, 1, ReasonKey}}, verifyChain(t).New)

		// The next purge records it before it is removed.
		_, err = Purge(context.Background(), now)

		require.NoError(t, err)
		assert.EqualValues(t, 3, firstID(t))
		assert.Equal(t, []Break{{1, 1, ReasonKey}}, verifyChain(t).Recorded)
	})
	t.Run("Restored", func(t *testing.T) {
		opt := startChain(t, 10)

		announce(t, opt, activity.ActionRestore)
		deleteEvents(t, 6, 10)
		setHead(t, 5)
		activity.Record(testEntry("next"))

		result := verifyChain(t)

		assert.Empty(t, result.New)
		assert.Equal(t, []Break{{6, 10, "restore"}}, result.Restores)
		add(t, 8)
		assert.Equal(t, []Break{{8, 8, ReasonKey}}, verifyChain(t).New)
	})
}

// announce adds a marker to the head file.
func announce(t *testing.T, opt Options, action activity.Action) {
	t.Helper()

	file, state, err := readHead(opt.KeysPath, testSigner("test"))

	require.NoError(t, err)
	require.Equal(t, headValid, state)
	file.Marker = newMarker(action)
	require.NoError(t, writeHead(opt.KeysPath, testSigner("test"), file))
}

// TestCommitBatch_HeadRow checks that values which do not match the head file do not stop recording.
func TestCommitBatch_HeadRow(t *testing.T) {
	for name, values := range map[string]entity.Values{
		"Key":  {"key_id": "other"},
		"ID":   {"event_id": uint(4294967290)},
		"Zero": {"event_id": uint(0), "row_hash": "", "key_id": ""},
	} {
		t.Run(name, func(t *testing.T) {
			startChain(t, 5)
			require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEventHead{}).Where("id = 1").UpdateColumns(values).Error)
			assert.Equal(t, []Break{{Reason: ReasonHead}}, verifyChain(t).New)
			activity.Record(testEntry("next"))

			found := findEvents(t)

			require.Len(t, found, 7)
			assert.EqualValues(t, 7, found[6].ID)
			assert.True(t, CurrentStatus().Recording)

			result := verifyChain(t)

			assert.Empty(t, result.New)
			assert.Equal(t, []Break{{Reason: ReasonHead}}, result.Recorded)
		})
	}
	t.Run("OtherKey", func(t *testing.T) {
		// Without the head row, the last entry tells that another key was used.
		opt := startChain(t, 5)

		require.NoError(t, entity.UnscopedDb().Where("1 = 1").Delete(&entity.AuditEventHead{}).Error)
		current.Store(nil)
		opt.Signer = func(bool) (Signer, error) { return testSigner("other"), nil }
		Configure(opt)
		activity.Record(testEntry("refused"))
		assert.Len(t, findEvents(t), 5)
		assert.False(t, CurrentStatus().Recording)
	})
}

// TestCommitBatch_Killed checks the state in which a process leaves the head file if it ends after the commit.
func TestCommitBatch_Killed(t *testing.T) {
	// outdated writes an entry, puts the content of the head file back, and writes another one.
	outdated := func(t *testing.T, opt Options) {
		t.Helper()

		content, err := os.ReadFile(headFileName(opt.KeysPath))

		require.NoError(t, err)
		activity.Record(testEntry("a"))
		require.NoError(t, os.WriteFile(headFileName(opt.KeysPath), content, fs.ModeFile)) //nolint:gosec // test folder

		current.Store(nil)
		Configure(opt)
		assert.Empty(t, verifyChain(t).New)
		activity.Record(testEntry("b"))
		assert.Empty(t, verifyChain(t).New)
	}

	// count returns the number of entries with the action.
	count := func(t *testing.T, action activity.Action) (n int) {
		for _, e := range findEvents(t) {
			if e.Action == string(action) {
				n++
			}
		}

		return n
	}

	t.Run("FirstEntry", func(t *testing.T) {
		opt := startChain(t, 1)

		// This is the content before the first commit.
		require.NoError(t, writeHead(opt.KeysPath, testSigner("test"), headFile{KeyID: testSigner("test").KeyID()}))
		assert.Empty(t, verifyChain(t).New)
		outdated(t, opt)
		assert.Equal(t, Result{Checked: 3}, verifyChain(t))
	})
	t.Run("Gap", func(t *testing.T) {
		opt := startChain(t, 2)
		other := newRecorder(opt)

		other.addLost(newItem(testEntry("lost")))
		other.saveGap()
		outdated(t, opt)
		assert.Equal(t, 1, count(t, activity.ActionGap))
	})
	t.Run("Restore", func(t *testing.T) {
		opt := startChain(t, 5)

		announce(t, opt, activity.ActionRestore)
		deleteEvents(t, 3, 5)
		setHead(t, 2)
		outdated(t, opt)
		assert.Equal(t, 1, count(t, activity.ActionRestore))
		assert.Equal(t, []Break{{3, 5, "restore"}}, verifyChain(t).Restores)
	})
	t.Run("Reset", func(t *testing.T) {
		opt := startChain(t, 5)
		last := findEvents(t)[4].RowHash

		announce(t, opt, activity.ActionReset)
		require.NoError(t, createTables())
		outdated(t, opt)
		assert.Equal(t, 1, count(t, activity.ActionReset))

		found := findEvents(t)

		require.Len(t, found, 3)
		assert.EqualValues(t, 6, found[0].ID)
		assert.Equal(t, "reset", found[0].Action)
		assert.Contains(t, string(found[0].Data), `"first":1`)
		assert.Contains(t, string(found[0].Data), `"last":5`)
		assert.Contains(t, string(found[0].Data), last)

		// The loss of entries is still noticed.
		deleteEvents(t, 7, 7)
		assert.Equal(t, []Break{{7, 7, ReasonMissing}}, verifyChain(t).New)
	})
	t.Run("Tail", func(t *testing.T) {
		opt := startChain(t, 5)

		deleteEvents(t, 4, 5)
		outdated2 := func() {
			content, err := os.ReadFile(headFileName(opt.KeysPath))

			require.NoError(t, err)
			activity.Record(testEntry("a"))
			require.NoError(t, os.WriteFile(headFileName(opt.KeysPath), content, fs.ModeFile)) //nolint:gosec // test folder
			activity.Record(testEntry("b"))
		}

		outdated2()
		assert.Equal(t, 1, count(t, activity.ActionBreak))
		assert.Equal(t, []Break{{4, 5, ReasonTail}}, verifyChain(t).Recorded)
		assert.Empty(t, verifyChain(t).New)
	})
}

// TestCommitBatch_LostConnection checks that a batch is written once if the connection is lost during the commit.
func TestCommitBatch_LostConnection(t *testing.T) {
	// lose returns errLost for the first transaction that writes entries, which is committed or not.
	lose := func(t *testing.T, committed bool, then func()) {
		t.Helper()

		previous, done := transaction, false

		transaction = func(db *gorm.DB, f func(tx *gorm.DB) error) error {
			if done {
				return previous(db, f)
			}

			done = true

			err := previous(db, func(tx *gorm.DB) error {
				if txErr := f(tx); txErr != nil || committed {
					return txErr
				}

				return errLost
			})

			if then != nil {
				then()
			}

			return errors.Join(err, errLost)
		}

		t.Cleanup(func() { transaction = previous })
	}

	paths := func(t *testing.T) (result []string) {
		for _, e := range findEvents(t) {
			result = append(result, e.Path+e.Action)
		}

		return result
	}

	for _, committed := range []bool{true, false} {
		t.Run(fmt.Sprintf("Committed=%t", committed), func(t *testing.T) {
			opt := startChain(t, 2)
			r := current.Load()

			r.addLost(newItem(testEntry("lost")))
			lose(t, committed, nil)

			require.Error(t, r.write([]*item{newItem(testEntry("a"))}))
			assert.True(t, r.hasGap(), "it is not known whether the gap was recorded")

			batch := r.attempt.batch

			require.NoError(t, r.write(batch))
			assert.Equal(t, []string{"1upload", "2upload", "gap", "aupload"}, paths(t))
			assert.Equal(t, Result{Checked: 4, Lost: 1}, verifyChain(t))

			file, state, err := readHead(opt.KeysPath, testSigner("test"))

			require.NoError(t, err)
			assert.Equal(t, headValid, state)
			assert.EqualValues(t, 4, file.ID)
			assert.Nil(t, r.attempt)
		})
		t.Run(fmt.Sprintf("OtherProcess/Committed=%t", committed), func(t *testing.T) {
			opt := startChain(t, 2)
			r := current.Load()

			lose(t, committed, nil)
			batch := []*item{newItem(testEntry("a"))}
			require.Error(t, r.write(batch))

			other := newRecorder(opt)
			require.NoError(t, other.write([]*item{newItem(testEntry("b"))}))
			require.NoError(t, r.write(batch))

			want := []string{"1upload", "2upload", "aupload", "bupload"}

			if !committed {
				want[2], want[3] = want[3], want[2]
			}

			assert.Equal(t, want, paths(t))
			assert.Equal(t, Result{Checked: 4}, verifyChain(t))

			file, _, err := readHead(opt.KeysPath, testSigner("test"))

			require.NoError(t, err)
			assert.EqualValues(t, 4, file.ID)
		})
		t.Run(fmt.Sprintf("Direct/Committed=%t", committed), func(t *testing.T) {
			startChain(t, 2)
			lose(t, committed, nil)
			activity.Record(testEntry("a"))
			assert.Equal(t, []string{"1upload", "2upload", "aupload"}, paths(t))
			assert.Zero(t, CurrentStatus().Failures)
		})
	}
	t.Run("OtherBatch", func(t *testing.T) {
		// Another batch of the same process is written before the first one is tried again.
		for _, committed := range []bool{true, false} {
			startChain(t, 2)
			r := current.Load()

			batch := []*item{newItem(testEntry("a"))}
			r.addLost(newItem(testEntry("lost")))
			lose(t, committed, nil)
			require.Error(t, r.write(batch))
			require.NoError(t, r.write([]*item{newItem(testEntry("b"))}))
			require.NoError(t, r.write(batch))

			if committed {
				assert.Equal(t, []string{"1upload", "2upload", "gap", "aupload", "bupload"}, paths(t))
			} else {
				assert.Equal(t, []string{"1upload", "2upload", "gap", "bupload", "aupload"}, paths(t))
			}

			assert.Empty(t, verifyChain(t).New)
		}
	})
	t.Run("OnlyGap", func(t *testing.T) {
		for _, committed := range []bool{true, false} {
			startChain(t, 2)
			r := current.Load()

			r.addLost(newItem(testEntry("lost")))
			lose(t, committed, nil)
			require.Error(t, r.write(nil))
			assert.True(t, r.hasGap(), "the writer has to try again")
			r.addLost(newItem(testEntry("lost")))
			require.NoError(t, r.write(nil))
			assert.False(t, r.hasGap())

			total := 0

			for _, e := range findEvents(t) {
				var data struct{ Count int }

				if e.Action == string(activity.ActionGap) {
					require.NoError(t, json.Unmarshal(e.Data, &data))
					total += data.Count
				}
			}

			assert.Equal(t, 2, total)
		}
	})
	t.Run("Break", func(t *testing.T) {
		startChain(t, 5)
		r := current.Load()

		setHead(t, 3)
		lose(t, true, nil)
		require.Error(t, r.write(nil))
		require.NoError(t, r.write(nil))
		assert.EqualValues(t, 1, CurrentStatus().Breaks)
		assert.Len(t, verifyChain(t).Recorded, 1)
	})
	t.Run("GapInFile", func(t *testing.T) {
		// Of two gaps, the first one was recorded by the attempt.
		opt := startChain(t, 2)
		r, other := current.Load(), newRecorder(opt)

		other.addLost(newItem(testEntry("lost")))
		other.saveGap()
		lose(t, true, nil)
		batch := []*item{newItem(testEntry("a"))}
		require.Error(t, r.write(batch))
		other.addLost(newItem(testEntry("lost")))
		other.saveGap()
		require.NoError(t, r.write(batch))
		assert.Equal(t, []string{"1upload", "2upload", "gap", "aupload", "gap"}, paths(t))

		for _, e := range findEvents(t) {
			if e.Action == string(activity.ActionGap) {
				assert.Contains(t, string(e.Data), `"count":1`)
			}
		}
	})
	t.Run("ManyGapsInFile", func(t *testing.T) {
		// The own gap was recorded by the attempt, unlike those that commands have added since.
		opt := startChain(t, 2)
		r := current.Load()

		r.addLost(newItem(testEntry("lost")))
		lose(t, true, nil)
		require.Error(t, r.write(nil))

		for range maxGaps {
			other := newRecorder(opt)
			other.addLost(newItem(testEntry("lost")))
			other.saveGap()
		}

		require.NoError(t, r.write(nil))
		require.NoError(t, r.write(nil))

		var counts []int

		for _, e := range findEvents(t) {
			var data struct{ Count int }

			if e.Action == string(activity.ActionGap) {
				require.NoError(t, json.Unmarshal(e.Data, &data))
				counts = append(counts, data.Count)
			}
		}

		assert.Equal(t, []int{1, maxGaps}, counts)
	})
	t.Run("GapAdded", func(t *testing.T) {
		// Entries that a command has lost in the meantime are kept.
		opt := startChain(t, 2)
		r := current.Load()

		lose(t, true, nil)
		batch := []*item{newItem(testEntry("a"))}
		require.Error(t, r.write(batch))

		other := newRecorder(opt)
		other.addLost(newItem(testEntry("lost")))
		other.saveGap()
		require.NoError(t, r.write(batch))
		require.NoError(t, r.write([]*item{newItem(testEntry("b"))}))
		assert.Equal(t, []string{"1upload", "2upload", "aupload", "gap", "bupload"}, paths(t))
	})
}

// TestCommitBatch_HeadFile checks what happens if the head file cannot be written.
func TestCommitBatch_HeadFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only folder")
	}

	// readOnly makes the keys folder read-only until the returned function is called.
	readOnly := func(t *testing.T, dir string) func() {
		t.Helper()
		require.NoError(t, os.Chmod(dir, 0o500)) //nolint:gosec // test folder

		restore := func() { require.NoError(t, os.Chmod(dir, 0o700)) } //nolint:gosec // test folder

		t.Cleanup(restore)

		return restore
	}

	t.Run("Outdated", func(t *testing.T) {
		opt := startChain(t, 2)
		restore := readOnly(t, opt.KeysPath)

		// The entries are stored, but the failure is reported.
		activity.Record(testEntry("3"))
		activity.Record(testEntry("4"))
		assert.Len(t, findEvents(t), 4)
		assert.False(t, CurrentStatus().Recording)
		assert.Zero(t, CurrentStatus().Failures)
		assert.Equal(t, Result{Checked: 4}, verifyChain(t))

		// Within this process, the loss of the last ones is noticed.
		deleteEvents(t, 4, 4)
		assert.Equal(t, []Break{{4, 4, ReasonTail}}, verifyChain(t).New)
		restore()
		activity.Record(testEntry("5"))
		assert.True(t, CurrentStatus().Recording)
		assert.Empty(t, verifyChain(t).New)

		file, state, err := readHead(opt.KeysPath, testSigner("test"))

		require.NoError(t, err)
		assert.Equal(t, headValid, state)
		assert.EqualValues(t, 6, file.ID)
	})
	t.Run("GapAdded", func(t *testing.T) {
		// Another process that can write the file adds lost entries to it.
		opt := startChain(t, 2)
		r := current.Load()
		restore := readOnly(t, opt.KeysPath)

		activity.Record(testEntry("3"))
		require.Error(t, r.headError())
		restore()

		other := newRecorder(opt)
		other.addLost(newItem(testEntry("lost")))
		other.saveGap()
		require.NoError(t, r.write(nil))

		found := findEvents(t)

		require.Len(t, found, 4)
		assert.Equal(t, "gap", found[3].Action)
	})
	t.Run("Missing", func(t *testing.T) {
		// A break is not recorded with every write.
		opt := startChain(t, 2)

		require.NoError(t, os.Remove(headFileName(opt.KeysPath)))
		restore := readOnly(t, opt.KeysPath)
		activity.Record(testEntry("lost"))
		assert.Len(t, findEvents(t), 2)
		restore()
		activity.Record(testEntry("3"))

		found := findEvents(t)

		require.Len(t, found, 5)
		assert.Equal(t, "break", found[2].Action)
		assert.Equal(t, "gap", found[3].Action)
	})
	t.Run("New", func(t *testing.T) {
		opt := startChain(t, 0)

		restore := readOnly(t, opt.KeysPath)
		activity.Record(testEntry("lost"))
		assert.Empty(t, findEvents(t), "nothing is recorded without a head file")
		restore()
		activity.Record(testEntry("1"))
		assert.Empty(t, verifyChain(t).New)
	})
}

// TestRecorder_SaveGap_Limit checks that many lost entries of several processes are counted once.
func TestRecorder_SaveGap_Limit(t *testing.T) {
	opt := startChain(t, 1)
	r := current.Load()

	for range maxGaps + 10 {
		other := newRecorder(opt)
		other.addLost(newItem(testEntry("lost")))
		other.saveGap()
	}

	r.addLost(newItem(testEntry("lost")))
	require.NoError(t, r.write(nil))
	require.NoError(t, r.write([]*item{newItem(testEntry("next"))}))

	found := findEvents(t)

	require.Equal(t, []string{"upload", "gap", "upload"}, findActions(t))
	assert.Contains(t, string(found[1].Data), fmt.Sprintf(`"count":%d`, maxGaps+11))
}

// TestOpenSigner_Slow checks that a database that does not answer does not prevent that lost entries are saved.
func TestOpenSigner_Slow(t *testing.T) {
	opt := startChain(t, 1)
	r := newRecorder(opt)

	r.addLost(newItem(testEntry("lost")))
	require.NoError(t, r.setRunning())

	blocked, waiting := make(chan struct{}), make(chan struct{})
	name := "test:slow"

	require.NoError(t, entity.Db().Callback().Query().Before("gorm:query").Register(name, func(*gorm.DB) {
		close(waiting)
		<-blocked
	}))

	done := make(chan struct{})

	go func() {
		defer close(done)
		_, _ = r.openSigner(true)
	}()

	<-waiting
	require.NoError(t, entity.Db().Callback().Query().Remove(name))
	r.saveGap()
	assert.False(t, r.hasGap())
	close(blocked)
	<-done
}

// TestRecorder_SaveGap checks that lost entries are recorded by the next process.
func TestRecorder_SaveGap(t *testing.T) {
	opt := startChain(t, 2)
	replaceWriteBatch(t, func(*recorder, []*item) (int, error) { return 0, errRefused })
	activity.Record(testEntry("lost"))
	activity.Record(testEntry("lost"))
	assert.False(t, current.Load().hasGap())

	writeBatch = commitBatch
	current.Store(nil)
	Configure(opt)
	activity.Record(testEntry("next"))

	found := findEvents(t)

	require.Len(t, found, 4)
	assert.Equal(t, "gap", found[2].Action)
	assert.Contains(t, string(found[2].Data), `"count":2`)

	activity.Record(testEntry("next"))
	assert.Len(t, findEvents(t), 5, "the gap is recorded once")
	assert.Empty(t, verifyChain(t).New)
}

// TestOpenSigner checks when a key may be created.
func TestOpenSigner(t *testing.T) {
	var (
		mu      sync.Mutex
		created []bool
	)

	// calls returns the values with which the key was opened.
	calls := func() []bool {
		mu.Lock()
		defer mu.Unlock()

		return slices.Clone(created)
	}

	configure := func(t *testing.T) {
		mu.Lock()
		created = nil
		mu.Unlock()
		current.Store(nil)
		Configure(Options{KeysPath: testKeysPath(t), Signer: func(create bool) (Signer, error) {
			mu.Lock()
			defer mu.Unlock()

			if created = append(created, create); !create {
				return nil, os.ErrNotExist
			}

			return testSigner("test"), nil
		}})
	}

	t.Run("Command", func(t *testing.T) {
		resetLog(t)
		captureLog(t)
		configure(t)
		activity.Record(testEntry("lost"))
		assert.NotEmpty(t, calls())
		assert.NotContains(t, calls(), true)
		assert.Empty(t, findEvents(t))
		assert.EqualValues(t, 1, CurrentStatus().Failures)
	})
	t.Run("Server", func(t *testing.T) {
		resetLog(t)
		captureLog(t)
		configure(t)
		startWriter(t)
		activity.Record(testEntry("first"))
		Close(10 * time.Second)
		assert.Equal(t, true, calls()[0])
		assert.NotEmpty(t, findEvents(t))
	})
	t.Run("ServerWithEntries", func(t *testing.T) {
		startChain(t, 2)
		configure(t)
		assert.ErrorIs(t, Start(), os.ErrNotExist)
		activity.Record(testEntry("kept"))
		require.Eventually(t, func() bool { return !CurrentStatus().Recording }, 5*time.Second, time.Millisecond)
		assert.NotContains(t, calls(), true)
		assert.Len(t, findEvents(t), 2)
	})
	t.Run("NoSigner", func(t *testing.T) {
		resetLog(t)

		_, err := newRecorder(Options{}).openSigner(true)

		require.Error(t, err)

		_, err = newRecorder(Options{Signer: func(bool) (Signer, error) { return nil, nil }}).openSigner(true)

		assert.Error(t, err)
	})
}

// TestProcesses checks that processes which write at the same time, or are killed, leave a chain without a break.
func TestProcesses(t *testing.T) {
	t.Run("Concurrent", func(t *testing.T) {
		opt := startChain(t, 0)
		a, b := startHelper(t, opt.KeysPath, 200), startHelper(t, opt.KeysPath, 200)

		for range 50 {
			activity.Record(testEntry("server"))
			assert.Empty(t, verifyChain(t).New)
		}

		require.NoError(t, a.Wait())
		require.NoError(t, b.Wait())
		assert.Zero(t, CurrentStatus().Failures)
		assert.Equal(t, Result{Checked: 450}, verifyChain(t))
	})
	t.Run("KilledAtStart", func(t *testing.T) {
		for i := range 15 {
			opt := startChain(t, 0)
			cmd := startHelper(t, opt.KeysPath, 0)

			require.Eventually(t, func() bool { return len(findEvents(t)) > 0 }, 20*time.Second, time.Duration(100*i+50)*time.Microsecond)
			require.NoError(t, cmd.Process.Kill())
			_ = cmd.Wait()
			assert.Empty(t, verifyChain(t).New)
			activity.Record(testEntry("next"))

			result := verifyChain(t)

			assert.Empty(t, result.New)
			assert.Empty(t, result.Recorded)
		}
	})
	t.Run("Killed", func(t *testing.T) {
		opt := startChain(t, 1)

		for i := range 5 {
			cmd := startHelper(t, opt.KeysPath, 0)
			count := len(findEvents(t))

			require.Eventually(t, func() bool { return len(findEvents(t)) > count+2+i }, 20*time.Second, time.Millisecond)
			require.NoError(t, cmd.Process.Kill())
			_ = cmd.Wait()
			assert.Empty(t, verifyChain(t).New)
			activity.Record(testEntry("next"))
		}

		result := verifyChain(t)

		assert.Empty(t, result.New)
		assert.Empty(t, result.Recorded)
	})
}

// TestVerify_OldEntries checks that entries from before a reset are reported.
func TestVerify_OldEntries(t *testing.T) {
	now := time.Now()

	startRetention(t, now, 104*day, 103*day, 102*day, 1*day)

	_, err := Purge(context.Background(), now)

	require.NoError(t, err)

	events := findEvents(t)
	last := events[len(events)-1]

	// The old entries consist of one that was kept and the checkpoint, which names the ID 3 as the last removed one.
	require.Len(t, events, 2)

	done := Replace(activity.ActionReset)
	require.NoError(t, createTables())
	done(nil)
	activity.Record(testEntry("new"))
	assert.Empty(t, verifyChain(t).New)
	require.NoError(t, createTables())
	require.NoError(t, entity.UnscopedDb().Create(&events).Error)
	require.NoError(t, updateHead(entity.UnscopedDb(), headFile{ID: last.ID, Hash: last.RowHash, KeyID: last.KeyID}))
	assert.Contains(t, verifyChain(t).New, Break{6, 7, ReasonTail})
}

func TestNewBreaks(t *testing.T) {
	t.Run("Joined", func(t *testing.T) {
		assert.Equal(t, []Break{{1, 3, ReasonChanged}, {4, 4, ReasonMissing}, {6, 6, ReasonMissing}},
			newBreaks([]Break{{6, 6, ReasonMissing}, {1, 1, ReasonChanged}, {3, 3, ReasonChanged}, {2, 2, ReasonChanged}, {4, 4, ReasonMissing}}, &auditTrail{}))
	})
	t.Run("Known", func(t *testing.T) {
		trail := &auditTrail{
			breaks:   []recordedBreak{{Break: Break{3, 4, ReasonTail}}, {Break: Break{0, 0, ReasonHead}}},
			restores: []Break{{6, 7, "restore"}},
		}

		assert.Equal(t, []Break{{1, 2, ReasonMissing}, {5, 5, ReasonMissing}, {8, 9, ReasonMissing}},
			newBreaks([]Break{{1, 9, ReasonMissing}}, trail))
		assert.Empty(t, newBreaks([]Break{{3, 4, ReasonMissing}, {3, 3, ReasonChanged}, {6, 7, ReasonTail}}, trail))

		// A restore explains only that entries are missing.
		assert.Equal(t, []Break{{6, 6, ReasonChanged}}, newBreaks([]Break{{6, 6, ReasonChanged}}, trail))
	})
	t.Run("WithoutRange", func(t *testing.T) {
		head, key := Break{Reason: ReasonHead}, Break{Reason: ReasonKey}
		trail := &auditTrail{breaks: []recordedBreak{{Break: head}, {Break: key}}}

		assert.Equal(t, []Break{head}, newBreaks([]Break{head, head, key}, trail))
	})
	t.Run("Limit", func(t *testing.T) {
		var breaks []Break

		for i := range uint(300) {
			breaks = append(breaks, Break{2*i + 1, 2*i + 1, ReasonChanged})
		}

		result := newBreaks(breaks, &auditTrail{})

		require.Len(t, result, maxBreaks)
		assert.Equal(t, Break{199, 599, ReasonChanged}, result[maxBreaks-1])
	})
}

func TestAuditTrail_Add(t *testing.T) {
	var a auditTrail

	for _, e := range []entity.AuditEvent{
		{ID: 7, Channel: "audit", Action: "checkpoint", Data: []byte(`{"first":1,"last":5,"hash":"b"}`)},
		{ID: 8, Channel: "audit", Action: "checkpoint", Data: []byte(`{"first":1,"last":3,"hash":"a"}`)},
		{ID: 9, Channel: "audit", Action: "break", Data: []byte(`{"first":6,"last":6,"reason":"changed"}`)},
		{ID: 10, Channel: "audit", Action: "restore"},
		{ID: 11, Channel: "audit", Action: "reset", Data: []byte(`{"previous":20}`)},
		{ID: 12, Channel: "audit", Action: "restore", Data: []byte(`{`)},
		{ID: 13, Channel: "delete", Action: "restore", Data: []byte(`{"first":1,"last":9}`)},
		{ID: 14, Channel: "audit", Action: "gap", Data: []byte(`{"first":"2026-12-28T12:00:00Z","last":"2026-12-28T12:01:00Z","count":3}`)},
		{ID: 15, Channel: "delete", Action: "gap", Data: []byte(`{"count":5}`)},
	} {
		a.add(e)
	}

	assert.Equal(t, auditTrail{removed: 5, removedHash: "b", purgeID: 8, lost: 3,
		breaks:   []recordedBreak{{Break: Break{6, 6, ReasonChanged}, id: 9}},
		restores: []Break{{Reason: "restore"}, {Reason: "reset"}},
	}, a, "the checkpoint with the highest ID counts")
	assert.Len(t, a.known(ReasonMissing), 3)
	assert.Len(t, a.known(ReasonChanged), 1)
}

func TestChainCheck_SkipRemoved(t *testing.T) {
	now := time.Now()

	startRetention(t, now, 104*day, 103*day, 1*day)

	// The first two entries were read before the purge has removed them.
	c := &chainCheck{signer: testSigner("test"), issues: []Break{{1, 1, ReasonChanged}, {2, 2, ReasonChanged}, {3, 3, ReasonChanged}}}

	_, err := Purge(context.Background(), now)

	require.NoError(t, err)
	require.NoError(t, entity.UnscopedDb().Create(&entity.AuditEvent{ID: 2, EventTime: entity.Now()}).Error)
	require.NoError(t, c.skipRemoved(entity.UnscopedDb()))
	assert.EqualValues(t, 2, c.trail.removed)
	assert.NotEmpty(t, c.trail.removedHash)
	assert.Equal(t, []Break{{2, 2, ReasonChanged}, {3, 3, ReasonChanged}}, c.issues, "an entry that still exists is reported")
}

func TestInRanges(t *testing.T) {
	ranges := []Break{{0, 0, ""}, {5, 7, ""}}

	assert.True(t, inRanges(ranges, 5))
	assert.True(t, inRanges(ranges, 7))
	assert.False(t, inRanges(ranges, 8))
	assert.False(t, inRanges(ranges, 0))
}

func TestSubtractRanges(t *testing.T) {
	b := Break{5, 9, ReasonChanged}

	assert.Equal(t, []Break{b}, subtractRanges(b, []Break{{1, 4, ""}, {10, 12, ""}}))
	assert.Equal(t, []Break{{7, 9, ReasonChanged}}, subtractRanges(b, []Break{{1, 6, ""}}))
	assert.Equal(t, []Break{{5, 6, ReasonChanged}}, subtractRanges(b, []Break{{7, 20, ""}}))
	assert.Equal(t, []Break{{5, 5, ReasonChanged}, {9, 9, ReasonChanged}}, subtractRanges(b, []Break{{6, 7, ""}, {7, 8, ""}}))
	assert.Empty(t, subtractRanges(b, []Break{{5, 9, ""}}))
}

func TestEachTargets(t *testing.T) {
	startChain(t, 0)

	for i := range 3 {
		e := testEntry(fmt.Sprint(i))

		if i == 1 {
			e.Targets = nil
		} else {
			e.Targets = append(e.Targets, activity.Target{UID: "camera/12", Changes: changes.Changes{"Name": {Old: "a", New: "b"}}})
		}

		activity.Record(e)
	}

	events, seen := findEvents(t), map[uint]int{}

	require.NoError(t, eachTargets(entity.UnscopedDb(), events, func(e entity.AuditEvent, targets []entity.AuditEventTarget) {
		seen[e.ID] = len(targets)

		for _, target := range targets {
			assert.Equal(t, e.ID, target.EventID)
			assert.NotEmpty(t, target.Changes)
		}
	}))
	assert.Equal(t, map[uint]int{1: 2, 2: 0, 3: 2}, seen)
}
