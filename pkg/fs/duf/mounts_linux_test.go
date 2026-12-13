//go:build linux

package duf

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLinuxMounts(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		// Get slice of mounted file systems.
		results, warnings, err := mounts()

		// No warnings or errors are expected.
		assert.NoError(t, err)
		assert.Empty(t, warnings)

		// At least one mount returned?
		if len(results) < 1 {
			t.Error("at least one result expected")
		} else {
			// If so, check the first mount for plausibility.
			result := results[0]
			assert.NotEmpty(t, result.Device)
			assert.Equal(t, "local", result.DeviceType)
			assert.Equal(t, "/", result.Mountpoint)
			assert.NotEmpty(t, result.Fstype)
			assert.NotEmpty(t, result.Opts)
			assert.NotEmpty(t, result.Total)
			assert.NotEmpty(t, result.Used)
			assert.NotEmpty(t, result.Free)
			assert.NotEmpty(t, result.Inodes)
			assert.NotEmpty(t, result.InodesFree)
			assert.NotEmpty(t, result.InodesUsed)
			assert.NotEmpty(t, result.Blocks)
			assert.NotEmpty(t, result.BlockSize)
			assert.NotEmpty(t, result.Metadata)
		}
	})
}

func TestParseMountInfoLine(t *testing.T) {
	type fields struct {
		MountPoint, Options, FSType, Source string
	}

	valid := []struct {
		name     string
		input    string
		expected fields
	}{
		{"Proc", "22 27 0:21 / /proc rw,nosuid,nodev,noexec,relatime shared:5 - proc proc rw", fields{"/proc", "rw,nosuid,nodev,noexec,relatime", "proc", "proc"}},
		{"Cgroup2", "31 23 0:27 / /sys/fs/cgroup rw,nosuid,nodev,noexec,relatime shared:9 - cgroup2 cgroup2 rw,nsdelegate,memory_recursiveprot", fields{"/sys/fs/cgroup", "rw,nosuid,nodev,noexec,relatime", "cgroup2", "cgroup2"}},
		{"NoSuperOptions", "40 27 0:33 / /tmp rw,nosuid,nodev shared:18 - tmpfs tmpfs", fields{"/tmp", "rw,nosuid,nodev", "tmpfs", "tmpfs"}},
		{"TwoOptionalFields", "40 27 0:33 / /tmp rw,nosuid,nodev shared:18 shared:22 - tmpfs tmpfs", fields{"/tmp", "rw,nosuid,nodev", "tmpfs", "tmpfs"}},
		{"NoOptionalFields", "50 27 0:33 / /tmp rw,nosuid,nodev - tmpfs tmpfs", fields{"/tmp", "rw,nosuid,nodev", "tmpfs", "tmpfs"}},
		{"DashSource", "328 27 0:73 / /mnt/a rw,relatime shared:206 - tmpfs - rw,inode64", fields{"/mnt/a", "rw,relatime", "tmpfs", "-"}},
		{"EmojiSource", "330 27 0:73 / /mnt/a rw,relatime shared:206 - tmpfs 👾 rw,inode64", fields{"/mnt/a", "rw,relatime", "tmpfs", "👾"}},
		{"EmojiMountPoint", "335 27 0:73 / /mnt/👾 rw,relatime shared:206 - tmpfs 👾 rw,inode64", fields{"/mnt/👾", "rw,relatime", "tmpfs", "👾"}},
		{"DashMountPoint", "509 27 0:78 / /mnt/- rw,relatime shared:223 - tmpfs 👾 rw,inode64", fields{"/mnt/-", "rw,relatime", "tmpfs", "👾"}},
		{"Space", `362 27 0:76 / /mnt/a\040b rw,relatime shared:215 - tmpfs 👾 rw,inode64`, fields{"/mnt/a b", "rw,relatime", "tmpfs", "👾"}},
		{"Tab", `1 2 3:3 / /mnt/\011 rw shared:7 - tmpfs - rw,inode64`, fields{"/mnt/\t", "rw", "tmpfs", "-"}},
		{"Newline", `11 2 3:3 / /mnt/a\012b rw shared:7 - tmpfs - rw,inode64`, fields{"/mnt/a\nb", "rw", "tmpfs", "-"}},
		{"Backslash", `111 2 3:3 / /mnt/a\134b rw shared:7 - tmpfs - rw,inode64`, fields{"/mnt/a\\b", "rw", "tmpfs", "-"}},
		{"EscapedQuote", `1111 2 3:3 / /mnt/a\042b rw shared:7 - tmpfs - rw,inode64`, fields{"/mnt/a\"b", "rw", "tmpfs", "-"}},
		{"QuoteAndSpace", `600 22 8:17 / /mnt/My"Photos\040NAS rw shared:7 - ext4 /dev/sdb1 rw`, fields{`/mnt/My"Photos NAS`, "rw", "ext4", "/dev/sdb1"}},
		{"NoBreakSpace", "601 22 8:17 / /mnt/My\u00a0Photos rw shared:7 - ext4 /dev/sdb1 rw", fields{"/mnt/My\u00a0Photos", "rw", "ext4", "/dev/sdb1"}},
		{"IdeographicSpace", "602 22 8:17 / /mnt/写真\u3000NAS rw shared:7 - ext4 /dev/sdb1 rw", fields{"/mnt/写真\u3000NAS", "rw", "ext4", "/dev/sdb1"}},
		{"CarriageReturn", "603 22 8:17 / /mnt/a\rb\vc\fd rw shared:7 - ext4 /dev/sdb1 rw", fields{"/mnt/a\rb\vc\fd", "rw", "ext4", "/dev/sdb1"}},
		{"InvalidUTF8", "604 22 8:17 / /mnt/a\xffb rw shared:7 - ext4 /dev/sdb1 rw", fields{"/mnt/a\xffb", "rw", "ext4", "/dev/sdb1"}},
		{"NoBreakSpaceSource", "606 22 0:65 / /mnt/nas rw shared:7 - cifs //nas/My\u00a0Photos rw,vers=3.1.1", fields{"/mnt/nas", "rw", "cifs", "//nas/My\u00a0Photos"}},
		{"EmptySource", "605 22 0:64 / /mnt/x rw shared:7 - tmpfs  rw,inode64", fields{"/mnt/x", "rw", "tmpfs", ""}},
	}

	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			m, ok := parseMountInfoLine(tc.input)
			assert.True(t, ok)
			assert.Equal(t, tc.expected, fields{m.MountPoint, m.Options, m.FSType, m.Source})
		})
	}

	t.Run("Invalid", func(t *testing.T) {
		for _, line := range []string{
			"",
			"1 2",
			"1\t2\t\t3   4",
			"1 2 3 4 5 6 7 NotASeparator 9 10 11",
			"1 2 3 4 5 6 7 8 9 10 11",
			"1 2 3 4 5 6 -",
			"1 2 3 4 5 6 - 9",
			"1 2 3 4 5 6 - 9  ",
			"1 2 3 / /x rw -  src rw",
		} {
			_, ok := parseMountInfoLine(line)
			assert.False(t, ok, line)
		}
	})
}

func TestMountsFromLines(t *testing.T) {
	// escape writes a path as the kernel does in mountinfo, which escapes only space, tab, newline and backslash.
	escape := strings.NewReplacer(" ", `\040`, "\t", `\011`, "\n", `\012`, `\`, `\134`).Replace

	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	names := []string{"Plain", "My Photos", "a\tb", "a\nb", `a\b`, `My"Photos`, `My"Photos NAS`, "My\u00a0Photos", "写真\u3000NAS", "a\rb\vc\fd", "a\xffb"}

	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(base, name)
			require.NoError(t, os.Mkdir(dir, 0o700))

			lines := []string{
				"1 0 8:1 / / rw,relatime shared:1 - ext4 /dev/sda1 rw",
				"2 1 0:65 / " + escape(dir) + " rw,relatime shared:2 - fuse.my\\040fs /dev/sdb1 rw",
			}

			result, warnings := mountsFromLines(lines)
			assert.Empty(t, warnings)
			require.Len(t, result, 2)

			found, err := findMounts(result, dir)
			require.NoError(t, err)
			require.NotEmpty(t, found)

			sort.SliceStable(found, func(i, j int) bool {
				return len(found[i].Mountpoint) > len(found[j].Mountpoint)
			})

			assert.Equal(t, dir, found[0].Mountpoint)
			assert.Equal(t, "/dev/sdb1", found[0].Device)
			assert.Equal(t, "rw,relatime", found[0].Opts)
			assert.Equal(t, "fuse.my fs", found[0].Fstype)
		})
	}

	t.Run("SkipsCommentsAndInvalidLines", func(t *testing.T) {
		result, warnings := mountsFromLines([]string{"", " ", "# comment", "1 2 3 / /x rw"})
		assert.Empty(t, result)
		assert.Equal(t, []string{"found invalid mountinfo line: 1 2 3 / /x rw"}, warnings)
	})
	t.Run("MissingMountPoint", func(t *testing.T) {
		missing := filepath.Join(base, "missing")
		result, warnings := mountsFromLines([]string{"3 1 8:33 / " + missing + " rw - ext4 /dev/sdc1 rw"})
		assert.Empty(t, result)
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0], missing)
	})
}
