package env

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testMountInfoV2 = "30 25 0:26 / /sys/fs/cgroup rw,nosuid,nodev,noexec,relatime shared:4 - cgroup2 cgroup2 rw,nsdelegate\n"
	testMountInfoV1 = "31 25 0:27 / /sys/fs/cgroup/memory rw,nosuid,nodev,noexec,relatime shared:5 - cgroup cgroup rw,memory\n" +
		"32 25 0:28 / /sys/fs/cgroup/cpu,cpuacct rw,nosuid shared:6 - cgroup cgroup rw,cpu,cpuacct\n"
)

// Fixture modes; pkg/fs cannot be imported here, since it depends on this package.
const (
	testModeDir  = 0o750
	testModeFile = 0o600
)

// writeCgroupFixture creates the named files below a temporary root directory and returns the root.
func writeCgroupFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()

	for name, content := range files {
		fileName := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(fileName), testModeDir))
		require.NoError(t, os.WriteFile(fileName, []byte(content), testModeFile))
	}

	return root
}

func TestReadCgroupMemory(t *testing.T) {
	t.Run("V2Limit", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":             "0::/\n",
			"proc/self/mountinfo":          testMountInfoV2,
			"sys/fs/cgroup/memory.max":     "943718400\n",
			"sys/fs/cgroup/memory.current": "104857600\n",
		})
		assert.Equal(t, cgroupMemory{Limit: 943718400, Headroom: 838860800, HeadroomKnown: true, Version: 2}, readCgroupMemory(root))
	})
	t.Run("V2Max", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":             "0::/\n",
			"proc/self/mountinfo":          testMountInfoV2,
			"sys/fs/cgroup/memory.max":     "max\n",
			"sys/fs/cgroup/memory.current": "104857600\n",
		})
		assert.Equal(t, cgroupMemory{}, readCgroupMemory(root))
	})
	t.Run("V2Missing", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":    "0::/\n",
			"proc/self/mountinfo": testMountInfoV2,
		})
		assert.Equal(t, cgroupMemory{}, readCgroupMemory(root))
	})
	t.Run("V2Garbage", func(t *testing.T) {
		for _, value := range []string{"", "\n", "abc", "0", "-5", "1.5G", "943718400 extra", "99999999999999999999999"} {
			root := writeCgroupFixture(t, map[string]string{
				"proc/self/cgroup":         "0::/\n",
				"proc/self/mountinfo":      testMountInfoV2,
				"sys/fs/cgroup/memory.max": value,
			})
			assert.Equal(t, cgroupMemory{}, readCgroupMemory(root), "value %q", value)
		}
	})
	t.Run("V2Unreadable", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":    "0::/\n",
			"proc/self/mountinfo": testMountInfoV2,
		})
		// A directory in place of the file cannot be read as a value.
		require.NoError(t, os.MkdirAll(filepath.Join(root, "sys/fs/cgroup/memory.max"), testModeDir))
		assert.Equal(t, cgroupMemory{}, readCgroupMemory(root))
	})
	t.Run("V2UsageUnreadable", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":         "0::/\n",
			"proc/self/mountinfo":      testMountInfoV2,
			"sys/fs/cgroup/memory.max": "943718400",
		})
		assert.Equal(t, cgroupMemory{Limit: 943718400, Version: 2}, readCgroupMemory(root))
	})
	t.Run("V2UsageAboveLimit", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":             "0::/\n",
			"proc/self/mountinfo":          testMountInfoV2,
			"sys/fs/cgroup/memory.max":     "943718400",
			"sys/fs/cgroup/memory.current": "943718401",
		})
		assert.Equal(t, cgroupMemory{Limit: 943718400, Headroom: 0, HeadroomKnown: true, Version: 2}, readCgroupMemory(root))
	})
	t.Run("V2ParentLimit", func(t *testing.T) {
		// A service in a slice: the lower limit of the slice applies, the root cgroup has no limit files.
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":    "0::/system.slice/photoprism.service\n",
			"proc/self/mountinfo": testMountInfoV2,
			"sys/fs/cgroup/system.slice/photoprism.service/memory.max":     "4294967296",
			"sys/fs/cgroup/system.slice/photoprism.service/memory.current": "1073741824",
			"sys/fs/cgroup/system.slice/memory.max":                        "2147483648",
			"sys/fs/cgroup/system.slice/memory.current":                    "1610612736",
		})
		assert.Equal(t, cgroupMemory{Limit: 2147483648, Headroom: 536870912, HeadroomKnown: true, Version: 2}, readCgroupMemory(root))
	})
	t.Run("V2NestedMountRoot", func(t *testing.T) {
		// The mount exposes a subtree, so the cgroup path is resolved relative to its root.
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":                  "0::/kubepods/pod1/ctr\n",
			"proc/self/mountinfo":               "30 25 0:26 /kubepods/pod1 /sys/fs/cgroup rw - cgroup2 cgroup2 rw\n",
			"sys/fs/cgroup/ctr/memory.max":      "536870912",
			"sys/fs/cgroup/kubepods/memory.max": "1",
			"sys/fs/cgroup/memory.max":          "1073741824",
		})
		assert.Equal(t, uint64(536870912), readCgroupMemory(root).Limit)
	})
	t.Run("V2PathOutsideMountRoot", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":         "0::/other\n",
			"proc/self/mountinfo":      "30 25 0:26 /kubepods/pod1 /sys/fs/cgroup rw - cgroup2 cgroup2 rw\n",
			"sys/fs/cgroup/memory.max": "536870912",
		})
		assert.Equal(t, cgroupMemory{}, readCgroupMemory(root))
	})
	t.Run("V2OutsideNamespace", func(t *testing.T) {
		// A process in another cgroup than the namespace root sees its path as "/..", and the root's limit does not bind it.
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":         "0::/../../init.scope\n",
			"proc/self/mountinfo":      testMountInfoV2,
			"sys/fs/cgroup/memory.max": "536870912",
		})
		assert.Equal(t, cgroupMemory{}, readCgroupMemory(root))
	})
	t.Run("V2MountRootOutsideNamespace", func(t *testing.T) {
		// A mount created in an ancestor namespace cannot resolve this namespace's paths.
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":                 "0::/payload\n",
			"proc/self/mountinfo":              "30 25 0:26 /../.. /sys/fs/cgroup rw - cgroup2 cgroup2 rw\n",
			"sys/fs/cgroup/payload/memory.max": "104857600",
		})
		assert.Equal(t, cgroupMemory{}, readCgroupMemory(root))
	})
	t.Run("V2InactiveFileIsFree", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":             "0::/\n",
			"proc/self/mountinfo":          testMountInfoV2,
			"sys/fs/cgroup/memory.max":     "6000000000",
			"sys/fs/cgroup/memory.current": "5530000000",
			"sys/fs/cgroup/memory.stat":    "anon 1000000000\nfile 4350000000\nactive_file 400000000\ninactive_file 3950000000\n",
		})
		assert.Equal(t, cgroupMemory{Limit: 6000000000, Headroom: 4420000000, HeadroomKnown: true, Version: 2}, readCgroupMemory(root))
	})
	t.Run("V2InactiveFileAboveUsage", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":             "0::/\n",
			"proc/self/mountinfo":          testMountInfoV2,
			"sys/fs/cgroup/memory.max":     "1000",
			"sys/fs/cgroup/memory.current": "600",
			"sys/fs/cgroup/memory.stat":    "inactive_file 700\n",
		})
		assert.Equal(t, cgroupMemory{Limit: 1000, Headroom: 400, HeadroomKnown: true, Version: 2}, readCgroupMemory(root))
	})
	t.Run("V2ZeroChildLimit", func(t *testing.T) {
		// A zero limit is ignored rather than read as no memory; the parent's limit and headroom apply.
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":                   "0::/child\n",
			"proc/self/mountinfo":                testMountInfoV2,
			"sys/fs/cgroup/child/memory.max":     "0",
			"sys/fs/cgroup/child/memory.current": "1",
			"sys/fs/cgroup/memory.max":           "1073741824",
			"sys/fs/cgroup/memory.current":       "73741824",
		})
		assert.Equal(t, cgroupMemory{Limit: 1073741824, Headroom: 1000000000, HeadroomKnown: true, Version: 2}, readCgroupMemory(root))
	})
	t.Run("V2StopsAtMountPoint", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":         "0::/\n",
			"proc/self/mountinfo":      testMountInfoV2,
			"sys/fs/cgroup/memory.max": "max",
			"sys/fs/memory.max":        "536870912",
			"sys/memory.max":           "536870912",
			"memory.max":               "536870912",
		})
		assert.Equal(t, cgroupMemory{}, readCgroupMemory(root))
	})
	t.Run("V2OversizedValue", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":         "0::/\n",
			"proc/self/mountinfo":      testMountInfoV2,
			"sys/fs/cgroup/memory.max": strings.Repeat("0", cgroupValueMaxBytes) + "536870912",
		})
		assert.Equal(t, cgroupMemory{}, readCgroupMemory(root))
	})
	t.Run("UnicodeSpaceMountPoint", func(t *testing.T) {
		// The kernel escapes only space, tab, newline and backslash, so other whitespace is part of the mount point.
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":                "0::/\n",
			"proc/self/mountinfo":             "30 25 0:26 / /sys/fs/cgroup\u3000x rw - cgroup2 cgroup2 rw\n",
			"sys/fs/cgroup\u3000x/memory.max": "536870912",
		})
		assert.Equal(t, uint64(536870912), readCgroupMemory(root).Limit)
	})
	t.Run("EscapedMountPoint", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":           "0::/\n",
			"proc/self/mountinfo":        "30 25 0:26 / /sys/fs/cgroup\\040x rw - cgroup2 cgroup2 rw\n",
			"sys/fs/cgroup x/memory.max": "536870912",
		})
		assert.Equal(t, uint64(536870912), readCgroupMemory(root).Limit)
	})
	t.Run("V1Limit", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":                           "5:cpu,cpuacct:/docker/abc\n4:memory:/docker/abc\n0::/docker/abc\n",
			"proc/self/mountinfo":                        "31 25 0:27 /docker/abc /sys/fs/cgroup/memory rw - cgroup cgroup rw,memory\n",
			"sys/fs/cgroup/memory/memory.limit_in_bytes": "536870912\n",
			"sys/fs/cgroup/memory/memory.usage_in_bytes": "268435456\n",
		})
		assert.Equal(t, cgroupMemory{Limit: 536870912, Headroom: 268435456, HeadroomKnown: true, Version: 1}, readCgroupMemory(root))
	})
	t.Run("V1MemoryMountNotFirst", func(t *testing.T) {
		// Other controllers are usually mounted before memory and must not be taken for it.
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup": "5:cpu,cpuacct:/\n4:memory:/\n",
			"proc/self/mountinfo": "32 25 0:28 / /sys/fs/cgroup/cpu,cpuacct rw - cgroup cgroup rw,cpu,cpuacct\n" +
				"31 25 0:27 / /sys/fs/cgroup/memory rw - cgroup cgroup rw,memory\n",
			"sys/fs/cgroup/memory/memory.limit_in_bytes": "536870912",
		})
		assert.Equal(t, cgroupMemory{Limit: 536870912, Version: 1}, readCgroupMemory(root))
	})
	t.Run("V1InactiveFileIsFree", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":                           "4:memory:/\n",
			"proc/self/mountinfo":                        testMountInfoV1,
			"sys/fs/cgroup/memory/memory.limit_in_bytes": "1000",
			"sys/fs/cgroup/memory/memory.usage_in_bytes": "900",
			"sys/fs/cgroup/memory/memory.stat":           "inactive_file 50\ntotal_inactive_file 500\n",
		})
		assert.Equal(t, cgroupMemory{Limit: 1000, Headroom: 600, HeadroomKnown: true, Version: 1}, readCgroupMemory(root))
	})
	t.Run("V1Unlimited", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":                           "4:memory:/\n",
			"proc/self/mountinfo":                        testMountInfoV1,
			"sys/fs/cgroup/memory/memory.limit_in_bytes": "9223372036854771712\n",
			"sys/fs/cgroup/memory/memory.usage_in_bytes": "268435456\n",
		})
		assert.Equal(t, cgroupMemory{}, readCgroupMemory(root))
	})
	t.Run("V1Garbage", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":                           "4:memory:/\n",
			"proc/self/mountinfo":                        testMountInfoV1,
			"sys/fs/cgroup/memory/memory.limit_in_bytes": "garbage",
		})
		assert.Equal(t, cgroupMemory{}, readCgroupMemory(root))
	})
	t.Run("HybridUsesV1Limit", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":                           "4:memory:/\n0::/\n",
			"proc/self/mountinfo":                        testMountInfoV1 + "33 25 0:29 / /sys/fs/cgroup/unified rw - cgroup2 cgroup2 rw\n",
			"sys/fs/cgroup/memory/memory.limit_in_bytes": "536870912",
		})
		assert.Equal(t, cgroupMemory{Limit: 536870912, Version: 1}, readCgroupMemory(root))
	})
	t.Run("LowerOfBothVersions", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":                           "4:memory:/\n0::/\n",
			"proc/self/mountinfo":                        testMountInfoV1 + "33 25 0:29 / /sys/fs/cgroup/unified rw - cgroup2 cgroup2 rw\n",
			"sys/fs/cgroup/memory/memory.limit_in_bytes": "536870912",
			"sys/fs/cgroup/unified/memory.max":           "268435456",
		})
		assert.Equal(t, cgroupMemory{Limit: 268435456, Version: 2}, readCgroupMemory(root))
	})
	t.Run("FallbackWithoutProcFiles", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"sys/fs/cgroup/memory.max":     "1073741824",
			"sys/fs/cgroup/memory.current": "73741824",
		})
		assert.Equal(t, cgroupMemory{Limit: 1073741824, Headroom: 1000000000, HeadroomKnown: true, Version: 2}, readCgroupMemory(root))
	})
	t.Run("NoCgroupMount", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":         "0::/\n",
			"proc/self/mountinfo":      "22 1 8:1 / / rw - ext4 /dev/sda1 rw\n",
			"sys/fs/cgroup/memory.max": "1073741824",
		})
		assert.Equal(t, cgroupMemory{}, readCgroupMemory(root))
	})
	t.Run("NothingReadable", func(t *testing.T) {
		assert.Equal(t, cgroupMemory{}, readCgroupMemory(t.TempDir()))
		assert.Equal(t, cgroupMemory{}, readCgroupMemory(filepath.Join(t.TempDir(), "missing")))
	})
	t.Run("MalformedProcFiles", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":         "garbage\n0:\n::\n0::relative\n",
			"proc/self/mountinfo":      "garbage\n - \n1 2 3 rel /x - cgroup2\n",
			"sys/fs/cgroup/memory.max": "1073741824",
		})
		assert.Equal(t, cgroupMemory{}, readCgroupMemory(root))
	})
}

func TestWalkCgroupMemory(t *testing.T) {
	root := writeCgroupFixture(t, map[string]string{
		"mnt/a/b/memory.max":     "300",
		"mnt/a/b/memory.current": "100",
		"mnt/a/memory.max":       "400",
		"mnt/a/memory.current":   "350",
		"memory.max":             "1",
	})
	t.Run("LowestLimitSmallestHeadroom", func(t *testing.T) {
		assert.Equal(t, cgroupMemory{Limit: 300, Headroom: 50, HeadroomKnown: true, Version: 2}, walkCgroupMemory(root, "/mnt/a/b", "/mnt", cgroupV2Files))
	})
	t.Run("LeafAtMount", func(t *testing.T) {
		assert.Equal(t, cgroupMemory{}, walkCgroupMemory(root, "/mnt", "/mnt", cgroupV2Files))
	})
	t.Run("OtherFiles", func(t *testing.T) {
		assert.Equal(t, cgroupMemory{}, walkCgroupMemory(root, "/mnt/a/b", "/mnt", cgroupV1Files))
	})
}

func TestReadCgroupValue(t *testing.T) {
	root := writeCgroupFixture(t, map[string]string{
		"value":    "536870912\n",
		"max":      "max\n",
		"oversize": strings.Repeat("1", cgroupValueMaxBytes+1),
	})
	v, ok := readCgroupValue(filepath.Join(root, "value"))
	assert.True(t, ok)
	assert.Equal(t, uint64(536870912), v)
	_, ok = readCgroupValue(filepath.Join(root, "max"))
	assert.False(t, ok)
	_, ok = readCgroupValue(filepath.Join(root, "oversize"))
	assert.False(t, ok)
	_, ok = readCgroupValue(filepath.Join(root, "missing"))
	assert.False(t, ok)
}

func TestResolveCgroupDir(t *testing.T) {
	t.Run("V2", func(t *testing.T) {
		dir, mount, ok := resolveCgroupDir([]byte("0::/a/b\n"), []byte(testMountInfoV2), 2)
		assert.True(t, ok)
		assert.Equal(t, "/sys/fs/cgroup/a/b", dir)
		assert.Equal(t, "/sys/fs/cgroup", mount)
	})
	t.Run("V1", func(t *testing.T) {
		dir, mount, ok := resolveCgroupDir([]byte("4:memory:/x\n"), []byte(testMountInfoV1), 1)
		assert.True(t, ok)
		assert.Equal(t, "/sys/fs/cgroup/memory/x", dir)
		assert.Equal(t, "/sys/fs/cgroup/memory", mount)
	})
	t.Run("NoMount", func(t *testing.T) {
		_, _, ok := resolveCgroupDir([]byte("0::/\n"), []byte(testMountInfoV1), 2)
		assert.False(t, ok)
	})
	t.Run("OutsideNamespace", func(t *testing.T) {
		_, _, ok := resolveCgroupDir([]byte("0::/..\n"), []byte(testMountInfoV2), 2)
		assert.False(t, ok)
	})
}

func TestCgroupMemoryLimit(t *testing.T) {
	// The process's own limit, if any, is never zero with a known version, and absent on other platforms.
	cg := cgroupMemoryLimit()
	if cg.Limit == 0 {
		assert.Equal(t, cgroupMemory{}, cg)
	} else {
		assert.Contains(t, []int{1, 2}, cg.Version)
	}
}

func TestReadCgroupStat(t *testing.T) {
	root := writeCgroupFixture(t, map[string]string{
		"memory.stat": "anon 1\ninactive_file_extra 9\ninactive_file 42\ntotal_inactive_file 7\nbroken\n",
		"garbage":     "inactive_file abc\n",
	})
	v, ok := readCgroupStat(filepath.Join(root, "memory.stat"), "inactive_file")
	assert.True(t, ok)
	assert.Equal(t, uint64(42), v)
	v, ok = readCgroupStat(filepath.Join(root, "memory.stat"), "total_inactive_file")
	assert.True(t, ok)
	assert.Equal(t, uint64(7), v)
	_, ok = readCgroupStat(filepath.Join(root, "memory.stat"), "missing")
	assert.False(t, ok)
	_, ok = readCgroupStat(filepath.Join(root, "garbage"), "inactive_file")
	assert.False(t, ok)
	_, ok = readCgroupStat(filepath.Join(root, "absent"), "inactive_file")
	assert.False(t, ok)
}

func TestHasDotDot(t *testing.T) {
	assert.True(t, hasDotDot("/.."))
	assert.True(t, hasDotDot("/a/../b"))
	assert.True(t, hasDotDot("//.."))
	assert.False(t, hasDotDot("/"))
	assert.False(t, hasDotDot("/..x/x.."))
	assert.False(t, hasDotDot(""))
}

func TestParseCgroupValue(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want uint64
		ok   bool
	}{
		{"943718400\n", 943718400, true},
		{" 1 ", 1, true},
		{"0", 0, true},
		{"max", 0, false},
		{"max\n", 0, false},
		{"", 0, false},
		{"-1", 0, false},
		{"12abc", 0, false},
		{"18446744073709551616", 0, false},
	} {
		got, ok := parseCgroupValue(tc.in)
		assert.Equal(t, tc.want, got, tc.in)
		assert.Equal(t, tc.ok, ok, tc.in)
	}
}

func TestCgroupPath(t *testing.T) {
	t.Run("V2", func(t *testing.T) {
		p, ok := cgroupPath([]byte("4:memory:/a\n0::/b/./c\n"), 2)
		assert.True(t, ok)
		assert.Equal(t, "/b/c", p)
	})
	t.Run("V1Combined", func(t *testing.T) {
		p, ok := cgroupPath([]byte("3:cpu,memory:/x\n"), 1)
		assert.True(t, ok)
		assert.Equal(t, "/x", p)
	})
	t.Run("OutsideNamespace", func(t *testing.T) {
		for _, line := range []string{"0::/..\n", "0::/../x\n", "4:memory:/../../y\n", "0::/./..\n", "0::/a/../../b\n"} {
			_, ok := cgroupPath([]byte(line), 2)
			assert.False(t, ok, line)
			_, ok = cgroupPath([]byte(line), 1)
			assert.False(t, ok, line)
		}
		p, ok := cgroupPath([]byte("0::/..x\n"), 2)
		assert.True(t, ok)
		assert.Equal(t, "/..x", p)
	})
	t.Run("V1NotMemory", func(t *testing.T) {
		_, ok := cgroupPath([]byte("3:cpu,memoryx:/x\n0::/\n"), 1)
		assert.False(t, ok)
	})
	t.Run("Empty", func(t *testing.T) {
		_, ok := cgroupPath(nil, 2)
		assert.False(t, ok)
	})
}

func TestRelCgroupPath(t *testing.T) {
	for _, tc := range []struct {
		root, path, want string
		ok               bool
	}{
		{"/", "/a/b", "/a/b", true},
		{"/a", "/a", "/", true},
		{"/a", "/a/b", "/b", true},
		{"/a/", "/a/b", "/b", true},
		{"/a", "/ab", "", false},
		{"/a", "/b", "", false},
		{"/..", "/x", "", false},
		{"/../..", "/payload", "", false},
		{"/../x", "/../x/y", "", false},
		{"/./..", "/x", "", false},
		{"//..", "/x", "", false},
		{"/a/../..", "/x", "", false},
		{"/..x", "/..x/y", "/y", true},
	} {
		got, ok := relCgroupPath(tc.root, tc.path)
		assert.Equal(t, tc.want, got, tc)
		assert.Equal(t, tc.ok, ok, tc)
	}
}

func TestCgroupMountInfo(t *testing.T) {
	t.Run("OptionalFields", func(t *testing.T) {
		root, mountPoint, fsType, superOpts, ok := cgroupMountInfo("36 35 98:0 /mnt1 /mnt2/ rw,noatime master:1 shared:2 - cgroup cgroup rw,memory")
		assert.True(t, ok)
		assert.Equal(t, "/mnt1", root)
		assert.Equal(t, "/mnt2", mountPoint)
		assert.Equal(t, "cgroup", fsType)
		assert.Equal(t, "rw,memory", superOpts)
	})
	t.Run("UnicodeSpace", func(t *testing.T) {
		_, mountPoint, fsType, _, ok := cgroupMountInfo("30 25 0:26 / /sys/fs/cgroup\u3000x rw - cgroup2 cgroup2 rw")
		assert.True(t, ok)
		assert.Equal(t, "/sys/fs/cgroup\u3000x", mountPoint)
		assert.Equal(t, "cgroup2", fsType)
	})
	t.Run("CarriageReturn", func(t *testing.T) {
		_, mountPoint, _, _, ok := cgroupMountInfo("30 25 0:26 / /sys/fs/cgroup\rx rw - cgroup2 cgroup2 rw")
		assert.True(t, ok)
		assert.Equal(t, "/sys/fs/cgroup\rx", mountPoint)
	})
	t.Run("EmptySource", func(t *testing.T) {
		_, _, fsType, superOpts, ok := cgroupMountInfo("36 35 98:0 / /sys/fs/cgroup/memory rw - cgroup  rw,memory")
		assert.True(t, ok)
		assert.Equal(t, "cgroup", fsType)
		assert.Equal(t, "rw,memory", superOpts)
	})
	t.Run("Invalid", func(t *testing.T) {
		for _, line := range []string{"", "1 2 3", "1 2 3 / /x rw", "1 2 3 / /x rw - ", "1 2 3 / /x rw master:1", "1 2 3 rel /x rw - cgroup2 c rw", "1 2 3 / rel rw - cgroup2 c rw"} {
			_, _, _, _, ok := cgroupMountInfo(line)
			assert.False(t, ok, line)
		}
	})
}

func TestHasOption(t *testing.T) {
	assert.True(t, hasOption("rw,memory", "memory"))
	assert.True(t, hasOption("memory", "memory"))
	assert.False(t, hasOption("rw,memoryx", "memory"))
	assert.False(t, hasOption("", "memory"))
}

func TestReadFileLimited(t *testing.T) {
	root := writeCgroupFixture(t, map[string]string{"value": "0123456789"})
	data, err := readFileLimited(filepath.Join(root, "value"), 4)
	assert.NoError(t, err)
	assert.Equal(t, "0123", string(data))
	_, err = readFileLimited(filepath.Join(root, "missing"), 4)
	assert.Error(t, err)
}

func TestLowerCgroupMemory(t *testing.T) {
	a := cgroupMemory{Limit: 2, Version: 2}
	b := cgroupMemory{Limit: 1, Version: 1}
	assert.Equal(t, b, lowerCgroupMemory(a, b))
	assert.Equal(t, b, lowerCgroupMemory(b, a))
	assert.Equal(t, a, lowerCgroupMemory(a, cgroupMemory{}))
	assert.Equal(t, a, lowerCgroupMemory(cgroupMemory{}, a))
	assert.Equal(t, cgroupMemory{}, lowerCgroupMemory(cgroupMemory{}, cgroupMemory{}))
}
