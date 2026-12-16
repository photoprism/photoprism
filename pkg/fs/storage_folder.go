package fs

import (
	"path/filepath"
	"strings"
	"sync"
)

// storageFoldersLimit bounds the total length of the names a StorageFolders memo keeps.
const storageFoldersLimit = 2 << 20

// IsStorageFolder reports whether dir holds a .ppstorage file, which marks a storage folder.
func IsStorageFolder(dir string) bool {
	return FileExists(filepath.Join(dir, PPStorageFilename))
}

// InStorageFolder reports whether a folder on the way from root to the relative path rel, rel included and
// root not, is named .photoprism or holds a .ppstorage file. Walks skip such folders, so callers that start
// below root use this to treat them as not there; rel must not lead above root.
func InStorageFolder(root, rel string) bool {
	return (*StorageFolders)(nil).In(root, rel)
}

// StorageFolders remembers which folders are storage folders, so that the checks of one request stat each
// folder once. A nil pointer checks without remembering; the zero value is ready for concurrent use.
type StorageFolders struct {
	mu    sync.Mutex
	dirs  map[string]bool
	files map[string]struct{}
	size  int
}

// fits reports whether a name of the specified length can be kept, and counts it if so; the caller holds mu.
func (s *StorageFolders) fits(n int) bool {
	if s.size+n > storageFoldersLimit {
		return false
	}

	s.size += n

	return true
}

// File records that name is a regular file, e.g. one listed in its folder, so that checking a path that
// ends in it needs no stat.
func (s *StorageFolders) File(name string) {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.files == nil {
		s.files = make(map[string]struct{})
	}

	if _, found := s.files[name]; !found && s.fits(len(name)) {
		s.files[name] = struct{}{}
	}
}

// isFile reports whether name was recorded as a regular file.
func (s *StorageFolders) isFile(name string) bool {
	if s == nil {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	_, found := s.files[name]

	return found
}

// Holds reports whether dir holds a .ppstorage file, reusing an earlier result for the same folder.
func (s *StorageFolders) Holds(dir string) bool {
	if s == nil {
		return IsStorageFolder(dir)
	}

	s.mu.Lock()
	result, found := s.dirs[dir]
	s.mu.Unlock()

	if found {
		return result
	}

	result = IsStorageFolder(dir)

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.dirs == nil {
		s.dirs = make(map[string]bool)
	}

	if _, found := s.dirs[dir]; !found && s.fits(len(dir)) {
		s.dirs[dir] = result
	}

	return result
}

// In reports like InStorageFolder whether rel lies in a storage folder below root.
func (s *StorageFolders) In(root, rel string) bool {
	rel = filepath.Clean(filepath.FromSlash(rel))

	if rel == "." || rel == string(filepath.Separator) {
		return false
	}

	dir := root

	for _, name := range strings.Split(strings.Trim(rel, string(filepath.Separator)), string(filepath.Separator)) {
		if name == "" || name == "." {
			continue
		}

		dir = filepath.Join(dir, name)

		switch {
		case strings.EqualFold(name, PPHiddenPathname):
			return true
		case s.isFile(dir):
			continue
		case s.Holds(dir):
			return true
		}
	}

	return false
}
