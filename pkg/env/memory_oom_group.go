package env

import (
	"path"
	"path/filepath"
	"sync"

	"github.com/photoprism/photoprism/pkg/fs/mountinfo"
)

var (
	oomGroupOnce   sync.Once
	oomGroup       bool
	oomGroupKnown  bool
	oomGroupReader = cgroupOOMGroup
)

// MemoryOOMGroup reports whether the kernel ends all processes of the process's control group together when
// one of them runs out of memory (cgroup v2 memory.oom.group), and whether that could be read; it reads it once.
func MemoryOOMGroup() (group, known bool) {
	oomGroupOnce.Do(func() {
		oomGroup, oomGroupKnown = oomGroupReader()
	})

	return oomGroup, oomGroupKnown
}

// readCgroupOOMGroup reads memory.oom.group of the process's cgroup v2 directory below the given root directory
// and of its parents up to the mount point, since a parent that sets it ends the processes of its children as well
// when it runs out of memory itself.
func readCgroupOOMGroup(root string) (group, known bool) {
	cgroups, cgErr := readFileLimited(filepath.Join(root, "proc", "self", "cgroup"), cgroupInfoMaxBytes)
	mounts, mntErr := readFileLimited(filepath.Join(root, mountinfo.File), cgroupInfoMaxBytes)

	// Fall back to the path a private cgroup namespace exposes when the process information is unavailable.
	dir, mount, ok := "/sys/fs/cgroup", "/sys/fs/cgroup", true

	if cgErr == nil && mntErr == nil {
		dir, mount, ok = resolveCgroupDir(cgroups, mounts, 2)
	}

	if !ok {
		return false, false
	}

	for d := dir; ; d = path.Dir(d) {
		if value, found := readCgroupValue(filepath.Join(root, filepath.FromSlash(d), "memory.oom.group")); found {
			if value == 1 {
				return true, true
			}

			known = true
		}

		if d == mount || d == "/" || d == "." {
			break
		}
	}

	return false, known
}
