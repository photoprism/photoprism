package mountinfo

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseLine(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		m, ok := ParseLine("36 35 98:0 /mnt1 /mnt2 rw,noatime master:1 shared:2 - cgroup cgroup rw,memory")
		assert.True(t, ok)
		assert.Equal(t, Mount{Root: "/mnt1", MountPoint: "/mnt2", Options: "rw,noatime", FSType: "cgroup", Source: "cgroup", SuperOptions: "rw,memory"}, m)
	})
	t.Run("NoOptionalFields", func(t *testing.T) {
		m, ok := ParseLine("30 25 0:26 / /sys/fs/cgroup rw,nosuid - cgroup2 cgroup2 rw,nsdelegate")
		assert.True(t, ok)
		assert.Equal(t, Mount{Root: "/", MountPoint: "/sys/fs/cgroup", Options: "rw,nosuid", FSType: "cgroup2", Source: "cgroup2", SuperOptions: "rw,nsdelegate"}, m)
	})
	t.Run("Escaped", func(t *testing.T) {
		m, ok := ParseLine(`592 591 0:60 /a\040b /mnt/My\040Photos rw - vfat /dev/sd\134c1 rw`)
		assert.True(t, ok)
		assert.Equal(t, "/a b", m.Root)
		assert.Equal(t, "/mnt/My Photos", m.MountPoint)
		assert.Equal(t, `/dev/sd\c1`, m.Source)
	})
	t.Run("EscapedFSType", func(t *testing.T) {
		m, ok := ParseLine(`600 22 0:63 / /mnt/fuse rw,nosuid - fuse.my\040fs src rw`)
		assert.True(t, ok)
		assert.Equal(t, "fuse.my fs", m.FSType)
	})
	t.Run("UnicodeSpace", func(t *testing.T) {
		// The kernel escapes only space, tab, newline, and backslash, so other whitespace is part of a path.
		m, ok := ParseLine("591 590 8:17 /srv/a b /mnt/写真　NAS rw - ext4 /dev/sdb1 rw")
		assert.True(t, ok)
		assert.Equal(t, "/srv/a b", m.Root)
		assert.Equal(t, "/mnt/写真　NAS", m.MountPoint)
		assert.Equal(t, "ext4", m.FSType)
	})
	t.Run("NoSeparator", func(t *testing.T) {
		// A line cut short still has a complete mount point, but nothing after the separator.
		m, ok := ParseLine("594 22 0:61 / /mnt/overlay rw,relatime master:1")
		assert.True(t, ok)
		assert.Equal(t, Mount{Root: "/", MountPoint: "/mnt/overlay", Options: "rw,relatime"}, m)
	})
	t.Run("OptionsCutShort", func(t *testing.T) {
		// One field after the mount point is enough to know the mount point is complete.
		m, ok := ParseLine("1 2 3 / /x r")
		assert.True(t, ok)
		assert.Equal(t, Mount{Root: "/", MountPoint: "/x", Options: "r"}, m)
	})
	t.Run("SeparatorAtEnd", func(t *testing.T) {
		m, ok := ParseLine("594 22 0:61 / /mnt/x rw -")
		assert.True(t, ok)
		assert.Equal(t, Mount{Root: "/", MountPoint: "/mnt/x", Options: "rw"}, m)
	})
	t.Run("MountOptionsDash", func(t *testing.T) {
		// The mount options are never taken for the separator.
		m, ok := ParseLine("1 2 3 / /x - - ext4 /dev/sda1 rw")
		assert.True(t, ok)
		assert.Equal(t, Mount{Root: "/", MountPoint: "/x", Options: "-", FSType: "ext4", Source: "/dev/sda1", SuperOptions: "rw"}, m)
	})
	t.Run("Incomplete", func(t *testing.T) {
		for _, line := range []string{"", "invalid line", "1 2 3 / /x", "595 22 0:62 / /mnt/" + strings.Repeat("x", 100)} {
			_, ok := ParseLine(line)
			assert.False(t, ok, line)
		}
	})
}

func TestUnescape(t *testing.T) {
	assert.Equal(t, "/mnt/My Photos", Unescape(`/mnt/My\040Photos`))
	assert.Equal(t, "/mnt/a\tb\\c", Unescape(`/mnt/a\011b\134c`))
	assert.Equal(t, "/mnt/plain", Unescape("/mnt/plain"))
	assert.Equal(t, `/mnt/x\9`, Unescape(`/mnt/x\9`))
	assert.Equal(t, `/mnt/x\999`, Unescape(`/mnt/x\999`))
	assert.Equal(t, `/mnt/x\777`, Unescape(`/mnt/x\777`))
	assert.Equal(t, `/a\04`, Unescape(`/a\04`))
	assert.Equal(t, "..", Unescape(`\056\056`))
}
