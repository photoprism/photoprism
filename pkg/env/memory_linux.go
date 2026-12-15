//go:build linux

package env

// cgroupMemoryLimit returns the memory limit of the control group the process runs in, if any.
func cgroupMemoryLimit() cgroupMemory {
	return readCgroupMemory("/")
}

// cgroupOOMGroup reports whether the control group the process runs in ends all its processes on out of memory.
func cgroupOOMGroup() (group, known bool) {
	return readCgroupOOMGroup("/")
}
