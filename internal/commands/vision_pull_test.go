package commands

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/vision"
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/capture"
)

// visionPullTestYAML configures the built-in models plus a small Ollama caption model.
const visionPullTestYAML = `Models:
- Type: labels
  Default: true
- Type: nsfw
  Default: true
- Type: face
  Default: true
- Type: caption
  Engine: ollama
  Name: tiny:latest
`

// withVisionPullConfig writes vision.yml and redirects the models path to a temporary directory.
func withVisionPullConfig(t *testing.T, content string) string {
	t.Helper()

	modelsPath := t.TempDir()
	withVisionYaml(t, content)

	conf := get.Config()
	previous := conf.Options().ModelsPath

	t.Cleanup(func() {
		conf.Options().ModelsPath = previous
	})

	conf.Options().ModelsPath = modelsPath

	return modelsPath
}

// visionPullTestMessages returns the messages logged by the command logger.
func visionPullTestMessages(t *testing.T) func() []string {
	t.Helper()

	logger, ok := log.(*logrus.Logger)
	require.True(t, ok)
	hook := captureLoggerHook(t, logger)

	return func() []string {
		var messages []string

		for _, entry := range hook.AllEntries() {
			messages = append(messages, entry.Message)
		}

		return messages
	}
}

// visionPullTestArchive builds a tar.gz archive with the given files.
func visionPullTestArchive(t *testing.T, entries map[string]string) []byte {
	t.Helper()

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)

	for name, body := range entries {
		require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))}))
		_, err := tw.Write([]byte(body))
		require.NoError(t, err)
	}

	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())

	return buf.Bytes()
}

// visionPullTestChecksum returns the SHA-256 checksum of data.
func visionPullTestChecksum(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

func TestVisionPullCommandRegistered(t *testing.T) {
	assert.Equal(t, "pull", VisionPullCommand.Name)
	assert.NotEmpty(t, VisionPullCommand.Usage)
	assert.Contains(t, VisionCommands.Subcommands, VisionPullCommand)

	names := map[string]bool{}

	for _, flag := range VisionPullCommand.Flags {
		for _, name := range flag.Names() {
			names[name] = true
		}
	}

	for _, name := range []string{"models", "m", "json", "j", "dry-run", "dry", "parallel", "timeout", "retries",
		"ollama-uri", "tf-repo", "onnx-repo", "checksum", "force", "f"} {
		assert.True(t, names[name], "missing flag %s", name)
	}
}

func TestVisionPullCommandInvalidFlags(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{args: []string{"pull", "--parallel=0"}, want: "--parallel"},
		{args: []string{"pull", "--retries=-1"}, want: "--retries"},
		{args: []string{"pull", "--timeout=0s"}, want: "--timeout"},
	}

	for _, tc := range cases {
		t.Run(tc.want, func(t *testing.T) {
			_, err := RunWithTestContext(VisionPullCommand, tc.args)
			require.Error(t, err)
			assertExitCode(t, err, 2)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestVisionPullCommandDryRun(t *testing.T) {
	modelsPath := withVisionPullConfig(t, visionPullTestYAML)
	t.Setenv("OLLAMA_BASE_URL", "http://ollama:11434")

	messages := visionPullTestMessages(t)

	_, err := RunWithTestContext(VisionPullCommand, []string{"pull", "--dry-run"})
	require.NoError(t, err)

	logged := strings.Join(messages(), "\n")

	assert.Contains(t, logged, "dry-run: would download onnx model efficientformerv2_s2 from https://dl.photoprism.app/onnx/models/efficientformerv2_s2.onnx")
	assert.Contains(t, logged, "dry-run: would download onnx model yahoo_open_nsfw from https://dl.photoprism.app/onnx/models/yahoo_open_nsfw.onnx")
	assert.Contains(t, logged, "dry-run: would download tensorflow model facenet from https://dl.photoprism.app/tensorflow/facenet.zip")
	assert.Contains(t, logged, "dry-run: would pull ollama model tiny:latest from http://ollama:11434")
	assert.Contains(t, logged, "dry-run: 1 to pull, 3 to download, 0 skipped")

	entries, readErr := os.ReadDir(modelsPath)
	require.NoError(t, readErr)
	assert.Empty(t, entries)
}

func TestVisionPullCommandJSON(t *testing.T) {
	withVisionPullConfig(t, visionPullTestYAML)
	t.Setenv("OLLAMA_BASE_URL", "http://ollama:11434")

	output, err := RunWithTestContext(VisionPullCommand, []string{"pull", "--dry-run", "--json"})
	require.NoError(t, err)

	var results []map[string]any
	require.NoError(t, json.Unmarshal([]byte(output), &results))
	require.Len(t, results, 4)

	byProvider := map[string]map[string]any{}

	for _, result := range results {
		for _, key := range []string{"model", "provider", "action", "status"} {
			assert.Contains(t, result, key)
		}

		assert.Equal(t, vision.PullStatusDryRun, result["status"])
		byProvider[result["provider"].(string)] = result
	}

	assert.Equal(t, "tiny:latest", byProvider["ollama"]["model"])
	assert.Equal(t, vision.PullActionPulled, byProvider["ollama"]["action"])
	assert.Equal(t, vision.PullActionUpdated, byProvider["onnx"]["action"])
	assert.Equal(t, vision.PullActionUpdated, byProvider["tensorflow"]["action"])
}

func TestVisionPullCommandOllama(t *testing.T) {
	var requests atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		assert.Equal(t, "/api/pull", r.URL.Path)

		var body struct {
			Model string `json:"model"`
		}

		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, "tiny:latest", body.Model)

		_, _ = w.Write([]byte(`{"status":"success"}`))
	}))
	defer server.Close()

	withVisionPullConfig(t, visionPullTestYAML)

	output, err := RunWithTestContext(VisionPullCommand, []string{
		"pull", "--models=tiny:latest", "--ollama-uri=" + server.URL, "--json", "--retries=0",
	})
	require.NoError(t, err)

	var results []vision.PullResult
	require.NoError(t, json.Unmarshal([]byte(output), &results))
	require.Len(t, results, 1)
	assert.Equal(t, "tiny:latest", results[0].Model)
	assert.Equal(t, vision.PullProviderOllama, results[0].Provider)
	assert.Equal(t, vision.PullActionPulled, results[0].Action)
	assert.Equal(t, vision.PullStatusOk, results[0].Status)
	assert.Equal(t, int32(1), requests.Load())
}

func TestVisionPullCommandOllamaUnreachable(t *testing.T) {
	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closed.URL
	closed.Close()

	withVisionPullConfig(t, visionPullTestYAML)

	output, err := RunWithTestContext(VisionPullCommand, []string{
		"pull", "--models=caption", "--ollama-uri=" + closedURL, "--json", "--retries=0", "--timeout=5s",
	})
	require.Error(t, err)
	assertExitCode(t, err, 1)

	var results []vision.PullResult
	require.NoError(t, json.Unmarshal([]byte(output), &results))
	require.Len(t, results, 1)
	assert.Equal(t, vision.PullStatusError, results[0].Status)
	assert.Contains(t, results[0].Error, "Ollama service not reachable at")
	assert.Contains(t, results[0].Error, "--ollama-uri")
}

func TestVisionPullCommandTensorFlow(t *testing.T) {
	archive := visionPullTestArchive(t, map[string]string{
		"saved_model.pb":             "model",
		"variables/variables.data-0": "weights",
	})
	archiveSum := visionPullTestChecksum(archive)

	var requests atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write(archive)
	}))
	defer server.Close()

	modelsPath := withVisionPullConfig(t, `Models:
- Type: face
  Name: custom_tf
  TensorFlow:
    Url: `+server.URL+`/custom.tar.gz
    SHA256: `+archiveSum+`
`)

	output, err := RunWithTestContext(VisionPullCommand, []string{"pull", "--models=custom_tf", "--json"})
	require.NoError(t, err)

	var results []vision.PullResult
	require.NoError(t, json.Unmarshal([]byte(output), &results))
	require.Len(t, results, 1)
	assert.Equal(t, vision.PullProviderTensorFlow, results[0].Provider)
	assert.Equal(t, vision.PullActionUpdated, results[0].Action)
	assert.Equal(t, vision.PullStatusOk, results[0].Status)

	data, err := os.ReadFile(filepath.Join(modelsPath, "custom_tf", "saved_model.pb"))
	require.NoError(t, err)
	assert.Equal(t, "model", string(data))

	marker, err := os.ReadFile(filepath.Join(modelsPath, "custom_tf", "version.txt"))
	require.NoError(t, err)
	assert.Contains(t, string(marker), archiveSum)

	// Re-running skips the installed archive.
	output, err = RunWithTestContext(VisionPullCommand, []string{"pull", "--models=custom_tf", "--json"})
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(output), &results))
	require.Len(t, results, 1)
	assert.Equal(t, vision.PullStatusSkipped, results[0].Status)
	assert.Equal(t, vision.PullActionSkipped, results[0].Action)

	// --force downloads it again.
	output, err = RunWithTestContext(VisionPullCommand, []string{"pull", "--models=custom_tf", "--force", "--json"})
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal([]byte(output), &results))
	require.Len(t, results, 1)
	assert.Equal(t, vision.PullStatusOk, results[0].Status)
	assert.Equal(t, int32(2), requests.Load())
}

func TestVisionPullCommandChecksumOverride(t *testing.T) {
	archive := visionPullTestArchive(t, map[string]string{"saved_model.pb": "model"})
	archiveSum := visionPullTestChecksum(archive)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer server.Close()

	withVisionPullConfig(t, `Models:
- Type: face
  Name: custom_tf
  TensorFlow:
    Url: `+server.URL+`/custom.tar.gz
`)

	output, err := RunWithTestContext(VisionPullCommand, []string{"pull", "--models=custom_tf", "--checksum=" + archiveSum, "--json"})
	require.NoError(t, err)

	var results []vision.PullResult
	require.NoError(t, json.Unmarshal([]byte(output), &results))
	require.Len(t, results, 1)
	assert.Equal(t, vision.PullStatusOk, results[0].Status)

	_, err = RunWithTestContext(VisionPullCommand, []string{"pull", "--checksum=" + archiveSum, "--dry-run"})
	require.Error(t, err)
	assertExitCode(t, err, 1)
	assert.Contains(t, err.Error(), "exactly one selected model")
}

func TestVisionPullCommandUnknownModel(t *testing.T) {
	withVisionPullConfig(t, visionPullTestYAML)

	_, err := RunWithTestContext(VisionPullCommand, []string{"pull", "--models=does-not-exist", "--dry-run"})
	require.Error(t, err)
	assertExitCode(t, err, 1)
	assert.Contains(t, err.Error(), `model "does-not-exist" is not configured`)
}

func TestVisionPullCommandHumanOutput(t *testing.T) {
	withVisionPullConfig(t, visionPullTestYAML)
	t.Setenv("OLLAMA_BASE_URL", "http://ollama:11434")

	messages := visionPullTestMessages(t)

	_, err := RunWithTestContext(VisionPullCommand, []string{"pull", "--dry-run", "--models=facenet"})
	require.NoError(t, err)

	logged := strings.Join(messages(), "\n")
	assert.Contains(t, logged, "dry-run: would download tensorflow model facenet")
	assert.Contains(t, logged, "dry-run: 0 to pull, 1 to download, 0 skipped")
}

func TestPrintVisionPullJSON(t *testing.T) {
	output := capture.Output(func() {
		require.NoError(t, printVisionPullJSON(nil))
	})

	assert.Equal(t, "[]\n", output)

	results := []vision.PullResult{{Model: "tiny:latest", Provider: "ollama", Action: "pulled", Status: "ok"}}
	output = capture.Output(func() {
		require.NoError(t, printVisionPullJSON(results))
	})

	var parsed []vision.PullResult
	require.NoError(t, json.Unmarshal([]byte(output), &parsed))
	assert.Equal(t, results, parsed)
}

func TestVisionPullFailed(t *testing.T) {
	assert.Equal(t, 0, visionPullFailed(nil))
	assert.Equal(t, 1, visionPullFailed([]vision.PullResult{{Status: vision.PullStatusOk}, {Status: vision.PullStatusError}}))
}

func TestVisionPullLocation(t *testing.T) {
	assert.Equal(t, "?", visionPullLocation(""))
	assert.Equal(t, "http://ollama:11434", visionPullLocation("http://ollama:11434"))

	redacted := visionPullLocation("https://user:secret@example.com/model.tar.gz?token=abc")
	assert.NotContains(t, redacted, "secret")
	assert.NotContains(t, redacted, "abc")

	assert.NotEmpty(t, visionPullLocation("://invalid"))
}

func TestVisionPullEndpoint(t *testing.T) {
	assert.Equal(t, "", visionPullEndpoint(nil))
	assert.Equal(t, "http://ollama:11434", visionPullEndpoint(&vision.PullTarget{Endpoint: "http://ollama:11434"}))
}

func TestVisionPullURL(t *testing.T) {
	assert.Equal(t, "", visionPullURL(nil))
	assert.Equal(t, "https://example.com/model.zip", visionPullURL(&vision.PullTarget{URL: "https://example.com/model.zip"}))
}

func TestPrintVisionPullResults(t *testing.T) {
	targets := []*vision.PullTarget{
		{Provider: vision.PullProviderOllama, Endpoint: "http://ollama:11434"},
		{Provider: vision.PullProviderONNX, URL: "https://example.com/model.onnx"},
		{Provider: vision.PullProviderTensorFlow, URL: "https://example.com/model.zip"},
		{Provider: vision.PullProviderTensorFlow, URL: "https://example.com/model2.zip"},
	}

	results := []vision.PullResult{
		{Model: "tiny:latest", Provider: vision.PullProviderOllama, Action: vision.PullActionPulled, Status: vision.PullStatusOk},
		{Model: "label-model", Provider: vision.PullProviderONNX, Action: vision.PullActionUpdated, Status: vision.PullStatusOk, Message: "saved to /models/label-model"},
		{Model: "facenet", Provider: vision.PullProviderTensorFlow, Action: vision.PullActionSkipped, Status: vision.PullStatusSkipped, Message: "already installed"},
		{Model: "broken", Provider: vision.PullProviderTensorFlow, Action: vision.PullActionUpdated, Status: vision.PullStatusError, Error: "checksum mismatch"},
	}

	messages := visionPullTestMessages(t)
	printVisionPullResults(targets, results, false)
	logged := strings.Join(messages(), "\n")

	assert.Contains(t, logged, "vision: pulled ollama model tiny:latest")
	assert.Contains(t, logged, "vision: downloaded onnx model label-model: saved to /models/label-model")
	assert.Contains(t, logged, "vision: skipped tensorflow model facenet: already installed")
	assert.Contains(t, logged, "vision: failed to pull tensorflow model broken: checksum mismatch")
	assert.Contains(t, logged, "vision: 1 pulled, 1 downloaded, 1 skipped, 1 failed")

	dryRunResults := []vision.PullResult{
		{Model: "tiny:latest", Provider: vision.PullProviderOllama, Action: vision.PullActionPulled, Status: vision.PullStatusDryRun},
		{Model: "label-model", Provider: vision.PullProviderONNX, Action: vision.PullActionUpdated, Status: vision.PullStatusDryRun},
		{Model: "facenet", Provider: vision.PullProviderTensorFlow, Action: vision.PullActionSkipped, Status: vision.PullStatusDryRun, Message: "already installed"},
	}

	messages = visionPullTestMessages(t)
	printVisionPullResults(targets, dryRunResults, true)
	logged = strings.Join(messages(), "\n")

	assert.Contains(t, logged, "dry-run: would pull ollama model tiny:latest from http://ollama:11434")
	assert.Contains(t, logged, "dry-run: would download onnx model label-model from https://example.com/model.onnx")
	assert.Contains(t, logged, "dry-run: would skip tensorflow model facenet: already installed")
	assert.Contains(t, logged, "dry-run: 1 to pull, 1 to download, 1 skipped")

	// Targets shorter than results must not panic.
	messages = visionPullTestMessages(t)
	printVisionPullResults(nil, []vision.PullResult{
		{Model: "x", Provider: vision.PullProviderONNX, Action: vision.PullActionUpdated, Status: vision.PullStatusOk},
		{Model: "y", Provider: vision.PullProviderONNX, Action: vision.PullActionUpdated, Status: vision.PullStatusDryRun},
	}, true)
	logged = strings.Join(messages(), "\n")
	assert.Contains(t, logged, "dry-run: would download onnx model y from ?")
}
