package config

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dustin/go-humanize/english"

	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/env"
	"github.com/photoprism/photoprism/pkg/fs"
)

// DecodeMemoryPercent is the share of the detected memory that a single decode may be estimated to need.
const DecodeMemoryPercent = 50

// indexWorkersLogOnce gates the per-process startup log emitted by IndexWorkers,
// so the chosen worker count and reason appear once instead of on every call.
var indexWorkersLogOnce sync.Once

// IndexWorkers returns the number of indexing workers and logs the
// chosen value once per process so support sessions can see why it was
// picked (configured override, low-memory cap, SQLite cap, or auto).
func (c *Config) IndexWorkers() int {
	num, reason := c.indexWorkers()
	indexWorkersLogOnce.Do(func() {
		log.Debugf("config: %s (%s, %s, driver %s)",
			english.Plural(num, "indexing worker", "indexing workers"),
			reason,
			english.Plural(env.CPUs(), "cpu", "cpus"),
			c.DatabaseDriver())
	})
	return num
}

// IndexWorkersReason returns a short tag describing how the current
// IndexWorkers() value was derived. It mirrors the internal computation
// without re-logging and is intended for the config report and tests.
func (c *Config) IndexWorkersReason() string {
	_, reason := c.indexWorkers()
	return reason
}

// indexWorkers derives the indexing worker count from the configured option, the usable CPUs, and the
// database driver, and returns it with a reason tag for the report and log. env.CPUs() follows CPU
// affinity and a CPU quota, unlike CPUID-based core probes, which are unreliable under virtualization.
func (c *Config) indexWorkers() (n int, reason string) {
	// Cap to one worker on systems below the recommended memory threshold.
	if TotalMem < RecommendedMem {
		return 1, "low-memory"
	}

	cpus := env.CPUs()
	configured := parseIndexWorkers(c.options.IndexWorkers)

	// SQLite serializes writes, so we cap workers to avoid lock contention.
	if c.DatabaseDriver() == dsn.DriverSQLite3 {
		switch {
		case configured > 4:
			return 4, "sqlite-cap"
		case configured > 0:
			return configured, "configured"
		case cpus >= 8:
			return 4, "sqlite-cap"
		}
		// Small SQLite installs fall through to the auto path below.
	}

	// Honor an explicit operator override, clamped to the visible CPUs.
	if configured > cpus {
		return cpus, "configured-clamped"
	}
	if configured > 0 {
		return configured, "configured"
	}

	// Half the visible CPUs leaves headroom for OS, DB, HTTP, and other workers.
	if half := cpus / 2; half >= 1 {
		return half, "auto"
	}

	return 1, "single-cpu"
}

// parseIndexWorkers normalizes the index-workers option to an int; empty,
// "auto", and unparseable values return 0 to fall through to auto-derivation.
func parseIndexWorkers(value string) int {
	value = strings.TrimSpace(value)

	if value == "" || strings.EqualFold(value, IndexWorkersAuto) {
		return 0
	}

	n, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}

	return n
}

// IndexSchedule returns the indexing schedule in cron format, e.g. "0 */3 * * *" to start indexing every 3 hours.
func (c *Config) IndexSchedule() string {
	return Schedule(c.options.IndexSchedule)
}

// WakeupInterval returns the duration between background worker runs
// required for face recognition and index maintenance (1-86400s).
func (c *Config) WakeupInterval() time.Duration {
	if c.options.WakeupInterval <= 0 {
		if c.Unsafe() {
			// Worker can be disabled only in unsafe mode.
			return time.Duration(0)
		} else {
			// Default to 15 minutes if no interval is set.
			return DefaultWakeupInterval
		}
	}

	// Do not run more than once per minute.
	if c.options.WakeupInterval < MinWakeupInterval/time.Second {
		return MinWakeupInterval
	} else if c.options.WakeupInterval < MinWakeupInterval {
		c.options.WakeupInterval *= time.Second
	}

	// Do not run less than once per day.
	if c.options.WakeupInterval > MaxWakeupInterval {
		return MaxWakeupInterval
	}

	return c.options.WakeupInterval
}

// AutoIndex returns the auto index delay duration.
func (c *Config) AutoIndex() time.Duration {
	if c.options.AutoIndex < 0 {
		return -1 * time.Second
	} else if c.options.AutoIndex == 0 || c.options.AutoIndex > 604800 {
		return DefaultAutoIndexDelay * time.Second
	}

	return time.Duration(c.options.AutoIndex) * time.Second
}

// AutoImport returns the auto import delay duration.
func (c *Config) AutoImport() time.Duration {
	if c.options.AutoImport < 0 || c.ReadOnly() {
		return -1 * time.Second
	} else if c.options.AutoImport == 0 || c.options.AutoImport > 604800 {
		return DefaultAutoImportDelay * time.Second
	}

	return time.Duration(c.options.AutoImport) * time.Second
}

// OriginalsLimit returns the maximum size of originals in MB, or -1 if there is none. A larger value
// is clamped to MaxSizeLimit.
func (c *Config) OriginalsLimit() int {
	if c.options.OriginalsLimit <= 0 {
		return -1
	} else if c.options.OriginalsLimit > MaxSizeLimit {
		return MaxSizeLimit
	}

	return c.options.OriginalsLimit
}

// OriginalsLimitBytes returns the maximum size of originals in bytes.
func (c *Config) OriginalsLimitBytes() int64 {
	if result := c.OriginalsLimit(); result <= 0 {
		return -1
	} else {
		return int64(result) * 1024 * 1024
	}
}

// DecodeHeadroom is how far above the configured resolution limit a decoder still accepts a
// geometry. The limit states which originals are supported; files above it are reported and
// still rendered, so the decode budget has to sit above it rather than on it.
const DecodeHeadroom = 4

// DecodeLimitPixels returns the largest geometry the decoders accept for the given resolution
// limit in megapixels, or 0 when the limit is disabled.
func DecodeLimitPixels(megapixels int) int {
	if megapixels <= 0 {
		return 0
	}

	if megapixels < DefaultResolutionLimit {
		megapixels = DefaultResolutionLimit
	}

	return megapixels * 1000000 * DecodeHeadroom
}

// DecodeLimitBytes returns the memory budget of a single decode for the detected total memory in bytes,
// or fs.DefaultDecodeBytes when it is unknown.
func DecodeLimitBytes(total uint64) int64 {
	if total == 0 {
		return fs.DefaultDecodeBytes
	}

	// Computed like env.GoMemoryLimit, and clamped in case the share is ever raised above 50%.
	return int64(min(total/100*DecodeMemoryPercent+total%100*DecodeMemoryPercent/100, math.MaxInt64))
}

// ResolutionLimit returns the maximum resolution of originals in megapixels (width x height).
func (c *Config) ResolutionLimit() int {
	result := c.options.ResolutionLimit

	// Disabling or increasing the limit is at your own risk.
	// Only sponsors receive support in case of problems.
	switch {
	case result == 0:
		return DefaultResolutionLimit
	case result < 0:
		return -1
	case result > 900:
		result = 900
	}

	return result
}
