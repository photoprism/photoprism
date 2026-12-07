package env

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// cgroupUnlimited is the value from which a cgroup v1 limit counts as unset; the kernel reports
	// an unset limit as the largest page-aligned 63-bit number.
	cgroupUnlimited = uint64(1) << 62
	// cgroupValueMaxBytes bounds the read of a single value file.
	cgroupValueMaxBytes = 64
	// cgroupInfoMaxBytes bounds the read of /proc/self/cgroup and /proc/self/mountinfo.
	cgroupInfoMaxBytes = 1 << 20
	// cgroupStatMaxBytes bounds the read of a memory.stat file.
	cgroupStatMaxBytes = 64 << 10
)

// cgroupFiles names the limit, usage and statistics files of one cgroup version, and the statistic
// that counts reclaimable page cache.
type cgroupFiles struct {
	version  int
	limit    string
	usage    string
	stat     string
	inactive string
}

var (
	cgroupV2Files = cgroupFiles{version: 2, limit: "memory.max", usage: "memory.current", stat: "memory.stat", inactive: "inactive_file"}
	cgroupV1Files = cgroupFiles{version: 1, limit: "memory.limit_in_bytes", usage: "memory.usage_in_bytes", stat: "memory.stat", inactive: "total_inactive_file"}
)

// readCgroupMemory reads the memory limit of the process's control group below the given root directory.
//
// It resolves the cgroup v2 and v1 memory directories from /proc/self/cgroup and /proc/self/mountinfo, and
// walks up to the mount point, since a parent limit applies as well; the lowest limit found wins.
func readCgroupMemory(root string) cgroupMemory {
	cgroups, cgErr := readFileLimited(filepath.Join(root, "proc", "self", "cgroup"), cgroupInfoMaxBytes)
	mounts, mntErr := readFileLimited(filepath.Join(root, "proc", "self", "mountinfo"), cgroupInfoMaxBytes)

	var v2Dir, v2Mount, v1Dir, v1Mount string
	var v2OK, v1OK bool

	if cgErr == nil && mntErr == nil {
		v2Dir, v2Mount, v2OK = resolveCgroupDir(cgroups, mounts, 2)
		v1Dir, v1Mount, v1OK = resolveCgroupDir(cgroups, mounts, 1)
	}

	// Fall back to the paths a private cgroup namespace exposes when the process information is unavailable.
	if cgErr != nil || mntErr != nil {
		v2Dir, v2Mount, v2OK = "/sys/fs/cgroup", "/sys/fs/cgroup", true
		v1Dir, v1Mount, v1OK = "/sys/fs/cgroup/memory", "/sys/fs/cgroup/memory", true
	}

	var result cgroupMemory

	if v2OK {
		result = lowerCgroupMemory(result, walkCgroupMemory(root, v2Dir, v2Mount, cgroupV2Files))
	}

	if v1OK {
		result = lowerCgroupMemory(result, walkCgroupMemory(root, v1Dir, v1Mount, cgroupV1Files))
	}

	return result
}

// lowerCgroupMemory returns whichever of two results has the lower limit, ignoring results without one.
func lowerCgroupMemory(a, b cgroupMemory) cgroupMemory {
	switch {
	case b.Limit == 0:
		return a
	case a.Limit == 0, b.Limit < a.Limit:
		return b
	default:
		return a
	}
}

// walkCgroupMemory reads the limit and usage files from dir up to the mount point and returns the lowest limit
// with the smallest headroom below any limit found on the way.
func walkCgroupMemory(root, dir, mount string, files cgroupFiles) (result cgroupMemory) {
	result.Version = files.version

	for d := dir; ; d = path.Dir(d) {
		hostDir := filepath.Join(root, filepath.FromSlash(d))

		if limit, ok := readCgroupValue(filepath.Join(hostDir, files.limit)); ok && limit > 0 && limit < cgroupUnlimited {
			if result.Limit == 0 || limit < result.Limit {
				result.Limit = limit
			}

			if usage, ok := readCgroupValue(filepath.Join(hostDir, files.usage)); ok {
				// Inactive page cache is reclaimed before the limit is enforced, so it counts as free.
				if inactive, found := readCgroupStat(filepath.Join(hostDir, files.stat), files.inactive); found && inactive <= usage {
					usage -= inactive
				}

				headroom := uint64(0)
				if usage < limit {
					headroom = limit - usage
				}

				if !result.HeadroomKnown || headroom < result.Headroom {
					result.Headroom = headroom
					result.HeadroomKnown = true
				}
			}
		}

		if d == mount || d == "/" || d == "." {
			break
		}
	}

	if result.Limit == 0 {
		return cgroupMemory{}
	}

	return result
}

// readCgroupValue reads a numeric cgroup value; "max", an empty, oversized or malformed value, and read errors return false.
func readCgroupValue(fileName string) (uint64, bool) {
	data, err := readFileLimited(fileName, cgroupValueMaxBytes+1)

	if err != nil || len(data) > cgroupValueMaxBytes {
		return 0, false
	}

	return parseCgroupValue(string(data))
}

// readCgroupStat returns the named value from a memory.stat file, and false if it is missing or malformed.
func readCgroupStat(fileName, key string) (uint64, bool) {
	data, err := readFileLimited(fileName, cgroupStatMaxBytes)

	if err != nil {
		return 0, false
	}

	for line := range strings.SplitSeq(string(data), "\n") {
		if name, value, found := strings.Cut(line, " "); found && name == key {
			return parseCgroupValue(value)
		}
	}

	return 0, false
}

// parseCgroupValue parses a numeric cgroup value; "max" and malformed values return false.
func parseCgroupValue(s string) (uint64, bool) {
	s = strings.TrimSpace(s)

	if s == "" || s == "max" {
		return 0, false
	}

	v, err := strconv.ParseUint(s, 10, 64)

	if err != nil {
		return 0, false
	}

	return v, true
}

// resolveCgroupDir returns the memory cgroup directory of the process and the mount point it lies under.
//
// The cgroup path from /proc/self/cgroup is made relative to the root of the matching mount from
// /proc/self/mountinfo; a path outside that root cannot be resolved and returns false.
func resolveCgroupDir(cgroups, mounts []byte, version int) (dir, mount string, ok bool) {
	cgPath, found := cgroupPath(cgroups, version)

	if !found {
		return "", "", false
	}

	scanner := bufio.NewScanner(bytes.NewReader(mounts))
	scanner.Buffer(make([]byte, 0, 4096), cgroupInfoMaxBytes)

	for scanner.Scan() {
		mountRoot, mountPoint, fsType, superOpts, valid := parseMountInfo(scanner.Text())

		if !valid {
			continue
		}

		switch version {
		case 2:
			if fsType != "cgroup2" {
				continue
			}
		case 1:
			if fsType != "cgroup" || !hasOption(superOpts, "memory") {
				continue
			}
		}

		rel, inside := relCgroupPath(mountRoot, cgPath)

		if !inside {
			continue
		}

		return path.Join(mountPoint, rel), mountPoint, true
	}

	return "", "", false
}

// cgroupPath returns the cgroup path of the process for the cgroup v2 hierarchy or the v1 memory controller.
//
// A path with ".." elements lies outside the reader's cgroup namespace and cannot be resolved, so it is skipped.
func cgroupPath(cgroups []byte, version int) (string, bool) {
	for line := range strings.SplitSeq(string(cgroups), "\n") {
		fields := strings.SplitN(line, ":", 3)

		if len(fields) != 3 || !strings.HasPrefix(fields[2], "/") || hasDotDot(fields[2]) {
			continue
		}

		switch version {
		case 2:
			if fields[0] == "0" && fields[1] == "" {
				return path.Clean(fields[2]), true
			}
		case 1:
			if hasOption(fields[1], "memory") {
				return path.Clean(fields[2]), true
			}
		}
	}

	return "", false
}

// relCgroupPath returns the cgroup path relative to the root of a mount, and false if it lies outside it.
//
// A mount root with ".." elements was created in an ancestor cgroup namespace and cannot be resolved from this one.
func relCgroupPath(mountRoot, cgPath string) (string, bool) {
	if hasDotDot(mountRoot) {
		return "", false
	}

	mountRoot = path.Clean(mountRoot)

	switch {
	case mountRoot == "/":
		return cgPath, true
	case cgPath == mountRoot:
		return "/", true
	case strings.HasPrefix(cgPath, mountRoot+"/"):
		return cgPath[len(mountRoot):], true
	default:
		return "", false
	}
}

// hasDotDot reports whether a slash-separated path has a ".." element.
func hasDotDot(p string) bool {
	for elem := range strings.SplitSeq(p, "/") {
		if elem == ".." {
			return true
		}
	}

	return false
}

// parseMountInfo returns the root, mount point, filesystem type and super options of a mountinfo line.
func parseMountInfo(line string) (root, mountPoint, fsType, superOpts string, ok bool) {
	pre, post, found := strings.Cut(line, " - ")

	if !found {
		return "", "", "", "", false
	}

	preFields := strings.Fields(pre)
	postFields := strings.Fields(post)

	if len(preFields) < 5 || len(postFields) < 1 {
		return "", "", "", "", false
	}

	root = unescapeMountInfo(preFields[3])
	mountPoint = unescapeMountInfo(preFields[4])

	if !strings.HasPrefix(root, "/") || !strings.HasPrefix(mountPoint, "/") {
		return "", "", "", "", false
	}

	fsType = postFields[0]

	if len(postFields) >= 3 {
		superOpts = postFields[2]
	}

	return root, path.Clean(mountPoint), fsType, superOpts, true
}

// unescapeMountInfo decodes the octal escapes the kernel writes for spaces, tabs, newlines and backslashes.
func unescapeMountInfo(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}

	var b strings.Builder

	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}

		b.WriteByte(s[i])
	}

	return b.String()
}

// hasOption reports whether a comma-separated option list contains the given option.
func hasOption(list, option string) bool {
	for o := range strings.SplitSeq(list, ",") {
		if o == option {
			return true
		}
	}

	return false
}

// readFileLimited reads at most maxBytes of a file.
func readFileLimited(fileName string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(fileName) //nolint:gosec // paths derived from kernel-reported cgroup data

	if err != nil {
		return nil, err
	}

	defer f.Close()

	return io.ReadAll(io.LimitReader(f, maxBytes))
}
