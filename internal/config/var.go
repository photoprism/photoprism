package config

import (
	"sync"
)

var (
	once            sync.Once
	initThumbsMutex sync.Mutex
	// LowMem indicates the detected memory is below the recommended minimum.
	LowMem = false
	// TotalMem stores the detected memory in bytes, the lower of the host memory and a container memory limit.
	TotalMem uint64
	// TotalMemSource names where TotalMem was read, such as "host" or "cgroup v2".
	TotalMemSource string
	// GoMemLimit is the soft memory limit set for the Go runtime from a container memory limit, or 0 if none was set.
	GoMemLimit int64
)
