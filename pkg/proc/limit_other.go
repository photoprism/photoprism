//go:build !linux

package proc

import "os/exec"

// Limit returns cmd unchanged, since the limits are set through Linux interfaces.
func Limit(cmd *exec.Cmd, limits Limits) *exec.Cmd {
	return cmd
}
