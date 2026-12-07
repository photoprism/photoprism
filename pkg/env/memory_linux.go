//go:build linux

package env

// cgroupMemoryLimit returns the memory limit of the control group the process runs in, if any.
func cgroupMemoryLimit() cgroupMemory {
	return readCgroupMemory("/")
}
