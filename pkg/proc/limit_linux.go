//go:build linux

package proc

import (
	"os"
	"os/exec"
	"strconv"
)

// limitShellAvailable reports whether the shell that applies the limits can be run.
var limitShellAvailable = func() bool {
	return shellAvailable(limitShell)
}

// shellAvailable reports whether the file at path, symbolic links resolved, is a regular file that may be executed.
func shellAvailable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// Limit changes cmd to run the same program through a shell that applies the limits, and returns it. The command
// keeps all its other settings, such as its output, environment, context and process attributes. It is returned
// unchanged if it is nil, was started or could not be resolved, so that its error is kept, or if the shell is not
// available and no address space limit is requested; a command that requests one is still changed and then fails
// to start.
func Limit(cmd *exec.Cmd, limits Limits) *exec.Cmd {
	if cmd == nil || cmd.Process != nil || cmd.Path == "" || cmd.Err != nil || limits.AddressSpace <= 0 && !limitShellAvailable() {
		return cmd
	}

	args := cmd.Args

	if len(args) == 0 {
		args = []string{cmd.Path}
	}

	kib := "unlimited"

	if limits.AddressSpace > 0 {
		kib = strconv.FormatInt(max(limits.AddressSpace/1024, 1), 10)
	}

	// The script is a constant, and the program and its arguments are passed as positional parameters.
	cmd.Args = append([]string{limitShell, "-c", limitScript, "sh", kib, strconv.Itoa(limits.OOMScoreAdj), cmd.Path}, args[1:]...)
	cmd.Path = limitShell

	return cmd
}
