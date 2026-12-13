package backup

import (
	"bufio"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/klauspost/compress/gzip"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/fs/disk"
)

// gunzipMember returns the content of the gzip file fileName and whether it is a single member.
func gunzipMember(t *testing.T, fileName string) (data []byte, single bool) {
	t.Helper()

	f, err := os.Open(fileName) //nolint:gosec // G304: test-owned path
	require.NoError(t, err)
	defer f.Close()

	br := bufio.NewReader(f)
	gz, err := gzip.NewReader(br)
	require.NoError(t, err)
	gz.Multistream(false)
	data, err = io.ReadAll(gz)
	require.NoError(t, err)

	_, err = br.Peek(1)

	return data, err == io.EOF
}

// setDumpTime sets the modification time of the dump fileName in dir.
func setDumpTime(t *testing.T, dir, fileName string, mtime time.Time) {
	t.Helper()
	require.NoError(t, os.Chtimes(filepath.Join(dir, fileName), mtime, mtime))
}

// withStorageCheck enables the free space check for the test and restores it afterwards.
func withStorageCheck(t *testing.T) {
	t.Helper()

	prev := config.DisableStorageCheck.Load()
	t.Cleanup(func() { config.DisableStorageCheck.Store(prev); disk.FlushFree() })
	config.DisableStorageCheck.Store(false)
	disk.FlushFree()
}

// withStorageThreshold sets the free storage percentage and floor for the test and restores them afterwards.
func withStorageThreshold(t *testing.T, pct float64, floor uint64) {
	t.Helper()

	prevPct, prevFloor := disk.StorageLowPct, disk.StorageLowBytes
	t.Cleanup(func() { disk.StorageLowPct, disk.StorageLowBytes = prevPct, prevFloor })
	disk.StorageLowPct, disk.StorageLowBytes = pct, floor
}

func TestCompressDump(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_120000.sql")
		mtime := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		setDumpTime(t, dir, "2026-12-08_120000.sql", mtime)

		require.NoError(t, compressDump(filepath.Join(dir, "2026-12-08_120000.sql")))
		assert.Equal(t, []string{"2026-12-08_120000.sql.gz"}, dirNames(t, dir))

		gzName := filepath.Join(dir, "2026-12-08_120000.sql.gz")
		data, single := gunzipMember(t, gzName)
		assert.Equal(t, "good 2026-12-08_120000.sql", string(data))
		assert.True(t, single)
		info, err := os.Stat(gzName)
		require.NoError(t, err)
		assert.Equal(t, fs.ModeBackupFile, info.Mode().Perm())
		assert.True(t, info.ModTime().Equal(mtime), info.ModTime())
	})
	t.Run("IntactCompressedExists", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_120000.sql")
		gzName := filepath.Join(dir, "2026-12-08_120000.sql.gz")
		existing := gzipBytes(t, []byte("good 2026-12-08_120000.sql"))
		require.NoError(t, os.WriteFile(gzName, existing, fs.ModeBackupFile))

		require.NoError(t, compressDump(filepath.Join(dir, "2026-12-08_120000.sql")))
		assert.Equal(t, []string{"2026-12-08_120000.sql.gz"}, dirNames(t, dir))
		data, err := os.ReadFile(gzName) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		assert.Equal(t, existing, data)
	})
	t.Run("OtherSizeCompressedKept", func(t *testing.T) {
		// The plain file may be a partial copy of the compressed one, as after an interrupted zcat.
		dir := seedDumps(t, "2026-12-08_120000.sql")
		gzName := filepath.Join(dir, "2026-12-08_120000.sql.gz")
		existing := gzipBytes(t, []byte("good 2026-12-08_120000.sql and more rows"))
		require.NoError(t, os.WriteFile(gzName, existing, fs.ModeBackupFile))

		var skip skipError
		require.ErrorAs(t, compressDump(filepath.Join(dir, "2026-12-08_120000.sql")), &skip)
		assert.Equal(t, []string{"2026-12-08_120000.sql", "2026-12-08_120000.sql.gz"}, dirNames(t, dir))
		data, err := os.ReadFile(gzName) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		assert.Equal(t, existing, data)
	})
	t.Run("UnreadableCompressedKept", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("file modes do not apply to root")
		}

		dir := seedDumps(t, "2026-12-08_120000.sql")
		gzName := filepath.Join(dir, "2026-12-08_120000.sql.gz")
		existing := gzipBytes(t, []byte("complete dump of more rows"))
		require.NoError(t, os.WriteFile(gzName, existing, 0o200))

		var skip skipError
		require.ErrorAs(t, compressDump(filepath.Join(dir, "2026-12-08_120000.sql")), &skip)
		require.NoError(t, os.Chmod(gzName, fs.ModeBackupFile))
		data, err := os.ReadFile(gzName) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		assert.Equal(t, existing, data)
		assert.Equal(t, []string{"2026-12-08_120000.sql", "2026-12-08_120000.sql.gz"}, dirNames(t, dir))
	})
	t.Run("RewrittenWhileCompressing", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_120000.sql")
		plain := filepath.Join(dir, "2026-12-08_120000.sql")
		prev := writeGzip
		t.Cleanup(func() { writeGzip = prev })
		writeGzip = func(in io.Reader, dst string, mtime time.Time, replace bool) error {
			if err := prev(in, dst, mtime, replace); err != nil {
				return err
			}
			// The same file is rewritten in place meanwhile.
			return os.WriteFile(plain, []byte("rewritten in place"), fs.ModeBackupFile)
		}

		var skip skipError
		require.ErrorAs(t, compressDump(plain), &skip)
		data, err := os.ReadFile(plain) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		assert.Equal(t, "rewritten in place", string(data))
	})
	t.Run("RewrittenSameSize", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_120000.sql")
		plain := filepath.Join(dir, "2026-12-08_120000.sql")
		prev := writeGzip
		t.Cleanup(func() { writeGzip = prev })
		writeGzip = func(in io.Reader, dst string, mtime time.Time, replace bool) error {
			if err := prev(in, dst, mtime, replace); err != nil {
				return err
			}
			// Same size, written in place one hour later.
			if err := os.WriteFile(plain, []byte("same 2026-12-08_120000.sql"), fs.ModeBackupFile); err != nil {
				return err
			}
			later := mtime.Add(time.Hour)
			return os.Chtimes(plain, later, later)
		}

		var skip skipError
		require.ErrorAs(t, compressDump(plain), &skip)
		data, err := os.ReadFile(plain) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		assert.Equal(t, "same 2026-12-08_120000.sql", string(data))
	})
	t.Run("ReplacedWhileCompressing", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_120000.sql")
		plain := filepath.Join(dir, "2026-12-08_120000.sql")
		prev := writeGzip
		t.Cleanup(func() { writeGzip = prev })
		writeGzip = func(in io.Reader, dst string, mtime time.Time, replace bool) error {
			if err := prev(in, dst, mtime, replace); err != nil {
				return err
			}
			// Another process publishes a new dump under the same name meanwhile.
			newer := filepath.Join(dir, "newer.tmp")
			if err := os.WriteFile(newer, []byte("newer dump"), fs.ModeBackupFile); err != nil {
				return err
			}
			return os.Rename(newer, plain)
		}

		var skip skipError
		require.ErrorAs(t, compressDump(plain), &skip)
		data, err := os.ReadFile(plain) //nolint:gosec // G304: test-owned path
		require.NoError(t, err)
		assert.Equal(t, "newer dump", string(data))
	})
	t.Run("CorruptCompressedExists", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_120000.sql")
		gzName := filepath.Join(dir, "2026-12-08_120000.sql.gz")
		data := gzipBytes(t, []byte("earlier copy"))
		require.NoError(t, os.WriteFile(gzName, data[:len(data)/2], fs.ModeBackupFile))

		require.NoError(t, compressDump(filepath.Join(dir, "2026-12-08_120000.sql")))
		assert.Equal(t, []string{"2026-12-08_120000.sql.gz"}, dirNames(t, dir))
		restored, _ := gunzipMember(t, gzName)
		assert.Equal(t, "good 2026-12-08_120000.sql", string(restored))
	})
	t.Run("CompressedIsDirectory", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_120000.sql")
		gzName := filepath.Join(dir, "2026-12-08_120000.sql.gz")
		require.NoError(t, os.Mkdir(gzName, fs.ModeDir))

		var skip skipError
		require.ErrorAs(t, compressDump(filepath.Join(dir, "2026-12-08_120000.sql")), &skip)
		assert.Equal(t, []string{"2026-12-08_120000.sql", "2026-12-08_120000.sql.gz"}, dirNames(t, dir))
	})
	t.Run("CompressedIsSymlink", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_120000.sql")
		target := filepath.Join(t.TempDir(), "valid.sql.gz")
		require.NoError(t, os.WriteFile(target, gzipBytes(t, []byte("good 2026-12-08_120000.sql")), fs.ModeBackupFile))
		require.NoError(t, os.Symlink(target, filepath.Join(dir, "2026-12-08_120000.sql.gz")))

		var skip skipError
		require.ErrorAs(t, compressDump(filepath.Join(dir, "2026-12-08_120000.sql")), &skip)
		assert.Equal(t, []string{"2026-12-08_120000.sql", "2026-12-08_120000.sql.gz"}, dirNames(t, dir))
	})
	t.Run("UnreadablePlain", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("file modes do not apply to root")
		}

		dir := seedDumps(t, "2026-12-08_120000.sql")
		require.NoError(t, os.Chmod(filepath.Join(dir, "2026-12-08_120000.sql"), 0o200))

		var skip skipError
		require.ErrorAs(t, compressDump(filepath.Join(dir, "2026-12-08_120000.sql")), &skip)
		assert.Equal(t, []string{"2026-12-08_120000.sql"}, dirNames(t, dir))
	})
	t.Run("WriteFails", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("file modes do not apply to root")
		}

		dir := seedDumps(t, "2026-12-08_120000.sql")
		require.NoError(t, os.Chmod(dir, 0o555))       //nolint:gosec // G302: read-only directory for the test
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) }) //nolint:gosec // G302: restores the test directory

		err := compressDump(filepath.Join(dir, "2026-12-08_120000.sql"))
		require.Error(t, err)
		var skip skipError
		assert.False(t, errors.As(err, &skip), "a write error stops compression")
		assert.Equal(t, []string{"2026-12-08_120000.sql"}, dirNames(t, dir))
	})
	t.Run("WriteErrorKeepsPlain", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_120000.sql")
		prev := writeGzip
		t.Cleanup(func() { writeGzip = prev })
		writeGzip = func(io.Reader, string, time.Time, bool) error { return errors.New("write failed") }

		err := compressDump(filepath.Join(dir, "2026-12-08_120000.sql"))
		require.EqualError(t, err, "write failed")
		assert.Equal(t, []string{"2026-12-08_120000.sql"}, dirNames(t, dir))
	})
	t.Run("NotRegular", func(t *testing.T) {
		dir := seedDumps(t, "target.sql")
		require.NoError(t, os.Symlink(filepath.Join(dir, "target.sql"), filepath.Join(dir, "2026-12-08_120000.sql")))

		var skip skipError
		require.ErrorAs(t, compressDump(filepath.Join(dir, "2026-12-08_120000.sql")), &skip)
		assert.Equal(t, []string{"2026-12-08_120000.sql", "target.sql"}, dirNames(t, dir))
	})
	t.Run("Missing", func(t *testing.T) {
		assert.Error(t, compressDump(filepath.Join(t.TempDir(), "2026-12-08_120000.sql")))
	})
}

func TestCompressDumps(t *testing.T) {
	// globbed returns the dumps in dir as globDumps lists them.
	globbed := func(t *testing.T, dir string) []string {
		t.Helper()
		files, err := globDumps(dir)
		require.NoError(t, err)
		return files
	}

	t.Run("OlderDatesOnly", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08.sql", "2026-12-09_120000.sql", "2026-12-09_180000.sql.gz", "2026-12-10_120000.sql", "2026-12-10_180000.sql", "manual.sql")

		compressDumps(dir, globbed(t, dir), "")
		assert.Equal(t, []string{"2026-12-08.sql.gz", "2026-12-09_120000.sql.gz", "2026-12-09_180000.sql.gz", "2026-12-10_120000.sql", "2026-12-10_180000.sql", "manual.sql"}, dirNames(t, dir))
	})
	t.Run("PublishedStaysPlain", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-09_020000.sql", "2026-12-09_030000.sql", "2026-12-10_030000.sql")

		compressDumps(dir, globbed(t, dir), filepath.Join(dir, "2026-12-09_020000.sql"))
		assert.Equal(t, []string{"2026-12-09_020000.sql", "2026-12-09_030000.sql.gz", "2026-12-10_030000.sql"}, dirNames(t, dir))
	})
	t.Run("InvalidDatesStayPlain", func(t *testing.T) {
		dir := seedDumps(t, "2026-13-39.sql", "2026-12-09_120000.sql", "2026-12-10_120000.sql")

		compressDumps(dir, globbed(t, dir), "")
		assert.Equal(t, []string{"2026-12-09_120000.sql.gz", "2026-12-10_120000.sql", "2026-13-39.sql"}, dirNames(t, dir))
	})
	t.Run("LowSpaceSkips", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-09_120000.sql", "2026-12-10_120000.sql")
		withStorageCheck(t)
		// The check flushes the free space cache, so the floor is raised above any real free space instead.
		withStorageThreshold(t, 1.0, math.MaxUint64)
		hook := captureLog(t)

		compressDumps(dir, globbed(t, dir), "")
		assert.Equal(t, []string{"2026-12-09_120000.sql", "2026-12-10_120000.sql"}, dirNames(t, dir))
		require.NotEmpty(t, logMessages(hook))
		assert.Contains(t, logMessages(hook)[0], "backup: skipped compressing older database backups")
	})
	t.Run("FreeSpaceIsCurrent", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-09_120000.sql", "2026-12-10_120000.sql")
		withStorageCheck(t)
		withStorageThreshold(t, 1.0, 0)
		// A cached value from before the dump was written must not decide.
		disk.SetFree(dir, 1*disk.MB, 1000*disk.MB)

		compressDumps(dir, globbed(t, dir), "")
		assert.Equal(t, []string{"2026-12-09_120000.sql.gz", "2026-12-10_120000.sql"}, dirNames(t, dir))
	})
	t.Run("UnreadableSkipped", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-09_120000.sql", "2026-12-10_120000.sql")
		require.NoError(t, os.Mkdir(filepath.Join(dir, "2026-12-08_120000.sql"), fs.ModeDir))
		hook := captureLog(t)

		compressDumps(dir, globbed(t, dir), "")
		assert.Equal(t, []string{"2026-12-08_120000.sql", "2026-12-09_120000.sql.gz", "2026-12-10_120000.sql"}, dirNames(t, dir))
		assert.Contains(t, logMessages(hook), "backup: skipped compressing database backup file 2026-12-08_120000.sql (2026-12-08_120000.sql is not a regular file)")
	})
	t.Run("WriteFailureStops", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("file modes do not apply to root")
		}

		dir := seedDumps(t, "2026-12-08_120000.sql", "2026-12-09_120000.sql", "2026-12-10_120000.sql")
		require.NoError(t, os.Chmod(dir, 0o555))       //nolint:gosec // G302: read-only directory for the test
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) }) //nolint:gosec // G302: restores the test directory
		hook := captureLog(t)

		compressDumps(dir, globbed(t, dir), "")
		assert.Equal(t, []string{"2026-12-08_120000.sql", "2026-12-09_120000.sql", "2026-12-10_120000.sql"}, dirNames(t, dir))
		require.Len(t, logMessages(hook), 1)
		assert.Contains(t, logMessages(hook)[0], "failed to compress database backup file 2026-12-08_120000.sql")
	})
	t.Run("Nothing", func(t *testing.T) {
		dir := t.TempDir()
		compressDumps(dir, nil, "")
		assert.Empty(t, dirNames(t, dir))
	})
}

func TestWriteGzipDump(t *testing.T) {
	mtime := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	t.Run("Success", func(t *testing.T) {
		dir := t.TempDir()
		dst := filepath.Join(dir, "2026-12-08_120000.sql.gz")

		require.NoError(t, writeGzipDump(strings.NewReader("SELECT 1;\n"), dst, mtime, false))
		data, single := gunzipMember(t, dst)
		assert.Equal(t, "SELECT 1;\n", string(data))
		assert.True(t, single)
		info, err := os.Stat(dst)
		require.NoError(t, err)
		assert.True(t, info.ModTime().Equal(mtime))
		assert.Equal(t, []string{"2026-12-08_120000.sql.gz"}, dirNames(t, dir))
	})
	t.Run("ExistingNotReplaced", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_120000.sql.gz")
		dst := filepath.Join(dir, "2026-12-08_120000.sql.gz")

		require.Error(t, writeGzipDump(strings.NewReader("SELECT 1;\n"), dst, mtime, false))
		assert.Equal(t, []string{"2026-12-08_120000.sql.gz"}, dirNames(t, dir))
	})
	t.Run("ReadError", func(t *testing.T) {
		dir := t.TempDir()
		dst := filepath.Join(dir, "2026-12-08_120000.sql.gz")

		var skip skipError
		require.ErrorAs(t, writeGzipDump(iotest.ErrReader(errors.New("read failed")), dst, mtime, false), &skip)
		assert.Empty(t, dirNames(t, dir))
	})
}

func TestGzipNameSize(t *testing.T) {
	dir := t.TempDir()
	data := gzipBytes(t, []byte("SELECT 1;\n"))

	t.Run("Valid", func(t *testing.T) {
		name := filepath.Join(dir, "x.sql.gz")
		require.NoError(t, os.WriteFile(name, data, fs.ModeBackupFile))
		size, err := gzipNameSize(name)
		require.NoError(t, err)
		assert.Equal(t, int64(10), size)
	})
	t.Run("Corrupt", func(t *testing.T) {
		name := filepath.Join(dir, "corrupt.sql.gz")
		require.NoError(t, os.WriteFile(name, data[:len(data)-3], fs.ModeBackupFile))
		_, err := gzipNameSize(name)
		assert.Error(t, err)
	})
	t.Run("Missing", func(t *testing.T) {
		_, err := gzipNameSize(filepath.Join(dir, "missing.sql.gz"))
		assert.Error(t, err)
	})
}

func TestSkipError(t *testing.T) {
	cause := errors.New("cause")
	err := error(skipError{cause})
	assert.Equal(t, "cause", err.Error())
	assert.ErrorIs(t, err, cause)
}

func TestSourceReader(t *testing.T) {
	t.Run("RecordsReadError", func(t *testing.T) {
		src := &sourceReader{r: iotest.ErrReader(errors.New("read failed"))}
		_, err := io.Copy(io.Discard, src)
		require.Error(t, err)
		assert.EqualError(t, src.err, "read failed")
	})
	t.Run("EOFIsNoError", func(t *testing.T) {
		src := &sourceReader{r: strings.NewReader("SELECT 1;")}
		_, err := io.Copy(io.Discard, src)
		require.NoError(t, err)
		assert.NoError(t, src.err)
	})
}

func TestRemovePlainDump(t *testing.T) {
	t.Run("Removed", func(t *testing.T) {
		dir := seedDumps(t, "2026-12-08_120000.sql")

		require.NoError(t, removePlainDump(filepath.Join(dir, "2026-12-08_120000.sql")))
		require.NoError(t, removePlainDump(filepath.Join(dir, "2026-12-08_120000.sql")))
		assert.Empty(t, dirNames(t, dir))
	})
	t.Run("Error", func(t *testing.T) {
		dir := t.TempDir()
		name := filepath.Join(dir, "2026-12-08_120000.sql")
		require.NoError(t, os.Mkdir(name, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(name, "keep"), []byte("x"), fs.ModeFile))

		assert.Error(t, removePlainDump(name))
	})
}
