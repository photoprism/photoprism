package audit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/fs"
)

// findActions returns the actions of all entries.
func findActions(t *testing.T) (result []string) {
	t.Helper()

	for _, e := range findEvents(t) {
		result = append(result, e.Action)
	}

	return result
}

func TestStart(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		resetLog(t)

		opt := testOptions(t)
		opt.Retention, opt.ReadOnly = 183*day, true
		Configure(opt)

		require.NoError(t, Start())
		require.Eventually(t, func() bool { return CurrentStatus().Checked }, 10*time.Second, time.Millisecond)
		assert.True(t, CurrentStatus().Integrity)
		activity.Record(testEntry("a"))
		Close(10 * time.Second)

		found := findEvents(t)

		require.Equal(t, []string{"start", "upload", "stop"}, findActions(t))
		assert.JSONEq(t, `{"retention":183,"readonly":true}`, string(found[0].Data))
		assert.Equal(t, "audit", found[0].Channel)
		assert.Equal(t, "system", found[0].Source)
		assert.Equal(t, "succeeded", found[2].Outcome)

		// The next server does not follow an unclean shutdown.
		current.Store(nil)
		Configure(opt)
		require.NoError(t, Start())
		Close(10 * time.Second)
		assert.Equal(t, Result{Checked: 5}, verifyChain(t))
	})
	t.Run("RemovesExpired", func(t *testing.T) {
		// A server that is never up at night removes old entries after its start.
		now := time.Now()

		startRetention(t, now, 104*day, 1*day)
		require.NoError(t, Start())
		require.Eventually(t, func() bool { return firstID(t) == 2 }, 10*time.Second, time.Millisecond)
		Close(10 * time.Second)
		assert.ElementsMatch(t, []string{"upload", "start", "checkpoint", "stop"}, findActions(t))
	})
	t.Run("RecordsBreak", func(t *testing.T) {
		// The check at the start finds what was changed while the server was not running.
		startChain(t, 5)
		updateEvent(t, 2, "path", "changed")
		require.NoError(t, Start())
		require.Eventually(t, func() bool { return CurrentStatus().Breaks == 1 }, 10*time.Second, time.Millisecond)
		assert.True(t, CurrentStatus().Recording)
		assert.Contains(t, findActions(t), "break")
	})
	t.Run("CountsBreakOnce", func(t *testing.T) {
		// The writer records the break with the start entry before the check has confirmed it.
		startChain(t, 5)
		setHead(t, 3)

		r := current.Load()

		unlock, err := r.lockHeadFile(lockTimeout)

		require.NoError(t, err)

		done := make(chan struct{})

		go func() {
			defer close(done)

			_, checkErr := Check(context.Background())
			assert.NoError(t, checkErr)
		}()

		time.Sleep(50 * time.Millisecond)

		// Without the lock, the same entry is written as if it had been free.
		signer := testSigner("test")
		events := findEvents(t)
		it := Break{Reason: ReasonHead}.item(activity.ActionBreak, nil)
		e := signItems(signer, []*item{it}, 5, events[4].RowHash)

		require.NoError(t, insertItems(entity.UnscopedDb(), e, []*item{it}))
		require.NoError(t, updateHead(entity.UnscopedDb(), headFile{ID: 6, Hash: e[0].RowHash, KeyID: signer.KeyID()}))
		r.addBreak(Break{Reason: ReasonHead}, 6)
		unlock()
		<-done
		assert.EqualValues(t, 1, CurrentStatus().Breaks)
	})
	t.Run("NoTables", func(t *testing.T) {
		resetLog(t)
		captureLog(t)
		t.Cleanup(func() { require.NoError(t, createTables()) })

		db := entity.UnscopedDb()

		require.NoError(t, db.Migrator().DropTable(&entity.AuditEventTarget{}))
		Configure(testOptions(t))
		require.Error(t, Start())
		assert.False(t, CurrentStatus().Recording)
	})
	t.Run("CreatesKeysFolder", func(t *testing.T) {
		resetLog(t)

		dir := filepath.Join(t.TempDir(), "config", "keys")

		Configure(Options{KeysPath: dir, Signer: func(create bool) (Signer, error) {
			if create {
				return testSigner("test"), os.WriteFile(filepath.Join(dir, fs.AuditKeyFile), []byte("test"), fs.ModeSecretFile)
			}

			return nil, os.ErrNotExist
		}})
		require.NoError(t, Start())
		Close(10 * time.Second)
		assert.Equal(t, []string{"start", "stop"}, findActions(t))
	})
	t.Run("WrongKey", func(t *testing.T) {
		opt := startChain(t, 2)

		require.NoError(t, os.Remove(headFileName(opt.KeysPath)))
		current.Store(nil)
		opt.Signer = func(bool) (Signer, error) { return testSigner("other"), nil }
		Configure(opt)
		require.ErrorContains(t, Start(), "signed with key")
		assert.False(t, CurrentStatus().Recording)
	})
}

func TestStop(t *testing.T) {
	t.Run("Unavailable", func(t *testing.T) {
		// A server that cannot write any longer stops without the entry, which marks an unclean shutdown.
		opt := startChain(t, 0)
		require.NoError(t, Start())
		require.Eventually(t, func() bool { return len(findEvents(t)) == 1 }, 10*time.Second, time.Millisecond)

		previous := transaction
		transaction = func(*gorm.DB, func(tx *gorm.DB) error) error { return errLost }

		t.Cleanup(func() { transaction = previous })

		start := time.Now()

		Close(200 * time.Millisecond)
		assert.Less(t, time.Since(start), 3*time.Second)
		<-current.Load().done
		transaction = previous
		current.Store(nil)
		Configure(opt)
		require.NoError(t, Start())
		Close(10 * time.Second)
		assert.Equal(t, []string{"start", "start", "stop"}, findActions(t))
		assert.Equal(t, 1, verifyChain(t).Unclean)
	})
	t.Run("DuringCheck", func(t *testing.T) {
		startChain(t, 5)

		reading, release := make(chan struct{}), make(chan struct{})

		beforeRead(t, 0, func() { close(reading); <-release })
		require.NoError(t, Start())
		<-reading

		done := make(chan struct{})

		go func() {
			defer close(done)
			Close(10 * time.Second)
		}()

		early := false

		select {
		case <-done:
			early = true
		case <-time.After(50 * time.Millisecond):
		}

		close(release)
		<-done
		assert.False(t, early, "the check has not ended")
		assert.False(t, CurrentStatus().Checked, "the check was canceled")
	})
}

// replaceTables emulates a restore that leaves the first entries, or all tables if none are left.
func replaceTables(t *testing.T, left uint) {
	t.Helper()

	if left == 0 {
		require.NoError(t, createTables())
		return
	}

	deleteEvents(t, left+1, 1000)
	setHead(t, left)
}

func TestReplace(t *testing.T) {
	t.Run("Off", func(t *testing.T) {
		resetLog(t)
		assert.NotPanics(t, func() { Replace(activity.ActionRestore)(nil); Flush() })
		assert.Empty(t, findEvents(t))
	})
	t.Run("Restore", func(t *testing.T) {
		startChain(t, 5)

		done := Replace(activity.ActionRestore)
		replaceTables(t, 3)
		done(nil)
		assert.Equal(t, []Break{{4, 5, "restore"}}, verifyChain(t).Restores, "also before it was recorded")
		assert.Empty(t, verifyChain(t).New)
		Flush()
		Flush()
		assert.Equal(t, []string{"upload", "upload", "upload", "restore"}, findActions(t))

		result := verifyChain(t)

		assert.Empty(t, result.New)
		assert.Equal(t, []Break{{4, 5, "restore"}}, result.Restores)
		assert.EqualValues(t, 6, findEvents(t)[3].ID, "no ID is used twice")
	})
	t.Run("Disabled", func(t *testing.T) {
		// What was replaced while recording is disabled is recorded by the next writer.
		for action, left := range map[activity.Action]uint{activity.ActionRestore: 3, activity.ActionReset: 0} {
			opt := startChain(t, 5)
			opt.Disabled = true
			Configure(opt)

			done := Replace(action)
			replaceTables(t, left)
			done(nil)
			Flush()
			assert.Len(t, findEvents(t), int(left))

			opt.Disabled = false
			Configure(opt)
			activity.Record(testEntry("enabled"))

			result := verifyChain(t)

			assert.Empty(t, result.New)
			assert.Empty(t, result.Recorded)
			assert.Equal(t, []Break{{left + 1, 5, string(action)}}, result.Restores)
			assert.Equal(t, []string{string(action), "upload"}, findActions(t)[left:])
		}
	})
	t.Run("DisabledSeveral", func(t *testing.T) {
		// Whatever follows a restore that is not recorded yet, its marker or a new one explains what is missing.
		for _, next := range []activity.Action{activity.ActionRestore, activity.ActionReset} {
			opt := startChain(t, 5)
			opt.Disabled = true
			Configure(opt)

			done := Replace(activity.ActionRestore)
			replaceTables(t, 3)
			done(nil)

			left := uint(0)

			if next == activity.ActionRestore {
				left = 2
			}

			done = Replace(next)
			replaceTables(t, left)
			done(nil)

			opt.Disabled = false
			Configure(opt)
			activity.Record(testEntry("enabled"))

			result := verifyChain(t)

			assert.Empty(t, result.New)
			assert.Empty(t, result.Recorded)
			assert.Equal(t, []Break{{left + 1, 5, string(next)}}, result.Restores)
		}
	})
	t.Run("DisabledBreakBefore", func(t *testing.T) {
		// A break is not recorded before a restore, but neither explained by it.
		opt := startChain(t, 5)
		opt.Disabled = true
		Configure(opt)
		deleteEvents(t, 5, 5)
		setHead(t, 4)
		Replace(activity.ActionRestore)(nil)
		assert.Len(t, findEvents(t), 4)

		opt.Disabled = false
		Configure(opt)
		activity.Record(testEntry("enabled"))
		assert.Equal(t, []Break{{5, 5, ReasonTail}}, verifyChain(t).Recorded)
	})
	t.Run("DisabledWithoutKey", func(t *testing.T) {
		// Without a key and a head file, there is nothing to announce.
		resetLog(t)
		hook := captureLog(t)
		Configure(Options{KeysPath: t.TempDir(), Disabled: true, Signer: func(create bool) (Signer, error) {
			assert.False(t, create)
			return nil, os.ErrNotExist
		}})

		for _, action := range []activity.Action{activity.ActionRestore, activity.ActionReset} {
			Replace(action)(nil)
		}

		assert.Empty(t, hook.AllEntries())
		assert.Equal(t, Result{}, verifyChain(t))

		// A head file without its key tells that something was recorded.
		require.NoError(t, os.WriteFile(headFileName(current.Load().opt.KeysPath), []byte("{}"), fs.ModeFile))
		Replace(activity.ActionRestore)(nil)
		assert.Len(t, logMessages(hook, "failed to announce a restore"), 1)
	})
	t.Run("RestoreWithoutTables", func(t *testing.T) {
		// The backup was created before the tables existed.
		startChain(t, 5)

		done := Replace(activity.ActionRestore)
		replaceTables(t, 0)
		done(nil)
		Flush()
		assert.Equal(t, []string{"restore"}, findActions(t))
		assert.Equal(t, []Break{{1, 5, "restore"}}, verifyChain(t).Restores)
		assert.Empty(t, verifyChain(t).New)
	})
	t.Run("RestoreToNewDatabase", func(t *testing.T) {
		// The database is new, while the keys folder was kept. The tables are created by the restore.
		startChain(t, 5)

		events := findEvents(t)[:3]

		require.NoError(t, entity.UnscopedDb().Migrator().DropTable(&entity.AuditEvent{}, &entity.AuditEventTarget{}, &entity.AuditEventHead{}))

		done := Replace(activity.ActionRestore)

		require.NoError(t, createTables())
		require.NoError(t, entity.UnscopedDb().Create(&events).Error)

		for _, e := range events {
			require.NoError(t, entity.UnscopedDb().Create(&entity.AuditEventTarget{EventID: e.ID, TargetUID: "ps6sg6be2lvl0yh7",
				Changes: newItem(testEntry("")).targets[0].Changes}).Error)
		}

		setHead(t, 3)
		done(nil)
		Flush()

		result := verifyChain(t)

		assert.Empty(t, result.New)
		assert.Empty(t, result.Recorded)
		assert.Equal(t, []Break{{4, 5, "restore"}}, result.Restores)
	})
	t.Run("OutdatedHeadFile", func(t *testing.T) {
		// The last writer has ended before it has updated the head file.
		for _, action := range []activity.Action{activity.ActionRestore, activity.ActionReset} {
			opt := startChain(t, 3)
			content, err := os.ReadFile(headFileName(opt.KeysPath))

			require.NoError(t, err)
			activity.Record(testEntry("4"))
			activity.Record(testEntry("5"))
			require.NoError(t, os.WriteFile(headFileName(opt.KeysPath), content, fs.ModeFile)) //nolint:gosec // test folder

			done := Replace(action)

			replaceTables(t, 0)
			done(nil)
			Flush()
			assert.Equal(t, []Break{{1, 5, string(action)}}, verifyChain(t).Restores)
			assert.EqualValues(t, 6, firstID(t), "no ID is used twice")
		}
	})
	t.Run("BreakBefore", func(t *testing.T) {
		// Entries that were already gone are recorded as a break, whether or not the restore succeeds.
		for _, err := range []error{nil, errRefused} {
			startChain(t, 5)
			deleteEvents(t, 5, 5)
			setHead(t, 4)
			Replace(activity.ActionRestore)(err)
			Flush()

			result := verifyChain(t)

			assert.Empty(t, result.New)
			assert.Equal(t, []Break{{5, 5, ReasonTail}}, result.Recorded)
		}
	})
	t.Run("BreakNotRecorded", func(t *testing.T) {
		// If entries that were already gone cannot be recorded, a restore does not explain them.
		for _, err := range []error{nil, errRefused} {
			startChain(t, 5)
			hook := captureLog(t)
			deleteEvents(t, 5, 5)
			setHead(t, 4)

			writeBatch = func(*recorder, []*item) (int, error) { return 0, errRefused }
			done := Replace(activity.ActionRestore)
			writeBatch = commitBatch

			assert.Len(t, logMessages(hook, "failed to announce a restore"), 1)
			done(err)
			Flush()
			assert.Equal(t, []Break{{5, 5, ReasonTail}}, verifyChain(t).Recorded)
		}
	})
	t.Run("CheckDuringRestore", func(t *testing.T) {
		// A server that is still running does not report entries whose targets are not restored yet.
		opt := startChain(t, 5)

		previous := lockTimeout
		lockTimeout = 20 * time.Millisecond

		t.Cleanup(func() { lockTimeout = previous })

		var targets []entity.AuditEventTarget

		require.NoError(t, entity.UnscopedDb().Find(&targets).Error)

		server := newRecorder(opt)
		done := Replace(activity.ActionRestore)

		require.NoError(t, entity.UnscopedDb().Where("1 = 1").Delete(&entity.AuditEventTarget{}).Error)

		_, err := server.check(context.Background())

		require.Error(t, err)
		assert.True(t, unavailable(err))
		assert.False(t, server.currentStatus().Checked)
		require.NoError(t, entity.UnscopedDb().Create(&targets).Error)
		done(nil)
		Flush()

		_, err = server.check(context.Background())

		require.NoError(t, err)
		assert.True(t, server.currentStatus().Integrity)
		assert.NotContains(t, findActions(t), "break")
	})
	t.Run("RestoreKeepsTables", func(t *testing.T) {
		// The backup does not contain the tables, so that the entries are still there.
		startChain(t, 5)
		Replace(activity.ActionRestore)(nil)
		Flush()

		found := findEvents(t)

		require.Len(t, found, 6)
		assert.Equal(t, "restore", found[5].Action)
		assert.NotContains(t, string(found[5].Data), "first")
		assert.Empty(t, verifyChain(t).New)
	})
	t.Run("RestoreFailed", func(t *testing.T) {
		opt := startChain(t, 5)

		Replace(activity.ActionRestore)(errRefused)
		Flush()
		assert.Len(t, findEvents(t), 5)

		file, _, err := readHead(opt.KeysPath, testSigner("test"))

		require.NoError(t, err)
		assert.Nil(t, file.Marker)

		// A restore that has failed halfway is recorded nevertheless.
		done := Replace(activity.ActionRestore)
		replaceTables(t, 3)
		done(errRefused)
		Flush()
		assert.Equal(t, []string{"upload", "upload", "upload", "restore"}, findActions(t))
	})
	t.Run("RestoreNew", func(t *testing.T) {
		// An instance that has not recorded anything yet restores the log of another one with the same key.
		opt := startChain(t, 5)

		require.NoError(t, os.Remove(headFileName(opt.KeysPath)))

		events, targets := findEvents(t), findTargets(t, 5)

		require.NoError(t, createTables())

		done := Replace(activity.ActionRestore)

		require.NoError(t, entity.UnscopedDb().Create(&events).Error)
		setHead(t, 5)
		require.Len(t, targets, 1)

		for i := range events {
			targets[0].EventID = events[i].ID
			require.NoError(t, entity.UnscopedDb().Create(&targets).Error)
		}

		done(nil)
		Flush()

		result := verifyChain(t)

		assert.Empty(t, result.New)
		assert.Len(t, result.Restores, 1)
		assert.Empty(t, result.Recorded)
	})
	t.Run("RestoreMissingHeadFile", func(t *testing.T) {
		// The missing head file is recorded as a break first, which the system log names after the restore.
		opt := startChain(t, 5)
		hook := captureLog(t)

		require.NoError(t, os.Remove(headFileName(opt.KeysPath)))

		done := Replace(activity.ActionRestore)
		assert.Equal(t, []Break{{0, 0, ReasonHead}}, verifyChain(t).Recorded)
		replaceTables(t, 3)
		done(nil)
		Flush()
		assert.Len(t, logMessages(hook, "recorded break"), 1)
		assert.Equal(t, []Break{{4, 6, "restore"}}, verifyChain(t).Restores)
		assert.Empty(t, verifyChain(t).New)
	})
	t.Run("RestoreHeadFileNotWritable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root can write to a read-only folder")
		}

		// A restore that cannot be announced goes on, and is reported as a break.
		opt := startChain(t, 5)
		hook := captureLog(t)

		require.NoError(t, os.Chmod(opt.KeysPath, 0o500))       //nolint:gosec // test folder
		t.Cleanup(func() { _ = os.Chmod(opt.KeysPath, 0o700) }) //nolint:gosec // test folder

		done := Replace(activity.ActionRestore)
		replaceTables(t, 3)
		done(nil)
		assert.Len(t, logMessages(hook, "failed to announce a restore"), 1)
		require.NoError(t, os.Chmod(opt.KeysPath, 0o700)) //nolint:gosec // test folder
		Flush()
		assert.Equal(t, []Break{{4, 5, ReasonTail}}, verifyChain(t).Recorded)
	})
	t.Run("Reset", func(t *testing.T) {
		startChain(t, 5)

		done := Replace(activity.ActionReset)
		replaceTables(t, 0)
		done(nil)
		Flush()
		activity.Record(testEntry("next"))

		found := findEvents(t)

		require.Equal(t, []string{"reset", "upload"}, findActions(t))
		assert.EqualValues(t, 6, found[0].ID)
		assert.Contains(t, string(found[0].Data), `"last":5`)
		assert.Empty(t, verifyChain(t).New)
	})
	t.Run("ResetFailed", func(t *testing.T) {
		startChain(t, 5)
		Replace(activity.ActionReset)(errRefused)
		activity.Record(testEntry("next"))
		assert.Equal(t, Result{Checked: 6}, verifyChain(t))
		assert.NotContains(t, findActions(t), "reset")
	})
	t.Run("ResetDamagedHeadFile", func(t *testing.T) {
		opt := startChain(t, 5)

		require.NoError(t, os.WriteFile(headFileName(opt.KeysPath), []byte("{}"), fs.ModeFile))

		done := Replace(activity.ActionReset)
		replaceTables(t, 0)
		done(nil)
		Flush()
		assert.Equal(t, []string{"reset"}, findActions(t))
		assert.Contains(t, string(findEvents(t)[0].Data), `"last":6`)
	})
	t.Run("ResetWithoutKey", func(t *testing.T) {
		// After a reset without the key, a server starts with a new one.
		opt := startChain(t, 5)

		current.Store(nil)

		created := ""
		opt.Signer = func(create bool) (Signer, error) {
			if create {
				created = "new"
			}

			if created == "" {
				return nil, os.ErrNotExist
			}

			return testSigner(created), nil
		}
		Configure(opt)
		Replace(activity.ActionReset)(errRefused)
		assert.FileExists(t, headFileName(opt.KeysPath))
		Replace(activity.ActionReset)(nil)
		assert.FileExists(t, headFileName(opt.KeysPath), "the entries still exist")

		done := Replace(activity.ActionReset)
		replaceTables(t, 0)
		done(nil)
		assert.NoFileExists(t, headFileName(opt.KeysPath))
		Flush()
		assert.Empty(t, findEvents(t), "a command does not create a key")
		require.NoError(t, Start())
		Close(10 * time.Second)
		assert.Contains(t, findActions(t), "start")
		assert.Empty(t, verifyChain(t).New)
	})
	t.Run("ResetUnreadableKey", func(t *testing.T) {
		// If the key exists, the head file is kept, so that the server notices that the entries are gone.
		opt := startChain(t, 5)

		current.Store(nil)

		signer := opt.Signer
		opt.Signer = func(bool) (Signer, error) { return nil, os.ErrPermission }
		Configure(opt)

		done := Replace(activity.ActionReset)
		replaceTables(t, 0)
		done(nil)
		assert.FileExists(t, headFileName(opt.KeysPath))

		opt.Signer = signer
		current.Store(nil)
		Configure(opt)
		activity.Record(testEntry("next"))
		assert.Equal(t, []Break{{1, 5, ReasonTail}}, verifyChain(t).Recorded)
	})
	t.Run("BlocksWriters", func(t *testing.T) {
		// A server that is still running writes its entries after the restore.
		opt := startChain(t, 5)

		previous := lockTimeout
		lockTimeout = 20 * time.Millisecond

		t.Cleanup(func() { lockTimeout = previous })

		done := Replace(activity.ActionRestore)
		server := newRecorder(opt)

		require.Error(t, server.write([]*item{newItem(testEntry("server"))}))
		replaceTables(t, 3)
		done(nil)
		require.NoError(t, server.write([]*item{newItem(testEntry("server"))}))
		assert.Equal(t, []string{"upload", "upload", "upload", "restore", "upload"}, findActions(t))
		assert.Empty(t, verifyChain(t).New)
	})
}

func TestRecorder_StartupCheck(t *testing.T) {
	startChain(t, 2)
	require.NoError(t, current.Load().startupCheck())

	_, err := Check(context.Background())

	require.NoError(t, err)

	provider := errors.New("no provider")
	r := newRecorder(Options{Signer: func(bool) (Signer, error) { return nil, provider }, KeysPath: t.TempDir()})

	assert.ErrorIs(t, r.startupCheck(), provider)
}
