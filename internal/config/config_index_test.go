package config

import (
	"math"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/env"
	"github.com/photoprism/photoprism/pkg/fs"
)

// pinMaxProcs sets GOMAXPROCS for the duration of a test and restores the previous value; it skips
// the test when the host has fewer CPUs, since env.CPUs() never exceeds runtime.NumCPU().
func pinMaxProcs(t *testing.T, n int) {
	t.Helper()
	if runtime.NumCPU() < n {
		t.Skipf("requires at least %d CPUs (have %d)", n, runtime.NumCPU())
	}
	prev := runtime.GOMAXPROCS(n)
	t.Cleanup(func() { runtime.GOMAXPROCS(prev) })
}

func TestConfig_IndexWorkers(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.GreaterOrEqual(t, c.IndexWorkers(), 1)
}

// TestConfig_IndexWorkersOverride exercises every branch of the
// configured-value parsing — the auto sentinel, an empty string, a
// numeric override, a junk string, and a value above env.CPUs() —
// and asserts the getter still respects the SQLite cap and returns at
// least one worker.
func TestConfig_IndexWorkersOverride(t *testing.T) {
	c := NewConfig(CliTestContext())
	original := c.options.IndexWorkers
	t.Cleanup(func() { c.options.IndexWorkers = original })

	cases := []struct {
		name     string
		value    string
		minCount int
	}{
		{"Auto", IndexWorkersAuto, 1},
		{"AutoMixedCase", "Auto", 1},
		{"Empty", "", 1},
		{"Numeric", "1", 1},
		{"Garbage", "not-a-number", 1},
		{"OverCPU", "9999", 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c.options.IndexWorkers = tc.value
			got := c.IndexWorkers()
			assert.GreaterOrEqual(t, got, tc.minCount)
			// The SQLite cap of four applies to a configured value without clamping it to the CPUs.
			assert.LessOrEqual(t, got, max(env.CPUs(), 4))
		})
	}
}

// TestConfig_IndexWorkersReason walks every branch of the auto-detection
// helper and pins the (count, reason) pair the report and startup log
// rely on. The DatabaseDriver and IndexWorkers options are mutated in
// place against a CliTestContext config and restored on cleanup; the
// global TotalMem is swapped via t.Cleanup to keep the suite isolated.
func TestConfig_IndexWorkersReason(t *testing.T) {
	c := NewConfig(CliTestContext())

	originalDriver := c.options.DatabaseDriver
	originalWorkers := c.options.IndexWorkers
	originalMem := TotalMem
	t.Cleanup(func() {
		c.options.DatabaseDriver = originalDriver
		c.options.IndexWorkers = originalWorkers
		TotalMem = originalMem
	})

	cpus := env.CPUs()

	t.Run("LowMemory", func(t *testing.T) {
		TotalMem = RecommendedMem - 1
		t.Cleanup(func() { TotalMem = originalMem })

		c.options.DatabaseDriver = dsn.DriverMySQL
		c.options.IndexWorkers = "16"

		got, reason := c.indexWorkers()
		assert.Equal(t, 1, got)
		assert.Equal(t, "low-memory", reason)
	})
	t.Run("SqliteAutoLargeHost", func(t *testing.T) {
		if cpus < 8 {
			t.Skipf("requires at least 8 CPUs (have %d)", cpus)
		}
		TotalMem = originalMem
		c.options.DatabaseDriver = dsn.DriverSQLite3
		c.options.IndexWorkers = IndexWorkersAuto

		got, reason := c.indexWorkers()
		assert.Equal(t, 4, got)
		assert.Equal(t, "sqlite-cap", reason)
	})
	t.Run("SqliteOverrideAboveCap", func(t *testing.T) {
		TotalMem = originalMem
		c.options.DatabaseDriver = dsn.DriverSQLite3
		c.options.IndexWorkers = "12"

		got, reason := c.indexWorkers()
		assert.Equal(t, 4, got)
		assert.Equal(t, "sqlite-cap", reason)
	})
	t.Run("SqliteOverrideAtOrBelowCap", func(t *testing.T) {
		TotalMem = originalMem
		c.options.DatabaseDriver = dsn.DriverSQLite3
		c.options.IndexWorkers = "3"

		got, reason := c.indexWorkers()
		assert.Equal(t, 3, got)
		assert.Equal(t, "configured", reason)
	})
	t.Run("MysqlAuto", func(t *testing.T) {
		TotalMem = originalMem
		c.options.DatabaseDriver = dsn.DriverMySQL
		c.options.IndexWorkers = IndexWorkersAuto

		got, reason := c.indexWorkers()
		switch {
		case cpus >= 2:
			assert.Equal(t, cpus/2, got)
			assert.Equal(t, "auto", reason)
		default:
			assert.Equal(t, 1, got)
			assert.Equal(t, "single-cpu", reason)
		}
	})
	t.Run("MysqlConfiguredWithinBudget", func(t *testing.T) {
		pinMaxProcs(t, 2)
		TotalMem = originalMem
		c.options.DatabaseDriver = dsn.DriverMySQL
		c.options.IndexWorkers = "2"

		got, reason := c.indexWorkers()
		assert.Equal(t, 2, got)
		assert.Equal(t, "configured", reason)
	})
	t.Run("MysqlConfiguredAboveCpus", func(t *testing.T) {
		TotalMem = originalMem
		c.options.DatabaseDriver = dsn.DriverMySQL
		c.options.IndexWorkers = "9999"

		got, reason := c.indexWorkers()
		assert.Equal(t, cpus, got)
		assert.Equal(t, "configured-clamped", reason)
	})
	t.Run("CpuQuota", func(t *testing.T) {
		// A CPU quota lowers GOMAXPROCS, which the auto value and the clamp follow.
		pinMaxProcs(t, 4)
		TotalMem = originalMem
		c.options.DatabaseDriver = dsn.DriverMySQL
		c.options.IndexWorkers = IndexWorkersAuto

		got, reason := c.indexWorkers()
		assert.Equal(t, 2, got)
		assert.Equal(t, "auto", reason)

		c.options.IndexWorkers = "9999"
		got, reason = c.indexWorkers()
		assert.Equal(t, 4, got)
		assert.Equal(t, "configured-clamped", reason)
	})
	t.Run("SingleProc", func(t *testing.T) {
		pinMaxProcs(t, 1)
		TotalMem = originalMem
		c.options.DatabaseDriver = dsn.DriverMySQL
		c.options.IndexWorkers = IndexWorkersAuto

		got, reason := c.indexWorkers()
		assert.Equal(t, 1, got)
		assert.Equal(t, "single-cpu", reason)
	})
	t.Run("ReportGetterMatchesHelper", func(t *testing.T) {
		TotalMem = originalMem
		c.options.DatabaseDriver = dsn.DriverMySQL
		c.options.IndexWorkers = IndexWorkersAuto

		want, wantReason := c.indexWorkers()
		assert.Equal(t, want, c.IndexWorkers())
		assert.Equal(t, wantReason, c.IndexWorkersReason())
	})
}

func TestParseIndexWorkers(t *testing.T) {
	cases := map[string]int{
		"":               0,
		" ":              0,
		IndexWorkersAuto: 0,
		"Auto":           0,
		"AUTO":           0,
		"0":              0,
		"-1":             -1,
		"4":              4,
		"  8 ":           8,
		"junk":           0,
	}

	for input, want := range cases {
		t.Run(input, func(t *testing.T) {
			assert.Equal(t, want, parseIndexWorkers(input))
		})
	}
}

func TestConfig_IndexSchedule(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, DefaultIndexSchedule, c.IndexSchedule())
}

func TestConfig_WakeupInterval(t *testing.T) {
	c := NewConfig(CliTestContext())
	i := c.WakeupInterval()

	assert.Equal(t, "1h34m9s", c.WakeupInterval().String())

	c.options.WakeupInterval = 45

	assert.Equal(t, "45s", c.WakeupInterval().String())

	c.options.WakeupInterval = 0

	assert.Equal(t, "15m0s", c.WakeupInterval().String())

	c.options.WakeupInterval = 150

	assert.Equal(t, "2m30s", c.WakeupInterval().String())

	c.options.WakeupInterval = i

	assert.Equal(t, "1h34m9s", c.WakeupInterval().String())
}

func TestConfig_AutoIndex(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, -1*time.Second, c.AutoIndex())
}

func TestConfig_AutoImport(t *testing.T) {
	c := NewConfig(CliTestContext())
	assert.Equal(t, 2*time.Hour, c.AutoImport())
}

func TestConfig_OriginalsLimit(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, -1, c.OriginalsLimit())
	c.options.OriginalsLimit = 800
	assert.Equal(t, 800, c.OriginalsLimit())
	// A large value is kept, and one above MaxSizeLimit is clamped to it.
	c.options.OriginalsLimit = 100001
	assert.Equal(t, 100001, c.OriginalsLimit())
	c.options.OriginalsLimit = math.MaxInt
	assert.Equal(t, MaxSizeLimit, c.OriginalsLimit())
	assert.Equal(t, int64(MaxSizeLimit)*1024*1024, c.OriginalsLimitBytes())
	assert.Greater(t, c.OriginalsLimitBytes(), int64(0))
	c.options.OriginalsLimit = 100000
	assert.Equal(t, 100000, c.OriginalsLimit())
}

func TestConfig_OriginalsLimitBytes(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, int64(-1), c.OriginalsLimitBytes())
	c.options.OriginalsLimit = 800
	assert.Equal(t, int64(838860800), c.OriginalsLimitBytes())
}

func TestConfig_ResolutionLimit(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, DefaultResolutionLimit, c.ResolutionLimit())
	c.options.ResolutionLimit = 800
	assert.Equal(t, 800, c.ResolutionLimit())
	c.options.ResolutionLimit = 950
	assert.Equal(t, 900, c.ResolutionLimit())
	c.options.ResolutionLimit = 0
	assert.Equal(t, DefaultResolutionLimit, c.ResolutionLimit())
	c.options.ResolutionLimit = -1
	assert.Equal(t, -1, c.ResolutionLimit())
	c.options.Sponsor = false
	assert.Equal(t, -1, c.ResolutionLimit())
	c.options.Sponsor = true
	assert.Equal(t, -1, c.ResolutionLimit())
}

func TestDecodeLimitPixels(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		assert.Equal(t, DefaultResolutionLimit*1000000*DecodeHeadroom, DecodeLimitPixels(DefaultResolutionLimit))
	})
	t.Run("Raised", func(t *testing.T) {
		assert.Equal(t, 900*1000000*DecodeHeadroom, DecodeLimitPixels(900))
	})
	t.Run("AboveTheLimitStillDecodes", func(t *testing.T) {
		// An original above the configured limit is reported and still rendered, so the
		// decode ceiling has to sit above the limit rather than on it.
		assert.Greater(t, DecodeLimitPixels(DefaultResolutionLimit), DefaultResolutionLimit*1000000)
	})
	t.Run("LoweredKeepsTheDefaultFloor", func(t *testing.T) {
		// Lowering which originals are supported must not lower what a thumbnail may decode,
		// or previews of already-indexed files would start failing.
		assert.Equal(t, DecodeLimitPixels(DefaultResolutionLimit), DecodeLimitPixels(1))
	})
	t.Run("Disabled", func(t *testing.T) {
		assert.Equal(t, 0, DecodeLimitPixels(-1))
		assert.Equal(t, 0, DecodeLimitPixels(0))
	})
}

func TestConfig_Propagate_MaxImagePixels(t *testing.T) {
	max := fs.MaxImagePixels
	defer func() { fs.MaxImagePixels = max }()
	c := NewConfig(CliTestContext())
	t.Run("Default", func(t *testing.T) {
		fs.MaxImagePixels = 1
		c.options.ResolutionLimit = 0
		c.Propagate()
		assert.Equal(t, DecodeLimitPixels(DefaultResolutionLimit), fs.MaxImagePixels)
	})
	t.Run("Raised", func(t *testing.T) {
		fs.MaxImagePixels = 1
		c.options.ResolutionLimit = 900
		c.Propagate()
		assert.Equal(t, DecodeLimitPixels(900), fs.MaxImagePixels)
	})
	t.Run("Disabled", func(t *testing.T) {
		fs.MaxImagePixels = 1
		c.options.ResolutionLimit = -1
		c.Propagate()
		assert.Equal(t, 0, fs.MaxImagePixels)
	})
}

func TestDecodeLimitBytes(t *testing.T) {
	t.Run("Detected", func(t *testing.T) {
		assert.Equal(t, int64(2*GigaByte), DecodeLimitBytes(4*GigaByte))
	})
	t.Run("ProgressiveAtTheDefaultLimit", func(t *testing.T) {
		// A progressive 4:4:4 JPEG at the default resolution limit needs about 2.25 GB.
		assert.Greater(t, DecodeLimitBytes(8*GigaByte), int64(2250000000))
		assert.Greater(t, fs.DefaultDecodeBytes, int64(2250000000))
	})
	t.Run("Unknown", func(t *testing.T) {
		assert.Equal(t, fs.DefaultDecodeBytes, DecodeLimitBytes(0))
	})
	t.Run("NoOverflow", func(t *testing.T) {
		assert.Equal(t, int64(math.MaxInt64), DecodeLimitBytes(math.MaxUint64))
		assert.Equal(t, int64(50), DecodeLimitBytes(101))
	})
}

func TestConfig_Propagate_MaxDecodeBytes(t *testing.T) {
	maxBytes, maxPixels := fs.MaxDecodeBytes, fs.MaxImagePixels
	t.Cleanup(func() { fs.MaxDecodeBytes, fs.MaxImagePixels = maxBytes, maxPixels })
	c := NewConfig(CliTestContext())
	fs.MaxDecodeBytes = 1
	// The memory budget follows the detected memory, also with the resolution limit disabled.
	c.options.ResolutionLimit = -1
	c.Propagate()
	assert.Equal(t, DecodeLimitBytes(TotalMem), fs.MaxDecodeBytes)
}
