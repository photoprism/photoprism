package backup

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dustin/go-humanize"
	"github.com/dustin/go-humanize/english"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// Database creates a database backup dump with the specified file and path name.
func Database(backupPath, fileName string, toStdOut, force bool, retain int) (err error) {
	// Ensure that only one database backup/restore operation is running at a time.
	backupDatabaseMutex.Lock()
	defer backupDatabaseMutex.Unlock()

	// Backup action shown in logs.
	backupAction := "creating"

	// Get configuration.
	c := get.Config()

	// Storage-gate the on-disk path only: when toStdOut is true the dump
	// streams to stdout and does not consume the local storage volume, so an
	// operator can still offload a backup over ssh or similar when the disk
	// is full. Path validation and the free space check run inside this branch only.
	if !toStdOut {
		if backupPath == "" {
			backupPath = c.BackupDatabasePath()
		}

		// The same absolute paths are used for writing, rotation, and the cleanup of staged files.
		if backupPath, err = filepath.Abs(backupPath); err != nil {
			return err
		} else if fileName != "" {
			if fileName, err = filepath.Abs(fileName); err != nil {
				return err
			}
		}

		// Create the backup path if it does not already exist.
		if err = fs.MkdirAll(backupPath); err != nil {
			return err
		}

		// Check if the backup path is writable.
		if !fs.PathWritable(backupPath) {
			return fmt.Errorf("backup path is not writable")
		}

		if fileName == "" {
			fileName = filepath.Join(backupPath, DumpFileName(time.Now()))
		}

		log.Debugf("backup: database backups will be stored in %s", clean.Log(backupPath))

		if _, err = os.Stat(fileName); err == nil && !force {
			return fmt.Errorf("%s already exists", clean.Log(filepath.Base(fileName)))
		} else if err == nil {
			backupAction = "replacing"
		}

		// Create the directory of the backup file if it does not exist.
		if err = fs.MkdirAll(filepath.Dir(fileName)); err != nil {
			return err
		}

		// Refuse to write a new database dump if its directory is low on free space. The files quota limits originals only.
		if free, low, _ := c.StorageLowAt(filepath.Dir(fileName)); low {
			return fmt.Errorf("%w (%s free)", status.ErrInsufficientStorage, humanize.Bytes(free))
		}
	}

	var cmd *exec.Cmd

	// The password the command was built with, which its rendering must mask.
	var password string

	switch c.DatabaseDriver() {
	case dsn.DriverMySQL, dsn.DriverMariaDB:
		conn := newMariadbConn(c, c.MariadbDumpBin())
		logDatabaseSsl(conn, "backup")
		warnNonInnodbTables(c.DbIfConnected(), conn.Name)
		password, cmd = conn.Password, conn.Cmd(mariadbDumpArgs()...)
	case dsn.DriverPostgres:
		if c.PgDumpBin() == "" {
			return errors.New("pg_dump not found")
		}

		conn := newPostgresConn(c, c.PgDumpBin())
		password, cmd = conn.Password, conn.Cmd(postgresDumpArgs()...)
	case dsn.DriverSQLite3:
		if !fs.FileExistsNotEmpty(c.DatabaseFile()) {
			return fmt.Errorf("sqlite database file %s not found", clean.LogQuote(c.DatabaseFile()))
		}

		cmd = exec.Command( // #nosec G204 sqlite dump uses configured binary and db path
			c.SqliteBin(),
			c.DatabaseFile(),
			".dump",
		)
	default:
		return fmt.Errorf("unsupported database type: %s", c.DatabaseDriver())
	}

	if toStdOut {
		log.Infof("backup: sending database backup to stdout")
		return runDump(cmd, os.Stdout, password)
	}

	log.Infof("backup: %s database backup file %s", backupAction, clean.Log(filepath.Base(fileName)))

	return writeDump(cmd, backupPath, fileName, password, force, retain)
}

// mariadbDumpArgs returns the flags a MariaDB or MySQL dump is created with: from a consistent snapshot
// without table locks, and with each INSERT statement committed on its own when restored.
func mariadbDumpArgs() []string {
	return []string{"--single-transaction", "--skip-add-locks", "--skip-no-autocommit"}
}

// engineCheckTimeout bounds the query that checks the storage engine of the tables before a dump.
var engineCheckTimeout = 5 * time.Second

// warnNonInnodbTables logs a warning naming the tables of the database that do not use InnoDB, as the
// snapshot a dump is created from does not cover them. The dump does not depend on the check.
func warnNonInnodbTables(db *gorm.DB, name string) {
	if db == nil {
		log.Debugf("backup: skipped checking the storage engine of the database tables, as the database is not connected")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), engineCheckTimeout)
	defer cancel()

	sqlDb, err := db.DB()

	if err != nil {
		log.Warnf("backup: failed to check the storage engine of the database tables (%s)", clean.Error(err))
		return
	}

	rows, err := sqlDb.QueryContext(ctx, "SELECT table_name FROM information_schema.tables WHERE table_schema = ? "+
		"AND table_type <> 'VIEW' AND (engine IS NULL OR engine <> 'InnoDB') ORDER BY table_name", name)

	if err != nil {
		log.Warnf("backup: failed to check the storage engine of the database tables (%s)", clean.Error(err))
		return
	}

	defer rows.Close()

	var tables []string

	for rows.Next() {
		var table string

		if err = rows.Scan(&table); err != nil {
			break
		}

		tables = append(tables, table)
	}

	if err == nil {
		err = rows.Err()
	}

	if err != nil {
		log.Warnf("backup: failed to check the storage engine of the database tables (%s)", clean.Error(err))
	} else {
		logNonInnodbTables(name, tables)
	}
}

// nonInnodbWarned holds the database and tables of the last warning, so a scheduled backup repeats it
// at debug level only.
var nonInnodbWarned struct {
	sync.Mutex
	key string
}

// logNonInnodbTables logs the tables of database name that do not use InnoDB, as a warning unless the last
// warning named the same tables.
func logNonInnodbTables(name string, tables []string) {
	nonInnodbWarned.Lock()
	defer nonInnodbWarned.Unlock()

	if len(tables) == 0 {
		nonInnodbWarned.key = ""
		return
	}

	msg := fmt.Sprintf("backup: found %s without InnoDB, which the consistent snapshot does not cover (%s)",
		english.Plural(len(tables), "table", "tables"), clean.LogNames(tables))

	if key := name + "\x00" + strings.Join(tables, "\x00"); key == nonInnodbWarned.key {
		log.Debug(msg)
	} else {
		nonInnodbWarned.key = key
		log.Warn(msg)
	}
}

// staleStageAge is the age after which a staged dump left by an interrupted run is removed.
const staleStageAge = 24 * time.Hour

// writeDump runs the dump command into a staged sibling of fileName and publishes it only once it
// completed, so a failed run leaves an existing file under that name untouched. Older dumps in
// backupPath are then rotated to retain.
func writeDump(cmd *exec.Cmd, backupPath, fileName, password string, force bool, retain int) (err error) {
	baseName := filepath.Base(fileName)

	if info, statErr := os.Lstat(fileName); statErr == nil {
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			return fmt.Errorf("%s is a symbolic link", clean.Log(baseName))
		case info.Mode().IsRegular():
		case isDumpName(baseName):
			return fmt.Errorf("%s is not a regular file", clean.Log(baseName))
		default:
			// A pipe or device named explicitly cannot be replaced by a rename, and holds no dump to keep.
			return writeDumpTo(cmd, fileName, password, os.Geteuid())
		}
	}

	removeStaleStages(filepath.Dir(fileName), staleStageAge)

	f, err := fs.OpenStageFileMode(fileName, fs.ModeBackupFile)

	if err != nil {
		return fmt.Errorf("failed to create %s (%s)", clean.Log(fileName), err)
	}

	stageName := f.Name()
	published := false

	defer func() {
		_ = f.Close()

		if !published {
			_ = os.Remove(stageName)
		}
	}()

	// Copying through a pipe returns write errors that some dump clients ignore.
	w := &dumpWriter{w: f}

	if err = runDump(cmd, w, password); w.err != nil {
		return w.err
	} else if err != nil {
		return err
	}

	if err = f.Sync(); err != nil {
		return err
	}

	info, err := f.Stat()

	if err != nil {
		return err
	} else if info.Size() == 0 {
		return fmt.Errorf("database dump for %s is empty", clean.Log(baseName))
	}

	if err = f.Close(); err != nil {
		return err
	}

	if err = fs.PublishFile(stageName, fileName, force); err != nil {
		return err
	}

	published = true

	return rotateDumps(backupPath, retain, fileName)
}

// writeDumpTo runs the dump command into an existing pipe or device owned by uid, without following
// a symlink.
func writeDumpTo(cmd *exec.Cmd, fileName, password string, uid int) error {
	// Checked before the open as well, since opening a pipe without a reader blocks.
	if info, err := os.Lstat(fileName); err == nil && !info.Mode().IsRegular() && !dumpTargetOwned(info, uid) {
		return fmt.Errorf("%s is not owned by the current user", clean.Log(filepath.Base(fileName)))
	}

	// #nosec G304 the name is an explicit destination checked by the caller
	f, err := os.OpenFile(fileName, os.O_WRONLY|fs.OpenNoFollow, 0)

	if err != nil {
		return fmt.Errorf("failed to open %s (%s)", clean.Log(fileName), err)
	}

	defer f.Close()

	// A regular file is written only through a staged sibling.
	if info, statErr := f.Stat(); statErr != nil {
		return statErr
	} else if info.Mode().IsRegular() {
		return fmt.Errorf("%s is a regular file", clean.Log(filepath.Base(fileName)))
	} else if !dumpTargetOwned(info, uid) {
		return fmt.Errorf("%s is not owned by the current user", clean.Log(filepath.Base(fileName)))
	}

	if err = runDump(cmd, f, password); err != nil {
		return err
	}

	return f.Close()
}

// dumpTargetOwned reports whether a pipe is owned by uid, or a device by uid or root.
func dumpTargetOwned(info os.FileInfo, uid int) bool {
	st, ok := info.Sys().(*syscall.Stat_t)

	if !ok {
		return false
	}

	owner := int(st.Uid)

	if info.Mode()&os.ModeNamedPipe != 0 {
		return owner == uid
	}

	return owner == uid || owner == 0
}

// removeStaleStages removes staged dumps in dir that were last written more than maxAge ago.
// A younger stage may belong to a run in another process, so it is kept.
func removeStaleStages(dir string, maxAge time.Duration) {
	var files []string

	for _, pattern := range sqlBackupFilePatterns {
		// A staged name ends with the extension of the name it is published under, .sql or .gz.
		found, err := globIn(dir, "."+pattern+".*"+fs.ExtTmp+filepath.Ext(pattern))

		if err != nil {
			return
		}

		files = append(files, found...)
	}

	for _, name := range files {
		if info, statErr := os.Lstat(name); statErr != nil || !info.Mode().IsRegular() || time.Since(info.ModTime()) <= maxAge {
			continue
		} else if err := os.Remove(name); err != nil {
			log.Warnf("backup: failed to remove stale database backup file %s (%s)", clean.Log(filepath.Base(name)), err)
		} else {
			log.Infof("backup: removed stale database backup file %s", clean.Log(filepath.Base(name)))
		}
	}
}

// dumpWriter passes writes to w and records the first write error.
type dumpWriter struct {
	w   io.Writer
	err error
}

// Write writes p to the underlying writer and records the first error.
func (d *dumpWriter) Write(p []byte) (int, error) {
	n, err := d.w.Write(p)

	if err != nil && d.err == nil {
		d.err = err
	}

	return n, err
}

// runDump runs the dump command with its output sent to w, returning stderr as the error if it fails.
func runDump(cmd *exec.Cmd, w io.Writer, password string) error {
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = w

	// Log the command for debugging in trace mode.
	log.Trace(clean.Cmd(cmd, password))

	if cmdErr := cmd.Run(); cmdErr != nil {
		if err := clientError(stderr.String(), password, "backup"); err != nil {
			return err
		}

		return cmdErr
	}

	clientDiagnostics(stderr.String(), password, "backup")

	return nil
}

// rotateDumps removes the dumps in backupPath that expiredDumps selects for a positive retain, keeps all for a
// negative one, and then compresses the kept dumps of older dates; retain 0 rotates nothing. The published
// dump is kept and stays plain, even if a clock step sorts it before older dumps.
func rotateDumps(backupPath string, retain int, published string) error {
	if backupPath == "" || retain == 0 {
		return nil
	}

	files, err := globDumps(backupPath)

	if err != nil {
		return err
	}

	if len(files) == 0 {
		return fmt.Errorf("found no database backup files in %s", backupPath)
	}

	if published != "" {
		if published, err = filepath.Abs(published); err != nil {
			return err
		}
	}

	remove := slices.DeleteFunc(expiredDumps(files, retain), func(fileName string) bool { return dumpStem(fileName) == dumpStem(published) })

	if len(remove) > 0 {
		log.Infof("backup: retaining %s, the newest of each of the last %s, and all of the latest day", english.Plural(retain, "database backup", "database backups"), english.Plural(retain, "day with backups", "days with backups"))

		for _, fileName := range remove {
			if err = removeDump(fileName); err != nil {
				return err
			}
		}
	}

	compressDumps(backupPath, slices.DeleteFunc(files, func(fileName string) bool { return slices.Contains(remove, fileName) }), published)

	return nil
}

// removeDump removes a rotated dump, plain and compressed; a dump that another run has already removed is not an error.
func removeDump(fileName string) error {
	stem := dumpStem(fileName)

	for _, name := range []string{stem, stem + SqlBackupGzExt} {
		if err := os.Remove(name); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}

		log.Infof("backup: removed database backup file %s", clean.Log(filepath.Base(name)))
	}

	return nil
}

// RestoreDatabase restores the database from a backup file with the specified path and name.
func RestoreDatabase(backupPath, fileName string, fromStdIn, force bool) (err error) {
	// Ensure that only one database backup/restore operation is running at a time.
	backupDatabaseMutex.Lock()
	defer backupDatabaseMutex.Unlock()

	c := get.Config()

	// If empty, use default backup file name.
	if !fromStdIn {
		if fileName == "" {
			if backupPath == "" {
				backupPath = c.BackupDatabasePath()
			}

			files, globErr := globDumps(backupPath)

			if globErr != nil {
				return globErr
			}

			if len(files) == 0 {
				return fmt.Errorf("failed to find a backup in %s, index cannot be restored", backupPath)
			}

			fileName = files[len(files)-1]

			if !fs.FileExistsNotEmpty(fileName) {
				return fmt.Errorf("failed to open %s, index cannot be restored", filepath.Base(fileName))
			}
		} else if backupPath == "" {
			if absName, absErr := filepath.Abs(fileName); absErr == nil && fs.FileExists(absName) {
				fileName = absName
			} else if dir := filepath.Dir(fileName); dir != "" && dir != "." {
				return fmt.Errorf("failed to find %s, index cannot be restored", clean.Log(fileName))
			} else if absName = filepath.Join(c.BackupDatabasePath(), fileName); !fs.FileExists(absName) {
				return fmt.Errorf("failed to find %s in the %s backup path, index cannot be restored", clean.Log(fileName), clean.Log(filepath.Base(c.BackupDatabasePath())))
			} else {
				fileName = absName
			}
		} else if absName, absErr := filepath.Abs(filepath.Join(backupPath, fileName)); absErr == nil && fs.FileExists(absName) {
			fileName = absName
		} else {
			return fmt.Errorf("failed to find %s in %s, index cannot be restored", clean.Log(filepath.Base(fileName)), clean.Log(backupPath))
		}
	}

	counts := struct{ Photos int }{}

	c.Db().Unscoped().Table("photos").
		Select("COUNT(*) AS photos").
		Take(&counts)

	switch {
	case counts.Photos == 0:
		// No existing data to guard against.
	case !force:
		return fmt.Errorf("found an existing index with %d pictures, backup not restored", counts.Photos)
	default:
		log.Warnf("restore: existing index with %d pictures will be replaced", counts.Photos)
	}

	// The command is prepared before any table is dropped.
	restore, err := prepareRestore(c)

	if err != nil {
		return err
	}

	// Read from stdin or file.
	var in io.Reader
	inputName := "stdin"

	if fromStdIn {
		in = os.Stdin
		// #nosec G304 backup path validated by configuration
	} else if f, openErr := os.OpenFile(fileName, os.O_RDONLY, 0); openErr != nil {
		return fmt.Errorf("failed to open %s: %s", clean.Log(fileName), openErr)
	} else {
		inputName = filepath.Base(fileName)
		defer f.Close()
		in = f
	}

	// The backup is read before any table is dropped, so one that cannot be read or is empty leaves the
	// index as it is.
	input := bufio.NewReader(in)

	// A gzip stream is detected by its magic bytes, so the extension does not matter. A compressed regular
	// file is read once to the end first, since a truncated or corrupt stream is only detected there.
	if magic, _ := input.Peek(len(gzipMagic)); bytes.Equal(magic, gzipMagic) {
		if f, isFile := in.(*os.File); isFile && !fromStdIn {
			if err = verifyGzipFile(f, input); err != nil {
				return fmt.Errorf("failed to read %s: %s, index cannot be restored", clean.Log(inputName), err)
			}
		}

		gz, gzErr := gzip.NewReader(input)

		if gzErr != nil {
			return fmt.Errorf("failed to read %s: %s", clean.Log(inputName), gzErr)
		}

		defer gz.Close()

		input = bufio.NewReader(gz)
	}

	if _, err = input.Peek(1); errors.Is(err, io.EOF) {
		return fmt.Errorf("backup %s is empty, index cannot be restored", clean.Log(inputName))
	} else if err != nil {
		return fmt.Errorf("failed to read %s: %s", clean.Log(inputName), err)
	}

	log.Infof("restore: restoring database backup from %s", clean.Log(inputName))

	replaced := audit.Replace(activity.ActionRestore)

	err = restore.run(input)
	replaced(err)

	// If a part was replaced nevertheless, this is recorded before anything else happens.
	if err != nil {
		audit.Flush()
	}

	return err
}

// gzipMagic are the first bytes of a gzip stream.
var gzipMagic = []byte{0x1f, 0x8b}

// verifyGzipFile reads the gzip stream in f to the end and resets input to the verified bytes of f. A file
// that is not a regular file, such as a pipe, cannot be read twice and is not verified.
func verifyGzipFile(f *os.File, input *bufio.Reader) error {
	if info, err := f.Stat(); err != nil {
		return err
	} else if !info.Mode().IsRegular() {
		log.Debugf("restore: %s is not a regular file and is restored without verifying it first", clean.Log(filepath.Base(f.Name())))
		return nil
	} else if _, err = f.Seek(0, io.SeekStart); err != nil {
		return err
	} else if err = verifyGzip(f); err != nil {
		return err
	}

	// The restore reads only what was verified, even if the file grows meanwhile.
	verified, err := f.Seek(0, io.SeekCurrent)

	if err != nil {
		return err
	}

	input.Reset(io.NewSectionReader(f, 0, verified))

	return nil
}

// verifyGzip reads the gzip stream r to the end, returning an error if it is truncated or corrupt.
func verifyGzip(r io.Reader) error {
	gz, err := gzip.NewReader(r)

	if err != nil {
		return err
	}

	defer gz.Close()

	_, err = io.Copy(io.Discard, gz) //nolint:gosec // G110: the restore reads the same stream to the end afterwards.

	return err
}

// logRestoreResult logs the outcome of a restore that completed, with a warning if statements failed.
func logRestoreResult(failed restoreFailures) {
	if failed.Count == 0 {
		log.Infof("restore: index database successfully restored")
		return
	}

	log.Warnf("restore: index database restored, but %s, so some rows may be missing (%s)", failed.Summary(),
		strings.Join(failed.Errors, ", "))
}

// restoreInput reads a backup and records a read error, so it is told apart from a client that stopped
// reading its input.
type restoreInput struct {
	r   io.Reader
	err error
}

// Read reads from the backup and records any error other than the end of input.
func (i *restoreInput) Read(p []byte) (int, error) {
	n, err := i.r.Read(p)

	if err != nil && !errors.Is(err, io.EOF) {
		i.err = err
	}

	return n, err
}

// restoreFailures describes the statements that failed while a restore continued: their number, and the
// first ones as error code and line number.
type restoreFailures struct {
	Count  int
	Errors []string
}

// Summary describes the failed statements, e.g. "2 statements failed".
func (f restoreFailures) Summary() string {
	return fmt.Sprintf("%s failed", english.Plural(f.Count, "statement", "statements"))
}

// runRestore runs the restore command with its input read from r, returning the first lines of stderr as
// the error if it fails, and the statements that failed while it continued. Otherwise, it logs only the
// warnings the client wrote before any other output. The input is copied through a pipe, so the client runs
// in batch mode even if r is a terminal, and the copy does not delay the result of a client that exits early.
func runRestore(cmd *exec.Cmd, r io.Reader, password string) (failed restoreFailures, err error) {
	stderr := &restoreOutput{}
	cmd.Stderr = stderr
	cmd.Stdout = os.Stdout

	stdin, err := cmd.StdinPipe()

	if err != nil {
		return failed, fmt.Errorf("failed to create stdin pipe: %w", err)
	}

	// The client reads end of input if the copy fails, so a failed copy is returned once it exits.
	copied := make(chan error, 1)

	go func() {
		defer stdin.Close()

		in := &restoreInput{r: r}
		_, _ = io.Copy(stdin, in)
		copied <- in.err
	}()

	// Log the command for debugging in trace mode.
	log.Trace(clean.Cmd(cmd, password))

	cmdErr := cmd.Run()
	stderr.Close()
	failed = stderr.Failures()

	// The result of the copy is sent before the client can read end of input, so it is available if the
	// client read all of it; a client that exits early is not held up by input that never ends.
	select {
	case copyErr := <-copied:
		if copyErr != nil {
			return failed, fmt.Errorf("failed to read backup: %s", clean.Error(copyErr))
		}
	default:
	}

	if cmdErr != nil {
		if err = clientError(stderr.String(), password, "restore"); err == nil {
			err = cmdErr
		}

		if failed.Count > 0 {
			err = fmt.Errorf("%w; %s (%s)", err, failed.Summary(), strings.Join(failed.Errors, ", "))
		}

		return failed, err
	}

	clientDiagnostics(stderr.Warnings(), password, "restore")

	return failed, nil
}
