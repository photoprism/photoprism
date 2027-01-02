package workers

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/service/webdav"
	"github.com/photoprism/photoprism/pkg/fs"
)

// syncLoopNotice is the account error reported when the sync folder is the local originals folder, so syncing
// would write files back into the folder they are read from.
const syncLoopNotice = "sync folder is the same as the originals folder"

// syncLoopFile reports whether info describes a local file with the specified remote size and modification time.
// WebDAV reports modification times to the second, so sub-second precision is ignored; a missing remote
// modification time never matches.
func syncLoopFile(info os.FileInfo, size int64, modTime time.Time) bool {
	return info != nil && !info.IsDir() && !modTime.IsZero() && info.Size() == size && info.ModTime().Unix() == modTime.Unix()
}

// syncLoopOriginalsPath returns the local path of a remote path below originals, if it stays inside originals.
func syncLoopOriginalsPath(originals, remoteName string) (string, bool) {
	if originals == "" {
		return "", false
	}

	rel := strings.Trim(strings.ReplaceAll(remoteName, "\\", "/"), "/")

	if rel == "" {
		return "", false
	}

	localName, err := fs.SafeJoin(originals, filepath.FromSlash(rel))

	if err != nil {
		return "", false
	}

	return localName, true
}

// syncOriginalsMatch reports whether originals holds the remote file with the specified size and modification
// time at its remote path or at a path with leading folders removed. The suffix covers a remote endpoint whose
// root contains the originals folder, e.g. when the sync path names the originals folder below the endpoint.
func syncOriginalsMatch(originals, remoteName string, size int64, modTime time.Time) (string, bool) {
	if originals == "" || modTime.IsZero() {
		return "", false
	}

	rel := strings.Trim(strings.ReplaceAll(remoteName, "\\", "/"), "/")

	for rel != "" {
		if localName, ok := syncLoopOriginalsPath(originals, rel); ok {
			if info, err := os.Stat(localName); err == nil && syncLoopFile(info, size, modTime) {
				return localName, true
			}
		}

		i := strings.IndexByte(rel, '/')

		if i < 0 {
			break
		}

		rel = rel[i+1:]
	}

	return "", false
}

// syncOriginalsFolder reports whether every remote file exists in originals with the same size and modification
// time, which means the remote folder is the originals folder. The first matching local path is returned.
func syncOriginalsFolder(originals string, files fs.FileInfos) (string, bool) {
	if originals == "" {
		return "", false
	}

	first, matched := "", 0

	for _, file := range files {
		if file.Dir || file.Abs == "" {
			continue
		}

		localName, ok := syncOriginalsMatch(originals, file.Abs, file.Size, file.Date)

		if !ok {
			return "", false
		}

		if first == "" {
			first = localName
		}

		matched++
	}

	return first, matched > 0
}

// syncParentPrefixes returns the remote folders above the sync path, from the nearest to the endpoint root, which
// is represented by an empty string.
func syncParentPrefixes(syncPath string) (result []string) {
	dir := path.Clean("/" + strings.ReplaceAll(syncPath, "\\", "/"))

	for dir != "/" && dir != "." {
		dir = path.Dir(dir)

		if dir == "/" {
			result = append(result, "")
			break
		}

		result = append(result, dir)
	}

	return result
}

// syncParentLoop reports whether a folder above the remote sync path holds the local originals folder. The first
// eligible local file is compared with the remote file at the same relative path below each parent folder, so an
// upload to the sync path would create files inside originals.
func syncParentLoop(client *webdav.Client, originals, syncPath string, files entity.Files) (string, bool) {
	prefixes := syncParentPrefixes(syncPath)

	if len(prefixes) == 0 || originals == "" {
		return "", false
	}

	for _, file := range files {
		if file.FileRoot != entity.RootOriginals || file.FileName == "" || webdav.SkipSyncPath(file.FileName) {
			continue
		}

		localName := filepath.Join(originals, filepath.FromSlash(file.FileName))
		info, err := os.Stat(localName)

		if err != nil || info.IsDir() {
			continue
		}

		for _, prefix := range prefixes {
			remoteName := path.Join("/", prefix, file.FileName)

			if remote, err := client.Stat(remoteName); err == nil && syncLoopFile(info, remote.Size, remote.Date) {
				return remoteName, true
			}
		}

		return "", false
	}

	return "", false
}
