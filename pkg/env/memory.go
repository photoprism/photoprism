package env

import (
	"github.com/pbnjay/memory"
)

// Memory sources reported by DetectMemory.
const (
	MemorySourceHost     = "host"
	MemorySourceCgroupV1 = "cgroup v1"
	MemorySourceCgroupV2 = "cgroup v2"
)

// Memory describes the memory available to the process and where its limit was read.
type Memory struct {
	Total  uint64
	Free   uint64
	Source string
}

// cgroupMemory is a memory limit read from a control group, with the headroom left below it.
type cgroupMemory struct {
	Limit    uint64
	Headroom uint64
	// HeadroomKnown is false when the usage could not be read; Free then stays the host value.
	HeadroomKnown bool
	Version       int
}

// DetectMemory returns the total and free memory, taking a container memory limit into account.
func DetectMemory() Memory {
	return combineMemory(memory.TotalMemory(), memory.FreeMemory(), cgroupMemoryLimit())
}

// TotalMemory returns the total memory available to the process in bytes.
func TotalMemory() uint64 {
	return DetectMemory().Total
}

// FreeMemory returns the free memory available to the process in bytes.
func FreeMemory() uint64 {
	return DetectMemory().Free
}

// combineMemory applies a control group limit to the host values when it is lower than the host total.
//
// Without a limit, or with one at or above the host total, the host values are returned unchanged,
// so a missing or unreadable limit never reports less memory than the host has.
func combineMemory(hostTotal, hostFree uint64, cg cgroupMemory) Memory {
	result := Memory{Total: hostTotal, Free: hostFree, Source: MemorySourceHost}

	if cg.Limit == 0 || (hostTotal > 0 && cg.Limit >= hostTotal) {
		return result
	}

	result.Total = cg.Limit

	if cg.Version == 1 {
		result.Source = MemorySourceCgroupV1
	} else {
		result.Source = MemorySourceCgroupV2
	}

	// Free stays at least one byte under a limit, since callers such as thumb.Init read zero as unknown.
	if cg.HeadroomKnown && (hostFree == 0 || cg.Headroom < hostFree) {
		result.Free = max(cg.Headroom, 1)
	}

	if result.Free > result.Total {
		result.Free = result.Total
	}

	return result
}
