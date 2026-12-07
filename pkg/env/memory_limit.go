package env

import (
	"math"
	"os"
	"runtime/debug"
)

// GoMemoryLimitPercent is the share of a container memory limit that Go's soft memory limit is set to.
const GoMemoryLimitPercent = 90

// GoMemoryLimit returns GoMemoryLimitPercent of a container memory limit in bytes, or 0 without one.
func GoMemoryLimit(mem Memory) int64 {
	if mem.Source != MemorySourceCgroupV2 && mem.Source != MemorySourceCgroupV1 || mem.Total == 0 {
		return 0
	}

	limit := mem.Total/100*GoMemoryLimitPercent + mem.Total%100*GoMemoryLimitPercent/100

	if limit > math.MaxInt64 {
		return math.MaxInt64
	}

	return int64(limit)
}

// SetGoMemoryLimit sets Go's soft memory limit to GoMemoryLimit(mem) and returns it, or returns 0 and leaves
// the limit unchanged if there is no container limit, GOMEMLIMIT is set, or the program has set a limit.
// The garbage collector then works harder near the container limit instead of the kernel ending the process.
func SetGoMemoryLimit(mem Memory) int64 {
	if os.Getenv("GOMEMLIMIT") != "" {
		return 0
	}

	limit := GoMemoryLimit(mem)

	if limit <= 0 || debug.SetMemoryLimit(-1) != math.MaxInt64 {
		return 0
	}

	debug.SetMemoryLimit(limit)

	return limit
}
