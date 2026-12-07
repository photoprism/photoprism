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
)
