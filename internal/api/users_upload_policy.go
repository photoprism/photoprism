package api

import (
	"errors"
	iofs "io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/media"
)

// uploadSidecarAllowed reports whether a file belongs to the web-upload format policy.
func uploadSidecarAllowed(name string) bool {
	if fs.HasReservedComponent(name) {
		return false
	}
	switch fs.FileType(name) {
	case fs.SidecarXMP, fs.SidecarText, fs.SidecarMarkdown:
		return true
	case fs.VideoLrv:
		// Proxy videos are only indexed next to their video in originals.
		return false
	default:
		return !media.FromName(name).IsSidecar()
	}
}

// supportedEntryName reports whether every name in an archive path is portable and not hidden, separated by
// slashes or backslashes like the path it is extracted to.
func supportedEntryName(name string) bool {
	return clean.UnsupportedPath(strings.ReplaceAll(name, "\\", "/")) == ""
}

// uploadArchiveEntryAllowed checks archive paths, names and file formats before extraction.
func uploadArchiveEntryAllowed(name string, isDir bool) bool {
	return !fs.HasReservedComponent(name) && supportedEntryName(name) && (isDir || uploadSidecarAllowed(name))
}

// errUploadSymlink rejects staged files that contain a symbolic link.
var errUploadSymlink = errors.New("symbolic links are not supported in web uploads")

// pruneUploadSidecars removes disallowed paths and sidecars before a web batch is imported.
func pruneUploadSidecars(dir string) error {
	info, err := os.Lstat(dir)

	if err != nil {
		return err
	}

	if info.Mode()&os.ModeSymlink != 0 {
		return errUploadSymlink
	}

	root, err := os.OpenRoot(dir)

	if err != nil {
		return err
	}

	defer root.Close()

	return iofs.WalkDir(root.FS(), ".", func(name string, entry iofs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.Type()&os.ModeSymlink != 0 {
			return errUploadSymlink
		}

		if entry.IsDir() && fs.HasReservedComponent(name) {
			if err = root.RemoveAll(name); err != nil {
				return err
			}

			return iofs.SkipDir
		}

		if entry.IsDir() || uploadSidecarAllowed(name) {
			return nil
		}

		return root.Remove(name)
	})
}

// removeCaseDuplicates removes the staged files whose names equal the name of another file in the same folder,
// ignoring case, keeping the one that sorts first, and returns their paths relative to dir.
func removeCaseDuplicates(dir string) (removed []string) {
	_ = filepath.WalkDir(dir, func(fileName string, d iofs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}

		dups, _ := fs.CaseDuplicates(fileName)

		for _, name := range slices.Sorted(maps.Keys(dups)) {
			dupName := filepath.Join(fileName, name)

			if removeErr := os.Remove(dupName); removeErr != nil {
				log.Warnf("upload: %s", clean.Error(removeErr))
			} else {
				removed = append(removed, fs.RelName(dupName, dir))
			}
		}

		return nil
	})

	return removed
}
