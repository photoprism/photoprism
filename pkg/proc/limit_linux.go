//go:build linux

package proc

import (
	"os/exec"
	"strconv"
)

// Limit returns a command that runs cmd with the specified limits, or cmd if it is nil, was started or could
// not be resolved, so that its error is kept.
// It must be called before the output of cmd is set up, since only the program, arguments, environment
// and working directory are carried over.
func Limit(cmd *exec.Cmd, limits Limits) *exec.Cmd {
	if cmd == nil || cmd.Process != nil || cmd.Path == "" || cmd.Err != nil {
		return cmd
	}

	kib := "unlimited"

	if limits.AddressSpace > 0 {
		kib = strconv.FormatInt(max(limits.AddressSpace/1024, 1), 10)
	}

	args := append([]string{"-c", limitScript, "sh", kib, strconv.Itoa(limits.OOMScoreAdj), cmd.Path}, cmd.Args[1:]...)

	// #nosec G204 -- the script is a constant, and the program and arguments are passed as positional parameters.
	limited := exec.Command(limitShell, args...)
	limited.Env = cmd.Env
	limited.Dir = cmd.Dir

	return limited
}
