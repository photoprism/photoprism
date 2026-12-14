package cluster

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

// Theme archive bounds for node bootstrap and the theme pull command.
var (
	themeArchiveSizeLimit int64 = 512 * fs.MB
	themeFileSizeLimit    int64 = 32 * fs.MB
	themeTotalSizeLimit   int64 = 512 * fs.MB
)

// themeStagePrefix is the name prefix of the staging folder InstallTheme creates in the theme folder.
const themeStagePrefix = ".theme-install-"

// ErrThemeArchiveTooLarge is returned for a theme archive above the archive size limit.
var ErrThemeArchiveTooLarge = errors.New("theme archive exceeds the size limit")

// errThemeRestore is returned when replaceThemeFiles could not move an entry back.
var errThemeRestore = errors.New("theme entries could not be restored")

// InstallTheme saves a theme archive read from r and extracts it into a staging folder inside dir, then
// replaces the entries of dir with the extracted files. The entries of dir stay as they are unless the
// archive was read within the size limit and extracted completely, or an entry could not be moved back.
func InstallTheme(r io.Reader, dir string) (err error) {
	if err = fs.MkdirAll(dir); err != nil {
		return err
	}

	stage, err := os.MkdirTemp(dir, themeStagePrefix+"*")

	if err != nil {
		return err
	}

	// Kept if an entry could not be moved back, since it then holds part of the previous theme.
	defer func() {
		if !errors.Is(err, errThemeRestore) {
			_ = os.RemoveAll(stage)
		}
	}()

	zipName := filepath.Join(stage, "theme.zip")
	files := filepath.Join(stage, "files")

	if err = saveThemeArchive(r, zipName); err != nil {
		return err
	} else if err = fs.MkdirAll(files); err != nil {
		return err
	} else if err = ExtractTheme(zipName, files); err != nil {
		return err
	}

	return replaceThemeFiles(files, dir, stage)
}

// saveThemeArchive writes a theme archive read from r to a new file, returning ErrThemeArchiveTooLarge
// once it exceeds themeArchiveSizeLimit.
func saveThemeArchive(r io.Reader, zipName string) error {
	file, err := os.OpenFile(zipName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fs.ModeFile) //nolint:gosec // name in a new staging folder

	if err != nil {
		return err
	}

	written, err := io.Copy(file, io.LimitReader(r, themeArchiveSizeLimit+1))

	if closeErr := file.Close(); err == nil {
		err = closeErr
	}

	if err == nil && written > themeArchiveSizeLimit {
		err = fmt.Errorf("%w (%d MiB)", ErrThemeArchiveTooLarge, themeArchiveSizeLimit/fs.MB)
	}

	return err
}

// replaceThemeFiles moves the entries of dir other than the staging folder to stage/previous, and then the
// entries of src into dir. If a move fails, the entries moved so far are moved back.
func replaceThemeFiles(src, dir, stage string) (err error) {
	previous := filepath.Join(stage, "previous")

	if err = fs.MkdirAll(previous); err != nil {
		return err
	}

	var moved, added []string

	defer func() {
		if err == nil {
			return
		}

		for _, name := range added {
			_ = os.RemoveAll(filepath.Join(dir, name))
		}

		for _, name := range moved {
			if restoreErr := os.Rename(filepath.Join(previous, name), filepath.Join(dir, name)); restoreErr != nil {
				err = errors.Join(err, errThemeRestore, restoreErr)
			}
		}
	}()

	entries, err := os.ReadDir(dir)

	if err != nil {
		return err
	}

	for _, entry := range entries {
		if name := entry.Name(); name == filepath.Base(stage) {
			continue
		} else if err = os.Rename(filepath.Join(dir, name), filepath.Join(previous, name)); err != nil {
			return err
		} else {
			moved = append(moved, name)
		}
	}

	if entries, err = os.ReadDir(src); err != nil {
		return err
	}

	for _, entry := range entries {
		name := entry.Name()

		if err = os.Rename(filepath.Join(src, name), filepath.Join(dir, name)); err != nil {
			return err
		}

		added = append(added, name)
	}

	return nil
}

// ExtractTheme extracts a theme archive into dir with fs.Unzip, skipping hidden and system names such as
// __MACOSX. Any other entry it cannot extract, including a name containing "..", fails the call, and the
// files it extracted are removed.
func ExtractTheme(zipName, dir string) error {
	ignored := make(map[string]bool)

	files, skipped, err := fs.Unzip(zipName, dir, themeFileSizeLimit, themeTotalSizeLimit, func(name string, _ bool) bool {
		if strings.Contains(name, "..") {
			return true
		} else if strings.HasPrefix(name, "__") || themeNameHidden(name) {
			ignored[name] = true
			return false
		}

		return true
	})

	if err == nil {
		for _, name := range skipped {
			if !ignored[name] {
				err = fmt.Errorf("theme archive entry %s cannot be extracted", clean.Log(name))
				break
			}
		}
	}

	if err == nil {
		return nil
	}

	// Removed in reverse order, so directories are empty when they are reached.
	for _, name := range slices.Backward(files) {
		_ = os.Remove(name)
	}

	return err
}

// themeNameHidden reports whether any component of an archive entry name is a hidden or system name, with a
// backslash read as a separator.
func themeNameHidden(name string) bool {
	for _, part := range strings.Split(strings.ReplaceAll(name, "\\", "/"), "/") {
		if part != "" && part != "." && fs.FileNameSystem(part) {
			return true
		}
	}

	return false
}
