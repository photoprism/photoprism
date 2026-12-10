package config

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/klauspost/cpuid/v2"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"
	"gopkg.in/yaml.v2"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/service/hub"
	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/pkg/env"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// ProjectRoot references the project root directory for use in tests.
var ProjectRoot = fs.Abs("../../")

// Runs first when package is tested.
func init() {
	hub.ApplyTestConfig()
}

// TestMain executes runTestMain returning it's results.  It is done this way so that defer can be used to cleanup.
func TestMain(m *testing.M) {
	os.Exit(runTestMain(m))
}

func runTestMain(m *testing.M) int {
	_ = os.Setenv("PHOTOPRISM_TEST", "true")
	log = logrus.StandardLogger()
	log.SetLevel(logrus.TraceLevel)

	c := TestConfig()
	defer c.CleanupTestFolder()
	defer func() {
		if err := c.CloseDb(); err != nil {
			log.Warnf("close db: %v", err)
		}
		// Remove temporary SQLite files after running the tests.
		fs.PurgeTestDbFiles(".", false)
	}()

	return m.Run()
}

// TestResourcesInfo checks that the startup log names the usable CPUs and the detected memory with its source.
func TestResourcesInfo(t *testing.T) {
	origTotal, origSource, origLimit := TotalMem, TotalMemSource, GoMemLimit
	t.Cleanup(func() { TotalMem, TotalMemSource, GoMemLimit = origTotal, origSource, origLimit })

	prev := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(prev) })

	TotalMem, TotalMemSource, GoMemLimit = 900*1000*1000, env.MemorySourceCgroupV2, 810*1000*1000
	info := resourcesInfo()

	assert.True(t, strings.HasSuffix(info, "1 cpu, 900 MB memory detected (cgroup v2)"), info)

	if cpuid.CPU.BrandName != "" {
		assert.True(t, strings.HasPrefix(info, "running on "), info)
	}
}

// TestGoMemLimitInfo checks the startup message for a Go memory limit set from a container memory limit.
func TestGoMemLimitInfo(t *testing.T) {
	origTotal, origLimit := TotalMem, GoMemLimit
	t.Cleanup(func() { TotalMem, GoMemLimit = origTotal, origLimit })

	t.Run("ContainerLimit", func(t *testing.T) {
		TotalMem, GoMemLimit = 900*1000*1000, 810*1000*1000
		assert.Equal(t, "go memory limit set to 810 MB, 90% of the 900 MB container memory limit", goMemLimitInfo())
	})
	t.Run("NoLimit", func(t *testing.T) {
		TotalMem, GoMemLimit = 16*GigaByte, 0
		assert.Equal(t, "", goMemLimitInfo())
	})
}

// TestLogResources checks that the Go memory limit is logged at info level and the detected resources at debug level.
func TestLogResources(t *testing.T) {
	origLog, origTotal, origSource, origLimit := log, TotalMem, TotalMemSource, GoMemLimit
	t.Cleanup(func() { log, TotalMem, TotalMemSource, GoMemLimit = origLog, origTotal, origSource, origLimit })

	logger, hook := logtest.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	log = logger

	messages := func(level logrus.Level) (result []string) {
		for _, e := range hook.AllEntries() {
			if e.Level == level {
				result = append(result, e.Message)
			}
		}

		return result
	}

	t.Run("ContainerLimit", func(t *testing.T) {
		hook.Reset()
		TotalMem, TotalMemSource, GoMemLimit = 900*1000*1000, env.MemorySourceCgroupV2, 810*1000*1000
		logResources()
		assert.Equal(t, []string{"config: go memory limit set to 810 MB, 90% of the 900 MB container memory limit"}, messages(logrus.InfoLevel))
		require.Len(t, messages(logrus.DebugLevel), 1)
		assert.True(t, strings.HasSuffix(messages(logrus.DebugLevel)[0], "900 MB memory detected (cgroup v2)"))
	})
	t.Run("Host", func(t *testing.T) {
		hook.Reset()
		TotalMem, TotalMemSource, GoMemLimit = 16*GigaByte, env.MemorySourceHost, 0
		logResources()
		assert.Empty(t, messages(logrus.InfoLevel))
		assert.Len(t, messages(logrus.DebugLevel), 1)
	})
}

// TestConfig_InitCoreLogsGoMemLimit checks that InitCore logs the Go memory limit once at info level.
func TestConfig_InitCoreLogsGoMemLimit(t *testing.T) {
	origLog, origTotal, origSource, origLimit := log, TotalMem, TotalMemSource, GoMemLimit
	t.Cleanup(func() { log, TotalMem, TotalMemSource, GoMemLimit = origLog, origTotal, origSource, origLimit })

	logger, hook := logtest.NewNullLogger()
	logger.SetLevel(logrus.TraceLevel)
	log = logger

	TotalMem, TotalMemSource, GoMemLimit = 2*GigaByte, env.MemorySourceCgroupV2, 1800*1000*1000

	c := NewMinimalTestConfig(t.TempDir())
	require.NoError(t, c.InitCore())

	var info []string

	for _, e := range hook.AllEntries() {
		if e.Level == logrus.InfoLevel && strings.Contains(e.Message, "go memory limit") {
			info = append(info, e.Message)
		}
	}

	assert.Equal(t, []string{"config: go memory limit set to 1.8 GB, 90% of the 2.0 GB container memory limit"}, info)
}

// TestInitMemory checks memory thresholds and environment or CLI unsafe overrides.
func TestInitMemory(t *testing.T) {
	origTotal, origLow, origArgs := TotalMem, LowMem, os.Args
	t.Cleanup(func() {
		TotalMem, LowMem, os.Args = origTotal, origLow, origArgs
	})

	for _, tt := range []struct {
		name   string
		total  uint64
		unsafe string
		args   []string
		low    bool
	}{
		{name: "UnknownMemory", low: true},
		{name: "BelowMinimum", total: MinMem - 1, low: true},
		{name: "AtMinimum", total: MinMem},
		{name: "AboveMinimum", total: MinMem + 1},
		{name: "UnsafeEnvironment", total: MinMem - 1, unsafe: "true"},
		{name: "SafeEnvironment", total: MinMem - 1, unsafe: "false", low: true},
		{name: "UnsafeFlag", total: MinMem - 1, args: []string{"--unsafe"}},
		{name: "SafeFlagOverridesEnvironment", total: MinMem - 1, unsafe: "true", args: []string{"--unsafe=false"}, low: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("PHOTOPRISM_UNSAFE", tt.unsafe)
			os.Args = append([]string{origArgs[0]}, tt.args...)
			LowMem = !tt.low

			initMemory(tt.total)

			assert.Equal(t, tt.total, TotalMem)
			assert.Equal(t, tt.low, LowMem)

			c := &Config{options: &Options{}}
			assert.Equal(t, tt.low, c.DisableTensorFlow())
			assert.Equal(t, tt.low, c.DisableFaces())
			assert.Equal(t, tt.low, c.DisableRaw())
		})
	}
}

// TestInitThumbs checks public size filtering, reverse order, and repeated initialization.
func TestInitThumbs(t *testing.T) {
	origNames, origSizes, origThumbs := thumb.Names, thumb.Sizes, Thumbs
	origCached, origOnDemand := thumb.SizeCached, thumb.SizeOnDemand
	t.Cleanup(func() {
		thumb.Names, thumb.Sizes, Thumbs = origNames, origSizes, origThumbs
		thumb.SizeCached, thumb.SizeOnDemand = origCached, origOnDemand
	})

	thumb.Names = []thumb.Name{"small", "private", "boundary", "large"}
	thumb.Sizes = thumb.SizeMap{
		"small":    {Width: 100, Height: 80, Public: true, Usage: "Small"},
		"private":  {Width: 150, Height: 150, Public: false},
		"boundary": {Width: 200, Height: 160, Public: true, Usage: "Boundary"},
		"large":    {Width: 300, Height: 240, Public: true, Usage: "Large"},
	}
	thumb.SizeCached, thumb.SizeOnDemand = 100, 200
	want := ThumbSizes{
		{Size: "boundary", Usage: "Boundary", Width: 200, Height: 160},
		{Size: "small", Usage: "Small", Width: 100, Height: 80},
	}

	t.Run("PublicSizesInReverseOrder", func(t *testing.T) {
		initThumbs()
		assert.Equal(t, want, Thumbs)
	})
	t.Run("RebuildWithoutDuplicates", func(t *testing.T) {
		initThumbs()
		initThumbs()
		assert.Equal(t, want, Thumbs)
	})
	t.Run("CachedLimit", func(t *testing.T) {
		thumb.SizeCached, thumb.SizeOnDemand = 200, 100
		initThumbs()
		assert.Equal(t, want, Thumbs)
	})
	t.Run("EmptyPresets", func(t *testing.T) {
		thumb.Names = nil
		initThumbs()
		assert.Empty(t, Thumbs)
	})
}

func TestNewConfig(t *testing.T) {
	ctx := CliTestContext()

	assert.True(t, ctx.IsSet("assets-path"))
	assert.False(t, ctx.Bool("debug"))

	c := NewConfig(ctx)

	assert.IsType(t, new(Config), c)
	assert.Equal(t, fs.Abs("../../assets"), c.AssetsPath())
	assert.False(t, c.Prod())
	assert.False(t, c.Debug())
	assert.False(t, c.ReadOnly())
	assert.Equal(t, Develop, c.Develop())
	assert.False(t, c.Experimental())
}

func TestConfig_CliApp(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		ctx := CliTestContext()
		c := &Config{cliCtx: ctx}
		assert.Same(t, ctx.App, c.CliApp())
	})
	t.Run("NoContext", func(t *testing.T) {
		assert.Nil(t, (&Config{}).CliApp())
	})
	t.Run("NilConfig", func(t *testing.T) {
		var c *Config
		assert.Nil(t, c.CliApp())
	})
}

func TestConfig_Prod(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.False(t, c.Prod())
	assert.False(t, c.Debug())
	assert.False(t, c.Trace())

	c.options.Prod = true
	c.options.Debug = true

	assert.True(t, c.Prod())
	assert.False(t, c.Debug())
	assert.False(t, c.Trace())

	c.options.Prod = false

	assert.True(t, c.Debug())
	assert.False(t, c.Trace())

	c.options.Debug = false

	assert.False(t, c.Debug())
	assert.False(t, c.Debug())
	assert.False(t, c.Trace())
}

func TestConfig_Name(t *testing.T) {
	c := NewConfig(CliTestContext())

	name := c.Name()
	assert.Equal(t, "PhotoPrism", name)
}

func TestConfig_About(t *testing.T) {
	c := NewConfig(CliTestContext())

	name := c.About()
	assert.Equal(t, "PhotoPrism®", name)
}

func TestConfig_Edition(t *testing.T) {
	c := NewConfig(CliTestContext())

	name := c.Edition()
	assert.NotEmpty(t, name)
}

func TestConfig_Version(t *testing.T) {
	c := NewConfig(CliTestContext())

	version := c.Version()
	assert.Equal(t, "0.0.0", version)
}

func TestConfig_VersionChecksum(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, uint32(0x2e5b4b86), c.VersionChecksum())
}

func TestConfig_Copyright(t *testing.T) {
	c := NewConfig(CliTestContext())

	copyright := c.Copyright()
	assert.Equal(t, "", copyright)
}

func TestConfig_OptionsYaml(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		assert.Contains(t, c.OptionsYaml(), "options.yml")
	})
	t.Run("ChangePath", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		assert.Contains(t, c.OptionsYaml(), "options.yml")
		c.options.ConfigPath = ProjectRoot + "/internal/config/testdata/"
		assert.Equal(t, ProjectRoot+"/internal/config/testdata/options.yml", c.OptionsYaml())
	})
	t.Run("PreferYamlExtension", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		tempDir := t.TempDir()
		c.options.ConfigPath = tempDir
		c.options.OptionsYaml = ""

		yamlPath := filepath.Join(tempDir, "options"+fs.ExtYaml)
		if err := os.WriteFile(yamlPath, []byte("foo: bar\n"), fs.ModeFile); err != nil {
			t.Fatalf("write %s: %v", yamlPath, err)
		}

		assert.Equal(t, yamlPath, c.OptionsYaml())
	})
}

func TestConfig_PIDFilename(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Contains(t, c.PIDFilename(), "/storage/testdata/photoprism.pid")
}

func TestConfig_LogFilename(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Contains(t, c.LogFilename(), "/storage/testdata/photoprism.log")
}

func TestConfig_DetachServer(t *testing.T) {
	c := NewConfig(CliTestContext())

	detachServer := c.DetachServer()
	assert.Equal(t, false, detachServer)
}

func TestConfig_OriginalsPath(t *testing.T) {
	c := NewConfig(CliTestContext())

	result := c.OriginalsPath()
	assert.True(t, strings.HasPrefix(result, "/"))
	assert.True(t, strings.HasSuffix(result, "/storage/testdata/originals"))
}

func TestConfig_ImportPath(t *testing.T) {
	c := NewConfig(CliTestContext())
	c.AssertTestData(t)

	assert.Equal(t, ProjectRoot+"/storage/testdata/import", c.ImportPath())
	result := c.ImportPath()
	assert.True(t, strings.HasPrefix(result, "/"))
	assert.True(t, strings.HasSuffix(result, "/storage/testdata/import"))

	c.options.ImportPath = ""
	if s := c.ImportPath(); s != "" && s != "/photoprism/import" {
		t.Errorf("unexpected import path: %s", s)
	}

	c.options.ImportPath = result
}

func TestConfig_CachePath(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.True(t, strings.HasSuffix(c.CachePath(), "storage/testdata/cache"))
}

func TestConfig_MediaCachePath(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.True(t, strings.HasPrefix(c.MediaCachePath(), "/"))
	assert.True(t, strings.HasSuffix(c.MediaCachePath(), "storage/testdata/cache/media"))
}

func TestConfig_MediaFileCachePath(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, c.MediaCachePath(), c.MediaFileCachePath(""))
	assert.Equal(t, filepath.Join(c.MediaCachePath(), "a"), c.MediaFileCachePath("a"))
	assert.Equal(t, filepath.Join(c.MediaCachePath(), "0", "b", "5"), c.MediaFileCachePath("0b57b50fe3f6d12bbbf5f1abda3ebcc8bb5ebcee"))
}

func TestConfig_ThumbCachePath(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.True(t, strings.HasPrefix(c.ThumbCachePath(), "/"))
	assert.True(t, strings.HasSuffix(c.ThumbCachePath(), "storage/testdata/cache/thumbnails"))
}

func TestConfig_AdminUser(t *testing.T) {
	c := NewConfig(CliTestContext())

	c.options.AdminUser = "foo  "
	assert.Equal(t, "foo", c.AdminUser())
	c.options.AdminUser = "  Admin"
	assert.Equal(t, "admin", c.AdminUser())

	t.Run("NotASCII", func(t *testing.T) {
		hook := captureVisionSystemLog(t)
		c.options.AdminUser = "Adminé"

		assert.Equal(t, "admin", c.AdminUser())
		require.NotNil(t, hook.LastEntry())
		assert.Equal(t, logrus.WarnLevel, hook.LastEntry().Level)
		assert.Equal(t, "config: admin user › username may only contain ASCII characters, value ignored", hook.LastEntry().Message)

		hook.Reset()
		assert.Equal(t, "admin", c.AdminUser())
		assert.Nil(t, hook.LastEntry())

		c.options.AdminUser = "\u212Aate"
		assert.Equal(t, "admin", c.AdminUser())
		require.NotNil(t, hook.LastEntry())
	})
}

func TestConfig_AdminInitName(t *testing.T) {
	c := NewConfig(CliTestContext())

	t.Run("Configured", func(t *testing.T) {
		c.options.AdminUser = " Jane "
		assert.Equal(t, "jane", c.AdminInitName())
	})
	t.Run("Unset", func(t *testing.T) {
		c.options.AdminUser = ""
		assert.Equal(t, "admin", c.AdminInitName())
	})
	t.Run("NotASCII", func(t *testing.T) {
		captureVisionSystemLog(t)
		c.options.AdminUser = "Jürgen"
		assert.Equal(t, "", c.AdminInitName())
		assert.Equal(t, "admin", c.AdminUser())
		assert.Equal(t, "", c.AdminInitName())
	})
}

func TestConfig_SamplesPath(t *testing.T) {
	c := NewConfig(CliTestContext())

	path := c.SamplesPath()
	assert.Equal(t, ProjectRoot+"/assets/samples", path)
}

func TestConfig_TemplatesPath(t *testing.T) {
	c := NewConfig(CliTestContext())

	path := c.TemplatesPath()
	assert.Equal(t, ProjectRoot+"/assets/templates", path)
}

func TestConfig_CustomTemplatesPath(t *testing.T) {
	c := NewConfig(CliTestContext())

	path := c.CustomTemplatesPath()
	assert.Equal(t, "", path)
}

func TestConfig_TemplatesFiles(t *testing.T) {
	c := NewConfig(CliTestContext())

	files := c.TemplateFiles()

	t.Logf("TemplateFiles: %#v", files)
}

func TestConfig_StaticPath(t *testing.T) {
	c := NewConfig(CliTestContext())

	path := c.StaticPath()
	assert.Equal(t, ProjectRoot+"/assets/static", path)
}

func TestConfig_StaticFile(t *testing.T) {
	c := NewConfig(CliTestContext())

	path := c.StaticFile("video/404.mp4")
	assert.Equal(t, ProjectRoot+"/assets/static/video/404.mp4", path)

	path = c.StaticFile("/img/logo.png")
	assert.Equal(t, filepath.Join(c.StaticPath(), "img/logo.png"), path)
}

func TestConfig_StaticBuildPath(t *testing.T) {
	c := NewConfig(CliTestContext())

	path := c.StaticBuildPath()
	assert.Equal(t, ProjectRoot+"/assets/static/build", path)
}

func TestConfig_StaticBuildFile(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, filepath.Join(c.StaticBuildPath(), fs.SwJsFile), c.StaticBuildFile(fs.SwJsFile))
	assert.Equal(t, filepath.Join(c.StaticBuildPath(), "chunk/app.js"), c.StaticBuildFile("chunk/app.js"))
}

func TestConfig_StaticImgPath(t *testing.T) {
	c := NewConfig(CliTestContext())

	result := c.StaticImgPath()
	assert.Equal(t, ProjectRoot+"/assets/static/img", result)
}

func TestConfig_StaticImgFile(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, filepath.Join(c.StaticImgPath(), "favicon.ico"), c.StaticImgFile("favicon.ico"))
	assert.Equal(t, filepath.Join(c.StaticImgPath(), "wallpapers/default.jpg"), c.StaticImgFile("/wallpapers/default.jpg"))
}

func TestConfig_ThemePath(t *testing.T) {
	c := NewConfig(CliTestContext())

	assert.Equal(t, ProjectRoot+"/storage/testdata/config/theme", c.ThemePath())
	c.SetThemePath("testdata/static/img/wallpaper")
	assert.Equal(t, ProjectRoot+"/internal/config/testdata/static/img/wallpaper", c.ThemePath())
	c.SetThemePath("")
	assert.Equal(t, ProjectRoot+"/storage/testdata/config/theme", c.ThemePath())
}

func TestConfig_Serial(t *testing.T) {
	c := TestConfig() // Use complete test context, as NewConfig may not have the required file.

	result := c.Serial()

	t.Logf("Serial: %s", result)

	assert.NotEmpty(t, result)
}

// TestReadSerialFile checks stored serial validation.
func TestReadSerialFile(t *testing.T) {
	valid := rnd.GenerateUID(serialPrefix)
	// write creates a serial fixture and returns its path.
	write := func(t *testing.T, data string) string {
		t.Helper()
		fileName := filepath.Join(t.TempDir(), fs.SerialFile)
		require.NoError(t, os.WriteFile(fileName, []byte(data), fs.ModeSecretFile))
		return fileName
	}
	t.Run("Valid", func(t *testing.T) {
		assert.Equal(t, valid, readSerialFile(write(t, valid)))
	})
	t.Run("TrailingNewline", func(t *testing.T) {
		// A stray newline must not discard the serial, as that would rotate the derived preview token.
		assert.Equal(t, valid, readSerialFile(write(t, valid+"\n")))
	})
	t.Run("Missing", func(t *testing.T) {
		assert.Empty(t, readSerialFile(filepath.Join(t.TempDir(), fs.SerialFile)))
	})
	t.Run("Truncated", func(t *testing.T) {
		assert.Empty(t, readSerialFile(write(t, valid[:8])))
	})
	t.Run("WrongPrefix", func(t *testing.T) {
		assert.Empty(t, readSerialFile(write(t, "a"+valid[1:])))
	})
	t.Run("NotAlnum", func(t *testing.T) {
		assert.Empty(t, readSerialFile(write(t, "z!!!!!!!!!!!!!!!")))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Empty(t, readSerialFile(write(t, "")))
	})
}

// TestConfig_InitSerial checks serial creation and backup recovery.
func TestConfig_InitSerial(t *testing.T) {
	t.Run("GeneratesAndPersists", func(t *testing.T) {
		c := NewMinimalTestConfig(t.TempDir())
		require.NoError(t, c.CreateDirectories())
		require.NoError(t, c.InitSerial())
		serial := c.Serial()
		assert.True(t, rnd.IsUID(serial, serialPrefix))
		// Written to the storage path and mirrored to the backup path, both readable back.
		assert.Equal(t, serial, readSerialFile(filepath.Join(c.StoragePath(), "serial")))
		assert.Equal(t, serial, readSerialFile(c.BackupPath(fs.SerialFile)))
		// Stable across calls: an existing serial is never regenerated.
		require.NoError(t, c.InitSerial())
		assert.Equal(t, serial, c.Serial())
	})
	t.Run("RecoversFromBackup", func(t *testing.T) {
		c := NewMinimalTestConfig(t.TempDir())
		require.NoError(t, c.CreateDirectories())
		require.NoError(t, c.InitSerial())
		serial := c.Serial()
		// Losing the storage copy must not change the serial, or every preview URL would break.
		require.NoError(t, os.Remove(filepath.Join(c.StoragePath(), fs.SerialFile)))
		c.serial = ""
		assert.Equal(t, serial, c.Serial())
	})
	t.Run("BackupFailureIsNotFatal", func(t *testing.T) {
		c := NewMinimalTestConfig(t.TempDir())
		require.NoError(t, c.CreateDirectories())
		// Block the backup copy by putting a directory where the file belongs; startup must continue,
		// since the backup only adds redundancy.
		require.NoError(t, os.MkdirAll(c.BackupPath(fs.SerialFile), fs.ModeDir))
		assert.NoError(t, c.InitSerial())
		assert.True(t, rnd.IsUID(c.Serial(), serialPrefix))
	})
}

func TestConfig_reportDownloadTokenOptions(t *testing.T) {
	// capture swaps the console-only system logger for a buffer, so the assertions do not depend on the
	// application log level or on what another test left behind.
	capture := func(t *testing.T) *bytes.Buffer {
		t.Helper()
		var buf bytes.Buffer
		logger := logrus.New()
		logger.Out = &buf
		logger.SetLevel(logrus.InfoLevel)
		origLog := event.SystemLog
		event.SystemLog = logger
		t.Cleanup(func() { event.SystemLog = origLog })
		return &buf
	}
	newConfig := func(downloadToken string, public bool) *Config {
		c := NewMinimalTestConfig(t.TempDir())
		c.options.Public = public
		c.options.Demo = false
		c.options.DownloadToken = downloadToken
		return c
	}
	t.Run("StaticTokenConfigured", func(t *testing.T) {
		buf := capture(t)
		newConfig("static-download-token", false).reportDownloadTokenOptions()
		// Reported at warning level so it stands out in an operator's log, and named after the option so
		// it can be traced back to the setting that caused it.
		assert.Contains(t, buf.String(), "level=warning")
		assert.Contains(t, buf.String(), "config: download-token")
		assert.Contains(t, buf.String(), "without identifying a session")
	})
	t.Run("NotConfigured", func(t *testing.T) {
		buf := capture(t)
		newConfig("", false).reportDownloadTokenOptions()
		assert.Empty(t, buf.String())
	})
	t.Run("PublicMode", func(t *testing.T) {
		// Nothing is scoped in public mode, so the trade-off does not apply.
		buf := capture(t)
		newConfig("static-download-token", true).reportDownloadTokenOptions()
		assert.Empty(t, buf.String())
	})
	t.Run("MaxAgeBelowMinimum", func(t *testing.T) {
		buf := capture(t)
		c := newConfig("", false)
		c.options.DownloadTokenMaxAge = 60
		c.reportDownloadTokenOptions()
		// Names both the configured value and the floor it was raised to, so the operator can see what
		// the instance actually uses; the clamp itself is covered by TestConfig_DownloadTokenMaxAge.
		assert.Contains(t, buf.String(), "config: download-token-maxage")
		assert.Contains(t, buf.String(), "60s is below the 900s minimum")
	})
}

func TestConfig_reportDevelopMode(t *testing.T) {
	develop := Develop
	t.Cleanup(func() { Develop = develop })

	// report returns the system log output of reportDevelopMode for the build flag, environment, command and test mode.
	report := func(t *testing.T, build bool, env string, starting, test bool) string {
		t.Helper()
		var buf bytes.Buffer
		logger := logrus.New()
		logger.Out = &buf
		logger.SetLevel(logrus.InfoLevel)
		origLog := event.SystemLog
		event.SystemLog = logger
		t.Cleanup(func() { event.SystemLog = origLog })

		Develop = build
		t.Setenv(EnvVar(EnvDevelop), env)
		c := NewMinimalTestConfig(t.TempDir())
		c.options.Test = test
		c.SetStarting(starting)
		c.reportDevelopMode()

		return buf.String()
	}

	t.Run("ReleaseBuild", func(t *testing.T) {
		out := report(t, false, "true", true, false)
		assert.Contains(t, out, "level=warning")
		assert.Contains(t, out, "config: develop › development mode is enabled in a release build")
	})
	t.Run("TestMode", func(t *testing.T) {
		out := report(t, false, "", true, true)
		assert.Contains(t, out, "level=warning")
		assert.Contains(t, out, "config: test › test mode is enabled in a release build")
	})
	t.Run("DevelopAndTestMode", func(t *testing.T) {
		out := report(t, false, "true", true, true)
		assert.Contains(t, out, "config: develop › development mode is enabled in a release build")
		assert.NotContains(t, out, "test mode is enabled")
	})
	t.Run("DevelopBuild", func(t *testing.T) {
		assert.Empty(t, report(t, true, "true", true, true))
	})
	t.Run("NotSet", func(t *testing.T) {
		assert.Empty(t, report(t, false, "", true, false))
	})
	t.Run("NotStarting", func(t *testing.T) {
		assert.Empty(t, report(t, false, "true", false, true))
	})
}

func TestConfig_SerialChecksum(t *testing.T) {
	c := NewConfig(CliTestContext())

	serial := "zr2g80wvjmm1zwzg"
	expected := "c7dcdb1c"

	c.serial = serial

	result := c.SerialChecksum()

	// t.Logf("Serial: %s", c.serial)
	// t.Logf("SerialChecksum: %s", result)

	assert.NotEmpty(t, result)
	assert.Equal(t, expected, result)
}

func TestConfig_Public(t *testing.T) {
	c := NewConfig(CliTestContext())

	c.options.Demo = false
	c.options.Public = false
	c.options.AuthMode = "public"

	assert.True(t, c.Public())

	c.options.Demo = true
	c.options.Public = false
	c.options.AuthMode = "public"

	assert.True(t, c.Public())

	c.options.Demo = true
	c.options.Public = true
	c.options.AuthMode = "public"

	assert.True(t, c.Public())

	c.options.Demo = false
	c.options.Public = false
	c.options.AuthMode = "other"

	assert.False(t, c.Public())

	c.options.Demo = false
	c.options.Public = false
	c.options.AuthMode = "password"

	assert.False(t, c.Public())

	c.options.Demo = false
	c.options.Public = true
	c.options.AuthMode = "password"

	assert.True(t, c.Public())

	c.options.Demo = true
	c.options.Public = false
	c.options.AuthMode = "password"

	assert.True(t, c.Public())
}

func TestConfig_Auth(t *testing.T) {
	c := NewConfig(CliTestContext())

	c.options.Demo = false
	c.options.Public = false
	c.options.AuthMode = "public"

	assert.False(t, c.Auth())

	c.options.Demo = true
	c.options.Public = false
	c.options.AuthMode = "public"

	assert.False(t, c.Auth())

	c.options.Demo = true
	c.options.Public = true
	c.options.AuthMode = "public"

	assert.False(t, c.Auth())

	c.options.Demo = false
	c.options.Public = false
	c.options.AuthMode = "other"

	assert.True(t, c.Auth())

	c.options.Demo = false
	c.options.Public = false
	c.options.AuthMode = "password"

	assert.True(t, c.Auth())

	c.options.Demo = false
	c.options.Public = true
	c.options.AuthMode = "password"

	assert.False(t, c.Auth())

	c.options.Demo = true
	c.options.Public = false
	c.options.AuthMode = "password"

	assert.False(t, c.Auth())
}

func TestConfigOptions(t *testing.T) {
	c := NewConfig(CliTestContext())
	r := c.Options()

	assert.False(t, r.DisableExifTool)
	assert.Equal(t, r.AutoImport, 7200)
	assert.Equal(t, r.AutoIndex, -1)

	c.options = nil
	r2 := c.Options()

	assert.Equal(t, r2.AutoImport, 0)
	assert.Equal(t, r2.AutoIndex, 0)
}

// TestConfig_SaveOptionsPatchAppliesOnlyThePatch pins that writing one option does not import
// every other key the file holds over options a flag or another writer provided for this run.
// Reading the file back is how recording a face model came to replace a live database
// configuration, which surfaces as a hang rather than an error: the DSN never resolves and the
// connection is retried instead of failing.
func TestConfig_SaveOptionsPatchAppliesOnlyThePatch(t *testing.T) {
	tempCfg := t.TempDir()
	c := NewConfig(CliTestContext())
	c.options.ConfigPath = tempCfg
	c.options.OptionsYaml = filepath.Join(tempCfg, "options.yml")

	seed := Values{"DatabaseDriver": "mysql", "DatabaseServer": "database:3306"}
	b, err := yaml.Marshal(seed)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(c.OptionsYaml(), b, fs.ModeFile))

	c.options.DatabaseDriver = "sqlite3"
	c.options.DatabaseServer = ""

	wrote, err := c.SaveOptionsPatch(Values{"FaceModel": "sface"})
	require.NoError(t, err)
	require.True(t, wrote)

	assert.Equal(t, "sface", c.options.FaceModel, "the patched key must be applied")
	assert.Equal(t, "sqlite3", c.options.DatabaseDriver, "an unpatched key must not be read back")
	assert.Empty(t, c.options.DatabaseServer)
}

// TestConfig_SaveOptionsPatchTypesValues pins that an integer option persists as an integer,
// so that the file and the running configuration cannot end up holding different numbers.
func TestConfig_SaveOptionsPatchTypesValues(t *testing.T) {
	newTestConfig := func(t *testing.T) *Config {
		t.Helper()

		tempCfg := t.TempDir()
		c := NewConfig(CliTestContext())
		c.options.ConfigPath = tempCfg
		c.options.OptionsYaml = filepath.Join(tempCfg, "options.yml")

		return c
	}

	t.Run("Success", func(t *testing.T) {
		c := newTestConfig(t)

		wrote, err := c.SaveOptionsPatch(Values{"JpegQuality": 85.61960784313726})
		require.NoError(t, err)
		require.True(t, wrote)

		assert.Equal(t, 86, c.options.JpegQuality)

		b, err := os.ReadFile(c.OptionsYaml())
		require.NoError(t, err)
		assert.Contains(t, string(b), "JpegQuality: 86")
		assert.NotContains(t, string(b), "85.61960784313726")

		// The value must survive a reload as the number that was written.
		values := Values{}
		require.NoError(t, yaml.Unmarshal(b, &values))
		assert.EqualValues(t, 86, values["JpegQuality"])
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		c := newTestConfig(t)

		wrote, err := c.SaveOptionsPatch(Values{"JpegQuality": math.NaN()})
		assert.ErrorIs(t, err, ErrInvalidOptionValue)
		assert.False(t, wrote)
		assert.NoFileExists(t, c.OptionsYaml(), "a rejected patch must not write the file")
	})
}

func TestConfig_saveOptionsPatch(t *testing.T) {
	newTestOptions := func(t *testing.T) *Config {
		t.Helper()

		c := NewConfig(CliTestContext())
		c.options.ConfigPath = t.TempDir()
		c.options.OptionsYaml = filepath.Join(c.options.ConfigPath, "options.yml")

		b, err := yaml.Marshal(Values{"FaceModel": "facenet", "SiteUrl": "https://photos.example.com/"})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(c.OptionsYaml(), b, fs.ModeFile))

		return c
	}

	readOptions := func(t *testing.T, c *Config) map[string]any {
		t.Helper()
		content, err := os.ReadFile(c.OptionsYaml())
		require.NoError(t, err)

		var merged map[string]any
		require.NoError(t, yaml.Unmarshal(content, &merged))

		return merged
	}

	t.Run("PatchAndRemove", func(t *testing.T) {
		c := newTestOptions(t)
		wrote, removed, err := c.saveOptionsPatch(Values{"SiteTitle": "Example"}, "FaceModel", "DatabaseDSN")
		require.NoError(t, err)
		assert.True(t, wrote)
		assert.Equal(t, []string{"FaceModel"}, removed)

		merged := readOptions(t, c)
		assert.NotContains(t, merged, "FaceModel")
		assert.Equal(t, "Example", merged["SiteTitle"])
		assert.Equal(t, "Example", c.options.SiteTitle)
	})
	t.Run("RemoveOnly", func(t *testing.T) {
		c := newTestOptions(t)
		wrote, removed, err := c.saveOptionsPatch(nil, "FaceModel")
		require.NoError(t, err)
		assert.True(t, wrote)
		assert.Equal(t, []string{"FaceModel"}, removed)
		assert.NotContains(t, readOptions(t, c), "FaceModel")
	})
	t.Run("Unchanged", func(t *testing.T) {
		c := newTestOptions(t)
		wrote, removed, err := c.saveOptionsPatch(Values{"SiteUrl": "https://photos.example.com/"}, "DatabaseDSN")
		require.NoError(t, err)
		assert.False(t, wrote)
		assert.Empty(t, removed)
		wrote, removed, err = c.saveOptionsPatch(nil)
		require.NoError(t, err)
		assert.False(t, wrote)
		assert.Empty(t, removed)
	})
}

func TestConfig_Starting(t *testing.T) {
	ctx := CliTestContext()
	ctx.Command = &cli.Command{Name: "start"}
	assert.True(t, NewConfig(ctx).Starting())

	c := NewConfig(CliTestContext())
	assert.False(t, c.Starting())
	c.SetStarting(true)
	assert.True(t, c.Starting())
	c.SetStarting(false)
	assert.False(t, c.Starting())

	var nilConfig *Config
	nilConfig.SetStarting(true)
	assert.False(t, nilConfig.Starting())
}

func TestConfig_StartReport(t *testing.T) {
	// startReport runs a start command whose -c/--config flag shares its names with the global config path.
	startReport := func(t *testing.T, args ...string) (report bool) {
		t.Helper()

		app := cli.NewApp()
		app.Flags = []cli.Flag{&cli.StringFlag{Name: "config-path", Aliases: []string{"config", "c"}}}
		action := func(ctx *cli.Context) error {
			report = NewConfig(ctx).StartReport()
			return nil
		}
		app.Commands = []*cli.Command{
			{Name: "start", Aliases: []string{"up"}, Flags: []cli.Flag{&cli.BoolFlag{Name: "config", Aliases: []string{"c"}}}, Action: action},
			{Name: "index", Action: action},
		}

		require.NoError(t, app.Run(append([]string{"photoprism"}, args...)))

		return report
	}

	configPath := t.TempDir()

	t.Run("Report", func(t *testing.T) {
		assert.True(t, startReport(t, "start", "--config"))
		assert.True(t, startReport(t, "up", "-c"))
		assert.True(t, startReport(t, "--config-path", configPath, "start", "-c"))
	})
	t.Run("Server", func(t *testing.T) {
		assert.False(t, startReport(t, "start"))
		assert.False(t, startReport(t, "--config", configPath, "start"))
		assert.False(t, startReport(t, "-c", configPath, "up"))
	})
	t.Run("OtherCommand", func(t *testing.T) {
		assert.False(t, startReport(t, "-c", configPath, "index"))
	})
	t.Run("Setter", func(t *testing.T) {
		c := NewConfig(CliTestContext())
		assert.False(t, c.StartReport())
		c.SetStartReport(true)
		assert.True(t, c.StartReport())
		c.SetStartReport(false)
		assert.False(t, c.StartReport())

		var nilConfig *Config
		nilConfig.SetStartReport(true)
		assert.False(t, nilConfig.StartReport())
	})
}

func TestConfig_DeleteOptionsPatch(t *testing.T) {
	newTestOptions := func(t *testing.T, values Values) *Config {
		t.Helper()

		tempCfg := t.TempDir()
		c := NewConfig(CliTestContext())
		c.options.ConfigPath = tempCfg
		c.options.OptionsYaml = filepath.Join(tempCfg, "options.yml")

		b, err := yaml.Marshal(values)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(c.OptionsYaml(), b, fs.ModeFile))

		return c
	}

	t.Run("Success", func(t *testing.T) {
		// Removing a key restores the default, which writing an empty value does not: the loader
		// cannot tell an option that was cleared from one that was set to nothing.
		c := newTestOptions(t, Values{"FaceModel": "facenet", "SiteUrl": "https://photos.example.com/"})

		wrote, err := c.DeleteOptionsPatch("FaceModel")
		require.NoError(t, err)
		assert.True(t, wrote)

		content, readErr := os.ReadFile(c.OptionsYaml())
		require.NoError(t, readErr)

		var merged map[string]any
		require.NoError(t, yaml.Unmarshal(content, &merged))
		assert.NotContains(t, merged, "FaceModel")
		assert.Equal(t, "https://photos.example.com/", merged["SiteUrl"])
	})
	t.Run("KeyNotPresent", func(t *testing.T) {
		c := newTestOptions(t, Values{"SiteUrl": "https://photos.example.com/"})

		wrote, err := c.DeleteOptionsPatch("FaceModel")
		require.NoError(t, err)
		assert.False(t, wrote, "a file that would not change must not be rewritten")
	})
	t.Run("MissingFileCreatesNothing", func(t *testing.T) {
		// A helper that removes a setting must not leave a directory tree behind as its only
		// effect, which reading the file through loadOptionsYAML would do.
		c := NewConfig(CliTestContext())
		c.options.ConfigPath = filepath.Join(t.TempDir(), "absent")
		c.options.OptionsYaml = filepath.Join(c.options.ConfigPath, "options.yml")

		wrote, err := c.DeleteOptionsPatch("FaceModel")

		require.NoError(t, err)
		assert.False(t, wrote)
		assert.NoDirExists(t, c.options.ConfigPath)
	})
	t.Run("NoKeys", func(t *testing.T) {
		c := newTestOptions(t, Values{"SiteUrl": "https://photos.example.com/"})

		wrote, err := c.DeleteOptionsPatch()
		assert.NoError(t, err)
		assert.False(t, wrote)
	})
	t.Run("UnreadableFile", func(t *testing.T) {
		c := newTestOptions(t, Values{"FaceModel": "facenet"})
		require.NoError(t, os.WriteFile(c.OptionsYaml(), []byte("\tnot: [yaml"), fs.ModeFile))

		_, err := c.DeleteOptionsPatch("FaceModel")
		assert.Error(t, err)
	})
	t.Run("NilConfig", func(t *testing.T) {
		wrote, err := (*Config)(nil).DeleteOptionsPatch("FaceModel")
		assert.NoError(t, err)
		assert.False(t, wrote)
	})
}

// TestConfig_SaveOptionsPatchSizeLimit checks that a patch is not saved or applied if the options file
// would exceed the size it can be read with.
func TestConfig_SaveOptionsPatchSizeLimit(t *testing.T) {
	tempCfg := t.TempDir()
	c := NewConfig(CliTestContext())
	c.options.ConfigPath = tempCfg
	c.options.OptionsYaml = filepath.Join(tempCfg, "options.yml")

	seed, err := yaml.Marshal(Values{"SiteCaption": strings.Repeat("c", optionsFileMaxBytes-1000)})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(c.OptionsYaml(), seed, fs.ModeFile))
	c.options.SiteDescription = "unchanged"

	_, err = c.SaveOptionsPatch(Values{"SiteDescription": strings.Repeat("d", 2000)})
	require.ErrorIs(t, err, ErrOptionsTooLarge)
	assert.Equal(t, "unchanged", c.options.SiteDescription)

	b, err := os.ReadFile(c.OptionsYaml())
	require.NoError(t, err)
	assert.Equal(t, seed, b)

	wrote, err := c.SaveOptionsPatch(Values{"SiteDescription": "short"})
	require.NoError(t, err)
	assert.True(t, wrote)
	assert.Equal(t, "short", c.options.SiteDescription)
}

// TestNewConfig_OptionsFileTooLarge checks that an options file that is too large to read is reported
// as an error, since none of its values apply.
func TestNewConfig_OptionsFileTooLarge(t *testing.T) {
	tempCfg := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(tempCfg, "options.yml"),
		[]byte("SiteCaption: "+strings.Repeat("c", optionsFileMaxBytes)+"\n"), fs.ModeFile))

	ctx := CliTestContext()
	require.NoError(t, ctx.Set("config-path", tempCfg))
	hook := captureLog(t)
	c := NewConfig(ctx)

	assert.NotContains(t, c.SiteCaption(), "ccc")

	var logged bool

	for _, entry := range hook.AllEntries() {
		if strings.Contains(entry.Message, "file too large") {
			logged = true
			assert.Equal(t, logrus.ErrorLevel, entry.Level)
		}
	}

	assert.True(t, logged, "expected the ignored options file to be logged")
}

func TestConfig_Propagate_AlbumOrders(t *testing.T) {
	album, moment, state := entity.DefaultOrderAlbum, entity.DefaultOrderMoment, entity.DefaultOrderState
	t.Cleanup(func() {
		entity.DefaultOrderAlbum, entity.DefaultOrderMoment, entity.DefaultOrderState = album, moment, state
	})

	c := NewConfig(CliTestContext())
	orders := c.Settings().Albums.Order
	t.Cleanup(func() { c.Settings().Albums.Order = orders })

	c.Settings().Albums.Order.Album = "oldest"
	c.Settings().Albums.Order.Moment = "title-asc"
	c.Settings().Albums.Order.State = "-asc"
	c.Propagate()

	assert.Equal(t, "newest-desc", entity.DefaultOrderAlbum)
	assert.Equal(t, "title", entity.DefaultOrderMoment)
	assert.Equal(t, state, entity.DefaultOrderState)
	assert.Equal(t, "oldest", c.Settings().Albums.Order.Album)
}
