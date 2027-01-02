package audit

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// testDbFile is the SQLite database of this package.
const testDbFile = ".audit.db"

func TestMain(m *testing.M) {
	os.Exit(runTestMain(m))
}

// runTestMain opens a database that has only the tables of this package, as they need no other fixtures.
func runTestMain(m *testing.M) int {
	event.SystemLog = logrus.StandardLogger()
	logrus.SetLevel(logrus.WarnLevel)

	conn := &entity.DbConn{Driver: os.Getenv("PHOTOPRISM_TEST_DRIVER"), Dsn: os.Getenv("PHOTOPRISM_TEST_DSN")}

	if conn.Dsn == "" || conn.Driver == "" || dsn.ParseDriver(conn.Driver) == dsn.DriverSQLite3 {
		conn = &entity.DbConn{Driver: dsn.DriverSQLite3, Dsn: testDbFile}
	}

	if conn.Dsn == testDbFile && os.Getenv(helperEnv) == "" {
		_ = os.Remove(testDbFile)
	}

	conn.Dsn = entity.TestDbDSN(conn.Driver, conn.Dsn)
	entity.SetDbProvider(conn)

	// The test binary also serves as a second process that writes entries.
	if keysPath := os.Getenv(helperEnv); keysPath != "" {
		defer conn.Close()
		return runHelper(keysPath)
	}

	defer fs.PurgeTestDbFiles(".", false)
	defer conn.Close()

	if err := createTables(); err != nil {
		fmt.Println(err)
		return 1
	}

	return m.Run()
}

const (
	// helperEnv is the variable that passes the keys folder to a second process.
	helperEnv = "PHOTOPRISM_TEST_AUDIT_KEYS"
	// helperEntries is the number of entries a second process writes, or 0 to write until it is killed.
	helperEntries = "PHOTOPRISM_TEST_AUDIT_ENTRIES"
)

// runHelper writes entries like a command and returns the exit code.
func runHelper(keysPath string) int {
	n, _ := strconv.Atoi(os.Getenv(helperEntries))

	Configure(Options{Signer: func(bool) (Signer, error) { return testSigner("test"), nil }, KeysPath: keysPath})

	for i := 0; n == 0 || i < n; i++ {
		activity.Record(testEntry(fmt.Sprintf("%d/%d", os.Getpid(), i)))
	}

	if CurrentStatus().Failures > 0 {
		return 1
	}

	return 0
}

// startHelper starts a second process that writes n entries, or writes until it is killed if n is 0.
func startHelper(t *testing.T, keysPath string, n int) *exec.Cmd {
	t.Helper()

	cmd := exec.Command(os.Args[0]) //nolint:gosec // the test binary
	cmd.Env = append(os.Environ(), helperEnv+"="+keysPath, helperEntries+"="+strconv.Itoa(n))
	cmd.Stderr = os.Stderr

	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	return cmd
}

// createTables drops and creates the tables of this package.
func createTables() error {
	db := entity.UnscopedDb()

	for _, model := range []any{&entity.AuditEvent{}, &entity.AuditEventTarget{}, &entity.AuditEventHead{}} {
		if err := db.Migrator().DropTable(model); err != nil {
			return err
		} else if err = entity.CreateTable(db, model); err != nil {
			return err
		}
	}

	return entity.CreateAuditEventHead(db)
}

// resetLog removes all entries, switches recording off, and restores both when the test ends.
func resetLog(t *testing.T) {
	t.Helper()

	reset := func() {
		db := entity.UnscopedDb()

		require.NoError(t, db.Where("1 = 1").Delete(&entity.AuditEventTarget{}).Error)
		require.NoError(t, db.Where("1 = 1").Delete(&entity.AuditEvent{}).Error)
		require.NoError(t, db.Where("1 = 1").Delete(&entity.AuditEventHead{}).Error)
		require.NoError(t, entity.CreateAuditEventHead(db))
	}

	reset()
	Disable()

	t.Cleanup(func() {
		stopWriter()
		Disable()
		reset()
	})
}

// testSigner signs with a key that is not secret.
type testSigner string

// Sign returns the signature of data.
func (s testSigner) Sign(data []byte) []byte {
	h := hmac.New(sha256.New, []byte(s))
	h.Write(data)

	return h.Sum(nil)
}

// KeyID returns the fingerprint of the key.
func (s testSigner) KeyID() string {
	return rnd.Sha256([]byte(s))[:16]
}

// testOptions returns options with an existing key and a keys folder that is removed when the test ends.
func testOptions(t *testing.T) Options {
	t.Helper()

	return Options{
		Signer:   func(bool) (Signer, error) { return testSigner("test"), nil },
		KeysPath: testKeysPath(t),
	}
}

// testKeysPath returns a new keys folder with a key file, which is only locked in tests.
func testKeysPath(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()

	require.NoError(t, os.WriteFile(filepath.Join(dir, fs.AuditKeyFile), []byte("test"), fs.ModeSecretFile))

	// A writer that is running must not create files while the folder is removed.
	t.Cleanup(stopWriter)

	return dir
}

// startWriter starts the writer without the entries that record the start and stop of a server.
func startWriter(t *testing.T) {
	t.Helper()

	r := current.Load()

	require.NoError(t, r.setRunning())

	go func() {
		defer close(r.done)
		r.run()
	}()
}

// stopWriter stops the writer, if one was started, and waits until it no longer uses anything a test replaced.
func stopWriter() {
	Close(0)

	if r := current.Load(); r != nil && r.running() {
		<-r.done
		r.background.Wait()
	}
}

// captureLog returns the hook that receives the system log until the test ends.
func captureLog(t *testing.T) *logtest.Hook {
	t.Helper()

	logger, hook := logtest.NewNullLogger()
	previous := event.SystemLog
	event.SystemLog = logger

	t.Cleanup(func() {
		stopWriter()
		event.SystemLog = previous
	})

	return hook
}

// logMessages returns the captured messages that contain s.
func logMessages(hook *logtest.Hook, s string) (result []string) {
	for _, e := range hook.AllEntries() {
		if strings.Contains(e.Message, s) {
			result = append(result, e.Message)
		}
	}

	return result
}

// replaceWriteBatch replaces the function that writes a batch until the test ends.
func replaceWriteBatch(t *testing.T, f func(r *recorder, batch []*item) (int, error)) {
	t.Helper()

	previous, delay := writeBatch, retryDelay
	writeBatch, retryDelay = f, 5*time.Millisecond

	t.Cleanup(func() {
		stopWriter()
		writeBatch, retryDelay = previous, delay
	})
}

// findEvents returns all entries in the order of their IDs.
func findEvents(t *testing.T) (result []entity.AuditEvent) {
	t.Helper()
	require.NoError(t, entity.UnscopedDb().Order("id").Find(&result).Error)

	return result
}

// findTargets returns the targets of an entry in the order of their UIDs.
func findTargets(t *testing.T, id uint) (result []entity.AuditEventTarget) {
	t.Helper()
	require.NoError(t, entity.UnscopedDb().Where("event_id = ?", id).Order("target_uid").Find(&result).Error)

	return result
}

// testEntry returns an entry whose path contains name.
func testEntry(name string) activity.Entry {
	return activity.Entry{
		Actor:   activity.Actor{UserUID: "uqxetse3cy5eo9z2", UserName: "alice", Source: activity.SourceWeb},
		Channel: activity.ChannelUpload,
		Action:  activity.ActionUpload,
		Outcome: status.Succeeded,
		Path:    name,
		Targets: []activity.Target{{UID: "ps6sg6be2lvl0yh7", Changes: changes.Changes{"Title": {Old: "before-value", New: "after-value"}}}},
	}
}

// errLost is an error for a lost connection, and errRefused one for a value the database does not accept.
var (
	errLost    = fmt.Errorf("test: %w", mysql.ErrInvalidConn)
	errRefused = errors.New("test: value refused")
)

func TestConfigure(t *testing.T) {
	t.Run("Off", func(t *testing.T) {
		resetLog(t)

		assert.False(t, Enabled())
		assert.False(t, Configured())
		assert.NoError(t, Start())
		activity.Record(testEntry("off"))
		Close(time.Second)
		assert.Empty(t, findEvents(t))
		assert.Equal(t, Status{}, CurrentStatus())
	})
	t.Run("Disable", func(t *testing.T) {
		resetLog(t)
		Configure(testOptions(t))
		assert.True(t, activity.Enabled())
		Disable()
		assert.False(t, Enabled())
		assert.False(t, activity.Enabled())
	})
	t.Run("OtherRecorder", func(t *testing.T) {
		// Actions that something else receives are not stored.
		resetLog(t)
		activity.SetRecorder(func(activity.Event) {})
		activity.Record(testEntry("other"))

		assert.True(t, activity.Enabled())
		assert.False(t, Enabled())
		assert.Empty(t, findEvents(t))
	})
	t.Run("Session", func(t *testing.T) {
		// A sign-in is stored once, also if recording was configured again.
		resetLog(t)
		Configure(testOptions(t))
		Configure(testOptions(t))
		event.SessionInfo(event.SessionEvent{Action: event.SessionLogin, Outcome: status.Succeeded, Record: event.SessionRecord{UserUID: "uqxetse3cy5eo9z2"}})

		found := findEvents(t)

		require.Len(t, found, 1)
		assert.Equal(t, []string{"session", "login"}, []string{found[0].Channel, found[0].Action})
	})
	t.Run("On", func(t *testing.T) {
		resetLog(t)
		Configure(testOptions(t))

		assert.True(t, Enabled())
		assert.True(t, CurrentStatus().Recording)
		assert.Empty(t, findEvents(t))
	})
	t.Run("Disabled", func(t *testing.T) {
		opt := startChain(t, 2)
		opt.Disabled = true
		Configure(opt)

		assert.Equal(t, []bool{true, false, true, false}, []bool{Configured(), Enabled(), Disabled(), activity.Enabled()})
		require.NoError(t, Start())
		activity.Record(testEntry("disabled"))
		record(activity.NewEvent(testEntry("disabled")))
		event.SessionInfo(event.SessionEvent{Action: event.SessionLogin, Outcome: status.Succeeded, Record: event.SessionRecord{UserUID: "uqxetse3cy5eo9z2"}})
		replaceWriteBatch(t, func(*recorder, []*item) (int, error) { t.Error("nothing is written"); return 0, nil })
		Probe(time.Second)
		Flush()
		Close(time.Second)
		assert.Equal(t, Status{}, CurrentStatus())
		assert.Len(t, findEvents(t), 2)

		// Existing entries can still be checked.
		assert.Equal(t, Result{Checked: 2}, verifyChain(t))
		require.NoError(t, CheckEntries(entity.UnscopedDb(), findEvents(t), func(_ entity.AuditEvent, _ []entity.AuditEventTarget, s Signature) {
			assert.Equal(t, SignatureValid, s)
		}))

		// The log continues without a break.
		replaceWriteBatch(t, commitBatch)
		opt.Disabled = false
		Configure(opt)
		assert.Equal(t, []bool{true, false, true}, []bool{Enabled(), Disabled(), activity.Enabled()})
		activity.Record(testEntry("enabled"))
		assert.Equal(t, Result{Checked: 3}, verifyChain(t))
	})
	t.Run("Running", func(t *testing.T) {
		resetLog(t)
		Configure(testOptions(t))
		startWriter(t)

		r := current.Load()

		Configure(testOptions(t))
		assert.Same(t, r, current.Load())
		assert.Error(t, Start(), "it was already started")
	})
}

func TestRecord(t *testing.T) {
	t.Run("Direct", func(t *testing.T) {
		resetLog(t)
		Configure(testOptions(t))

		activity.Record(testEntry("first"))
		activity.Record(testEntry("second"))

		found := findEvents(t)

		require.Len(t, found, 2)
		assert.EqualValues(t, 1, found[0].ID)
		assert.EqualValues(t, 2, found[1].ID)
		assert.Equal(t, "first", found[0].Path)
		assert.Equal(t, "alice", found[0].UserName)
		assert.Equal(t, "upload", found[0].Channel)
		assert.Equal(t, level.Info, found[0].Severity)
		assert.WithinDuration(t, time.Now(), found[0].EventTime, 5*time.Second)

		targets := findTargets(t, 2)

		require.Len(t, targets, 1)
		assert.JSONEq(t, `{"Title":{"old":"before-value","new":"after-value"}}`, string(targets[0].Changes))
		assert.False(t, CurrentStatus().LastWrite.IsZero())
	})
	t.Run("Queued", func(t *testing.T) {
		resetLog(t)
		Configure(testOptions(t))
		startWriter(t)

		for i := range 250 {
			activity.Record(testEntry(fmt.Sprintf("%03d", i)))
		}

		require.Eventually(t, func() bool { return CurrentStatus().Queued == 0 }, 10*time.Second, 5*time.Millisecond)

		found := findEvents(t)

		require.Len(t, found, 250)

		for i, e := range found {
			assert.EqualValues(t, i+1, e.ID)
			assert.Equal(t, fmt.Sprintf("%03d", i), e.Path)
		}
	})
	t.Run("ValuesChangeLater", func(t *testing.T) {
		resetLog(t)
		Configure(testOptions(t))
		startWriter(t)

		albums := []string{"as6sg6bipotaajfa"}
		e := testEntry("copy")
		e.Data = map[string]any{"albums": albums}
		e.Targets[0].Changes["Albums"] = changes.Change{Old: []string{}, New: albums}

		activity.Record(e)

		albums[0], e.Data["albums"], e.Targets[0].UID = "changed", "changed", "changed"
		e.Targets[0].Changes["Title"] = changes.Change{New: "changed"}

		Close(10 * time.Second)

		found := findEvents(t)

		require.Len(t, found, 1)
		assert.JSONEq(t, `{"albums":["as6sg6bipotaajfa"]}`, string(found[0].Data))

		targets := findTargets(t, 1)

		require.Len(t, targets, 1)
		assert.Equal(t, "ps6sg6be2lvl0yh7", targets[0].TargetUID)
		assert.JSONEq(t, `{"Albums":{"new":["as6sg6bipotaajfa"],"old":[]},"Title":{"new":"after-value","old":"before-value"}}`, string(targets[0].Changes))
	})
	t.Run("Panic", func(t *testing.T) {
		resetLog(t)
		Configure(testOptions(t))

		e := testEntry("panic")
		e.Data = map[string]any{"files": 1, "value": panicValue{}}

		assert.NotPanics(t, func() { activity.Record(e) })

		found := findEvents(t)

		require.Len(t, found, 1)
		assert.JSONEq(t, `{"files":1,"value":null}`, string(found[0].Data))
	})
	t.Run("NoDatabase", func(t *testing.T) {
		resetLog(t)
		hook := captureLog(t)
		Configure(testOptions(t))

		provider := &entity.DbConn{Driver: dsn.DriverSQLite3, Dsn: dsn.SQLiteTestDSN(testDbFile)}

		if entity.DbDialect() != dsn.DialectSQLite {
			t.Skip("the provider is restored only on SQLite")
		}

		entity.SetDbProvider(nil)
		t.Cleanup(func() { entity.SetDbProvider(provider) })

		activity.Record(testEntry("lost"))

		assert.False(t, CurrentStatus().Recording)
		assert.EqualValues(t, 1, CurrentStatus().Failures)
		assert.Len(t, logMessages(hook, "lost entry"), 1)
		entity.SetDbProvider(provider)
	})
}

// panicValue is a value that cannot be encoded.
type panicValue struct{}

// MarshalJSON panics.
func (panicValue) MarshalJSON() ([]byte, error) { panic("test") }

// TestRecord_Unavailable checks that no entry is lost or written twice while the database is unavailable.
func TestRecord_Unavailable(t *testing.T) {
	resetLog(t)
	hook := captureLog(t)

	var mu sync.Mutex

	attempts, available := 0, false

	replaceWriteBatch(t, func(r *recorder, batch []*item) (int, error) {
		mu.Lock()
		defer mu.Unlock()

		if attempts++; !available {
			return 0, errLost
		}

		return commitBatch(r, batch)
	})

	Configure(testOptions(t))
	startWriter(t)

	for i := range 150 {
		activity.Record(testEntry(fmt.Sprintf("%03d", i)))
	}

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()

		return attempts > 3
	}, 5*time.Second, time.Millisecond)

	s := CurrentStatus()

	assert.False(t, s.Recording)
	assert.EqualValues(t, 150, s.Queued)
	assert.Zero(t, s.Failures)
	assert.False(t, s.LastFailure.IsZero())
	assert.Empty(t, findEvents(t))

	mu.Lock()
	available = true
	mu.Unlock()

	require.Eventually(t, func() bool { return CurrentStatus().Queued == 0 }, 5*time.Second, time.Millisecond)

	s = CurrentStatus()

	assert.True(t, s.Recording)
	assert.False(t, s.LastFailure.IsZero(), "the outage stays visible")

	found := findEvents(t)

	require.Len(t, found, 150)

	for i, e := range found {
		assert.Equal(t, fmt.Sprintf("%03d", i), e.Path)
	}

	// The first error is reported at once, repeated ones at most once per interval above debug level.
	failures := 0

	for _, e := range hook.AllEntries() {
		if e.Level == logrus.ErrorLevel {
			failures++
		}
	}

	assert.Equal(t, 1, failures)
	assert.Len(t, logMessages(hook, "recording resumed"), 1)
}

// TestRecord_Refused checks that an entry the database refuses does not affect the others.
func TestRecord_Refused(t *testing.T) {
	// refuse writes a batch unless it contains the path "bad".
	refuse := func(r *recorder, batch []*item) (int, error) {
		for _, it := range batch {
			if it.event.Path == "bad" {
				return 0, errRefused
			}
		}

		return commitBatch(r, batch)
	}

	t.Run("Queued", func(t *testing.T) {
		resetLog(t)
		hook := captureLog(t)
		replaceWriteBatch(t, refuse)
		Configure(testOptions(t))
		startWriter(t)

		for _, name := range []string{"a", "b", "bad", "c"} {
			activity.Record(testEntry(name))
		}

		Close(10 * time.Second)

		var paths, actions []string

		for _, e := range findEvents(t) {
			paths = append(paths, e.Path)
			actions = append(actions, e.Action)
		}

		assert.Equal(t, []string{"a", "b", "", "c"}, paths)
		assert.Equal(t, []string{"upload", "upload", "gap", "upload"}, actions)
		assert.EqualValues(t, 1, verifyChain(t).Lost)
		assert.EqualValues(t, 1, CurrentStatus().Failures)
		assert.True(t, CurrentStatus().Recording)

		lost := logMessages(hook, "lost entry")

		require.Len(t, lost, 1)
		assert.Contains(t, lost[0], "alice")
		assert.Contains(t, lost[0], "upload/upload")
		assert.Contains(t, lost[0], "succeeded")
		assert.Contains(t, lost[0], "targets ps6sg6be2lvl0yh7 'Title'")
		assert.NotContains(t, lost[0], "before-value")
		assert.NotContains(t, lost[0], "after-value")
	})
	t.Run("Last", func(t *testing.T) {
		resetLog(t)
		captureLog(t)
		replaceWriteBatch(t, refuse)
		Configure(testOptions(t))
		startWriter(t)
		activity.Record(testEntry("bad"))

		// The gap is recorded without waiting for another entry.
		require.Eventually(t, func() bool { return len(findEvents(t)) == 1 }, 5*time.Second, 5*time.Millisecond)
		assert.Equal(t, "gap", findEvents(t)[0].Action)
		assert.True(t, CurrentStatus().Recording)
	})
	t.Run("Direct", func(t *testing.T) {
		resetLog(t)
		captureLog(t)
		replaceWriteBatch(t, refuse)
		Configure(testOptions(t))
		activity.Record(testEntry("bad"))
		assert.False(t, CurrentStatus().Recording)
		activity.Record(testEntry("good"))
		assert.True(t, CurrentStatus().Recording)

		found := findEvents(t)

		require.Len(t, found, 2)
		assert.Equal(t, "gap", found[0].Action)
		assert.Equal(t, "good", found[1].Path)
	})
	t.Run("Everything", func(t *testing.T) {
		resetLog(t)
		captureLog(t)
		replaceWriteBatch(t, func(*recorder, []*item) (int, error) { return 0, errRefused })
		Configure(testOptions(t))
		startWriter(t)
		activity.Record(testEntry("kept"))

		// An entry is not lost if the database refuses to write without it as well.
		require.Eventually(t, func() bool { return !CurrentStatus().Recording }, 5*time.Second, time.Millisecond)
		time.Sleep(50 * time.Millisecond)
		assert.EqualValues(t, 1, CurrentStatus().Queued)
		assert.Zero(t, CurrentStatus().Failures)
	})
}

// TestRecord_Outage checks that nothing is lost if the database becomes unavailable while entries are written singly.
func TestRecord_Outage(t *testing.T) {
	resetLog(t)
	captureLog(t)

	single := 0

	replaceWriteBatch(t, func(r *recorder, batch []*item) (int, error) {
		switch {
		case len(batch) > 1 && single == 0:
			return 0, errRefused
		case len(batch) == 1:
			if single++; single == 2 {
				return 0, errLost
			}
		}

		return commitBatch(r, batch)
	})
	Configure(testOptions(t))
	startWriter(t)

	for _, name := range []string{"a", "b", "c"} {
		activity.Record(testEntry(name))
	}

	Close(10 * time.Second)

	var paths []string

	for _, e := range findEvents(t) {
		paths = append(paths, e.Path)
	}

	assert.Equal(t, []string{"a", "b", "c"}, paths)
	assert.Zero(t, CurrentStatus().Failures)
}

// TestRecord_QueueFull checks that Record does not wait for the writer, and that lost entries are counted.
func TestRecord_QueueFull(t *testing.T) {
	t.Run("Entries", func(t *testing.T) {
		resetLog(t)
		hook := captureLog(t)

		var unblock sync.Once

		blocked := make(chan struct{})

		replaceWriteBatch(t, func(r *recorder, batch []*item) (int, error) {
			<-blocked
			return commitBatch(r, batch)
		})
		t.Cleanup(func() { unblock.Do(func() { close(blocked) }) })
		Configure(testOptions(t))
		startWriter(t)

		start := time.Now()

		for range queueSize + 30 {
			activity.Record(testEntry("full"))
		}

		assert.Less(t, time.Since(start), 5*time.Second)
		assert.EqualValues(t, queueSize, CurrentStatus().Queued)
		assert.EqualValues(t, 30, CurrentStatus().Failures)
		assert.False(t, CurrentStatus().Recording)
		assert.Len(t, logMessages(hook, "lost entry"), 30)

		failed := logMessages(hook, "recording failed")

		require.NotEmpty(t, failed)
		assert.Contains(t, failed[0], "queue is full")
		assert.Equal(t, logrus.ErrorLevel, hook.AllEntries()[0].Level)

		unblock.Do(func() { close(blocked) })
		require.Eventually(t, func() bool { return CurrentStatus().Queued == 0 }, 30*time.Second, 5*time.Millisecond)

		var gaps []entity.AuditEvent

		require.NoError(t, entity.UnscopedDb().Where("action = ?", activity.ActionGap).Find(&gaps).Error)
		require.Len(t, gaps, 1)
		assert.Contains(t, string(gaps[0].Data), `"actions":{"upload/upload":30},"count":30`)
		assert.Len(t, findEvents(t), queueSize+1)
		assert.True(t, CurrentStatus().Recording)
	})
	t.Run("Memory", func(t *testing.T) {
		resetLog(t)
		captureLog(t)
		replaceWriteBatch(t, func(*recorder, []*item) (int, error) { return 0, errLost })
		Configure(testOptions(t))
		startWriter(t)

		r := current.Load()

		r.mu.Lock()
		r.bytes = queueBytes
		r.mu.Unlock()

		small, large := newItem(testEntry("small")), newItem(testEntry("large"))
		large.size = smallItemBytes + 1

		r.record(small)
		r.record(large)

		// Nothing is lost, but the values of a large entry are left out.
		assert.Zero(t, CurrentStatus().Failures)
		assert.EqualValues(t, 2, CurrentStatus().Queued)
		assert.Contains(t, string(small.targets[0].Changes), "after-value")
		assert.Equal(t, `{"Title":{"changed":true,"omitted":true}}`, string(large.targets[0].Changes))

		r.mu.Lock()
		assert.Equal(t, queueBytes+small.size+large.size, r.bytes)
		r.bytes = maxQueueBytes
		r.mu.Unlock()

		e := testEntry("full")

		for i := range 500 {
			e.Targets = append(e.Targets, activity.Target{UID: fmt.Sprint(i)})
		}

		full := newItem(e)

		require.Greater(t, full.size, smallItemBytes)

		r.record(newItem(testEntry("small")))
		assert.Zero(t, CurrentStatus().Failures)
		r.record(full)
		assert.EqualValues(t, 1, CurrentStatus().Failures)
	})
}

func TestClose(t *testing.T) {
	t.Run("WritesQueue", func(t *testing.T) {
		resetLog(t)
		Configure(testOptions(t))
		startWriter(t)

		for i := range 10 {
			activity.Record(testEntry(fmt.Sprint(i)))
		}

		start := time.Now()

		Close(10 * time.Second)
		assert.Less(t, time.Since(start), 5*time.Second)
		assert.Len(t, findEvents(t), 10)
		assert.Zero(t, CurrentStatus().Failures)
		assert.NotPanics(t, func() { Close(time.Second) })
	})
	t.Run("Timeout", func(t *testing.T) {
		resetLog(t)
		hook := captureLog(t)
		replaceWriteBatch(t, func(*recorder, []*item) (int, error) { return 0, errLost })
		Configure(testOptions(t))
		startWriter(t)

		for range 3 {
			activity.Record(testEntry("lost"))
		}

		Close(50 * time.Millisecond)
		assert.EqualValues(t, 3, CurrentStatus().Failures)
		assert.Zero(t, CurrentStatus().Queued)
		assert.Len(t, logMessages(hook, "lost entry"), 3)

		// Entries recorded later are lost as well, and reported.
		activity.Record(testEntry("late"))
		assert.EqualValues(t, 4, CurrentStatus().Failures)
		assert.Len(t, logMessages(hook, "lost entry"), 4)
	})
	t.Run("Stuck", func(t *testing.T) {
		resetLog(t)
		hook := captureLog(t)

		blocked, grace := make(chan struct{}), closeGrace
		closeGrace = 20 * time.Millisecond

		replaceWriteBatch(t, func(*recorder, []*item) (int, error) {
			<-blocked
			return 0, errRefused
		})
		t.Cleanup(func() { closeGrace = grace })
		Configure(testOptions(t))
		startWriter(t)
		activity.Record(testEntry("stuck"))

		r := current.Load()

		require.Eventually(t, func() bool { return len(r.waiting()) == 1 }, 5*time.Second, time.Millisecond)

		start := time.Now()

		Close(20 * time.Millisecond)
		assert.Less(t, time.Since(start), 2*time.Second)
		assert.EqualValues(t, 1, CurrentStatus().Failures)

		assert.Equal(t, 1, len(logMessages(hook, "lost entry")))

		// The writer stops once the write returns, and does not report the entry again.
		close(blocked)
		<-r.done
		assert.EqualValues(t, 1, CurrentStatus().Failures)
		assert.Len(t, logMessages(hook, "lost entry"), 1)
		assert.Empty(t, findEvents(t))
	})
	t.Run("StuckSingle", func(t *testing.T) {
		resetLog(t)
		hook := captureLog(t)

		started, blocked, grace := make(chan struct{}), make(chan struct{}), closeGrace
		closeGrace = 20 * time.Millisecond

		// The batch is refused, and the write of its first entry does not return before the timeout.
		replaceWriteBatch(t, func(_ *recorder, batch []*item) (int, error) {
			if len(batch) == 1 && batch[0].event.Path == "a" {
				close(started)
				<-blocked
			}

			if len(batch) == 0 {
				return 0, nil
			}

			return 0, errRefused
		})
		t.Cleanup(func() { closeGrace = grace })
		Configure(testOptions(t))
		startWriter(t)
		activity.Record(testEntry("a"))
		activity.Record(testEntry("b"))
		<-started
		Close(0)

		r := current.Load()

		close(blocked)
		<-r.done
		assert.EqualValues(t, 2, CurrentStatus().Failures)
		assert.Len(t, logMessages(hook, "lost entry"), 2)
	})
	t.Run("SavesGap", func(t *testing.T) {
		// Lost entries are saved although the write that waits for the database holds the lock on the head file.
		opt := startChain(t, 1)
		previous, grace, blocked, waiting := transaction, closeGrace, make(chan struct{}), make(chan struct{})
		closeGrace = 20 * time.Millisecond

		transaction = func(*gorm.DB, func(tx *gorm.DB) error) error {
			close(waiting)
			<-blocked

			return errLost
		}

		t.Cleanup(func() { transaction, closeGrace = previous, grace })
		startWriter(t)
		activity.Record(testEntry("a"))
		activity.Record(testEntry("b"))
		<-waiting
		Close(0)

		file, state, err := readHead(opt.KeysPath, testSigner("test"))

		require.NoError(t, err)
		require.Equal(t, headValid, state)
		require.Len(t, file.Gaps, 1)
		assert.EqualValues(t, 2, file.Gaps[0].Count)
		close(blocked)
		<-current.Load().done
	})
	t.Run("StuckInDatabase", func(t *testing.T) {
		resetLog(t)
		captureLog(t)

		blocked, grace := make(chan struct{}), closeGrace
		closeGrace = 20 * time.Millisecond

		// The write goes on while the entry is reported as lost, which the race detector covers.
		replaceWriteBatch(t, func(r *recorder, batch []*item) (int, error) {
			<-blocked
			return commitBatch(r, batch)
		})
		t.Cleanup(func() { closeGrace = grace })
		Configure(testOptions(t))
		startWriter(t)
		activity.Record(testEntry("stuck"))

		r := current.Load()

		require.Eventually(t, func() bool { return len(r.waiting()) == 1 }, 5*time.Second, time.Millisecond)

		done := make(chan struct{})

		go func() {
			defer close(done)
			Close(0)
		}()

		time.Sleep(closeGrace)
		close(blocked)
		<-done
		<-r.done
	})
	t.Run("Direct", func(t *testing.T) {
		resetLog(t)
		Configure(testOptions(t))
		Close(time.Second)
		activity.Record(testEntry("command"))
		assert.Len(t, findEvents(t), 1)
	})
}
