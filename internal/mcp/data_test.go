package mcp

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/config"
)

// TestBuildConfigOptions asserts that every non-hidden config flag
// surfaced by buildConfigOptions carries a section title, environment
// variable, and CLI flag.
func TestBuildConfigOptions(t *testing.T) {
	items := buildConfigOptions()
	require.NotEmpty(t, items, "buildConfigOptions must return items")

	for i, item := range items {
		require.NotEmpty(t, item.Environment, "item %d must have an environment variable", i)
		require.NotEmpty(t, item.CLIFlag, "item %d must have a CLI flag", i)
		require.NotEmpty(t, item.Section, "item %d (%s) must have a section", i, item.Environment)
	}
}

// TestBuildSearchFilters asserts that every search filter row surfaced
// by buildSearchFilters carries a filter name and type.
func TestBuildSearchFilters(t *testing.T) {
	items := buildSearchFilters()
	require.NotEmpty(t, items, "buildSearchFilters must return items")

	for i, item := range items {
		require.NotEmpty(t, item.Filter, "item %d must have a filter name", i)
		require.NotEmpty(t, item.Type, "item %d must have a type", i)
	}
}

// TestNormalizeEdition covers trimming, case-folding, and the empty-input
// fallback to "unknown" in normalizeEdition.
func TestNormalizeEdition(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"", "unknown"},
		{" ", "unknown"},
		{"CE", "ce"},
		{"pro", "pro"},
		{"  Plus  ", "plus"},
		{"Portal", "portal"},
	}

	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			require.Equal(t, tc.expected, normalizeEdition(tc.input))
		})
	}
}

// TestBuildConfigOptionsReturnsDocumentedDefaults pins the dataset contract behind
// photoprism://config-options and list_config_keys: rows carry the defaults compiled
// into the binary, never the runtime values an operator supplies. Each marker maps to
// one Secret-annotated flag whose Default must stay empty.
func TestBuildConfigOptionsReturnsDocumentedDefaults(t *testing.T) {
	const (
		adminMarker     = "TestBuildConfigOptionsReturnsDocumentedDefaults-admin"
		dbMarker        = "TestBuildConfigOptionsReturnsDocumentedDefaults-db"
		dsnMarker       = "user:TestBuildConfigOptionsReturnsDocumentedDefaults-dsn@tcp(localhost:4001)/photoprism"
		oidcMarker      = "TestBuildConfigOptionsReturnsDocumentedDefaults-oidc"
		joinMarker      = "TestBuildConfigOptionsReturnsDocumentedDefaults-join"
		downloadMarker  = "TestBuildConfigOptionsReturnsDocumentedDefaults-download"
		previewMarker   = "TestBuildConfigOptionsReturnsDocumentedDefaults-preview"
		visionMarker    = "TestBuildConfigOptionsReturnsDocumentedDefaults-vision"
		authMarker      = "TestBuildConfigOptionsReturnsDocumentedDefaults-auth"
		nodeMarker      = "TestBuildConfigOptionsReturnsDocumentedDefaults-node"
		proxyMarker     = "TestBuildConfigOptionsReturnsDocumentedDefaults-proxy"
		visionUrlMarker = "TestBuildConfigOptionsReturnsDocumentedDefaults-visionurl"
	)

	// Covers every flag that TestFlagsSecretAnnotation requires to set Secret.
	env := map[string]string{
		"PHOTOPRISM_ADMIN_PASSWORD":     adminMarker,
		"PHOTOPRISM_DATABASE_PASSWORD":  dbMarker,
		"PHOTOPRISM_DATABASE_DSN":       dsnMarker,
		"PHOTOPRISM_OIDC_SECRET":        oidcMarker,
		"PHOTOPRISM_JOIN_TOKEN":         joinMarker,
		"PHOTOPRISM_DOWNLOAD_TOKEN":     downloadMarker,
		"PHOTOPRISM_PREVIEW_TOKEN":      previewMarker,
		"PHOTOPRISM_VISION_KEY":         visionMarker,
		"PHOTOPRISM_AUTH_SECRET":        authMarker,
		"PHOTOPRISM_NODE_CLIENT_SECRET": nodeMarker,
		"PHOTOPRISM_HTTPS_PROXY":        "http://user:" + proxyMarker + "@proxy.example.com:3128",
		"PHOTOPRISM_VISION_URI":         "https://user:" + visionUrlMarker + "@vision.example.com/api/v1/vision",
	}

	for k, v := range env {
		t.Setenv(k, v)
	}

	app := cli.NewApp()
	app.Flags = config.Flags.Cli()
	app.Action = func(*cli.Context) error { return nil }
	require.NoError(t, app.Run([]string{"photoprism"}))

	items := buildConfigOptions()
	require.NotEmpty(t, items)

	markers := []string{adminMarker, dbMarker, dsnMarker, oidcMarker, joinMarker, downloadMarker, previewMarker, visionMarker, authMarker, nodeMarker, proxyMarker, visionUrlMarker}

	for _, item := range items {
		fields := []struct {
			name  string
			value string
		}{
			{"Environment", item.Environment},
			{"CLIFlag", item.CLIFlag},
			{"Default", item.Default},
			{"Description", item.Description},
		}

		for _, f := range fields {
			for _, marker := range markers {
				require.NotContains(t, f.value, marker,
					"item %s field %s echoed runtime value %q", item.Environment, f.name, marker)
			}
		}
	}

	expectEmpty := map[string]struct{}{
		"PHOTOPRISM_ADMIN_PASSWORD":     {},
		"PHOTOPRISM_DATABASE_PASSWORD":  {},
		"PHOTOPRISM_DATABASE_DSN":       {},
		"PHOTOPRISM_OIDC_SECRET":        {},
		"PHOTOPRISM_JOIN_TOKEN":         {},
		"PHOTOPRISM_DOWNLOAD_TOKEN":     {},
		"PHOTOPRISM_PREVIEW_TOKEN":      {},
		"PHOTOPRISM_VISION_KEY":         {},
		"PHOTOPRISM_AUTH_SECRET":        {},
		"PHOTOPRISM_NODE_CLIENT_SECRET": {},
	}

	for _, item := range items {
		// Match the exact env var, not a substring: PHOTOPRISM_DOWNLOAD_TOKEN is a prefix of
		// PHOTOPRISM_DOWNLOAD_TOKEN_MAXAGE (a non-secret lifetime that legitimately has a numeric default).
		if _, ok := expectEmpty[item.Environment]; !ok {
			continue
		}

		require.Empty(t, item.Default,
			"flag %s must surface an empty Default; got %q", item.Environment, item.Default)
	}
}

// TestEditionSupportFor exercises the tag-to-edition mapping that drives
// the edition_support hint returned by list_config_keys, including the
// "unknown" short-circuit and the priority order (portal > pro > plus >
// essentials > all).
func TestEditionSupportFor(t *testing.T) {
	tests := []struct {
		name           string
		tags           []string
		currentEdition string
		expected       string
	}{
		{"NoTags", nil, "ce", "all"},
		{"EmptyTags", []string{}, "ce", "all"},
		{"Portal", []string{"portal"}, "pro", "portal"},
		{"Pro", []string{"pro"}, "pro", "pro"},
		{"Plus", []string{"plus"}, "pro", "plus"},
		{"Essentials", []string{"essentials"}, "pro", "essentials"},
		{"UnknownEdition", []string{"pro"}, "unknown", "unknown"},
		{"UnrelatedTag", []string{"sponsor"}, "ce", "all"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			option := ConfigOption{Tags: tc.tags}
			require.Equal(t, tc.expected, editionSupportFor(option, tc.currentEdition))
		})
	}
}

// TestBuildConfigOptionsRedactsUrlDefaults checks that a URL default with credentials is published masked.
func TestBuildConfigOptionsRedactsUrlDefaults(t *testing.T) {
	const marker = "TestBuildConfigOptionsRedactsUrlDefaults"

	flags := config.Flags
	t.Cleanup(func() { config.Flags = flags })

	config.Flags = append(append(config.CliFlags{}, flags...), config.CliFlag{Flag: &cli.StringFlag{
		Name:    "test-redacted-url",
		Usage:   "test `URL`",
		Value:   "http://proxyuser:" + marker + "@proxy.example.com:3128",
		EnvVars: config.EnvVars("TEST_REDACTED_URL"),
	}})

	for _, item := range buildConfigOptions() {
		if item.Environment == "PHOTOPRISM_TEST_REDACTED_URL" {
			require.NotContains(t, item.Default, marker)
			require.Contains(t, item.Default, "proxy.example.com:3128")
			return
		}
	}

	t.Fatal("PHOTOPRISM_TEST_REDACTED_URL not found")
}
