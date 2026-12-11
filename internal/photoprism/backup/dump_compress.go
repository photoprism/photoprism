package backup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dustin/go-humanize"
	"github.com/klauspost/compress/gzip"

	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/fs/disk"
)

// dumpCompressionLevel trades a slightly larger file for low CPU load, which suits small devices.
const dumpCompressionLevel = gzip.BestSpeed

// writeGzip writes a compressed dump; tests replace it to simulate a failed write.
var writeGzip = writeGzipDump

// skipError marks a dump that cannot be read or replaced safely, so it stays plain and compression goes on.
type skipError struct{ err error }

// Error returns the cause.
func (e skipError) Error() string { return e.err.Error() }

// Unwrap returns the cause.
func (e skipError) Unwrap() error { return e.err }

// sourceReader reads a plain dump and records a read error, so it is told apart from a write error.
type sourceReader struct {
	r   io.Reader
	err error
}

// Read reads from the plain dump and records any error other than the end of input.
func (s *sourceReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)

	if err != nil && !errors.Is(err, io.EOF) {
		s.err = err
	}

	return n, err
}

// compressDumps compresses the plain dumps in files, as globDumps lists them, whose date is before the latest
// date. The published dump stays plain. A dump that cannot be read is skipped; low free space and other
// failures stop it. Each is logged, and no error is returned, since the backup that was just written succeeded.
func compressDumps(backupPath string, files []string, published string) {
	latest := ""

	for i := len(files) - 1; i >= 0 && latest == ""; i-- {
		latest, _ = dumpDate(filepath.Base(files[i]))
	}

	for _, fileName := range files {
		date, ok := dumpDate(filepath.Base(fileName))

		if !ok || date == latest || strings.HasSuffix(fileName, SqlBackupGzExt) || dumpStem(fileName) == dumpStem(published) {
			continue
		}

		// The cached free space predates the dump that was just written and the files compressed since.
		disk.FlushFree()

		if free, low, _ := get.Config().StorageLowAt(backupPath); low {
			log.Warnf("backup: skipped compressing older database backups, as only %s are free", humanize.Bytes(free))
			return
		}

		var skip skipError

		if err := compressDump(fileName); errors.As(err, &skip) {
			log.Warnf("backup: skipped compressing database backup file %s (%s)", clean.Log(filepath.Base(fileName)), clean.Error(err))
		} else if err != nil {
			log.Warnf("backup: failed to compress database backup file %s (%s)", clean.Log(filepath.Base(fileName)), clean.Error(err))
			return
		}
	}
}

// compressDump writes the plain dump fileName as fileName.gz with its modification time and removes the plain
// file only once the compressed file is complete. A compressed file that exists already replaces the plain file
// if it is intact and as large decompressed, is written again if it is not intact, and is kept otherwise.
func compressDump(fileName string) error {
	gzName := fileName + SqlBackupGzExt

	info, err := os.Lstat(fileName)

	if err != nil {
		return skipError{err}
	} else if !info.Mode().IsRegular() {
		return skipError{fmt.Errorf("%s is not a regular file", clean.Log(filepath.Base(fileName)))}
	}

	replace := false

	if gzInfo, gzErr := os.Lstat(gzName); gzErr == nil {
		if !gzInfo.Mode().IsRegular() {
			return skipError{fmt.Errorf("%s is not a regular file", clean.Log(filepath.Base(gzName)))}
		} else if size, verifyErr := gzipNameSize(gzName); verifyErr == nil && size == info.Size() {
			// A compressed file left by an interrupted run was published complete.
			return removePlainDump(fileName)
		} else if verifyErr == nil {
			// Either file may be a partial copy of the other, so both are kept.
			return skipError{fmt.Errorf("%s has a different size than %s", clean.Log(filepath.Base(gzName)), clean.Log(filepath.Base(fileName)))}
		} else if errors.Is(verifyErr, os.ErrPermission) {
			// A compressed file that cannot be read is not known to be broken.
			return skipError{verifyErr}
		}

		replace = true
	} else if !errors.Is(gzErr, os.ErrNotExist) {
		return gzErr
	}

	in, err := os.Open(fileName) //nolint:gosec // G304: dump name listed by globDumps

	if err != nil {
		return skipError{err}
	}

	defer in.Close()

	if err = writeGzip(in, gzName, info.ModTime(), replace); err != nil {
		return err
	}

	log.Infof("backup: compressed database backup file %s", clean.Log(filepath.Base(fileName)))

	// The plain file is removed only if it is still the file that was compressed, unchanged.
	if now, statErr := os.Lstat(fileName); statErr != nil || !os.SameFile(info, now) || now.Size() != info.Size() || !now.ModTime().Equal(info.ModTime()) {
		return skipError{fmt.Errorf("%s changed while it was compressed", clean.Log(filepath.Base(fileName)))}
	}

	return removePlainDump(fileName)
}

// writeGzipDump compresses in into a staged sibling of dst, syncs it, and publishes it as dst with the
// modification time mtime, replacing dst only if replace is set. A read error from in is a skipError.
func writeGzipDump(in io.Reader, dst string, mtime time.Time, replace bool) (err error) {
	f, err := fs.OpenStageFileMode(dst, fs.ModeBackupFile)

	if err != nil {
		return err
	}

	stageName := f.Name()
	published := false

	defer func() {
		_ = f.Close()

		if !published {
			_ = os.Remove(stageName)
		}
	}()

	gz, err := gzip.NewWriterLevel(f, dumpCompressionLevel)

	if err != nil {
		return err
	}

	src := &sourceReader{r: in}

	if _, err = io.Copy(gz, src); src.err != nil {
		return skipError{src.err}
	} else if err != nil {
		return err
	} else if err = gz.Close(); err != nil {
		return err
	} else if err = f.Sync(); err != nil {
		return err
	} else if err = f.Close(); err != nil {
		return err
	} else if err = os.Chtimes(stageName, mtime, mtime); err != nil {
		return err
	} else if err = fs.PublishFile(stageName, dst, replace); err != nil {
		return err
	}

	published = true

	return nil
}

// gzipNameSize reads the gzip file fileName to the end and returns its decompressed size, or an error if it
// is truncated or corrupt.
func gzipNameSize(fileName string) (int64, error) {
	f, err := os.Open(fileName) //nolint:gosec // G304: dump name listed by globDumps

	if err != nil {
		return 0, err
	}

	defer f.Close()

	gz, err := gzip.NewReader(f)

	if err != nil {
		return 0, err
	}

	defer gz.Close()

	return io.Copy(io.Discard, gz) //nolint:gosec // G110: an operator's backup file that is restored the same way.
}

// removePlainDump removes the plain dump fileName after it was compressed.
func removePlainDump(fileName string) error {
	if err := os.Remove(fileName); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	return nil
}
