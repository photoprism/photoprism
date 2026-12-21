package testconfig

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
)

// CleanupTestRemoveOriginalsSidecar recreates the empty OriginalsPath, SidecarPath and CachePath
func CleanupTestRemoveOriginalsSidecar(t testing.TB) {
	t.Helper()
	t.Cleanup(func() {
		c := config.TestConfig()
		op := c.OriginalsPath()
		require.NoError(t, os.RemoveAll(op))
		sp := c.SidecarPath()
		require.NoError(t, os.RemoveAll(sp))
		cp := c.CachePath()
		require.NoError(t, os.RemoveAll(cp))
		require.NoError(t, c.CreateDirectories())
	})
}

// CleanupTestResetOptionPreviewToken reverts the PreviewToken option on test exit in the config provided.
func CleanupTestResetOptionPreviewToken(t testing.TB, c *config.Config) {
	t.Helper()
	conf := c
	origPreviewToken := conf.Options().PreviewToken
	t.Cleanup(func() {
		conf.Options().PreviewToken = origPreviewToken
	})
}

// CleanupTestResetOptionAuthMode reverts the AuthMode option on test exit in the config provided.
func CleanupTestResetOptionAuthMode(t testing.TB, c *config.Config) {
	t.Helper()
	conf := c
	saveAuthMode := conf.Options().AuthMode
	t.Cleanup(func() {
		conf.SetAuthMode(saveAuthMode)
	})
}

// CleanupTestResetAllOptions reverts config.Options and resets the auth mode.
func CleanupTestResetAllOptions(t testing.TB, conf *config.Config) {
	t.Helper()
	options := *conf.Options()
	mode := conf.AuthMode()
	t.Cleanup(func() {
		*conf.Options() = options
		conf.SetAuthMode(mode)
	})
}

// CleanupTestResetNamedFeatures reverts the named features to their original values.
func CleanupTestResetNamedFeatures(t testing.TB, conf *config.Config, names ...string) {
	t.Helper()
	features := conf.Settings().Features
	var origImport, origUpload bool
	for _, name := range names {
		switch name {
		case "Import":
			origImport = features.Import
		case "Upload":
			origUpload = features.Upload
		default:
			t.Fatalf("name %s is not supported", name)
		}
	}
	t.Cleanup(func() {
		for _, name := range names {
			switch name {
			case "Import":
				conf.Settings().Features.Import = origImport
			case "Upload":
				conf.Settings().Features.Upload = origUpload
			}
		}
	})
}

// CleanupTestResetNamedOptions reverts the named options to their original values.
func CleanupTestResetNamedOptions(t testing.TB, conf *config.Config, names ...string) {
	t.Helper()
	options := conf.Options()
	var origPreviewToken, origNodeRole, origJoinToken, origDatabaseProvisionDSN, origClusterCIDR, origCustomThemePath, origOriginalsPath, origUploadAllow,
		origDatabaseName, origDatabaseServer, origDatabaseUser, origDatabasePassword string
	var origUploadNSFW, origUploadArchives bool
	for _, name := range names {
		switch name {
		case "PreviewToken":
			origPreviewToken = options.PreviewToken
		case "NodeRole":
			origNodeRole = options.NodeRole
		case "JoinToken":
			origJoinToken = options.JoinToken
		case "DatabaseProvisionDSN":
			origDatabaseProvisionDSN = options.DatabaseProvisionDSN
		case "DatabaseName":
			origDatabaseName = options.DatabaseName
		case "DatabaseServer":
			origDatabaseServer = options.DatabaseServer
		case "DatabaseUser":
			origDatabaseUser = options.DatabaseUser
		case "DatabasePassword":
			origDatabasePassword = options.DatabasePassword
		case "ClusterCIDR":
			origClusterCIDR = options.ClusterCIDR
		case "UploadNSFW":
			origUploadNSFW = options.UploadNSFW
		case "UploadArchives":
			origUploadArchives = options.UploadArchives
		case "CustomThemePath":
			origCustomThemePath = options.CustomThemePath
		case "OriginalsPath":
			origOriginalsPath = options.OriginalsPath
		case "UploadAllow":
			origUploadAllow = options.UploadAllow
		default:
			t.Fatalf("name %s is not supported", name)
		}
	}

	t.Cleanup(func() {
		for _, name := range names {
			switch name {
			case "PreviewToken":
				options.PreviewToken = origPreviewToken
			case "NodeRole":
				options.NodeRole = origNodeRole
			case "JoinToken":
				options.JoinToken = origJoinToken
			case "DatabaseProvisionDSN":
				options.DatabaseProvisionDSN = origDatabaseProvisionDSN
			case "DatabaseName":
				options.DatabaseName = origDatabaseName
			case "DatabaseServer":
				options.DatabaseServer = origDatabaseServer
			case "DatabaseUser":
				options.DatabaseUser = origDatabaseUser
			case "DatabasePassword":
				options.DatabasePassword = origDatabasePassword
			case "ClusterCIDR":
				options.ClusterCIDR = origClusterCIDR
			case "UploadNSFW":
				options.UploadNSFW = origUploadNSFW
			case "UploadArchives":
				options.UploadArchives = origUploadArchives
			case "CustomThemePath":
				options.CustomThemePath = origCustomThemePath
			case "OriginalsPath":
				options.OriginalsPath = origOriginalsPath
			case "UploadAllow":
				options.UploadAllow = origUploadAllow
			}
		}
	})
}
