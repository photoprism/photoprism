//go:build linux

package proc

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLimit_ShellUnavailable(t *testing.T) {
	orig := limitShellAvailable
	t.Cleanup(func() { limitShellAvailable = orig })
	limitShellAvailable = func() bool { return false }

	cmd := exec.Command("sh", "-c", "exit 0")
	path := cmd.Path
	assert.Same(t, cmd, Limit(cmd, ConverterLimits))
	assert.Equal(t, path, cmd.Path)
	assert.False(t, Limited(cmd))
	assert.NoError(t, cmd.Run())
}

func TestLimit_ShellUnavailableWithAddressSpace(t *testing.T) {
	orig := limitShellAvailable
	t.Cleanup(func() { limitShellAvailable = orig })
	limitShellAvailable = func() bool { return false }

	// A command that needs an address space limit is not run without it.
	cmd := Limit(exec.Command("sh", "-c", "exit 0"), Limits{AddressSpace: 1 << 30, OOMScoreAdj: 1000})
	assert.True(t, Limited(cmd))
}

func TestLimit_EmptyArgs(t *testing.T) {
	// A command without arguments runs its program, as os/exec does.
	cmd := Limit(&exec.Cmd{Path: "/bin/true"}, ConverterLimits)
	assert.True(t, Limited(cmd))
	assert.Equal(t, "true", Name(cmd))
	assert.NoError(t, cmd.Run())
}

func TestShellAvailable(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "exe")
	plain := filepath.Join(dir, "plain")
	assert.NoError(t, os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755))
	assert.NoError(t, os.WriteFile(plain, []byte("text"), 0o644))

	assert.True(t, shellAvailable(exe))
	assert.False(t, shellAvailable(plain), "not executable")
	assert.False(t, shellAvailable(dir), "directory")
	assert.False(t, shellAvailable(filepath.Join(dir, "missing")), "missing")

	_, err := os.Stat(limitShell)
	assert.Equal(t, err == nil, limitShellAvailable())
}
