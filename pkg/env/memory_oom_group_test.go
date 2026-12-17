package env

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestReadCgroupOOMGroup(t *testing.T) {
	t.Run("Group", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":               "0::/\n",
			"proc/self/mountinfo":            testMountInfoV2,
			"sys/fs/cgroup/memory.oom.group": "1\n",
		})
		group, known := readCgroupOOMGroup(root)
		assert.True(t, group)
		assert.True(t, known)
	})
	t.Run("NoGroup", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":               "0::/\n",
			"proc/self/mountinfo":            testMountInfoV2,
			"sys/fs/cgroup/memory.oom.group": "0\n",
			// Above the mount point, so it is not read.
			"sys/fs/memory.oom.group": "1\n",
		})
		group, known := readCgroupOOMGroup(root)
		assert.False(t, group)
		assert.True(t, known)
	})
	t.Run("Parent", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":                       "0::/pod/app\n",
			"proc/self/mountinfo":                    testMountInfoV2,
			"sys/fs/cgroup/pod/app/memory.oom.group": "0\n",
			"sys/fs/cgroup/pod/memory.oom.group":     "1\n",
		})
		group, known := readCgroupOOMGroup(root)
		assert.True(t, group)
		assert.True(t, known)
	})
	t.Run("Unreadable", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":               "0::/\n",
			"proc/self/mountinfo":            testMountInfoV2,
			"sys/fs/cgroup/memory.oom.group": "x\n",
		})
		group, known := readCgroupOOMGroup(root)
		assert.False(t, group)
		assert.False(t, known)
	})
	t.Run("Fallback", func(t *testing.T) {
		// Without the process information, the path a private cgroup namespace exposes is read.
		root := writeCgroupFixture(t, map[string]string{
			"sys/fs/cgroup/memory.oom.group": "1\n",
		})
		group, known := readCgroupOOMGroup(root)
		assert.True(t, group)
		assert.True(t, known)
	})
	t.Run("Missing", func(t *testing.T) {
		group, known := readCgroupOOMGroup(t.TempDir())
		assert.False(t, group)
		assert.False(t, known)
	})
	t.Run("CgroupV1", func(t *testing.T) {
		root := writeCgroupFixture(t, map[string]string{
			"proc/self/cgroup":    "4:memory:/\n",
			"proc/self/mountinfo": testMountInfoV1,
		})
		group, known := readCgroupOOMGroup(root)
		assert.False(t, group)
		assert.False(t, known)
	})
}

func TestMemoryOOMGroup(t *testing.T) {
	reader, group, known := oomGroupReader, oomGroup, oomGroupKnown
	t.Cleanup(func() {
		oomGroupReader, oomGroup, oomGroupKnown, oomGroupOnce = reader, group, known, sync.Once{}
	})
	oomGroupOnce = sync.Once{}
	calls := 0
	oomGroupReader = func() (bool, bool) {
		calls++
		return true, true
	}
	for i := 0; i < 2; i++ {
		g, k := MemoryOOMGroup()
		assert.True(t, g)
		assert.True(t, k)
	}
	assert.Equal(t, 1, calls)
}

func TestCgroupOOMGroup(t *testing.T) {
	group, known := cgroupOOMGroup()
	if !known {
		assert.False(t, group)
	}
}
