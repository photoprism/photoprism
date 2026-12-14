package proc

import (
	"os/exec"
	"path/filepath"
)

// Limits are resource limits a command runs with.
type Limits struct {
	AddressSpace int64 // AddressSpace is the virtual memory in bytes the command may map, or 0 for no limit.
	OOMScoreAdj  int   // OOMScoreAdj is written to /proc/self/oom_score_adj, e.g. 1000 to make it the first OOM victim.
}

// limitScript lowers the address space limit of the shell to $1 KiB, unless it is lower already, and sets its
// OOM score adjustment to $2; the command it then runs inherits both. It does not run if the limit fails or the
// current limit cannot be read.
const limitScript = `cur=$(ulimit -v); case "$cur" in unlimited) cur=;; ''|*[!0-9]*) exit 125;; esac; if [ "$1" != unlimited ] && { [ -z "$cur" ] || [ "$cur" -gt "$1" ]; }; then ulimit -v "$1" || exit 125; fi; { echo "$2" > /proc/self/oom_score_adj; } 2>/dev/null; shift 2; exec "$@"`

// limitShell is the shell that runs limitScript.
const limitShell = "/bin/sh"

// Name returns the file name of the program a command runs, also when Limit wrapped it.
func Name(cmd *exec.Cmd) string {
	if cmd == nil {
		return ""
	} else if len(cmd.Args) > 6 && cmd.Path == limitShell && cmd.Args[1] == "-c" && cmd.Args[2] == limitScript {
		return filepath.Base(cmd.Args[6])
	}

	return filepath.Base(cmd.Path)
}
