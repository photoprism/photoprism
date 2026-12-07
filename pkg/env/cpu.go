package env

import "runtime"

// CPUs returns the number of CPUs the process may use, which follows a CPU quota or a GOMAXPROCS setting.
//
// runtime.GOMAXPROCS(0) reflects the cgroup CPU limit on Linux and the core count elsewhere; it is
// capped at runtime.NumCPU(), since a larger GOMAXPROCS value adds no cores, and floored at one.
func CPUs() int {
	return max(min(runtime.GOMAXPROCS(0), runtime.NumCPU()), 1)
}
