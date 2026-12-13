package fs

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/photoprism/photoprism/pkg/fs/mountinfo"
)

// mountInfoBuffer is the number of bytes read per mountinfo line; escaped paths take up to 4 bytes per byte.
const mountInfoBuffer = 64 * 1024

// MountPoints returns the paths of the file systems mounted below dir, as paths below dir, also if dir is a
// link. It reads mountinfo.File and returns an error if it is missing, e.g. on other operating systems.
func MountPoints(dir string) ([]string, error) {
	if dir == "" {
		return nil, nil
	}

	f, err := os.Open(mountinfo.File)

	if err != nil {
		return nil, err
	}

	defer f.Close()

	dir = filepath.Clean(dir)
	realDir := dir

	if resolved, evalErr := filepath.EvalSymlinks(dir); evalErr == nil {
		realDir = resolved
	}

	return mountPointsFrom(f, dir, realDir)
}

// mountPointsFrom returns the mount points in a mountinfo table that are below realDir, mapped to dir, in the
// order listed and without duplicates. Only the leading part of a line longer than the read buffer is parsed.
func mountPointsFrom(r io.Reader, dir, realDir string) (result []string, err error) {
	br := bufio.NewReaderSize(r, mountInfoBuffer)

	for {
		line, more, readErr := br.ReadLine()

		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return result, nil
			}

			return result, readErr
		}

		m, complete := mountinfo.ParseLine(string(line))

		// Discard the rest of a long line.
		for more && readErr == nil {
			_, more, readErr = br.ReadLine()
		}

		if complete {
			mountPoint := filepath.Clean(m.MountPoint)

			if mountPoint != realDir && InDir(mountPoint, realDir) {
				if p := filepath.Join(dir, RelName(mountPoint, realDir)); !slices.Contains(result, p) {
					result = append(result, p)
				}
			}
		}

		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return result, readErr
		}
	}
}
