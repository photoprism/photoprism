//go:build !linux

package env

// cgroupMemoryLimit returns no limit, since control groups exist only on Linux.
func cgroupMemoryLimit() cgroupMemory {
	return cgroupMemory{}
}
