package commands

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/service/cluster"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// Verifies OAuth path in cluster theme pull using client_id/client_secret.
func TestClusterThemePull_OAuth(t *testing.T) {
	// Theme pull runs on a node that has not joined yet, so it must not need the database the Portal provides.
	// The harness reassigns InitConfig for each run, so the test checks that the core loader was used.
	initCoreConfig := InitCoreConfig
	t.Cleanup(func() { InitCoreConfig = initCoreConfig })
	var core atomic.Bool
	InitCoreConfig = func(ctx *cli.Context, quiet bool) (*config.Config, error) {
		core.Store(true)
		return initCoreConfig(ctx, quiet)
	}
	t.Cleanup(func() { assert.True(t, core.Load()) })

	// Build an in-memory zip with one file
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	f, _ := zw.Create("ok.txt")
	_, _ = f.Write([]byte("ok\n"))
	_ = zw.Close()

	// Fake portal server
	var gotBasic string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/oauth/token":
			// Expect Basic auth for nodeid:secret
			gotBasic = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "token_type": "Bearer", "scope": "cluster vision"})
		case "/api/v1/cluster/theme":
			if r.Header.Get("Authorization") != "Bearer tok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/zip")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(zipBuf.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	// Prepare destination with a file the theme does not have.
	dest := t.TempDir()
	assert.NoError(t, os.WriteFile(filepath.Join(dest, "old.txt"), []byte("old\n"), fs.ModeFile))
	// Run CLI with OAuth creds
	out, err := RunWithTestContext(ClusterThemePullCommand.Subcommands[0], []string{
		"pull", "--dest", dest, "-f",
		"--portal-url=" + ts.URL,
		"--client-id=nodeid",
		"--client-secret=secret",
	})
	_ = out
	assert.NoError(t, err)
	// Verify file extracted
	assert.FileExists(t, filepath.Join(dest, "ok.txt"))
	assert.NoFileExists(t, filepath.Join(dest, "old.txt"))
	// Verify Basic header format
	expect := "Basic " + base64.StdEncoding.EncodeToString([]byte("nodeid:secret"))
	assert.Equal(t, expect, gotBasic)
}

// Verifies that when only a join token is provided, the command obtains
// client credentials via the register endpoint, then uses OAuth to pull the theme.
func TestClusterThemePull_JoinTokenToOAuth(t *testing.T) {
	// Zip fixture
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	_, _ = zw.Create("ok2.txt")
	_ = zw.Close()

	// Fake portal server responds with register then token then theme
	var sawRotateSecret bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/cluster/nodes/register":
			// Must have Bearer join token
			if r.Header.Get("Authorization") != "Bearer "+cluster.ExampleJoinToken {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			// Read body to check rotateSecret flag
			var req cluster.RegisterRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			sawRotateSecret = req.RotateSecret
			w.Header().Set("Content-Type", "application/json")
			// Return NodeClientID and a fresh secret
			_ = json.NewEncoder(w).Encode(cluster.RegisterResponse{
				UUID:        rnd.UUID(),
				ClusterCIDR: "203.0.113.0/24",
				Node:        cluster.Node{ClientID: cluster.ExampleClientID, Name: "pp-node-01"},
				Secrets:     &cluster.RegisterSecrets{ClientSecret: cluster.ExampleClientSecret},
			})
		case "/api/v1/oauth/token":
			// Expect Basic for the returned creds
			if r.Header.Get("Authorization") != "Basic "+base64.StdEncoding.EncodeToString([]byte(cluster.ExampleClientID+":"+cluster.ExampleClientSecret)) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok2", "token_type": "Bearer"})
		case "/api/v1/cluster/theme":
			if r.Header.Get("Authorization") != "Bearer tok2" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/zip")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(zipBuf.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	dest := t.TempDir()
	out, err := RunWithTestContext(ClusterThemePullCommand.Subcommands[0], []string{
		"pull", "--dest", dest, "-f",
		"--portal-url=" + ts.URL,
		"--join-token=" + cluster.ExampleJoinToken,
	})
	_ = out
	assert.NoError(t, err)
	assert.True(t, sawRotateSecret)
}

// Verifies that a forced pull keeps the destination files when the theme cannot be downloaded or extracted.
func TestClusterThemePull_ForceKeepsFilesOnFailure(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"InvalidArchive": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write([]byte("not a zip"))
		},
		"Interrupted": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1024")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("PK"))
		},
		"Forbidden": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		},
	}

	for name, theme := range cases {
		t.Run(name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/oauth/token":
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "token_type": "Bearer", "scope": "cluster"})
				case "/api/v1/cluster/theme":
					theme(w, r)
				default:
					http.NotFound(w, r)
				}
			}))
			defer ts.Close()

			dest := t.TempDir()
			assert.NoError(t, os.WriteFile(filepath.Join(dest, fs.AppJsFile), []byte("v1\n"), fs.ModeFile))

			_, err := RunWithTestContext(ClusterThemePullCommand.Subcommands[0], []string{
				"pull", "--dest", dest, "-f",
				"--portal-url=" + ts.URL,
				"--client-id=nodeid",
				"--client-secret=secret",
			})

			assert.Error(t, err)
			data, readErr := os.ReadFile(filepath.Join(dest, fs.AppJsFile)) //nolint:gosec // test temp directory
			assert.NoError(t, readErr)
			assert.Equal(t, "v1\n", string(data))
			entries, readErr := os.ReadDir(dest)
			assert.NoError(t, readErr)
			assert.Len(t, entries, 1)
		})
	}
}

// Verifies the exit code that each refused theme download returns.
func TestClusterThemePull_ExitCodes(t *testing.T) {
	cases := []struct {
		name   string
		status int
		code   int
	}{
		{"BadRequest", http.StatusBadRequest, 2},
		{"Unauthorized", http.StatusUnauthorized, 4},
		{"Forbidden", http.StatusForbidden, 4},
		{"NotFound", http.StatusNotFound, 3},
		{"TooManyRequests", http.StatusTooManyRequests, 6},
		{"ServerError", http.StatusInternalServerError, 1},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/oauth/token":
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "token_type": "Bearer", "scope": "cluster"})
				case "/api/v1/cluster/theme":
					w.WriteHeader(c.status)
				default:
					http.NotFound(w, r)
				}
			}))
			defer ts.Close()

			_, err := RunWithTestContext(ClusterThemePullCommand.Subcommands[0], []string{
				"pull", "--dest", t.TempDir(), "-f",
				"--portal-url=" + ts.URL,
				"--client-id=nodeid",
				"--client-secret=secret",
			})

			var exitErr cli.ExitCoder
			if assert.ErrorAs(t, err, &exitErr) {
				assert.Equal(t, c.code, exitErr.ExitCode())
			}
		})
	}
}
