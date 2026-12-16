package config

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/fs/disk"
	"github.com/photoprism/photoprism/pkg/fs/duf"
)

func TestConfig_Usage(t *testing.T) {
	c := TestConfig()

	FlushUsageCache()
	c.options.UsageInfo = true
	result := c.Usage()
	assert.GreaterOrEqual(t, result.FilesUsed, uint64(60000000))

	t.Logf("Storage Used: %d MB (%d%%), Free: %d MB (%d%%), Total %d MB", result.FilesUsed/duf.MB, result.FilesUsedPct, result.FilesFree/duf.MB, result.FilesFreePct, result.FilesTotal/duf.MB)

	c.options.FilesQuota = uint64(1)
	result2 := c.Usage()

	t.Logf("Storage Used: %d MB (%d%%), Free: %d MB (%d%%), Total %d MB", result2.FilesUsed/duf.MB, result2.FilesUsedPct, result2.FilesFree/duf.MB, result2.FilesFreePct, result2.FilesTotal/duf.MB)

	// result cached
	assert.GreaterOrEqual(t, result2.FilesUsed, uint64(60000000))
	assert.GreaterOrEqual(t, result2.FilesTotal, uint64(60000000))

	FlushUsageCache()
	result3 := c.Usage()

	t.Logf("Storage Used: %d MB (%d%%), Free: %d MB (%d%%), Total %d MB", result3.FilesUsed/duf.MB, result3.FilesUsedPct, result3.FilesFree/duf.MB, result3.FilesFreePct, result3.FilesTotal/duf.MB)

	assert.GreaterOrEqual(t, result3.FilesUsed, uint64(60000000))
	assert.GreaterOrEqual(t, result3.FilesTotal, uint64(18))

	c.options.UsageInfo = false
	c.options.FilesQuota = uint64(0)
	assert.Equal(t, c.Usage().FilesUsed, uint64(0))
}

func TestConfig_UsageCountFailed(t *testing.T) {
	c := TestConfig()
	origCount, origUsageInfo := countUsers, c.options.UsageInfo
	t.Cleanup(func() {
		countUsers = origCount
		c.options.UsageInfo = origUsageInfo
		FlushUsageCache()
	})
	c.options.UsageInfo = true
	FlushUsageCache()

	// A failed count is reported for this call only, not cached.
	countUsers = func(bool, bool, []string, []string) (int, error) { return 0, errors.New("count failed") }
	assert.Equal(t, 0, c.Usage().UsersActive)

	countUsers = func(bool, bool, []string, []string) (int, error) { return 7, nil }
	assert.Equal(t, 7, c.Usage().UsersActive)

	// A successful count is cached.
	countUsers = func(bool, bool, []string, []string) (int, error) { return 9, nil }
	assert.Equal(t, 7, c.Usage().UsersActive)
}

func TestUsage_Ratios(t *testing.T) {
	t.Run("FilesUsedRatio", func(t *testing.T) {
		t.Run("ZeroUsage", func(t *testing.T) {
			assert.Zero(t, (&Usage{}).FilesUsedRatio())
		})
		t.Run("WithTotals", func(t *testing.T) {
			assert.InEpsilon(t, 0.5, (&Usage{FilesUsed: 50, FilesTotal: 100}).FilesUsedRatio(), 0.001)
		})
		t.Run("MissingTotals", func(t *testing.T) {
			assert.InEpsilon(t, 0.01, (&Usage{FilesUsed: 1, FilesTotal: 0}).FilesUsedRatio(), 0.001)
		})
	})
	t.Run("UsersUsedRatio", func(t *testing.T) {
		t.Run("NoQuota", func(t *testing.T) {
			assert.Zero(t, (&Usage{UsersActive: 5, UsersQuota: 0}).UsersUsedRatio())
		})
		t.Run("NoActive", func(t *testing.T) {
			assert.Zero(t, (&Usage{UsersActive: 0, UsersQuota: 10}).UsersUsedRatio())
		})
		t.Run("WithQuota", func(t *testing.T) {
			assert.InEpsilon(t, 0.5, (&Usage{UsersActive: 3, UsersQuota: 6}).UsersUsedRatio(), 0.001)
		})
	})
	t.Run("ActiveCountsNonNegative", func(t *testing.T) {
		c := TestConfig()
		FlushUsageCache()
		c.options.UsersQuota = 0

		usage := c.Usage()

		assert.GreaterOrEqual(t, usage.UsersActive, 0)
		assert.GreaterOrEqual(t, usage.GuestsActive, 0)
	})
}

func TestConfig_Quota(t *testing.T) {
	c := TestConfig()

	FlushUsageCache()
	assert.Equal(t, uint64(0), c.FilesQuota())
	assert.Equal(t, 0, c.UsersQuota())

	c.options.FilesQuota = uint64(1)
	c.options.UsersQuota = 10

	assert.Equal(t, uint64(1), c.FilesQuota())
	assert.Equal(t, uint64(fs.GB), c.FilesQuotaBytes())
	assert.Equal(t, 10, c.UsersQuota())

	c.options.FilesQuota = uint64(0)
	c.options.UsersQuota = 0
}

func TestConfig_FilesQuotaReached(t *testing.T) {
	c := TestConfig()

	FlushUsageCache()
	assert.False(t, c.FilesQuotaReached())
	assert.False(t, c.FilesQuotaExceeded(-1))
	assert.False(t, c.FilesQuotaExceeded(99))
	assert.False(t, c.FilesQuotaExceeded(99))

	c.options.FilesQuota = uint64(1)
	FlushUsageCache()
	assert.True(t, c.FilesQuotaReached())
	assert.True(t, c.FilesQuotaExceeded(-1))
	assert.True(t, c.FilesQuotaExceeded(99))
	assert.True(t, c.FilesQuotaExceeded(100))

	c.options.FilesQuota = uint64(5)
	FlushUsageCache()
	assert.False(t, c.FilesQuotaReached())

	c.options.FilesQuota = uint64(0)
}

func TestConfig_StorageLow(t *testing.T) {
	c := TestConfig()

	free, low, err := c.StorageLow()
	assert.NoError(t, err)
	assert.False(t, low, "test storage filesystem must not be reported as low")
	assert.NotZero(t, free)
}

func TestConfig_StorageLow_SkipCheck(t *testing.T) {
	c := TestConfig()

	// Seed a low entry so the check would normally return low=true.
	disk.SetFree(c.StoragePath(), 1*disk.MB, 1000*disk.MB)
	t.Cleanup(disk.FlushFree)

	// Toggling DisableStorageCheck mirrors what PHOTOPRISM_STORAGE_FREE="-1" does at startup.
	prev := DisableStorageCheck.Load()
	DisableStorageCheck.Store(true)
	t.Cleanup(func() { DisableStorageCheck.Store(prev) })

	free, low, err := c.StorageLow()
	assert.NoError(t, err)
	assert.False(t, low, "skip flag must bypass the disk probe")
	assert.Zero(t, free)
}

func TestConfig_StorageLowAt(t *testing.T) {
	c := TestConfig()
	dir := t.TempDir()
	prev := DisableStorageCheck.Load()
	t.Cleanup(func() { DisableStorageCheck.Store(prev); disk.FlushFree() })
	DisableStorageCheck.Store(false)

	t.Run("Low", func(t *testing.T) {
		disk.SetFree(dir, 1*disk.MB, 1000*disk.MB)
		free, low, err := c.StorageLowAt(dir)
		assert.NoError(t, err)
		assert.True(t, low)
		assert.Equal(t, 1*disk.MB, free)
	})
	t.Run("NotLow", func(t *testing.T) {
		disk.SetFree(dir, 900*disk.MB, 1000*disk.MB)
		_, low, err := c.StorageLowAt(dir)
		assert.NoError(t, err)
		assert.False(t, low)
	})
	t.Run("SkipCheck", func(t *testing.T) {
		disk.SetFree(dir, 1*disk.MB, 1000*disk.MB)
		DisableStorageCheck.Store(true)
		t.Cleanup(func() { DisableStorageCheck.Store(false) })
		_, low, err := c.StorageLowAt(dir)
		assert.NoError(t, err)
		assert.False(t, low)
	})
	t.Run("UnreadablePath", func(t *testing.T) {
		_, low, err := c.StorageLowAt(filepath.Join(dir, "missing", "\x00"))
		require.Error(t, err)
		assert.False(t, low)
		assert.False(t, DisableStorageCheck.Load(), "a backup path error must not disable the check")
	})
}

func TestConfig_InsufficientStorage(t *testing.T) {
	c := TestConfig()

	// Drive the disk side from the cache so the verdict is independent of the host filesystem.
	disk.SetFree(c.StoragePath(), 999*disk.MB, 1000*disk.MB)
	t.Cleanup(disk.FlushFree)

	t.Run("Neither", func(t *testing.T) {
		c.options.FilesQuota = 0
		FlushUsageCache()
		disk.SetFree(c.StoragePath(), 950*disk.MB, 1000*disk.MB)

		assert.False(t, c.InsufficientStorage())
	})
	t.Run("QuotaOnly", func(t *testing.T) {
		c.options.FilesQuota = 1
		FlushUsageCache()
		disk.SetFree(c.StoragePath(), 999*disk.MB, 1000*disk.MB)

		assert.True(t, c.InsufficientStorage())
	})
	t.Run("StorageLowOnly", func(t *testing.T) {
		c.options.FilesQuota = 0
		FlushUsageCache()
		disk.SetFree(c.StoragePath(), 1*disk.MB, 1000*disk.MB)

		assert.True(t, c.InsufficientStorage())
	})
	t.Run("Both", func(t *testing.T) {
		c.options.FilesQuota = 1
		FlushUsageCache()
		disk.SetFree(c.StoragePath(), 1*disk.MB, 1000*disk.MB)

		assert.True(t, c.InsufficientStorage())
	})

	c.options.FilesQuota = 0
}

func TestConfig_Usage_StorageLow(t *testing.T) {
	c := TestConfig()

	// Make the verdict independent of host state and prior tests: enable the probe,
	// pin the threshold, and drive free space from the cache.
	prevDisable := DisableStorageCheck.Load()
	prevPct := disk.StorageLowPct
	DisableStorageCheck.Store(false)
	disk.StorageLowPct = 1.0
	disk.FlushFree()
	t.Cleanup(func() {
		DisableStorageCheck.Store(prevDisable)
		disk.StorageLowPct = prevPct
		disk.FlushFree()
		FlushUsageCache()
		c.options.UsageInfo = false
	})

	t.Run("ReportedWhenUsageInfoDisabled", func(t *testing.T) {
		c.options.UsageInfo = false
		c.options.FilesQuota = 0
		c.options.UsersQuota = 0
		FlushUsageCache()
		disk.SetFree(c.StoragePath(), 1*disk.MB, 1000*disk.MB)

		u := c.Usage()
		assert.True(t, u.StorageLow, "storageLow must be reported even when usage info is disabled")
		assert.Zero(t, u.FilesUsed, "detailed usage must stay unset when usage info is disabled")
	})
	t.Run("HealthyWhenUsageInfoEnabled", func(t *testing.T) {
		c.options.UsageInfo = true
		FlushUsageCache()
		disk.SetFree(c.StoragePath(), 950*disk.MB, 1000*disk.MB)

		assert.False(t, c.Usage().StorageLow)
	})
}

func TestConfig_UsersQuotaReached(t *testing.T) {
	c := TestConfig()

	FlushUsageCache()
	assert.False(t, c.UsersQuotaReached(acl.RoleUser))

	c.options.UsersQuota = 1
	FlushUsageCache()

	// A quota of one is reached once a single active registered user exists. How many the fixtures
	// hold is not this test's subject and another test may have changed it, so derive the expected
	// verdict from the count rather than assuming it is non-zero; the ratio is zero without one.
	// TestUsage_Ratios covers the ratio arithmetic itself on owned values.
	quotaReached := c.Usage().UsersActive > 0

	assert.Equal(t, quotaReached, c.UsersQuotaExceeded(99, acl.RoleAdmin))
	assert.Equal(t, quotaReached, c.UsersQuotaExceeded(100, acl.RoleAdmin))
	assert.Equal(t, quotaReached, c.UsersQuotaReached(acl.RoleAdmin))
	assert.Equal(t, quotaReached, c.UsersQuotaReached(acl.RoleUser))
	assert.False(t, c.UsersQuotaReached(acl.RoleNone))
	assert.False(t, c.UsersQuotaReached(acl.RoleGuest))
	assert.False(t, c.UsersQuotaReached(acl.RoleVisitor))

	c.options.UsersQuota = 100000
	FlushUsageCache()
	assert.False(t, c.UsersQuotaReached(acl.RoleAdmin))
	assert.False(t, c.UsersQuotaReached(acl.RoleUser))
	assert.False(t, c.UsersQuotaReached(acl.RoleNone))
	assert.False(t, c.UsersQuotaReached(acl.RoleGuest))
	assert.False(t, c.UsersQuotaReached(acl.RoleVisitor))

	c.options.UsersQuota = 0
}

func TestUsage_ForGrants(t *testing.T) {
	usage := Usage{StorageLow: true, FilesUsed: 1024, FilesUsedPct: 40, FilesFree: 2048, FilesFreePct: 60, FilesTotal: 3072, UsersUsedPct: 50, UsersFreePct: 50}
	t.Run("FullAccess", func(t *testing.T) {
		assert.Equal(t, usage, usage.ForGrants(acl.Grants{acl.ResourceUsers: acl.GrantFullAccess, acl.ResourcePhotos: acl.GrantFullAccess}))
	})
	t.Run("UploadOnly", func(t *testing.T) {
		result := usage.ForGrants(acl.Grants{acl.ResourcePhotos: acl.Grant{acl.ActionUpload: true}})
		assert.Equal(t, uint64(3072), result.FilesTotal)
		assert.Equal(t, -1, result.UsersUsedPct)
		assert.Equal(t, -1, result.UsersFreePct)
	})
	t.Run("ManageOnly", func(t *testing.T) {
		result := usage.ForGrants(acl.Grants{acl.ResourcePhotos: acl.Grant{acl.ActionManage: true}})
		assert.Equal(t, uint64(3072), result.FilesTotal)
		assert.Equal(t, 40, result.FilesUsedPct)
	})
	t.Run("NoGrants", func(t *testing.T) {
		assert.Equal(t, Usage{FilesUsedPct: -1, FilesFreePct: -1, UsersUsedPct: -1, UsersFreePct: -1}, usage.ForGrants(nil))
	})
}
