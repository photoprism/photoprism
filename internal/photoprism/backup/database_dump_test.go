package backup

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/txt"
)

// seedDumps creates the named files with their names as content and returns the directory.
func seedDumps(t *testing.T, names ...string) string {
	t.Helper()

	dir := t.TempDir()

	for _, name := range names {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("good "+name), fs.ModeBackupFile))
	}

	return dir
}

// dirNames returns the sorted names of all entries in dir, including hidden ones.
func dirNames(t *testing.T, dir string) []string {
	t.Helper()

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)

	names := make([]string, 0, len(entries))

	for _, e := range entries {
		names = append(names, e.Name())
	}

	sort.Strings(names)

	return names
}

func TestWriteDump(t *testing.T) {
	t.Run("FailedKeepsExisting", func(t *testing.T) {
		dir := seedDumps(t, "2026-09-23.sql", "2026-09-24.sql", "2026-09-25.sql")
		fileName := filepath.Join(dir, "2026-09-25.sql")
		cmd := exec.Command("sh", "-c", "printf partial; exit 23")

		err := writeDump(cmd, dir, fileName, "", true, 1)

		require.Error(t, err)
		data, readErr := os.ReadFile(fileName) //nolint:gosec // G304: test-owned path
		require.NoError(t, readErr)
		assert.Equal(t, "good 2026-09-25.sql", string(data))
		assert.Equal(t, []string{"2026-09-23.sql", "2026-09-24.sql", "2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("KeepsPublishedDump", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-10_030000.sql", "2026-12-11_030000.sql", "2026-12-11_040000.sql")
		cmd := exec.Command("sh", "-c", "printf 'complete dump'")

		require.NoError(t, writeDump(cmd, dir, filepath.Join(dir, "2026-12-10_020000.sql"), "", false, 2))
		assert.Equal(t, []string{"2026-12-10_020000.sql", "2026-12-10_030000.sql.gz", "2026-12-11_030000.sql", "2026-12-11_040000.sql"}, dirNames(t, dir))
	})
	t.Run("KeepsPublishedDumpInGlobPath", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "backup[1]")
		require.NoError(t, os.Mkdir(dir, fs.ModeDir))
		for _, name := range []string{"2026-12-10_030000.sql", "2026-12-11_030000.sql", "2026-12-11_040000.sql"} {
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("good "+name), fs.ModeBackupFile))
		}
		cmd := exec.Command("sh", "-c", "printf 'complete dump'")

		require.NoError(t, writeDump(cmd, dir, filepath.Join(dir, "2026-12-10_020000.sql"), "", false, 2))
		assert.Equal(t, []string{"2026-12-10_020000.sql", "2026-12-10_030000.sql.gz", "2026-12-11_030000.sql", "2026-12-11_040000.sql"}, dirNames(t, dir))
	})
	t.Run("SuccessReplacesAndRotates", func(t *testing.T) {
		dir := seedDumps(t, "2026-09-23.sql", "2026-09-24.sql", "2026-09-25.sql")
		fileName := filepath.Join(dir, "2026-09-25.sql")
		require.NoError(t, os.Chmod(fileName, 0o644)) //nolint:gosec // G302: wider mode the replacement must not keep
		cmd := exec.Command("sh", "-c", "printf 'complete dump'")

		err := writeDump(cmd, dir, fileName, "", true, 2)

		require.NoError(t, err)
		data, readErr := os.ReadFile(fileName) //nolint:gosec // G304: test-owned path
		require.NoError(t, readErr)
		assert.Equal(t, "complete dump", string(data))
		info, statErr := os.Stat(fileName)
		require.NoError(t, statErr)
		assert.Equal(t, fs.ModeBackupFile, info.Mode().Perm())
		assert.Equal(t, []string{"2026-09-24.sql.gz", "2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("NewFile", func(t *testing.T) {
		dir := seedDumps(t)
		fileName := filepath.Join(dir, "2026-09-25.sql")
		cmd := exec.Command("sh", "-c", "printf 'complete dump'")

		require.NoError(t, writeDump(cmd, dir, fileName, "", false, 0))

		data, err := os.ReadFile(fileName) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		assert.Equal(t, "complete dump", string(data))
		assert.Equal(t, []string{"2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("EmptyNotPublished", func(t *testing.T) {
		dir := seedDumps(t, "2026-09-24.sql", "2026-09-25.sql")
		fileName := filepath.Join(dir, "2026-09-25.sql")
		cmd := exec.Command("sh", "-c", "exit 0")

		err := writeDump(cmd, dir, fileName, "", true, 1)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "empty")
		data, readErr := os.ReadFile(fileName) //nolint:gosec // G304: test-owned path
		require.NoError(t, readErr)
		assert.Equal(t, "good 2026-09-25.sql", string(data))
		assert.Equal(t, []string{"2026-09-24.sql", "2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("ExistingWithoutForce", func(t *testing.T) {
		dir := seedDumps(t, "2026-09-25.sql")
		fileName := filepath.Join(dir, "2026-09-25.sql")
		cmd := exec.Command("sh", "-c", "printf 'complete dump'")

		err := writeDump(cmd, dir, fileName, "", false, 0)

		require.Error(t, err)
		data, readErr := os.ReadFile(fileName) //nolint:gosec // G304: test-owned path
		require.NoError(t, readErr)
		assert.Equal(t, "good 2026-09-25.sql", string(data))
		assert.Equal(t, []string{"2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("StageFile", func(t *testing.T) {
		dir := seedDumps(t)
		fileName := filepath.Join(dir, "2026-09-25.sql")

		// The command reports the directory entries and their modes while it writes the stage.
		cmd := exec.Command("sh", "-c", `cd "$1" && for f in .* *; do [ -f "$f" ] && stat -c '%a %n' "$f"; done; true`, "sh", dir) //nolint:gosec // G204: test command

		require.NoError(t, writeDump(cmd, dir, fileName, "", false, 0))

		data, err := os.ReadFile(fileName) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		require.Len(t, lines, 1)
		mode, stageName, found := strings.Cut(lines[0], " ")
		require.True(t, found)
		assert.Equal(t, "600", mode)
		assert.True(t, strings.HasPrefix(stageName, ".2026-09-25.sql."), stageName)
		assert.False(t, isDumpName(stageName), stageName)
		assert.Equal(t, []string{"2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("FirstBackupWithRetain", func(t *testing.T) {
		dir := seedDumps(t)
		fileName := filepath.Join(dir, "2026-09-25.sql")
		cmd := exec.Command("sh", "-c", "printf 'complete dump'")

		require.NoError(t, writeDump(cmd, dir, fileName, "", false, 1))
		assert.Equal(t, []string{"2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("PublishFailsKeepsOlder", func(t *testing.T) {
		dir := seedDumps(t, "2026-09-24.sql", "2026-09-25.sql")
		fileName := filepath.Join(dir, "2026-09-25.sql")
		cmd := exec.Command("sh", "-c", "printf 'complete dump'")

		require.Error(t, writeDump(cmd, dir, fileName, "", false, 1))
		assert.Equal(t, []string{"2026-09-24.sql", "2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("ForcedPublishFailsRemovesStage", func(t *testing.T) {
		dir := seedDumps(t)
		fileName := filepath.Join(dir, "2026-09-25.sql")

		// The command occupies the destination with a non-empty directory, which a rename cannot replace.
		cmd := exec.Command("sh", "-c", `printf data; mkdir "$1" && touch "$1/x"`, "sh", fileName) //nolint:gosec // G204: test command

		require.Error(t, writeDump(cmd, dir, fileName, "", true, 0))
		assert.Equal(t, []string{"2026-09-25.sql"}, dirNames(t, dir))
		assert.DirExists(t, fileName)
	})
	t.Run("WriteError", func(t *testing.T) {
		dir := seedDumps(t, "2026-09-24.sql", "2026-09-25.sql")
		fileName := filepath.Join(dir, "2026-09-25.sql")

		// The command ignores failed writes and exits 0, as the sqlite3 shell does.
		cmd := exec.Command("sh", "-c", "head -c 65536 /dev/zero; exit 0")

		var limit syscall.Rlimit
		require.NoError(t, syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit))
		require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 4096, Max: limit.Max}))
		t.Cleanup(func() { _ = syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit) })
		err := writeDump(cmd, dir, fileName, "", true, 1)
		require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit))

		require.Error(t, err)
		assert.Contains(t, err.Error(), "file too large")
		data, readErr := os.ReadFile(fileName) //nolint:gosec // G304: test-owned path
		require.NoError(t, readErr)
		assert.Equal(t, "good 2026-09-25.sql", string(data))
		assert.Equal(t, []string{"2026-09-24.sql", "2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("SymlinkRefused", func(t *testing.T) {
		dir := seedDumps(t, "target.sql")
		fileName := filepath.Join(dir, "2026-09-25.sql")
		require.NoError(t, os.Symlink("target.sql", fileName))
		marker := filepath.Join(dir, "ran")
		cmd := exec.Command("sh", "-c", `touch "$1"; printf 'complete dump'`, "sh", marker) //nolint:gosec // G204: test command

		err := writeDump(cmd, dir, fileName, "", true, 0)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "symbolic link")
		assert.NoFileExists(t, marker)
		info, lstatErr := os.Lstat(fileName)
		require.NoError(t, lstatErr)
		assert.Equal(t, os.ModeSymlink, info.Mode().Type())
		data, readErr := os.ReadFile(filepath.Join(dir, "target.sql")) //nolint:gosec // G304: test-owned path
		require.NoError(t, readErr)
		assert.Equal(t, "good target.sql", string(data))
		assert.Equal(t, []string{"2026-09-25.sql", "target.sql"}, dirNames(t, dir))
	})
	t.Run("DanglingSymlinkRefused", func(t *testing.T) {
		dir := seedDumps(t)
		fileName := filepath.Join(dir, "2026-09-25.sql")
		require.NoError(t, os.Symlink("missing.sql", fileName))
		cmd := exec.Command("sh", "-c", "printf 'complete dump'")

		err := writeDump(cmd, dir, fileName, "", false, 0)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "symbolic link")
		assert.NoFileExists(t, filepath.Join(dir, "missing.sql"))
		assert.Equal(t, []string{"2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("Pipe", func(t *testing.T) {
		dir := seedDumps(t)
		fileName := filepath.Join(dir, "dump.pipe")
		require.NoError(t, syscall.Mkfifo(fileName, 0o600))

		// Opening the pipe read-write keeps the reader from blocking on a missing writer.
		reader, err := os.OpenFile(fileName, os.O_RDWR, 0) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		t.Cleanup(func() { _ = reader.Close() })

		done := make(chan error, 1)

		go func() {
			done <- writeDump(exec.Command("sh", "-c", "printf 'complete dump'"), dir, fileName, "", true, 0)
		}()

		select {
		case err = <-done:
			require.NoError(t, err)
		case <-time.After(10 * time.Second):
			t.Fatal("dump to pipe did not complete")
		}

		buf := make([]byte, 64)
		n, err := reader.Read(buf)
		require.NoError(t, err)
		assert.Equal(t, "complete dump", string(buf[:n]))
		info, err := os.Lstat(fileName)
		require.NoError(t, err)
		assert.Equal(t, os.ModeNamedPipe, info.Mode().Type())
		assert.Equal(t, []string{"dump.pipe"}, dirNames(t, dir))
	})
	t.Run("PipeWithDumpName", func(t *testing.T) {
		dir := seedDumps(t)
		fileName := filepath.Join(dir, "2026-09-25.sql")
		require.NoError(t, syscall.Mkfifo(fileName, 0o600))
		done := make(chan error, 1)

		go func() {
			done <- writeDump(exec.Command("sh", "-c", "printf 'complete dump'"), dir, fileName, "", true, 0)
		}()

		select {
		case err := <-done:
			require.Error(t, err)
			assert.Contains(t, err.Error(), "not a regular file")
		case <-time.After(10 * time.Second):
			t.Fatal("dump to pipe with a dump name was not refused")
		}

		assert.Equal(t, []string{"2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("PipeWithTimestampedDumpName", func(t *testing.T) {
		dir := seedDumps(t)
		name := DumpFileName(time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC))
		fileName := filepath.Join(dir, name)
		require.NoError(t, syscall.Mkfifo(fileName, 0o600))
		done := make(chan error, 1)

		go func() {
			done <- writeDump(exec.Command("sh", "-c", "printf 'complete dump'"), dir, fileName, "", true, 0)
		}()

		select {
		case err := <-done:
			require.Error(t, err)
			assert.Contains(t, err.Error(), "not a regular file")
		case <-time.After(10 * time.Second):
			t.Fatal("dump to pipe with a dump name was not refused")
		}

		assert.Equal(t, []string{name}, dirNames(t, dir))
	})
	t.Run("WriteErrorBeatsStderr", func(t *testing.T) {
		dir := seedDumps(t, "2026-09-25.sql")
		fileName := filepath.Join(dir, "2026-09-25.sql")

		// The command warns on stderr and fails once its output pipe is closed.
		cmd := exec.Command("sh", "-c", "echo 'Warning: slow' >&2; head -c 1048576 /dev/zero")

		var limit syscall.Rlimit
		require.NoError(t, syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit))
		require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 4096, Max: limit.Max}))
		t.Cleanup(func() { _ = syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit) })
		err := writeDump(cmd, dir, fileName, "", true, 0)
		require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit))

		require.Error(t, err)
		assert.Contains(t, err.Error(), "file too large")
		assert.NotContains(t, err.Error(), "Warning")
		assert.Equal(t, []string{"2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("RemovesStaleStage", func(t *testing.T) {
		stale, fresh := ".2026-09-23.sql.abcd1234.tmp.sql", ".2026-09-24.sql.efgh5678.tmp.sql"
		dir := seedDumps(t, stale, fresh)
		old := time.Now().Add(-staleStageAge - time.Hour)
		require.NoError(t, os.Chtimes(filepath.Join(dir, stale), old, old))
		fileName := filepath.Join(dir, "2026-09-25.sql")
		cmd := exec.Command("sh", "-c", "printf 'complete dump'")

		require.NoError(t, writeDump(cmd, dir, fileName, "", false, 0))
		assert.Equal(t, []string{fresh, "2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("MissingDir", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "missing")
		cmd := exec.Command("sh", "-c", "printf 'complete dump'")

		err := writeDump(cmd, dir, filepath.Join(dir, "2026-09-25.sql"), "", false, 0)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to create")
	})
}

func TestWriteDumpTo(t *testing.T) {
	t.Run("Device", func(t *testing.T) {
		require.NoError(t, writeDumpTo(exec.Command("sh", "-c", "printf 'complete dump'"), os.DevNull, "", os.Geteuid()))
	})
	t.Run("Symlink", func(t *testing.T) {
		dir := seedDumps(t, "target.sql")
		fileName := filepath.Join(dir, "link.sql")
		require.NoError(t, os.Symlink("target.sql", fileName))

		err := writeDumpTo(exec.Command("sh", "-c", "printf 'complete dump'"), fileName, "", os.Geteuid())

		require.Error(t, err)
		data, readErr := os.ReadFile(filepath.Join(dir, "target.sql")) //nolint:gosec // G304: test-owned path
		require.NoError(t, readErr)
		assert.Equal(t, "good target.sql", string(data))
	})
	t.Run("RegularFile", func(t *testing.T) {
		dir := seedDumps(t, "manual.sql")
		fileName := filepath.Join(dir, "manual.sql")

		err := writeDumpTo(exec.Command("sh", "-c", "printf 'complete dump'"), fileName, "", os.Geteuid())

		require.Error(t, err)
		assert.Contains(t, err.Error(), "regular file")
		data, readErr := os.ReadFile(fileName) //nolint:gosec // G304: test-owned path
		require.NoError(t, readErr)
		assert.Equal(t, "good manual.sql", string(data))
	})
	t.Run("OtherOwner", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "dump.pipe")
		require.NoError(t, syscall.Mkfifo(fileName, 0o600))
		marker := filepath.Join(t.TempDir(), "ran")
		cmd := exec.Command("sh", "-c", `touch "$1"; printf 'complete dump'`, "sh", marker) //nolint:gosec // G204: test command
		done := make(chan error, 1)

		// Without a reader, the pipe is refused before the open, which would block.
		go func() { done <- writeDumpTo(cmd, fileName, "", os.Geteuid()+1) }()

		select {
		case err := <-done:
			require.Error(t, err)
			assert.Contains(t, err.Error(), "not owned")
		case <-time.After(10 * time.Second):
			t.Fatal("pipe of another owner was not refused before the open")
		}

		assert.NoFileExists(t, marker)
	})
	t.Run("CommandFails", func(t *testing.T) {
		require.Error(t, writeDumpTo(exec.Command("sh", "-c", "exit 23"), os.DevNull, "", os.Geteuid()))
	})
	t.Run("Missing", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "missing.sql")

		require.Error(t, writeDumpTo(exec.Command("sh", "-c", "printf 'complete dump'"), fileName, "", os.Geteuid()))
		assert.NoFileExists(t, fileName)
	})
}

func TestDumpTargetOwned(t *testing.T) {
	uid := os.Geteuid()

	t.Run("OwnPipe", func(t *testing.T) {
		fileName := filepath.Join(t.TempDir(), "dump.pipe")
		require.NoError(t, syscall.Mkfifo(fileName, 0o600))
		info, err := os.Lstat(fileName)
		require.NoError(t, err)

		assert.True(t, dumpTargetOwned(info, uid))
		assert.False(t, dumpTargetOwned(info, uid+1))
	})
	t.Run("RootDevice", func(t *testing.T) {
		info, err := os.Stat(os.DevNull)
		require.NoError(t, err)

		assert.True(t, dumpTargetOwned(info, uid+1))
	})
	t.Run("RootPipe", func(t *testing.T) {
		info := fakeFileInfo{mode: os.ModeNamedPipe, sys: &syscall.Stat_t{Uid: 0}}

		assert.False(t, dumpTargetOwned(info, 1000))
		assert.True(t, dumpTargetOwned(info, 0))
	})
	t.Run("OtherDevice", func(t *testing.T) {
		info := fakeFileInfo{mode: os.ModeDevice | os.ModeCharDevice, sys: &syscall.Stat_t{Uid: 1001}}

		assert.False(t, dumpTargetOwned(info, 1000))
		assert.True(t, dumpTargetOwned(info, 1001))
	})
	t.Run("NoStat", func(t *testing.T) {
		assert.False(t, dumpTargetOwned(fakeFileInfo{mode: os.ModeNamedPipe}, uid))
	})
}

// fakeFileInfo is a FileInfo with a given mode and system-specific attributes.
type fakeFileInfo struct {
	os.FileInfo
	mode os.FileMode
	sys  any
}

// Sys returns the system-specific attributes.
func (f fakeFileInfo) Sys() any { return f.sys }

// Mode returns the file mode.
func (f fakeFileInfo) Mode() os.FileMode { return f.mode }

func TestIsDumpName(t *testing.T) {
	assert.True(t, isDumpName("2026-09-25.sql"))
	assert.True(t, isDumpName("2026-09-25_235959.sql"))
	assert.False(t, isDumpName(".2026-09-25.sql.abcd1234.tmp.sql"))
	assert.False(t, isDumpName(".2026-09-25_120000.sql.abcd1234.tmp.sql"))
	assert.False(t, isDumpName("2026-09-25_1200.sql"))
	assert.False(t, isDumpName("2026-09-25-120000.sql"))
	assert.False(t, isDumpName("manual.sql"))
	assert.True(t, isDumpName("2026-09-25.sql.gz"))
	assert.True(t, isDumpName("2026-09-25_235959.sql.gz"))
	assert.False(t, isDumpName("2026-09-25.gz"))
	assert.False(t, isDumpName("2026-09-25.sql.gz.gz"))
	assert.False(t, isDumpName(".2026-09-25_120000.sql.gz.abcd1234.tmp.gz"))
}

func TestRemoveStaleStages(t *testing.T) {
	t.Run("AgeBoundary", func(t *testing.T) {
		stale, fresh := ".2026-09-23.sql.abcd1234.tmp.sql", ".2026-09-24.sql.efgh5678.tmp.sql"
		other, dump := ".manual.sql.ijkl9012.tmp.sql", "2026-09-20.sql"
		dir := seedDumps(t, stale, fresh, other, dump)
		now := time.Now()

		for name, age := range map[string]time.Duration{stale: 25 * time.Hour, fresh: 23 * time.Hour, other: 48 * time.Hour, dump: 48 * time.Hour} {
			require.NoError(t, os.Chtimes(filepath.Join(dir, name), now.Add(-age), now.Add(-age)))
		}

		removeStaleStages(dir, 24*time.Hour)

		assert.Equal(t, []string{fresh, other, dump}, dirNames(t, dir))
	})
	t.Run("CompressedNames", func(t *testing.T) {
		stale, fresh := ".2026-12-08_120000.sql.gz.abcd1234.tmp.gz", ".2026-12-08.sql.gz.efgh5678.tmp.gz"
		dump := "2026-12-08_120000.sql.gz"
		dir := seedDumps(t, stale, fresh, dump)
		now := time.Now()

		for name, age := range map[string]time.Duration{stale: 25 * time.Hour, fresh: 23 * time.Hour, dump: 48 * time.Hour} {
			require.NoError(t, os.Chtimes(filepath.Join(dir, name), now.Add(-age), now.Add(-age)))
		}

		removeStaleStages(dir, 24*time.Hour)

		assert.Equal(t, []string{fresh, dump}, dirNames(t, dir))
	})
	t.Run("TimestampedNames", func(t *testing.T) {
		stale, fresh := ".2026-12-09_120000.sql.abcd1234.tmp.sql", ".2026-12-09_180000.sql.efgh5678.tmp.sql"
		dump := "2026-12-09_120000.sql"
		dir := seedDumps(t, stale, fresh, dump)
		now := time.Now()

		for name, age := range map[string]time.Duration{stale: 25 * time.Hour, fresh: 23 * time.Hour, dump: 48 * time.Hour} {
			require.NoError(t, os.Chtimes(filepath.Join(dir, name), now.Add(-age), now.Add(-age)))
		}

		removeStaleStages(dir, 24*time.Hour)

		assert.Equal(t, []string{fresh, dump}, dirNames(t, dir))
	})
	t.Run("RelativeDir", func(t *testing.T) {
		stale := ".2026-09-23.sql.abcd1234.tmp.sql"
		dir := seedDumps(t, stale)
		old := time.Now().Add(-48 * time.Hour)
		require.NoError(t, os.Chtimes(filepath.Join(dir, stale), old, old))
		t.Chdir(dir)

		removeStaleStages(".", 24*time.Hour)

		assert.Empty(t, dirNames(t, dir))
	})
	t.Run("MissingDir", func(t *testing.T) {
		removeStaleStages(filepath.Join(t.TempDir(), "missing"), time.Hour)
	})
}

func TestDumpWriter(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		var out strings.Builder
		w := &dumpWriter{w: &out}

		n, err := w.Write([]byte("dump"))

		require.NoError(t, err)
		assert.Equal(t, 4, n)
		assert.Equal(t, "dump", out.String())
		assert.NoError(t, w.err)
	})
	t.Run("KeepsFirstError", func(t *testing.T) {
		f, err := os.Create(filepath.Join(t.TempDir(), "closed.sql"))
		require.NoError(t, err)
		require.NoError(t, f.Close())
		w := &dumpWriter{w: f}

		_, firstErr := w.Write([]byte("a"))
		_, _ = w.Write([]byte("b"))

		require.Error(t, firstErr)
		assert.Same(t, firstErr, w.err)
	})
}

func TestRunDump(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		var out strings.Builder

		require.NoError(t, runDump(exec.Command("sh", "-c", "printf ok"), &out, ""))
		assert.Equal(t, "ok", out.String())
	})
	t.Run("ExitStatus", func(t *testing.T) {
		err := runDump(exec.Command("sh", "-c", "exit 23"), io.Discard, "")

		require.Error(t, err)
		assert.Contains(t, err.Error(), "23")
	})
	t.Run("StderrMasksPassword", func(t *testing.T) {
		err := runDump(exec.Command("sh", "-c", "echo 'access denied for s3cr3tpass' >&2; exit 1"), io.Discard, "s3cr3tpass")

		require.Error(t, err)
		assert.Contains(t, err.Error(), "access denied")
		assert.NotContains(t, err.Error(), "s3cr3tpass")
	})
	t.Run("WarningsOnlyFailure", func(t *testing.T) {
		// A client that fails with nothing but warnings still fails, with its exit status as the error.
		err := runDump(exec.Command("sh", "-c", "echo 'WARNING: x' >&2; exit 2"), io.Discard, "")

		require.Error(t, err)
		assert.Contains(t, err.Error(), "exit status 2")
	})
	t.Run("SuccessWarningAfterNotice", func(t *testing.T) {
		// A warning after another line, such as a notice about the program name, is still logged.
		hook := captureLog(t)
		require.NoError(t, runDump(exec.Command("sh", "-c", "echo \"mysqldump: Deprecated program name. It will be removed in a future release, use '/usr/bin/mariadb-dump' instead\" >&2; echo 'WARNING: option --ssl-verify-server-cert is disabled' >&2; printf ok"), io.Discard, ""))
		assert.Contains(t, logMessages(hook), "backup: option --ssl-verify-server-cert is disabled")
	})
	t.Run("SuccessWarnings", func(t *testing.T) {
		// A warning is logged even though the client succeeded, e.g. if TLS verification was disabled.
		hook := captureLog(t)
		require.NoError(t, runDump(exec.Command("sh", "-c", "echo 'WARNING: option --ssl-verify-server-cert is disabled' >&2; printf ok"), io.Discard, ""))
		assert.Contains(t, logMessages(hook), "backup: option --ssl-verify-server-cert is disabled")
	})
	t.Run("StderrWithoutWarnings", func(t *testing.T) {
		hook := captureLog(t)
		err := runDump(exec.Command("sh", "-c", "echo 'WARNING: insecure' >&2; echo 'Got error: 2005' >&2; echo 'when connecting' >&2; exit 2"), io.Discard, "")

		require.Error(t, err)
		assert.Equal(t, "Got error: 2005; when connecting", err.Error())
		assert.Contains(t, logMessages(hook), "backup: insecure")
	})
}

func TestRunRestore(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		// The client reads the dump from its input.
		out := filepath.Join(t.TempDir(), "restored.sql")
		_, err := runRestore(exec.Command("sh", "-c", "cat > '"+out+"'"), strings.NewReader("SELECT 1;\n"), "") //nolint:gosec // G204: test command on a temp path
		require.NoError(t, err)                                                                                 //nolint:gosec // G204: test command on a temp path
		data, err := os.ReadFile(out)                                                                           //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		assert.Equal(t, "SELECT 1;\n", string(data))
	})
	t.Run("SuccessWarnings", func(t *testing.T) {
		hook := captureLog(t)
		failed, err := runRestore(exec.Command("sh", "-c", "echo 'WARNING: insecure' >&2; cat >/dev/null"), strings.NewReader(""), "")
		require.NoError(t, err)
		assert.Zero(t, failed.Count)
		assert.Contains(t, logMessages(hook), "restore: insecure")
	})
	t.Run("ExitStatus", func(t *testing.T) {
		_, err := runRestore(exec.Command("sh", "-c", "exit 23"), strings.NewReader(""), "")

		require.Error(t, err)
		assert.Contains(t, err.Error(), "23")
	})
	t.Run("StderrWithoutWarnings", func(t *testing.T) {
		hook := captureLog(t)
		script := "echo 'WARNING: insecure s3cr3tpass' >&2; echo 'ERROR 2026 (HY000): TLS/SSL error for s3cr3tpass' >&2; echo 'more' >&2; exit 1"
		_, err := runRestore(exec.Command("sh", "-c", script), strings.NewReader(""), "s3cr3tpass")

		require.Error(t, err)
		assert.Equal(t, "ERROR 2026 (HY000): TLS/SSL error for "+txt.Masked+"; more", err.Error())
		assert.Contains(t, logMessages(hook), "restore: insecure "+txt.Masked)
	})
	t.Run("FailedStatements", func(t *testing.T) {
		// Failed statements are counted and reported by error code and line, never by content.
		hook := captureLog(t)
		script := `printf '%s\n' '--------------' "INSERT INTO t VALUES (3,'val-ccc'),(1,'val-ddd')" '--------------' '' ` +
			`"ERROR 1062 (23000) at line 4: Duplicate entry '1' for key 'PRIMARY'" '--------------' ` +
			`'CREATE TABLE u (id INT) ENGINE=NoSuchEngine' '--------------' '' ` +
			`"ERROR 1286 (42000) at line 5: Unknown storage engine 'NoSuchEngine'" >&2; cat >/dev/null`
		failed, err := runRestore(exec.Command("sh", "-c", script), strings.NewReader("SELECT 1;\n"), "")
		require.NoError(t, err)
		assert.Equal(t, 2, failed.Count)
		assert.Equal(t, []string{"error 1062 at line 4", "error 1286 at line 5"}, failed.Errors)
		for _, entry := range hook.AllEntries() {
			if entry.Level == logrus.TraceLevel {
				continue // The trace of the test command line contains the script itself.
			}
			assert.NotContains(t, entry.Message, "val-")
			assert.NotContains(t, entry.Message, "Duplicate entry")
		}
	})
	t.Run("FailedStatementsExitStatus", func(t *testing.T) {
		// A client that exits with an error has not completed the restore, and the failed statements are listed.
		script := `printf '%s\n' "ERROR 1062 (23000) at line 4: Duplicate entry" >&2; exit 1`
		failed, err := runRestore(exec.Command("sh", "-c", script), strings.NewReader(""), "")
		require.EqualError(t, err, "ERROR 1062 (23000) at line 4: Duplicate entry; 1 statement failed (error 1062 at line 4)")
		assert.Equal(t, 1, failed.Count)
	})
	t.Run("FailedWithoutStatements", func(t *testing.T) {
		script := `printf '%s\n' "Runtime error near line 3: UNIQUE constraint failed: t.id (19)" "Runtime error near line 4: disk I/O error (10)" >&2; exit 1`
		failed, err := runRestore(exec.Command("sh", "-c", script), strings.NewReader(""), "")
		require.EqualError(t, err, "Runtime error near line 3: UNIQUE constraint failed: t.id (19); Runtime error near line 4: disk I/O error (10)")
		assert.Zero(t, failed.Count)
	})
	t.Run("KilledAfterFailedStatements", func(t *testing.T) {
		// A client killed by a signal has not completed the restore.
		script := `printf '%s\n' "Runtime error near line 1: UNIQUE constraint failed: t.id (19)" >&2; kill -9 $$`
		_, err := runRestore(exec.Command("sh", "-c", script), strings.NewReader(""), "")
		require.Error(t, err)
	})

	t.Run("InputReadError", func(t *testing.T) {
		// A backup that cannot be read to the end is not reported as restored.
		r := io.MultiReader(strings.NewReader("SELECT 1;\n"), iotest.ErrReader(errors.New("read failed")))
		_, err := runRestore(exec.Command("sh", "-c", "cat >/dev/null"), r, "")
		require.EqualError(t, err, "failed to read backup: read failed")
	})
	t.Run("ClientErrorExitStatus", func(t *testing.T) {
		script := `printf '%s\n' "ERROR 2013 (HY000) at line 812: Lost connection to server during query" >&2; exit 1`
		_, err := runRestore(exec.Command("sh", "-c", script), strings.NewReader(""), "")
		require.EqualError(t, err, "ERROR 2013 (HY000) at line 812: Lost connection to server during query; 1 statement failed (error 2013 at line 812)")
	})
	t.Run("PipedFromFile", func(t *testing.T) {
		// A file or terminal is passed through a pipe, so the client never reads it interactively.
		dir := t.TempDir()
		in, out := filepath.Join(dir, "dump.sql"), filepath.Join(dir, "stdin")
		require.NoError(t, os.WriteFile(in, []byte("SELECT 1;\n"), 0o600))
		f, err := os.Open(in) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		defer f.Close()

		_, err = runRestore(exec.Command("sh", "-c", "if [ -p /dev/stdin ]; then echo pipe; else echo other; fi > '"+out+"'; cat >/dev/null"), f, "") //nolint:gosec // G204: test command on a temp path
		require.NoError(t, err)
		data, err := os.ReadFile(out) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		assert.Equal(t, "pipe\n", string(data))
	})
	t.Run("EarlyExit", func(t *testing.T) {
		// A client that fails before reading its input reports its own error.
		_, err := runRestore(exec.Command("sh", "-c", "echo 'ERROR 2026 (HY000): TLS/SSL error' >&2; exit 1"), strings.NewReader(strings.Repeat("x", 1<<20)), "")

		require.Error(t, err)
		assert.Equal(t, "ERROR 2026 (HY000): TLS/SSL error", err.Error())
	})
	t.Run("EarlyExitWhileInputBlocks", func(t *testing.T) {
		// The result does not wait for input that never arrives, such as a terminal nobody types into.
		pr, pw := io.Pipe()
		t.Cleanup(func() { _ = pw.Close() })

		done := make(chan error, 1)
		go func() {
			_, err := runRestore(exec.Command("sh", "-c", "echo 'ERROR 2026 (HY000): TLS/SSL error' >&2; exit 1"), pr, "")
			done <- err
		}()

		select {
		case err := <-done:
			assert.EqualError(t, err, "ERROR 2026 (HY000): TLS/SSL error")
		case <-time.After(10 * time.Second):
			t.Fatal("restore did not return after the client exited")
		}
	})
}

// logMessages returns the messages of the captured log entries.
func logMessages(hook *test.Hook) []string {
	var result []string

	for _, entry := range hook.AllEntries() {
		result = append(result, entry.Message)
	}

	return result
}

func TestRemoveDump(t *testing.T) {
	t.Run("Removed", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-09_120000.sql")

		require.NoError(t, removeDump(filepath.Join(dir, "2026-12-09_120000.sql")))
		assert.Empty(t, dirNames(t, dir))
	})
	t.Run("AlreadyRemoved", func(t *testing.T) {
		assert.NoError(t, removeDump(filepath.Join(t.TempDir(), "2026-12-09_120000.sql")))
	})
	t.Run("BothForms", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-09_120000.sql", "2026-12-09_120000.sql.gz", "2026-12-09_180000.sql")

		require.NoError(t, removeDump(filepath.Join(dir, "2026-12-09_120000.sql")))
		assert.Equal(t, []string{"2026-12-09_180000.sql"}, dirNames(t, dir))
	})
	t.Run("Compressed", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-09_120000.sql.gz")

		require.NoError(t, removeDump(filepath.Join(dir, "2026-12-09_120000.sql.gz")))
		assert.Empty(t, dirNames(t, dir))
	})
	t.Run("Error", func(t *testing.T) {
		dir := seedDumps(t)
		name := filepath.Join(dir, "2026-12-09_120000.sql")
		require.NoError(t, os.Mkdir(name, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(name, "keep"), []byte("x"), fs.ModeFile))

		assert.Error(t, removeDump(name))
	})
}

func TestRotateDumps(t *testing.T) {
	t.Run("Retain", func(t *testing.T) {
		dir := seedDumps(t, "2026-09-23.sql", "2026-09-24.sql", "2026-09-25.sql", ".2026-09-22.sql.abcd1234.tmp.sql", "manual.sql")

		require.NoError(t, rotateDumps(dir, 1, ""))
		assert.Equal(t, []string{".2026-09-22.sql.abcd1234.tmp.sql", "2026-09-25.sql", "manual.sql"}, dirNames(t, dir))
	})
	t.Run("RelativeDir", func(t *testing.T) {
		dir := seedDumps(t, "2026-09-23.sql", "2026-09-24.sql", "2026-09-25.sql")
		t.Chdir(dir)

		require.NoError(t, rotateDumps(".", 1, ""))
		assert.Equal(t, []string{"2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("Disabled", func(t *testing.T) {
		dir := seedDumps(t, "2026-09-24.sql", "2026-09-25.sql")

		require.NoError(t, rotateDumps(dir, 0, ""))
		require.NoError(t, rotateDumps("", 1, ""))
		assert.Equal(t, []string{"2026-09-24.sql", "2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("MixedNames", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08.sql", "2026-12-09.sql", "2026-12-09_120000.sql", "2026-12-09_180000.sql", "2026-12-10_120000.sql", ".2026-12-07_120000.sql.abcd1234.tmp.sql")

		require.NoError(t, rotateDumps(dir, 3, ""))
		assert.Equal(t, []string{".2026-12-07_120000.sql.abcd1234.tmp.sql", "2026-12-08.sql.gz", "2026-12-09_120000.sql.gz", "2026-12-09_180000.sql.gz", "2026-12-10_120000.sql"}, dirNames(t, dir))
	})
	t.Run("OlderTimestampedName", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_120000.sql", "2026-12-09.sql", "2026-12-10_120000.sql")

		require.NoError(t, rotateDumps(dir, 2, ""))
		assert.Equal(t, []string{"2026-12-09.sql.gz", "2026-12-10_120000.sql"}, dirNames(t, dir))
	})
	t.Run("OlderCompressedNamesRotate", func(t *testing.T) {
		// A compressed name counts as a dump, also one that was not written by PhotoPrism.
		dir := seedDumps(t, "2026-09-01_120000.sql.gz", "2026-09-02.sql.gz", "2026-12-09_120000.sql", "2026-12-10_120000.sql")

		require.NoError(t, rotateDumps(dir, 2, ""))
		assert.Equal(t, []string{"2026-12-09_120000.sql.gz", "2026-12-10_120000.sql"}, dirNames(t, dir))
	})
	t.Run("KeepsPublishedStem", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_120000.sql", "2026-12-08_120000.sql.gz", "2026-12-09_120000.sql", "2026-12-10_120000.sql")

		require.NoError(t, rotateDumps(dir, 1, filepath.Join(dir, "2026-12-08_120000.sql.gz")))
		assert.Equal(t, []string{"2026-12-08_120000.sql", "2026-12-08_120000.sql.gz", "2026-12-10_120000.sql"}, dirNames(t, dir))
	})
	t.Run("CompressedCountsOnce", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-07_120000.sql.gz", "2026-12-08_120000.sql", "2026-12-08_120000.sql.gz", "2026-12-09_120000.sql", "2026-12-10_120000.sql")

		// The seeded .gz is not valid gzip, so the plain file is compressed again and replaces it.
		require.NoError(t, rotateDumps(dir, 3, ""))
		assert.Equal(t, []string{"2026-12-08_120000.sql.gz", "2026-12-09_120000.sql.gz", "2026-12-10_120000.sql"}, dirNames(t, dir))

		require.NoError(t, rotateDumps(dir, 2, ""))
		assert.Equal(t, []string{"2026-12-09_120000.sql.gz", "2026-12-10_120000.sql"}, dirNames(t, dir))
	})
	t.Run("LatestDayKeepsAll", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_120000.sql", "2026-12-09_120000.sql", "2026-12-09_180000.sql")

		require.NoError(t, rotateDumps(dir, 1, ""))
		assert.Equal(t, []string{"2026-12-09_120000.sql", "2026-12-09_180000.sql"}, dirNames(t, dir))
	})
	t.Run("OlderDaysKeepTheirNewest", func(t *testing.T) {
		dir := seedDumps(t, "2026-09-01.sql", "2026-09-02_120000.sql", "2026-09-10.sql", "2026-09-10_080000.sql", "2026-09-30_110000.sql", "2026-09-30_115000.sql", "manual.sql")
		hook := captureLog(t)

		require.NoError(t, rotateDumps(dir, 2, ""))
		assert.Equal(t, []string{"2026-09-10_080000.sql.gz", "2026-09-30_110000.sql", "2026-09-30_115000.sql", "manual.sql"}, dirNames(t, dir))
		assert.Contains(t, logMessages(hook), "backup: retaining 2 database backups, the newest of each of the last 2 days with backups, and all of the latest day")
	})
	t.Run("LongPause", func(t *testing.T) {
		dir := seedDumps(t, "2025-01-01_120000.sql", "2025-06-01_120000.sql")

		require.NoError(t, rotateDumps(dir, 3, ""))
		assert.Equal(t, []string{"2025-01-01_120000.sql.gz", "2025-06-01_120000.sql"}, dirNames(t, dir))
	})
	t.Run("KeepsPublished", func(t *testing.T) {
		// A clock that stepped back wrote the new dump under an earlier day that is thinned otherwise.
		dir := seedDumps(t, "2026-12-10_020000.sql", "2026-12-10_030000.sql", "2026-12-11_030000.sql", "2026-12-11_040000.sql")

		require.NoError(t, rotateDumps(dir, 2, filepath.Join(dir, "2026-12-10_020000.sql")))
		assert.Equal(t, []string{"2026-12-10_020000.sql", "2026-12-10_030000.sql.gz", "2026-12-11_030000.sql", "2026-12-11_040000.sql"}, dirNames(t, dir))

		require.NoError(t, rotateDumps(dir, 2, ""))
		assert.Equal(t, []string{"2026-12-10_030000.sql.gz", "2026-12-11_030000.sql", "2026-12-11_040000.sql"}, dirNames(t, dir))
	})
	t.Run("KeepsPublishedRelativeName", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-10_020000.sql", "2026-12-10_030000.sql", "2026-12-11_030000.sql", "2026-12-11_040000.sql")
		t.Chdir(dir)

		require.NoError(t, rotateDumps(dir, 2, "./2026-12-10_020000.sql"))
		assert.Equal(t, []string{"2026-12-10_020000.sql", "2026-12-10_030000.sql.gz", "2026-12-11_030000.sql", "2026-12-11_040000.sql"}, dirNames(t, dir))
	})
	t.Run("KeepAll", func(t *testing.T) {
		dir := seedDumps(t, "2026-09-24.sql", "2026-09-25.sql")

		// Keeping all still compresses the dumps of older dates.
		require.NoError(t, rotateDumps(dir, -1, ""))
		assert.Equal(t, []string{"2026-09-24.sql.gz", "2026-09-25.sql"}, dirNames(t, dir))
	})
	t.Run("NoDumps", func(t *testing.T) {
		dir := seedDumps(t, ".2026-09-25.sql.abcd1234.tmp.sql")

		err := rotateDumps(dir, 1, "")

		require.Error(t, err)
		assert.Contains(t, err.Error(), "found no database backup files")
	})
}

func TestRestoreDatabase_StageFiles(t *testing.T) {
	t.Run("OnlyStage", func(t *testing.T) {
		dir := seedDumps(t, ".2026-09-25.sql.abcd1234.tmp.sql")

		err := RestoreDatabase(dir, "", false, false)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to find a backup")
	})
	t.Run("EmptyDumpAndStage", func(t *testing.T) {
		dir := seedDumps(t, ".2026-09-25.sql.abcd1234.tmp.sql")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "2026-09-24.sql"), nil, fs.ModeBackupFile))

		err := RestoreDatabase(dir, "", false, false)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to open 2026-09-24.sql")
	})
	t.Run("RelativeDir", func(t *testing.T) {
		dir := seedDumps(t, ".2026-09-25.sql.abcd1234.tmp.sql")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "2026-09-24.sql"), nil, fs.ModeBackupFile))
		t.Chdir(dir)

		// The empty dump is selected and refused before anything is restored.
		err := RestoreDatabase(".", "", false, false)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to open 2026-09-24.sql")
	})
}

func TestRestoreDatabase_Latest(t *testing.T) {
	t.Run("MixedNames", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_180000.sql", "2026-12-09.sql", "2026-12-09_120000.sql")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "2026-12-09_180000.sql"), nil, fs.ModeBackupFile))

		// The newest dump is empty, so it is selected and refused before anything is restored.
		err := RestoreDatabase(dir, "", false, false)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to open 2026-12-09_180000.sql")
	})
	t.Run("Compressed", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_180000.sql")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "2026-12-09_120000.sql.gz"), nil, fs.ModeBackupFile))

		err := RestoreDatabase(dir, "", false, false)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to open 2026-12-09_120000.sql.gz")
	})
	t.Run("PlainPreferred", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-09_120000.sql.gz")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "2026-12-09_120000.sql"), nil, fs.ModeBackupFile))

		err := RestoreDatabase(dir, "", false, false)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to open 2026-12-09_120000.sql,")
	})
	t.Run("DatedNameAfterTimestamped", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_180000.sql")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "2026-12-09.sql"), nil, fs.ModeBackupFile))

		err := RestoreDatabase(dir, "", false, false)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to open 2026-12-09.sql")
	})
}

func TestRestoreDatabase_Input(t *testing.T) {
	c := get.Config()
	switch c.Options().DatabaseDriver {
	case dsn.DriverMySQL, dsn.DriverPostgres:
		testconfig.CleanupTestResetNamedOptions(t, c, "DatabaseName", "DatabaseServer", "DatabaseUser", "DatabasePassword")
	}

	if _, err := prepareRestore(c); err != nil {
		t.Skipf("restore client unavailable: %s", err)
	}

	// photoCount returns the number of pictures in the index.
	photoCount := func(t *testing.T) int {
		t.Helper()
		counts := struct{ Photos int }{}
		require.NoError(t, c.Db().Unscoped().Table("photos").Select("COUNT(*) AS photos").Take(&counts).Error)
		return counts.Photos
	}

	before := photoCount(t)
	require.Positive(t, before)

	t.Run("Empty", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "2026-10-08.sql"), nil, fs.ModeBackupFile))

		err := RestoreDatabase(dir, "2026-10-08.sql", false, true)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "is empty")
		assert.Equal(t, before, photoCount(t))
	})
	t.Run("EmptyGzip", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "2026-10-08.sql.gz"), gzipBytes(t, nil), fs.ModeBackupFile))

		err := RestoreDatabase(dir, "2026-10-08.sql.gz", false, true)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "is empty")
		assert.Equal(t, before, photoCount(t))
	})
	t.Run("TruncatedGzip", func(t *testing.T) {
		dir := t.TempDir()
		data := gzipBytes(t, []byte(strings.Repeat("DROP TABLE IF EXISTS photos;\n", 1000)))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "2026-10-08.sql.gz"), data[:len(data)/2], fs.ModeBackupFile))

		err := RestoreDatabase(dir, "2026-10-08.sql.gz", false, true)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to read 2026-10-08.sql.gz")
		assert.Equal(t, before, photoCount(t))
	})
	t.Run("CorruptGzip", func(t *testing.T) {
		dir := t.TempDir()
		data := gzipBytes(t, []byte("DROP TABLE IF EXISTS photos;\n"))
		data[len(data)-5] ^= 0xff // Corrupts the checksum in the trailer.
		require.NoError(t, os.WriteFile(filepath.Join(dir, "2026-10-08.sql.gz"), data, fs.ModeBackupFile))

		err := RestoreDatabase(dir, "2026-10-08.sql.gz", false, true)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to read 2026-10-08.sql.gz")
		assert.Equal(t, before, photoCount(t))
	})
	t.Run("TrailingZerosGzip", func(t *testing.T) {
		dir := t.TempDir()
		data := append(gzipBytes(t, []byte("DROP TABLE IF EXISTS photos;\n")), make([]byte, 64)...)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "2026-10-08.sql.gz"), data, fs.ModeBackupFile))

		err := RestoreDatabase(dir, "2026-10-08.sql.gz", false, true)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to read 2026-10-08.sql.gz")
		assert.Equal(t, before, photoCount(t))
	})
	t.Run("EmptyGzipStdin", func(t *testing.T) {
		name := filepath.Join(t.TempDir(), "stdin.gz")
		require.NoError(t, os.WriteFile(name, gzipBytes(t, nil), fs.ModeBackupFile))
		stdin, err := os.Open(name) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)

		orig := os.Stdin
		os.Stdin = stdin
		t.Cleanup(func() {
			os.Stdin = orig
			_ = stdin.Close()
		})

		err = RestoreDatabase("", "", true, true)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "is empty")
		assert.Equal(t, before, photoCount(t))
	})
	t.Run("Unreadable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("file modes do not apply to root")
		}

		dir := t.TempDir()
		fileName := filepath.Join(dir, "2026-10-08.sql")
		require.NoError(t, os.WriteFile(fileName, []byte("SELECT 1;\n"), 0o000))

		err := RestoreDatabase(dir, "2026-10-08.sql", false, true)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to open")
		assert.Equal(t, before, photoCount(t))
	})
	t.Run("UnreadableStdin", func(t *testing.T) {
		stdin, err := os.Open(t.TempDir())
		require.NoError(t, err)

		orig := os.Stdin
		os.Stdin = stdin
		t.Cleanup(func() {
			os.Stdin = orig
			_ = stdin.Close()
		})

		err = RestoreDatabase("", "", true, true)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to read")
		assert.Equal(t, before, photoCount(t))
	})
	t.Run("EmptyStdin", func(t *testing.T) {
		stdin, err := os.Open(os.DevNull)
		require.NoError(t, err)

		orig := os.Stdin
		os.Stdin = stdin
		t.Cleanup(func() {
			os.Stdin = orig
			_ = stdin.Close()
		})

		err = RestoreDatabase("", "", true, true)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "is empty")
		assert.Equal(t, before, photoCount(t))
	})
}

// gzipBytes returns data compressed with gzip.
func gzipBytes(t *testing.T, data []byte) []byte {
	t.Helper()

	var buf bytes.Buffer

	gz := gzip.NewWriter(&buf)
	_, err := gz.Write(data)
	require.NoError(t, err)
	require.NoError(t, gz.Close())

	return buf.Bytes()
}

func TestVerifyGzip(t *testing.T) {
	data := gzipBytes(t, []byte("SELECT 1;\n"))

	t.Run("Complete", func(t *testing.T) {
		assert.NoError(t, verifyGzip(bytes.NewReader(data)))
	})
	t.Run("Multistream", func(t *testing.T) {
		assert.NoError(t, verifyGzip(bytes.NewReader(append(append([]byte{}, data...), data...))))
	})
	t.Run("Truncated", func(t *testing.T) {
		assert.Error(t, verifyGzip(bytes.NewReader(data[:len(data)-4])))
	})
	t.Run("Checksum", func(t *testing.T) {
		corrupt := append([]byte{}, data...)
		corrupt[len(corrupt)-8] ^= 0xff
		assert.ErrorIs(t, verifyGzip(bytes.NewReader(corrupt)), gzip.ErrChecksum)
	})
	t.Run("NotGzip", func(t *testing.T) {
		assert.Error(t, verifyGzip(strings.NewReader("SELECT 1;\n")))
	})
	t.Run("TrailingZeros", func(t *testing.T) {
		assert.Error(t, verifyGzip(bytes.NewReader(append(append([]byte{}, data...), make([]byte, 64)...))))
	})
	t.Run("MemberBoundaryCut", func(t *testing.T) {
		// A two-member file cut after the first member is byte-identical to a complete one-member file, so it
		// verifies: each checksum covers its own member. This documents the limit rather than pinning code.
		twoMembers := append(append([]byte{}, data...), gzipBytes(t, []byte("SELECT 2;\n"))...)
		assert.NoError(t, verifyGzip(bytes.NewReader(twoMembers[:len(data)])))
	})
}

func TestVerifyGzipFile(t *testing.T) {
	dir := t.TempDir()
	data := gzipBytes(t, []byte("SELECT 1;\n"))

	t.Run("RewindsRegularFile", func(t *testing.T) {
		name := filepath.Join(dir, "complete.sql.gz")
		require.NoError(t, os.WriteFile(name, data, fs.ModeBackupFile))
		f, err := os.Open(name) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		defer f.Close()
		// A small buffer leaves most of the file unread by Peek, so the rewind is what makes it readable.
		input := bufio.NewReaderSize(f, 16)
		_, err = input.Peek(2)
		require.NoError(t, err)

		require.NoError(t, verifyGzipFile(f, input))
		rest, err := io.ReadAll(input)
		require.NoError(t, err)
		assert.Equal(t, data, rest)
	})
	t.Run("ReadsVerifiedLength", func(t *testing.T) {
		name := filepath.Join(dir, "growing.sql.gz")
		require.NoError(t, os.WriteFile(name, data, fs.ModeBackupFile))
		f, err := os.OpenFile(name, os.O_RDWR, 0) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		defer f.Close()
		input := bufio.NewReaderSize(f, 16)

		require.NoError(t, verifyGzipFile(f, input))
		_, err = f.WriteAt([]byte("appended"), int64(len(data)))
		require.NoError(t, err)
		rest, err := io.ReadAll(input)
		require.NoError(t, err)
		assert.Equal(t, data, rest)
	})
	t.Run("Truncated", func(t *testing.T) {
		name := filepath.Join(dir, "truncated.sql.gz")
		require.NoError(t, os.WriteFile(name, data[:len(data)/2], fs.ModeBackupFile))
		f, err := os.Open(name) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		defer f.Close()

		assert.Error(t, verifyGzipFile(f, bufio.NewReader(f)))
	})
	t.Run("Pipe", func(t *testing.T) {
		r, w, err := os.Pipe()
		require.NoError(t, err)
		defer r.Close()
		require.NoError(t, w.Close())

		assert.NoError(t, verifyGzipFile(r, bufio.NewReader(r)))
	})
}
