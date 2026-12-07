//go:build linux

package duf

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/photoprism/photoprism/pkg/fs/mountinfo"
)

// Stat returns the mountpoint's stat information.
func (m *Mount) Stat() unix.Statfs_t {
	return m.Metadata.(unix.Statfs_t)
}

// mounts returns the mounts in the mount table of the process, with a warning for each line it skips.
func mounts() ([]Mount, []string, error) {
	lines, err := readLines(mountinfo.File)
	if err != nil {
		return nil, nil, err
	}

	ret, warnings := mountsFromLines(lines)

	return ret, warnings, nil
}

// mountsFromLines returns the mounts of the given mountinfo lines, with a warning for each line it skips.
func mountsFromLines(lines []string) ([]Mount, []string) {
	var warnings []string

	ret := make([]Mount, 0, len(lines))
	for _, line := range lines {
		// Ignore comments and empty lines.
		if strings.TrimSpace(line) == "" || line[0] == '#' {
			continue
		}

		m, ok := parseMountInfoLine(line)

		if !ok {
			warnings = append(warnings, fmt.Sprintf("found invalid mountinfo line: %s", line))
			continue
		}

		mountPoint := m.MountPoint
		mountOpts := m.Options
		fstype := m.FSType
		device := m.Source

		var stat unix.Statfs_t
		err := unix.Statfs(mountPoint, &stat)
		if err != nil {
			if err != os.ErrPermission {
				warnings = append(warnings, fmt.Sprintf("%s: %s", mountPoint, err))
				continue
			}

			stat = unix.Statfs_t{}
		}

		d := Mount{
			Device:     device,
			Mountpoint: mountPoint,
			Fstype:     fstype,
			Type:       fsTypeMap[int64(stat.Type)], //nolint:unconvert
			Opts:       mountOpts,
			Metadata:   stat,
			Total:      (uint64(stat.Blocks) * uint64(stat.Bsize)),                      //nolint:unconvert,gosec // stat values are kernel-provided
			Free:       (uint64(stat.Bavail) * uint64(stat.Bsize)),                      //nolint:unconvert,gosec
			Used:       (uint64(stat.Blocks) - uint64(stat.Bfree)) * uint64(stat.Bsize), //nolint:unconvert,gosec
			Inodes:     stat.Files,
			InodesFree: stat.Ffree,
			InodesUsed: stat.Files - stat.Ffree,
			Blocks:     uint64(stat.Blocks), //nolint:unconvert
			BlockSize:  uint64(stat.Bsize),  //nolint:gosec // kernel-provided value fits uint64
		}
		d.DeviceType = deviceType(d)

		// resolve /dev/mapper/* device names
		if strings.HasPrefix(d.Device, "/dev/mapper/") {
			re := regexp.MustCompile(`^\/dev\/mapper\/(.*)-(.*)`)
			match := re.FindAllStringSubmatch(d.Device, -1)
			if len(match) > 0 && len(match[0]) == 3 {
				d.Device = filepath.Join("/dev", match[0][1], match[0][2])
			}
		}

		ret = append(ret, d)
	}

	return ret, warnings
}

// parseMountInfoLine returns the fields of a mountinfo line, and false unless it has a complete mount point,
// a file system type, and a source or super options. Paths may contain unescaped whitespace other than
// space, tab and newline, which is why mountinfo.ParseLine splits a line on single spaces only.
func parseMountInfoLine(line string) (mountinfo.Mount, bool) {
	m, ok := mountinfo.ParseLine(line)

	if !ok || m.FSType == "" || m.Source == "" && m.SuperOptions == "" {
		return m, false
	}

	return m, true
}
