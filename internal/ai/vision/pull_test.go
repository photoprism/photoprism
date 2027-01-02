package vision

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/ai/onnx"
	"github.com/photoprism/photoprism/internal/ai/tensorflow"
	"github.com/photoprism/photoprism/internal/ai/vision/ollama"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/safe"
)

// pullTestChecksum returns the lowercase SHA-256 checksum of data.
func pullTestChecksum(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// pullTestZip builds a zip archive containing the given entries.
func pullTestZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	for name, body := range entries {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte(body))
		require.NoError(t, err)
	}

	require.NoError(t, zw.Close())

	return buf.Bytes()
}

// pullTestTarEntry describes a tar archive entry.
type pullTestTarEntry struct {
	Name     string
	Body     string
	Typeflag byte
	Linkname string
}

// pullTestTar builds a tar or tar.gz archive from entries.
func pullTestTar(t *testing.T, entries []pullTestTarEntry, compressed bool) []byte {
	t.Helper()

	var buf bytes.Buffer
	var w io.Writer = &buf

	var gz *gzip.Writer

	if compressed {
		gz = gzip.NewWriter(&buf)
		w = gz
	}

	tw := tar.NewWriter(w)

	for _, entry := range entries {
		typeflag := entry.Typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}

		hdr := &tar.Header{
			Name:     entry.Name,
			Mode:     0o644,
			Size:     int64(len(entry.Body)),
			Typeflag: typeflag,
			Linkname: entry.Linkname,
		}

		if typeflag != tar.TypeReg {
			hdr.Size = 0
		}

		require.NoError(t, tw.WriteHeader(hdr))

		if typeflag == tar.TypeReg {
			_, err := tw.Write([]byte(entry.Body))
			require.NoError(t, err)
		}
	}

	require.NoError(t, tw.Close())

	if gz != nil {
		require.NoError(t, gz.Close())
	}

	return buf.Bytes()
}

// pullTestOllamaModel returns an Ollama caption model pointing at uri.
func pullTestOllamaModel(name, uri string) *Model {
	m := &Model{
		Type:   ModelTypeCaption,
		Engine: ollama.EngineName,
		Name:   name,
		Service: Service{
			Uri:           uri,
			RequestFormat: ApiFormatOllama,
		},
	}

	m.Engine = ollama.EngineName
	m.Service.RequestFormat = ApiFormatOllama
	m.Service.ResponseFormat = ApiFormatOllama

	return m
}

func TestParsePullModels(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		assert.Nil(t, ParsePullModels(""))
		assert.Nil(t, ParsePullModels("   "))
	})
	t.Run("Deduplicates", func(t *testing.T) {
		assert.Equal(t, []string{"caption", "GEMMA4:latest"}, ParsePullModels(" caption , GEMMA4:latest , caption "))
		assert.Equal(t, []string{"Caption", "labels"}, ParsePullModels("Caption,labels,caption"))
	})
}

func TestContainsFold(t *testing.T) {
	assert.True(t, containsFold([]string{"A", "b"}, "a"))
	assert.False(t, containsFold([]string{"A", "b"}, "c"))
	assert.False(t, containsFold(nil, "a"))
}

func TestPullOptionsWithDefaults(t *testing.T) {
	opts := PullOptions{}.withDefaults()

	assert.Equal(t, DefaultTFRepo, opts.TFRepo)
	assert.Equal(t, DefaultONNXRepo, opts.ONNXRepo)
	assert.Equal(t, DefaultPullParallel, opts.Parallel)
	assert.Equal(t, DefaultPullTimeout, opts.Timeout)
	assert.Equal(t, 0, opts.Retries)
	assert.Equal(t, defaultPullRetryDelay, opts.RetryDelay)

	custom := PullOptions{
		TFRepo:     "https://example.com/tf/",
		ONNXRepo:   "https://example.com/onnx/",
		Parallel:   5,
		Timeout:    time.Minute,
		Retries:    -1,
		RetryDelay: -time.Second,
	}.withDefaults()

	assert.Equal(t, "https://example.com/tf/", custom.TFRepo)
	assert.Equal(t, "https://example.com/onnx/", custom.ONNXRepo)
	assert.Equal(t, 5, custom.Parallel)
	assert.Equal(t, time.Minute, custom.Timeout)
	assert.Equal(t, 0, custom.Retries)
	assert.Equal(t, defaultPullRetryDelay, custom.RetryDelay)
}

func TestPullOptionsLogf(t *testing.T) {
	// A nil logger is a no-op.
	PullOptions{}.logf("ignored %s", "message")

	var messages []string
	opts := PullOptions{Logf: func(format string, args ...any) {
		messages = append(messages, format)
	}}

	opts.logf("vision: pulled %s", "model")

	require.Len(t, messages, 1)
	assert.Equal(t, "vision: pulled %s", messages[0])
}

func TestRedactURL(t *testing.T) {
	assert.Equal(t, "", redactURL(""))
	assert.Equal(t, "http://ollama:11434/api/pull", redactURL("http://ollama:11434/api/pull"))

	redacted := redactURL("https://user:secret@example.com/path?token=abc")
	assert.NotContains(t, redacted, "secret")
	assert.NotContains(t, redacted, "abc")

	invalid := redactURL("://secret")
	assert.NotContains(t, invalid, "secret")
	assert.NotEmpty(t, invalid)
}

func TestNormalizeBaseURL(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "Generate", raw: "http://ollama:11434/api/generate", want: "http://ollama:11434"},
		{name: "ChatTrailingSlash", raw: "http://ollama:11434/api/chat/", want: "http://ollama:11434"},
		{name: "BaseTrailingSlash", raw: "http://ollama:11434/", want: "http://ollama:11434"},
		{name: "ProxyPrefix", raw: "http://host/proxy/api/generate", want: "http://host/proxy"},
		{name: "Cloud", raw: "https://ollama.com/api/generate", want: "https://ollama.com"},
		{name: "ApiSuffix", raw: "http://host:11434/api", want: "http://host:11434"},
		{name: "UserInfo", raw: "http://user:pass@host:11434/api/generate", want: "http://user:pass@host:11434"},
		{name: "UserInfoWithoutPath", raw: "http://user:secret@host", want: "http://user:secret@host"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeBaseURL(tc.raw)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	for _, raw := range []string{"", "ftp://host", "http://", "://bad"} {
		t.Run("Invalid/"+raw, func(t *testing.T) {
			got, err := normalizeBaseURL(raw)
			require.Error(t, err)
			assert.Empty(t, got)
			assert.NotContains(t, err.Error(), "secret")
		})
	}
}

func TestJoinRepoURL(t *testing.T) {
	got, err := joinRepoURL("https://mirror.example/onnx/models/", "efficientformerv2_s2.onnx")
	require.NoError(t, err)
	assert.Equal(t, "https://mirror.example/onnx/models/efficientformerv2_s2.onnx", got)

	got, err = joinRepoURL("https://mirror.example/onnx/models", "a b.onnx")
	require.NoError(t, err)
	assert.Equal(t, "https://mirror.example/onnx/models/a%20b.onnx", got)

	for _, base := range []string{"", "ftp://user:secret@host/models/", "not a url"} {
		got, err = joinRepoURL(base, "x.onnx")
		require.Error(t, err)
		assert.Empty(t, got)
		assert.NotContains(t, err.Error(), "secret")
	}
}

func TestValidateRepoURL(t *testing.T) {
	got, err := validateRepoURL(" https://example.com/model.tar.gz ", "TensorFlow archive")
	require.NoError(t, err)
	assert.Equal(t, "https://example.com/model.tar.gz", got)

	got, err = validateRepoURL("http://127.0.0.1:8080/model.zip", "TensorFlow archive")
	require.NoError(t, err)
	assert.Equal(t, "http://127.0.0.1:8080/model.zip", got)

	for _, raw := range []string{"", "ftp://user:secret@example.com/m.zip", "http://", "://bad"} {
		got, err = validateRepoURL(raw, "TensorFlow archive")
		require.Error(t, err)
		assert.Empty(t, got)
		assert.NotContains(t, err.Error(), "secret")
		assert.Contains(t, err.Error(), "TensorFlow archive")
	}
}

func TestNormalizeChecksum(t *testing.T) {
	valid := strings.Repeat("AB", 32)
	got, err := normalizeChecksum(" " + valid + " ")
	require.NoError(t, err)
	assert.Equal(t, strings.ToLower(valid), got)

	got, err = normalizeChecksum("")
	require.NoError(t, err)
	assert.Equal(t, "", got)

	for _, raw := range []string{"abc", strings.Repeat("z", 64), strings.Repeat("a", 65)} {
		got, err = normalizeChecksum(raw)
		require.Error(t, err)
		assert.Empty(t, got)
		assert.Contains(t, err.Error(), "invalid SHA-256 checksum")
	}
}

func TestOllamaBaseURL(t *testing.T) {
	t.Run("Override", func(t *testing.T) {
		base, err := ollamaBaseURL(nil, "http://override:11434/api/generate")
		require.NoError(t, err)
		assert.Equal(t, "http://override:11434", base)
	})
	t.Run("ModelEndpoint", func(t *testing.T) {
		model := pullTestOllamaModel("tiny:latest", "http://model:11434/api/generate")
		base, err := ollamaBaseURL(model, "")
		require.NoError(t, err)
		assert.Equal(t, "http://model:11434", base)
	})
	t.Run("Environment", func(t *testing.T) {
		t.Setenv(ollama.BaseUrlEnv, "http://envhost:11434")
		model := &Model{Type: ModelTypeCaption, Engine: ollama.EngineName, Name: "tiny:latest", Service: Service{Uri: "${OLLAMA_BASE_URL}/api/generate"}}

		base, err := ollamaBaseURL(model, "")
		require.NoError(t, err)
		assert.Equal(t, "http://envhost:11434", base)
	})
	t.Run("RefusedVariableFallsBackToEnvironment", func(t *testing.T) {
		t.Setenv(ollama.BaseUrlEnv, "http://env2:11434")
		t.Setenv("REFUSED_CUSTOM", "http://ignored:11434")
		model := &Model{Type: ModelTypeCaption, Engine: ollama.EngineName, Name: "tiny:latest", Service: Service{Uri: "${REFUSED_CUSTOM}/api/generate"}}

		base, err := ollamaBaseURL(model, "")
		require.NoError(t, err)
		assert.Equal(t, "http://env2:11434", base)
	})
	t.Run("Default", func(t *testing.T) {
		t.Setenv(ollama.BaseUrlEnv, "")
		base, err := ollamaBaseURL(nil, "")
		require.NoError(t, err)
		assert.Equal(t, ollama.DefaultBaseUrl, base)
	})
	t.Run("InvalidOverride", func(t *testing.T) {
		base, err := ollamaBaseURL(nil, "ftp://bad")
		require.Error(t, err)
		assert.Empty(t, base)
	})
}

func TestLocalModelRel(t *testing.T) {
	assert.Equal(t, "", localModelRel(nil))
	assert.Equal(t, "facenet", localModelRel(&Model{Name: "facenet"}))
	assert.Equal(t, "my_model", localModelRel(&Model{Name: "My Model"}))
	assert.Equal(t, "custom_dir", localModelRel(&Model{Name: "ignored", Path: "custom_dir"}))
	assert.Equal(t, "", localModelRel(&Model{Path: "../escape"}))
}

func TestONNXModelFile(t *testing.T) {
	modelsPath := t.TempDir()

	file, err := onnxModelFile(&Model{Type: ModelTypeLabels, Name: "efficientformerv2_s2", ONNX: &onnx.ModelInfo{File: "efficientformerv2_s2.onnx"}}, modelsPath)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(modelsPath, "efficientformerv2_s2", "efficientformerv2_s2.onnx"), file)

	file, err = onnxModelFile(&Model{Type: ModelTypeLabels, Name: "Custom", Path: "custom_21k", ONNX: &onnx.ModelInfo{File: "custom_21k.onnx"}}, modelsPath)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(modelsPath, "custom_21k", "custom_21k.onnx"), file)

	file, err = onnxModelFile(&Model{Type: ModelTypeLabels, Name: "Custom", Path: "custom/model.onnx", ONNX: &onnx.ModelInfo{File: "ignored.onnx"}}, modelsPath)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(modelsPath, "custom", "model.onnx"), file)

	file, err = onnxModelFile(&Model{Type: ModelTypeLabels, Name: "My Model", ONNX: &onnx.ModelInfo{}}, modelsPath)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(modelsPath, "my_model", "my_model.onnx"), file)

	file, err = onnxModelFile(&Model{Type: ModelTypeLabels, ONNX: &onnx.ModelInfo{File: "x.onnx"}}, modelsPath)
	require.ErrorIs(t, err, errMissingModelName)
	assert.Empty(t, file)

	file, err = onnxModelFile(nil, modelsPath)
	require.ErrorIs(t, err, errMissingModelName)
	assert.Empty(t, file)

	file, err = onnxModelFile(&Model{Type: ModelTypeLabels, Name: "custom", Path: "../escape", ONNX: &onnx.ModelInfo{}}, modelsPath)
	require.ErrorIs(t, err, errMissingModelName)
	assert.Empty(t, file)
}

func TestArchiveModelDir(t *testing.T) {
	modelsPath := t.TempDir()

	dir, err := archiveModelDir(&Model{Type: ModelTypeFace, Name: "facenet"}, modelsPath)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(modelsPath, "facenet"), dir)

	dir, err = archiveModelDir(&Model{Type: ModelTypeLabels, Name: "ignored", Path: "custom_tf"}, modelsPath)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(modelsPath, "custom_tf"), dir)

	dir, err = archiveModelDir(&Model{Type: ModelTypeLabels, Name: "ignored", Path: "custom/model.onnx"}, modelsPath)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(modelsPath, "custom", "model"), dir)

	dir, err = archiveModelDir(&Model{Type: ModelTypeLabels, Name: "inception-v3-tensorflow2-classification-v2"}, modelsPath)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(modelsPath, "inception-v3-tensorflow2-classification-v2"), dir)

	dir, err = archiveModelDir(&Model{Type: ModelTypeLabels}, modelsPath)
	require.ErrorIs(t, err, errMissingModelName)
	assert.Empty(t, dir)

	dir, err = archiveModelDir(&Model{Type: ModelTypeLabels, Name: "custom", Path: "../escape"}, modelsPath)
	require.ErrorIs(t, err, errMissingModelName)
	assert.Empty(t, dir)

	dir, err = archiveModelDir(nil, modelsPath)
	require.ErrorIs(t, err, errMissingModelName)
	assert.Empty(t, dir)
}

func TestTensorFlowArchiveURL(t *testing.T) {
	t.Run("Direct", func(t *testing.T) {
		model := &Model{Type: ModelTypeNsfw, Name: "custom", TensorFlow: &tensorflow.ModelInfo{Url: "https://example.com/model.tar.gz"}}
		got, err := tensorflowArchiveURL(model, DefaultTFRepo)
		require.NoError(t, err)
		assert.Equal(t, "https://example.com/model.tar.gz", got)
	})
	t.Run("DirectExpandedEnv", func(t *testing.T) {
		t.Setenv("MY_TF_ARCHIVE", "https://env.example/archive.zip")
		model := &Model{Type: ModelTypeNsfw, Name: "custom", TensorFlow: &tensorflow.ModelInfo{Url: "${MY_TF_ARCHIVE}"}}
		got, err := tensorflowArchiveURL(model, DefaultTFRepo)
		require.NoError(t, err)
		assert.Equal(t, "https://env.example/archive.zip", got)
	})
	t.Run("DirectUnresolvedEnv", func(t *testing.T) {
		t.Setenv("UNSET_TF_ARCHIVE_TEST", "")
		model := &Model{Type: ModelTypeNsfw, Name: "custom", TensorFlow: &tensorflow.ModelInfo{Url: "${UNSET_TF_ARCHIVE_TEST}"}}
		got, err := tensorflowArchiveURL(model, DefaultTFRepo)
		require.Error(t, err)
		assert.Empty(t, got)
		assert.Contains(t, err.Error(), "does not resolve")
	})
	t.Run("DirectInvalid", func(t *testing.T) {
		model := &Model{Type: ModelTypeNsfw, Name: "custom", TensorFlow: &tensorflow.ModelInfo{Url: "ftp://bad"}}
		got, err := tensorflowArchiveURL(model, DefaultTFRepo)
		require.Error(t, err)
		assert.Empty(t, got)
	})
	t.Run("FacenetDefault", func(t *testing.T) {
		model := &Model{Type: ModelTypeFace, Name: "facenet", TensorFlow: &tensorflow.ModelInfo{}}
		got, err := tensorflowArchiveURL(model, "")
		require.NoError(t, err)
		assert.Equal(t, defaultFacenetArchive, got)

		got, err = tensorflowArchiveURL(model, DefaultTFRepo)
		require.NoError(t, err)
		assert.Equal(t, defaultFacenetArchive, got)
	})
	t.Run("FacenetCustomRepo", func(t *testing.T) {
		model := &Model{Type: ModelTypeFace, Name: "facenet", TensorFlow: &tensorflow.ModelInfo{}}
		got, err := tensorflowArchiveURL(model, "https://mirror.example/tensorflow/")
		require.NoError(t, err)
		assert.Equal(t, "https://mirror.example/tensorflow/facenet.zip", got)
	})
	t.Run("CustomConvention", func(t *testing.T) {
		model := &Model{Type: ModelTypeLabels, Name: "inception-v3-tensorflow2-classification-v2", TensorFlow: &tensorflow.ModelInfo{}}
		got, err := tensorflowArchiveURL(model, DefaultTFRepo)
		require.NoError(t, err)
		assert.Equal(t, DefaultTFRepo+"inception-v3-tensorflow2-classification-v2.tar.gz", got)

		got, err = tensorflowArchiveURL(model, "https://mirror.example/models/")
		require.NoError(t, err)
		assert.Equal(t, "https://mirror.example/models/inception-v3-tensorflow2-classification-v2.tar.gz", got)
	})
	t.Run("Errors", func(t *testing.T) {
		got, err := tensorflowArchiveURL(nil, DefaultTFRepo)
		require.Error(t, err)
		assert.Empty(t, got)

		got, err = tensorflowArchiveURL(&Model{Type: ModelTypeLabels, Name: "x"}, DefaultTFRepo)
		require.Error(t, err)
		assert.Empty(t, got)

		got, err = tensorflowArchiveURL(&Model{Type: ModelTypeLabels, TensorFlow: &tensorflow.ModelInfo{}}, DefaultTFRepo)
		require.ErrorIs(t, err, errMissingModelName)
		assert.Empty(t, got)

		got, err = tensorflowArchiveURL(&Model{Type: ModelTypeLabels, Name: "x", TensorFlow: &tensorflow.ModelInfo{}}, "ftp://bad")
		require.Error(t, err)
		assert.Empty(t, got)
	})
}

func TestIsLocalPullProvider(t *testing.T) {
	assert.True(t, isLocalPullProvider(PullProviderONNX))
	assert.True(t, isLocalPullProvider(PullProviderTensorFlow))
	assert.False(t, isLocalPullProvider(PullProviderOllama))
	assert.False(t, isLocalPullProvider(PullProviderRemote))
}

func TestPullTargetMatches(t *testing.T) {
	caption := pullTestOllamaModel("gemma4:latest", "http://ollama:11434/api/generate")
	target := &PullTarget{Model: caption, Name: "gemma4:11434", ModelType: ModelTypeCaption}
	target.Name = "gemma4:latest"

	assert.True(t, pullTargetMatches(target, "gemma4:latest"))
	assert.True(t, pullTargetMatches(target, "GEMMA4:LATEST"))
	assert.True(t, pullTargetMatches(target, "gemma4"))
	assert.True(t, pullTargetMatches(target, "caption"))
	assert.False(t, pullTargetMatches(target, "labels"))
	assert.False(t, pullTargetMatches(target, ""))
	assert.False(t, pullTargetMatches(nil, "caption"))
}

func TestPullTargetName(t *testing.T) {
	assert.Equal(t, "", pullTargetName(nil))
	assert.Equal(t, "facenet", pullTargetName(&Model{Name: "facenet"}))
	assert.Equal(t, "custom_dir", pullTargetName(&Model{Path: "custom_dir"}))
	assert.Equal(t, "labels", pullTargetName(&Model{Type: ModelTypeLabels}))
}

func TestResolvePullTargets(t *testing.T) {
	modelsPath := t.TempDir()
	checksum := strings.Repeat("ab", 32)

	label := &Model{Type: ModelTypeLabels, Name: "efficientformerv2_s2", ONNX: &onnx.ModelInfo{File: "efficientformerv2_s2.onnx", SHA256: strings.ToUpper(checksum)}}
	nsfw := &Model{Type: ModelTypeNsfw, Name: "yahoo_open_nsfw", ONNX: &onnx.ModelInfo{File: "yahoo_open_nsfw.onnx"}}
	faceNet := &Model{Type: ModelTypeFace, Name: "facenet", TensorFlow: &tensorflow.ModelInfo{Tags: []string{"serve"}}}
	caption := pullTestOllamaModel("gemma4:latest", "http://ollama.test:11434/api/generate")
	customONNX := &Model{Type: ModelTypeLabels, Name: "custom", Path: "custom_dir", ONNX: &onnx.ModelInfo{File: "c.onnx", SHA256: checksum}}
	directTF := &Model{Type: ModelTypeNsfw, Name: "direct_tf", TensorFlow: &tensorflow.ModelInfo{Url: "https://example.com/direct.tar.gz", SHA256: checksum}}
	remoteOpenAI := &Model{Type: ModelTypeCaption, Engine: "openai", Model: "gpt-4o-mini", Service: Service{Uri: "https://api.example.com/v1/responses", RequestFormat: ApiFormatOpenAI}}
	cloud := &Model{Type: ModelTypeCaption, Engine: ollama.EngineName, Model: "minimax-m3:cloud"}
	cloud.ApplyEngineDefaults()
	missingID := &Model{Type: ModelTypeCaption, Engine: ollama.EngineName}
	noArtifact := &Model{Type: ModelTypeCaption}
	missingONNXName := &Model{Type: ModelTypeLabels, ONNX: &onnx.ModelInfo{File: "x.onnx"}}
	missingTFName := &Model{Type: ModelTypeLabels, TensorFlow: &tensorflow.ModelInfo{}}

	all := Models{nil, label, nsfw, faceNet, caption, customONNX, directTF, remoteOpenAI, cloud, missingID, noArtifact, missingONNXName, missingTFName}

	opts := PullOptions{ModelsPath: modelsPath}

	targets, err := ResolvePullTargets(all, opts)
	require.NoError(t, err)
	require.Len(t, targets, 12)

	// Labels model.
	assert.Equal(t, PullProviderONNX, targets[0].Provider)
	assert.Equal(t, "efficientformerv2_s2", targets[0].Name)
	assert.Equal(t, DefaultONNXRepo+"efficientformerv2_s2.onnx", targets[0].URL)
	assert.Equal(t, filepath.Join(modelsPath, "efficientformerv2_s2", "efficientformerv2_s2.onnx"), targets[0].File)
	assert.Equal(t, checksum, targets[0].Checksum)
	assert.Empty(t, targets[0].Skip)

	// NSFW model without a checksum.
	assert.Equal(t, PullProviderONNX, targets[1].Provider)
	assert.Equal(t, DefaultONNXRepo+"yahoo_open_nsfw.onnx", targets[1].URL)
	assert.Empty(t, targets[1].Checksum)

	// Built-in FaceNet archive.
	assert.Equal(t, PullProviderTensorFlow, targets[2].Provider)
	assert.Equal(t, "facenet", targets[2].Name)
	assert.Equal(t, defaultFacenetArchive, targets[2].URL)
	assert.Equal(t, filepath.Join(modelsPath, "facenet"), targets[2].Dir)
	assert.Empty(t, targets[2].Checksum)

	// Ollama model uses the endpoint base URL.
	assert.Equal(t, PullProviderOllama, targets[3].Provider)
	assert.Equal(t, "gemma4:latest", targets[3].Name)
	assert.Equal(t, "http://ollama.test:11434", targets[3].Endpoint)

	// Custom ONNX model uses Path and File.
	assert.Equal(t, filepath.Join(modelsPath, "custom_dir", "c.onnx"), targets[4].File)
	assert.Equal(t, DefaultONNXRepo+"c.onnx", targets[4].URL)

	// Direct TensorFlow archive URL.
	assert.Equal(t, PullProviderTensorFlow, targets[5].Provider)
	assert.Equal(t, "https://example.com/direct.tar.gz", targets[5].URL)
	assert.Equal(t, checksum, targets[5].Checksum)

	// Remote service model is skipped.
	assert.Equal(t, "openai", targets[6].Provider)
	assert.Equal(t, "remote service model", targets[6].Skip)

	// Cloud Ollama models need no local pull.
	assert.Equal(t, PullProviderOllama, targets[7].Provider)
	assert.Equal(t, "cloud model", targets[7].Skip)

	// Missing model identifier.
	assert.Equal(t, PullProviderOllama, targets[8].Provider)
	assert.Equal(t, "missing model identifier", targets[8].Skip)
	assert.Equal(t, string(ModelTypeCaption), targets[8].Name)

	// Model without a downloadable artifact.
	assert.Equal(t, "no downloadable artifact configured", targets[9].Skip)

	// Missing local model name.
	assert.Equal(t, "missing model name", targets[10].Skip)
	assert.Equal(t, "missing model name", targets[11].Skip)

	t.Run("Selection", func(t *testing.T) {
		selected, err := ResolvePullTargets(Models{label, nsfw, faceNet, caption}, PullOptions{ModelsPath: modelsPath, Selected: []string{"facenet", "facenet"}})
		require.NoError(t, err)
		require.Len(t, selected, 1)
		assert.Equal(t, "facenet", selected[0].Name)

		selected, err = ResolvePullTargets(Models{label, nsfw, faceNet, caption}, PullOptions{ModelsPath: modelsPath, Selected: []string{"gemma4"}})
		require.NoError(t, err)
		require.Len(t, selected, 1)
		assert.Equal(t, PullProviderOllama, selected[0].Provider)

		selected, err = ResolvePullTargets(Models{label, nsfw, faceNet, caption}, PullOptions{ModelsPath: modelsPath, Selected: []string{"labels"}})
		require.NoError(t, err)
		require.Len(t, selected, 1)
		assert.Equal(t, "efficientformerv2_s2", selected[0].Name)

		selected, err = ResolvePullTargets(Models{label, nsfw, faceNet, caption}, PullOptions{ModelsPath: modelsPath, Selected: []string{"unknown"}})
		require.Error(t, err)
		assert.Nil(t, selected)
		assert.Contains(t, err.Error(), `model "unknown" is not configured`)
	})
	t.Run("ChecksumOverride", func(t *testing.T) {
		override := strings.Repeat("CD", 32)
		selected, err := ResolvePullTargets(Models{label, nsfw}, PullOptions{ModelsPath: modelsPath, Selected: []string{"efficientformerv2_s2"}, Checksum: override})
		require.NoError(t, err)
		require.Len(t, selected, 1)
		assert.Equal(t, strings.ToLower(override), selected[0].Checksum)

		_, err = ResolvePullTargets(Models{label, nsfw}, PullOptions{ModelsPath: modelsPath, Selected: []string{"efficientformerv2_s2"}, Checksum: "invalid"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid SHA-256 checksum")

		_, err = ResolvePullTargets(Models{label, nsfw}, PullOptions{ModelsPath: modelsPath, Checksum: override})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "requires exactly one selected model")

		_, err = ResolvePullTargets(Models{caption}, PullOptions{ModelsPath: modelsPath, Checksum: override})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "only supported for local model downloads")
	})
	t.Run("InvalidModelChecksum", func(t *testing.T) {
		badONNX := &Model{Type: ModelTypeLabels, Name: "bad", ONNX: &onnx.ModelInfo{File: "bad.onnx", SHA256: "bad"}}
		_, err := ResolvePullTargets(Models{badONNX}, PullOptions{ModelsPath: modelsPath})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid SHA-256 checksum")

		badTF := &Model{Type: ModelTypeLabels, Name: "bad", TensorFlow: &tensorflow.ModelInfo{Url: "https://example.com/x.tar.gz", SHA256: "bad"}}
		_, err = ResolvePullTargets(Models{badTF}, PullOptions{ModelsPath: modelsPath})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid SHA-256 checksum")
	})
	t.Run("Repos", func(t *testing.T) {
		selected, err := ResolvePullTargets(Models{label, faceNet}, PullOptions{
			ModelsPath: modelsPath,
			ONNXRepo:   "https://mirror.example/onnx/",
			TFRepo:     "https://mirror.example/tensorflow/",
		})
		require.NoError(t, err)
		require.Len(t, selected, 2)
		assert.Equal(t, "https://mirror.example/onnx/efficientformerv2_s2.onnx", selected[0].URL)
		assert.Equal(t, "https://mirror.example/tensorflow/facenet.zip", selected[1].URL)

		_, err = ResolvePullTargets(Models{label}, PullOptions{ModelsPath: modelsPath, ONNXRepo: "ftp://bad"})
		require.Error(t, err)

		_, err = ResolvePullTargets(Models{faceNet}, PullOptions{ModelsPath: modelsPath, TFRepo: "ftp://bad"})
		require.Error(t, err)
	})
	t.Run("InvalidOllamaURI", func(t *testing.T) {
		_, err := ResolvePullTargets(Models{caption}, PullOptions{ModelsPath: modelsPath, OllamaURI: "ftp://bad"})
		require.Error(t, err)
	})
}

func TestChecksumMatches(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "artifact.bin")
	require.NoError(t, os.WriteFile(file, []byte("content"), fs.ModeFile))

	sum := pullTestChecksum([]byte("content"))

	assert.True(t, checksumMatches(file, sum))
	assert.True(t, checksumMatches(file, strings.ToUpper(sum)))
	assert.False(t, checksumMatches(file, strings.Repeat("0", 64)))
	assert.False(t, checksumMatches(file, ""))
	assert.False(t, checksumMatches(filepath.Join(dir, "missing"), sum))
}

func TestArchiveInstalled(t *testing.T) {
	dir := t.TempDir()
	sum := strings.Repeat("ab", 32)
	marker := filepath.Join(dir, completionFileName)

	assert.False(t, archiveInstalled(dir, ""))
	assert.False(t, archiveInstalled(dir, sum))

	require.NoError(t, os.WriteFile(marker, []byte("facenet 20260101 "+sum+"\n"), fs.ModeFile))

	assert.True(t, archiveInstalled(dir, ""))
	assert.True(t, archiveInstalled(dir, sum))
	assert.True(t, archiveInstalled(dir, strings.ToUpper(sum)))
	assert.False(t, archiveInstalled(dir, strings.Repeat("cd", 32)))

	require.NoError(t, os.Remove(marker))
	require.NoError(t, os.WriteFile(marker, nil, fs.ModeFile))

	assert.False(t, archiveInstalled(dir, ""))
}

func TestIsPullTargetInstalled(t *testing.T) {
	dir := t.TempDir()
	sum := strings.Repeat("ab", 32)

	assert.False(t, isPullTargetInstalled(nil, PullOptions{}))

	onnxFile := filepath.Join(dir, "model.onnx")
	onnxTarget := &PullTarget{Provider: PullProviderONNX, File: onnxFile, Checksum: sum}

	assert.False(t, isPullTargetInstalled(onnxTarget, PullOptions{}))
	require.NoError(t, os.WriteFile(onnxFile, []byte("content"), fs.ModeFile))
	assert.False(t, isPullTargetInstalled(onnxTarget, PullOptions{}))

	onnxTarget.Checksum = pullTestChecksum([]byte("content"))
	assert.True(t, isPullTargetInstalled(onnxTarget, PullOptions{}))
	assert.False(t, isPullTargetInstalled(onnxTarget, PullOptions{Force: true}))

	onnxTarget.Checksum = ""
	assert.True(t, isPullTargetInstalled(onnxTarget, PullOptions{}))
	require.NoError(t, os.Remove(onnxFile))
	onnxTarget.Checksum = sum
	assert.False(t, isPullTargetInstalled(onnxTarget, PullOptions{}))

	tfTarget := &PullTarget{Provider: PullProviderTensorFlow, Dir: filepath.Join(dir, "facenet"), Checksum: sum}
	assert.False(t, isPullTargetInstalled(tfTarget, PullOptions{}))
	require.NoError(t, os.MkdirAll(tfTarget.Dir, fs.ModeDir))
	require.NoError(t, os.WriteFile(filepath.Join(tfTarget.Dir, completionFileName), []byte("facenet 20260101 "+sum+"\n"), fs.ModeFile))
	assert.True(t, isPullTargetInstalled(tfTarget, PullOptions{}))
	assert.False(t, isPullTargetInstalled(tfTarget, PullOptions{Force: true}))

	assert.False(t, isPullTargetInstalled(&PullTarget{Provider: PullProviderOllama}, PullOptions{}))
}

func TestSkippedPullResult(t *testing.T) {
	result := skippedPullResult(&PullTarget{Name: "gemma4:latest", ModelType: ModelTypeCaption, Provider: PullProviderOllama}, "cloud model")

	assert.Equal(t, "gemma4:latest", result.Model)
	assert.Equal(t, "caption", result.Type)
	assert.Equal(t, PullActionSkipped, result.Action)
	assert.Equal(t, PullStatusSkipped, result.Status)
	assert.Equal(t, "cloud model", result.Message)

	result = skippedPullResult(&PullTarget{ModelType: ModelTypeNsfw, Provider: PullProviderONNX}, "missing model name")
	assert.Equal(t, "nsfw", result.Model)
}

func TestPlanPullTarget(t *testing.T) {
	dir := t.TempDir()
	sum := pullTestChecksum([]byte("content"))

	ollamaTarget := &PullTarget{Name: "gemma4:latest", Provider: PullProviderOllama}
	result := planPullTarget(ollamaTarget, PullOptions{})
	assert.Equal(t, PullActionPulled, result.Action)
	assert.Equal(t, PullStatusDryRun, result.Status)

	onnxTarget := &PullTarget{Name: "labels", Provider: PullProviderONNX, File: filepath.Join(dir, "model.onnx"), Checksum: sum}
	result = planPullTarget(onnxTarget, PullOptions{})
	assert.Equal(t, PullActionUpdated, result.Action)
	assert.Equal(t, PullStatusDryRun, result.Status)

	require.NoError(t, os.WriteFile(onnxTarget.File, []byte("content"), fs.ModeFile))

	result = planPullTarget(onnxTarget, PullOptions{})
	assert.Equal(t, PullActionSkipped, result.Action)
	assert.Equal(t, PullStatusDryRun, result.Status)
	assert.Equal(t, "already installed", result.Message)

	result = planPullTarget(onnxTarget, PullOptions{Force: true})
	assert.Equal(t, PullActionUpdated, result.Action)
}

func TestPullModelsDryRun(t *testing.T) {
	modelsPath := t.TempDir()
	content := []byte("onnx-content")
	sum := pullTestChecksum(content)

	label := &Model{Type: ModelTypeLabels, Name: "labels_model", ONNX: &onnx.ModelInfo{File: "labels_model.onnx", SHA256: sum}}
	faceNet := &Model{Type: ModelTypeFace, Name: "facenet", TensorFlow: &tensorflow.ModelInfo{Tags: []string{"serve"}}}
	caption := pullTestOllamaModel("gemma4:latest", "http://127.0.0.1:1/api/generate")
	remote := &Model{Type: ModelTypeCaption, Engine: "openai", Model: "gpt-4o-mini", Service: Service{Uri: "https://api.example.com/v1/responses", RequestFormat: ApiFormatOpenAI}}

	targets, err := ResolvePullTargets(Models{label, faceNet, caption, remote, nil}, PullOptions{ModelsPath: modelsPath})
	require.NoError(t, err)
	require.Len(t, targets, 4)

	results := PullModels(context.Background(), targets, PullOptions{ModelsPath: modelsPath, DryRun: true})
	require.Len(t, results, 4)

	assert.Equal(t, PullActionUpdated, results[0].Action)
	assert.Equal(t, PullStatusDryRun, results[0].Status)
	assert.Equal(t, PullActionUpdated, results[1].Action)
	assert.Equal(t, PullStatusDryRun, results[1].Status)
	assert.Equal(t, PullActionPulled, results[2].Action)
	assert.Equal(t, PullStatusDryRun, results[2].Status)
	assert.Equal(t, PullActionSkipped, results[3].Action)
	assert.Equal(t, PullStatusSkipped, results[3].Status)

	// Dry-run must not create model files.
	_, err = os.Stat(filepath.Join(modelsPath, "labels_model"))
	assert.True(t, os.IsNotExist(err))
	_, err = os.Stat(filepath.Join(modelsPath, "facenet"))
	assert.True(t, os.IsNotExist(err))

	// Installed artifacts are reported as skipped unless force is set.
	require.NoError(t, os.MkdirAll(filepath.Join(modelsPath, "labels_model"), fs.ModeDir))
	require.NoError(t, os.WriteFile(filepath.Join(modelsPath, "labels_model", "labels_model.onnx"), content, fs.ModeFile))

	installed, err := ResolvePullTargets(Models{label, faceNet, caption}, PullOptions{ModelsPath: modelsPath, Selected: []string{"labels_model"}})
	require.NoError(t, err)
	results = PullModels(context.Background(), installed, PullOptions{ModelsPath: modelsPath, DryRun: true})
	require.Len(t, results, 1)
	assert.Equal(t, PullActionSkipped, results[0].Action)
	assert.Equal(t, PullStatusDryRun, results[0].Status)

	results = PullModels(context.Background(), installed, PullOptions{ModelsPath: modelsPath, DryRun: true, Force: true})
	require.Len(t, results, 1)
	assert.Equal(t, PullActionUpdated, results[0].Action)
}

func TestPullModelsInvalidTargets(t *testing.T) {
	results := PullModels(context.Background(), []*PullTarget{nil, {Name: "unknown", Provider: "mystery"}}, PullOptions{})
	require.Len(t, results, 2)

	assert.Equal(t, PullStatusError, results[0].Status)
	assert.Contains(t, results[0].Error, "invalid pull target")

	assert.Equal(t, PullStatusError, results[1].Status)
	assert.Contains(t, results[1].Error, "unsupported pull provider mystery")
}

func TestPullONNX(t *testing.T) {
	content := []byte("onnx-model-bytes")
	sum := pullTestChecksum(content)

	var requests atomic.Int32

	mux := http.NewServeMux()
	mux.HandleFunc("/onnx/efficientformerv2_s2.onnx", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)

		if r.URL.Query().Get("fail") == "1" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		_, _ = w.Write(content)
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	model := &Model{Type: ModelTypeLabels, Name: "efficientformerv2_s2", ONNX: &onnx.ModelInfo{File: "efficientformerv2_s2.onnx", SHA256: sum}}
	modelsPath := t.TempDir()
	opts := PullOptions{ModelsPath: modelsPath, ONNXRepo: server.URL + "/onnx/"}

	resolve := func() []*PullTarget {
		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)
		require.Len(t, targets, 1)

		return targets
	}

	t.Run("DownloadThenSkip", func(t *testing.T) {
		results := PullModels(context.Background(), resolve(), opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)
		assert.Equal(t, PullActionUpdated, results[0].Action)
		assert.Equal(t, PullProviderONNX, results[0].Provider)
		assert.Contains(t, results[0].Message, "saved to")

		data, err := os.ReadFile(filepath.Join(modelsPath, "efficientformerv2_s2", "efficientformerv2_s2.onnx"))
		require.NoError(t, err)
		assert.Equal(t, content, data)
		assert.Equal(t, int32(1), requests.Load())

		results = PullModels(context.Background(), resolve(), opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusSkipped, results[0].Status)
		assert.Equal(t, PullActionSkipped, results[0].Action)
		assert.Equal(t, "already installed", results[0].Message)
		assert.Equal(t, int32(1), requests.Load())

		forceOpts := opts
		forceOpts.Force = true
		results = PullModels(context.Background(), resolve(), forceOpts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)
		assert.Equal(t, int32(2), requests.Load())
	})
	t.Run("ReplacesMismatchedFile", func(t *testing.T) {
		file := filepath.Join(modelsPath, "efficientformerv2_s2", "efficientformerv2_s2.onnx")
		require.NoError(t, os.WriteFile(file, []byte("corrupt"), fs.ModeFile))

		before := requests.Load()
		results := PullModels(context.Background(), resolve(), opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)
		assert.Equal(t, before+1, requests.Load())

		data, err := os.ReadFile(file)
		require.NoError(t, err)
		assert.Equal(t, content, data)

		entries, err := os.ReadDir(modelsPath)
		require.NoError(t, err)

		for _, entry := range entries {
			assert.False(t, strings.HasPrefix(entry.Name(), ".pull-"), "temporary directory was not cleaned up")
		}
	})
	t.Run("RetriesServerError", func(t *testing.T) {
		var attempts atomic.Int32
		retryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if attempts.Add(1) == 1 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}

			_, _ = w.Write(content)
		}))
		defer retryServer.Close()

		retryPath := t.TempDir()
		retryOpts := PullOptions{ModelsPath: retryPath, ONNXRepo: retryServer.URL + "/onnx/", Retries: 1, RetryDelay: time.Millisecond}
		targets, err := ResolvePullTargets(Models{model}, retryOpts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, retryOpts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)
		assert.Equal(t, int32(2), attempts.Load())
	})
	t.Run("NotFound", func(t *testing.T) {
		var attempts atomic.Int32
		notFoundServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			w.WriteHeader(http.StatusNotFound)
		}))
		defer notFoundServer.Close()

		opts404 := PullOptions{ModelsPath: t.TempDir(), ONNXRepo: notFoundServer.URL + "/onnx/", Retries: 2, RetryDelay: time.Millisecond}
		targets, err := ResolvePullTargets(Models{model}, opts404)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, opts404)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusError, results[0].Status)
		assert.Equal(t, PullActionUpdated, results[0].Action)
		assert.Contains(t, results[0].Error, "HTTP 404")
		assert.Equal(t, int32(1), attempts.Load())
	})
	t.Run("ChecksumMismatch", func(t *testing.T) {
		badModel := &Model{Type: ModelTypeLabels, Name: "bad-model", ONNX: &onnx.ModelInfo{File: "bad-model.onnx", SHA256: strings.Repeat("0", 64)}}
		badPath := t.TempDir()

		badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(content)
		}))
		defer badServer.Close()

		badOpts := PullOptions{ModelsPath: badPath, ONNXRepo: badServer.URL + "/onnx/"}
		targets, err := ResolvePullTargets(Models{badModel}, badOpts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, badOpts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusError, results[0].Status)
		assert.Contains(t, results[0].Error, "checksum mismatch")
		assert.Contains(t, results[0].Error, "expected")
		assert.Contains(t, results[0].Error, "got")

		_, statErr := os.Stat(filepath.Join(badPath, "bad-model", "bad-model.onnx"))
		assert.True(t, os.IsNotExist(statErr))
	})
	t.Run("ConnectionError", func(t *testing.T) {
		closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		closedURL := closed.URL
		closed.Close()

		connOpts := PullOptions{ModelsPath: t.TempDir(), ONNXRepo: closedURL + "/onnx/", Timeout: 5 * time.Second}
		targets, err := ResolvePullTargets(Models{model}, connOpts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, connOpts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusError, results[0].Status)
		assert.Contains(t, results[0].Error, "download failed")
	})
	t.Run("Timeout", func(t *testing.T) {
		slowServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		defer slowServer.Close()

		timeoutOpts := PullOptions{ModelsPath: t.TempDir(), ONNXRepo: slowServer.URL + "/onnx/", Timeout: 50 * time.Millisecond}
		targets, err := ResolvePullTargets(Models{model}, timeoutOpts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, timeoutOpts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusError, results[0].Status)
		assert.Contains(t, results[0].Error, "timed out after 50ms")
	})
}

func TestPullOllama(t *testing.T) {
	t.Run("SuccessAndAuth", func(t *testing.T) {
		var requests atomic.Int32
		var mu = make(chan struct{}, 1)

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu <- struct{}{}
			defer func() { <-mu }()

			requests.Add(1)

			assert.Equal(t, http.MethodPost, r.Method)
			assert.Equal(t, "/api/pull", r.URL.Path)
			assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
			assert.Equal(t, "Bearer secret-token", r.Header.Get("Authorization"))

			var body struct {
				Model  string `json:"model"`
				Stream *bool  `json:"stream"`
			}

			if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&body)) {
				return
			}

			assert.Equal(t, "tiny:latest", body.Model)
			if assert.NotNil(t, body.Stream) {
				assert.False(t, *body.Stream)
			}

			_, _ = w.Write([]byte(`{"status":"success"}`))
		}))
		defer server.Close()

		model := pullTestOllamaModel("tiny:latest", server.URL+"/api/generate")
		model.Service.Key = "secret-token"

		opts := PullOptions{ModelsPath: t.TempDir()}
		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)
		require.Len(t, targets, 1)
		assert.Equal(t, server.URL, targets[0].Endpoint)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)
		assert.Equal(t, PullActionPulled, results[0].Action)
		assert.Equal(t, PullProviderOllama, results[0].Provider)
		assert.Equal(t, "tiny:latest", results[0].Model)

		// Re-running is idempotent.
		results = PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)
		assert.Equal(t, int32(2), requests.Load())
	})
	t.Run("StreamingResponse", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("{\"status\":\"pulling manifest\"}\n{\"status\":\"downloading\"}\n{\"status\":\"success\",\"done\":true}\n"))
		}))
		defer server.Close()

		model := pullTestOllamaModel("tiny:latest", server.URL+"/api/generate")
		opts := PullOptions{ModelsPath: t.TempDir()}
		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)
	})
	t.Run("NameKeyFallback", func(t *testing.T) {
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)

			var body struct {
				Model string `json:"model"`
				Name  string `json:"name"`
			}

			if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&body)) {
				return
			}

			if body.Name == "" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"missing name"}`))
				return
			}

			assert.Equal(t, "tiny:latest", body.Name)
			_, _ = w.Write([]byte(`{"status":"success"}`))
		}))
		defer server.Close()

		model := pullTestOllamaModel("tiny:latest", server.URL+"/api/generate")
		opts := PullOptions{ModelsPath: t.TempDir()}
		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)
		assert.Equal(t, int32(2), requests.Load())
	})
	t.Run("BadRequestTwice", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid tag"}`))
		}))
		defer server.Close()

		model := pullTestOllamaModel("tiny:latest", server.URL+"/api/generate")
		opts := PullOptions{ModelsPath: t.TempDir()}
		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusError, results[0].Status)
		assert.Contains(t, results[0].Error, "HTTP 400")
		assert.Contains(t, results[0].Error, "invalid tag")
	})
	t.Run("NotFound", func(t *testing.T) {
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"model 'tiny:latest' not found"}`))
		}))
		defer server.Close()

		model := pullTestOllamaModel("tiny:latest", server.URL+"/api/generate")
		opts := PullOptions{ModelsPath: t.TempDir(), Retries: 2, RetryDelay: time.Millisecond}
		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusError, results[0].Status)
		assert.Contains(t, results[0].Error, "HTTP 404")
		assert.Contains(t, results[0].Error, "not found")
		assert.Equal(t, int32(1), requests.Load())
	})
	t.Run("RetriesServerError", func(t *testing.T) {
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if requests.Add(1) == 1 {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"busy"}`))
				return
			}

			_, _ = w.Write([]byte(`{"status":"success"}`))
		}))
		defer server.Close()

		model := pullTestOllamaModel("tiny:latest", server.URL+"/api/generate")
		opts := PullOptions{ModelsPath: t.TempDir(), Retries: 1, RetryDelay: time.Millisecond}
		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)
		assert.Equal(t, int32(2), requests.Load())
	})
	t.Run("Unreachable", func(t *testing.T) {
		closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		closedURL := closed.URL
		closed.Close()

		// Credentials in the URI must not appear in the error message.
		model := pullTestOllamaModel("tiny:latest", strings.Replace(closedURL, "http://", "http://user:secret@", 1)+"/api/generate")
		opts := PullOptions{ModelsPath: t.TempDir(), Timeout: 5 * time.Second, Retries: 0}

		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusError, results[0].Status)
		assert.Contains(t, results[0].Error, "Ollama service not reachable at")
		assert.Contains(t, results[0].Error, "--ollama-uri")
		assert.NotContains(t, results[0].Error, "secret")
	})
	t.Run("Timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		defer server.Close()

		model := pullTestOllamaModel("tiny:latest", server.URL+"/api/generate")
		opts := PullOptions{ModelsPath: t.TempDir(), Timeout: 50 * time.Millisecond, Retries: 1, RetryDelay: time.Millisecond}
		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusError, results[0].Status)
		assert.Contains(t, results[0].Error, "timed out after 50ms")
	})
	t.Run("OllamaURIOverride", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"status":"success"}`))
		}))
		defer server.Close()

		model := pullTestOllamaModel("tiny:latest", "http://unused.invalid:11434/api/generate")
		opts := PullOptions{ModelsPath: t.TempDir(), OllamaURI: server.URL}
		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)
		require.Len(t, targets, 1)
		assert.Equal(t, server.URL, targets[0].Endpoint)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)
	})
}

func TestPullOllamaCloudSkipped(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()

	model := &Model{Type: ModelTypeCaption, Engine: ollama.EngineName, Model: "minimax-m3:cloud", Service: Service{Uri: server.URL + "/api/generate", RequestFormat: ApiFormatOllama}}
	opts := PullOptions{ModelsPath: t.TempDir()}
	targets, err := ResolvePullTargets(Models{model}, opts)
	require.NoError(t, err)
	require.Len(t, targets, 1)

	results := PullModels(context.Background(), targets, opts)
	require.Len(t, results, 1)
	assert.Equal(t, PullStatusSkipped, results[0].Status)
	assert.Equal(t, PullActionSkipped, results[0].Action)
	assert.Equal(t, "cloud model", results[0].Message)
	assert.Equal(t, int32(0), requests.Load())
}

func TestPostOllamaPull(t *testing.T) {
	resp, err := postOllamaPull(context.Background(), "://bad", "tiny:latest", "model", "")
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Contains(t, err.Error(), "invalid Ollama URI")
}

func TestOllamaErrorText(t *testing.T) {
	assert.Equal(t, "no error message", ollamaErrorText(nil))
	assert.Equal(t, "model not found", ollamaErrorText([]byte(`{"error":"model not found"}`)))
	assert.Equal(t, "plain text", ollamaErrorText([]byte(" plain text \n")))
	assert.Equal(t, "no error message", ollamaErrorText([]byte("   ")))

	long := strings.Repeat("x", 300)
	assert.Len(t, ollamaErrorText([]byte(long)), 200)
}

func TestParseOllamaPullResponse(t *testing.T) {
	t.Run("SuccessStatus", func(t *testing.T) {
		require.NoError(t, parseOllamaPullResponse(strings.NewReader(`{"status":"success"}`), "tiny"))
	})
	t.Run("Done", func(t *testing.T) {
		require.NoError(t, parseOllamaPullResponse(strings.NewReader("{\"status\":\"pulling\"}\n{\"done\":true}\n"), "tiny"))
	})
	t.Run("ErrorField", func(t *testing.T) {
		err := parseOllamaPullResponse(strings.NewReader(`{"error":"tag missing"}`), "tiny")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "tag missing")
	})
	t.Run("Empty", func(t *testing.T) {
		err := parseOllamaPullResponse(strings.NewReader(""), "tiny")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "empty response")
	})
	t.Run("Incomplete", func(t *testing.T) {
		err := parseOllamaPullResponse(strings.NewReader(`{"status":"pulling"}`), "tiny")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "did not complete")
	})
	t.Run("InvalidJSON", func(t *testing.T) {
		err := parseOllamaPullResponse(strings.NewReader(`{"status":`), "tiny")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid response")
		assert.True(t, isRetryableError(err))
	})
}

func TestRetryPull(t *testing.T) {
	t.Run("SuccessAfterRetry", func(t *testing.T) {
		attempts := 0
		err := retryPull(context.Background(), PullOptions{Retries: 2, RetryDelay: time.Millisecond}, func() error {
			attempts++
			if attempts == 1 {
				return &retryableError{err: errors.New("transient")}
			}

			return nil
		})

		require.NoError(t, err)
		assert.Equal(t, 2, attempts)
	})
	t.Run("NonRetryable", func(t *testing.T) {
		attempts := 0
		err := retryPull(context.Background(), PullOptions{Retries: 2, RetryDelay: time.Millisecond}, func() error {
			attempts++
			return errors.New("permanent")
		})

		require.Error(t, err)
		assert.Equal(t, 1, attempts)
	})
	t.Run("Exhausted", func(t *testing.T) {
		attempts := 0
		err := retryPull(context.Background(), PullOptions{Retries: 2, RetryDelay: time.Millisecond}, func() error {
			attempts++
			return &retryableError{err: errors.New("transient")}
		})

		require.Error(t, err)
		assert.Equal(t, 3, attempts)
		assert.Contains(t, err.Error(), "transient")
	})
	t.Run("NoRetries", func(t *testing.T) {
		attempts := 0
		err := retryPull(context.Background(), PullOptions{Retries: 0, RetryDelay: time.Millisecond}, func() error {
			attempts++
			return &retryableError{err: errors.New("transient")}
		})

		require.Error(t, err)
		assert.Equal(t, 1, attempts)
	})
	t.Run("Canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		attempts := 0
		err := retryPull(ctx, PullOptions{Retries: 2, RetryDelay: time.Hour}, func() error {
			attempts++
			return &retryableError{err: errors.New("transient")}
		})

		require.ErrorIs(t, err, context.Canceled)
		assert.Equal(t, 1, attempts)
	})
	t.Run("BackoffCap", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()

		err := retryPull(ctx, PullOptions{Retries: 1, RetryDelay: time.Hour}, func() error {
			return &retryableError{err: errors.New("transient")}
		})

		require.ErrorIs(t, err, context.DeadlineExceeded)
	})
}

func TestIsRetryableError(t *testing.T) {
	assert.False(t, isRetryableError(nil))
	assert.True(t, isRetryableError(&retryableError{err: errors.New("x")}))
	assert.True(t, isRetryableError(&ollamaUnreachableError{uri: "http://x", err: errors.New("x")}))
	assert.False(t, isRetryableError(errors.New("x")))

	wrapped := &retryableError{err: errors.New("inner")}
	assert.Equal(t, "inner", wrapped.Error())
	assert.Equal(t, "inner", wrapped.Unwrap().Error())
}

func TestDownloadWithRetriesInvalidURL(t *testing.T) {
	err := downloadWithRetries(context.Background(), "ftp://example.com/model.onnx", filepath.Join(t.TempDir(), "model.onnx"), PullOptions{Retries: 0, RetryDelay: time.Millisecond})
	require.Error(t, err)
	assert.False(t, isRetryableError(err))
}

func TestFileSize(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file.bin")
	require.NoError(t, os.WriteFile(file, []byte("12345"), fs.ModeFile))

	size, err := fileSize(file)
	require.NoError(t, err)
	assert.Equal(t, int64(5), size)

	size, err = fileSize(filepath.Join(t.TempDir(), "missing"))
	require.Error(t, err)
	assert.Equal(t, int64(0), size)
}

func TestChecksumOrDash(t *testing.T) {
	assert.Equal(t, "-", checksumOrDash(""))
	assert.Equal(t, "abc", checksumOrDash("abc"))
}

func TestArchiveKind(t *testing.T) {
	dir := t.TempDir()

	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(p, data, fs.ModeFile))
		return p
	}

	zipPath := write("a.zip", pullTestZip(t, map[string]string{"model/saved_model.pb": "x"}))
	kind, err := archiveKind(zipPath)
	require.NoError(t, err)
	assert.Equal(t, "zip", kind)

	tgzPath := write("a.tar.gz", pullTestTar(t, []pullTestTarEntry{{Name: "model/saved_model.pb", Body: "x"}}, true))
	kind, err = archiveKind(tgzPath)
	require.NoError(t, err)
	assert.Equal(t, "targz", kind)

	tarPath := write("a.tar", pullTestTar(t, []pullTestTarEntry{{Name: "model/saved_model.pb", Body: "x"}}, false))
	kind, err = archiveKind(tarPath)
	require.NoError(t, err)
	assert.Equal(t, "tar", kind)

	badPath := write("bad.bin", []byte("not an archive"))
	kind, err = archiveKind(badPath)
	require.Error(t, err)
	assert.Empty(t, kind)

	kind, err = archiveKind(filepath.Join(dir, "missing"))
	require.Error(t, err)
	assert.Empty(t, kind)
}

func TestExtractArchive(t *testing.T) {
	dir := t.TempDir()

	zipPath := filepath.Join(dir, "model.zip")
	require.NoError(t, os.WriteFile(zipPath, pullTestZip(t, map[string]string{"bundle/saved_model.pb": "zip"}), fs.ModeFile))

	zipDir := filepath.Join(dir, "zip-out")
	require.NoError(t, os.MkdirAll(zipDir, fs.ModeDir))
	require.NoError(t, extractArchive(zipPath, zipDir))

	data, err := os.ReadFile(filepath.Join(zipDir, "bundle", "saved_model.pb"))
	require.NoError(t, err)
	assert.Equal(t, "zip", string(data))

	tgzPath := filepath.Join(dir, "model.tar.gz")
	require.NoError(t, os.WriteFile(tgzPath, pullTestTar(t, []pullTestTarEntry{{Name: "bundle/saved_model.pb", Body: "tar"}}, true), fs.ModeFile))

	tarDir := filepath.Join(dir, "tar-out")
	require.NoError(t, os.MkdirAll(tarDir, fs.ModeDir))
	require.NoError(t, extractArchive(tgzPath, tarDir))

	data, err = os.ReadFile(filepath.Join(tarDir, "bundle", "saved_model.pb"))
	require.NoError(t, err)
	assert.Equal(t, "tar", string(data))

	badPath := filepath.Join(dir, "bad.bin")
	require.NoError(t, os.WriteFile(badPath, []byte("not an archive"), fs.ModeFile))
	assert.Error(t, extractArchive(badPath, t.TempDir()))
}

func TestArchiveEntryPath(t *testing.T) {
	base := t.TempDir()

	got, err := archiveEntryPath(base, "a/b.txt")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(base, "a", "b.txt"), got)

	got, err = archiveEntryPath(base, "a/./b.txt")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(base, "a", "b.txt"), got)

	for _, name := range []string{
		"",
		"a\\b.txt",
		"../escape.txt",
		"/absolute.txt",
		"C:/drive.txt",
		"a/../../escape.txt",
		"a/.hidden/file",
		"__MACOSX/file",
		"a/\x00b",
	} {
		t.Run("Invalid/"+name, func(t *testing.T) {
			got, err = archiveEntryPath(base, name)
			require.Error(t, err)
			assert.Empty(t, got)
		})
	}
}

func TestExtractTarArchive(t *testing.T) {
	dir := t.TempDir()

	t.Run("SkipsUnsafeAndSpecial", func(t *testing.T) {
		archive := filepath.Join(dir, "mixed.tar")
		entries := []pullTestTarEntry{
			{Name: "bundle/", Typeflag: tar.TypeDir},
			{Name: "bundle/saved_model.pb", Body: "ok"},
			{Name: "../escape.txt", Body: "bad"},
			{Name: "bundle/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
			{Name: "bundle/fifo", Typeflag: tar.TypeFifo},
			{Name: ".hidden", Body: "bad"},
		}

		require.NoError(t, os.WriteFile(archive, pullTestTar(t, entries, false), fs.ModeFile))

		out := filepath.Join(dir, "out")
		require.NoError(t, os.MkdirAll(out, fs.ModeDir))
		require.NoError(t, extractTarArchive(archive, out, false))

		data, err := os.ReadFile(filepath.Join(out, "bundle", "saved_model.pb"))
		require.NoError(t, err)
		assert.Equal(t, "ok", string(data))

		_, err = os.Stat(filepath.Join(dir, "escape.txt"))
		assert.True(t, os.IsNotExist(err))

		_, err = os.Stat(filepath.Join(out, "bundle", "link"))
		assert.True(t, os.IsNotExist(err))

		_, err = os.Stat(filepath.Join(out, "bundle", "fifo"))
		assert.True(t, os.IsNotExist(err))

		_, err = os.Stat(filepath.Join(out, ".hidden"))
		assert.True(t, os.IsNotExist(err))
	})
	t.Run("InvalidGzip", func(t *testing.T) {
		archive := filepath.Join(dir, "bad.tar.gz")
		require.NoError(t, os.WriteFile(archive, []byte{0x1f, 0x8b, 0x00, 0x01}, fs.ModeFile))

		err := extractTarArchive(archive, t.TempDir(), true)
		require.Error(t, err)
	})
	t.Run("InvalidTar", func(t *testing.T) {
		archive := filepath.Join(dir, "bad.tar")
		require.NoError(t, os.WriteFile(archive, []byte("not a tar archive at all"), fs.ModeFile))

		err := extractTarArchive(archive, t.TempDir(), false)
		require.Error(t, err)
	})
	t.Run("MissingArchive", func(t *testing.T) {
		err := extractTarArchive(filepath.Join(dir, "missing.tar"), t.TempDir(), false)
		require.Error(t, err)
	})
}

func TestArchiveModelRoot(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		root, err := archiveModelRoot(t.TempDir())
		require.Error(t, err)
		assert.Empty(t, root)
		assert.Contains(t, err.Error(), "archive is empty")
	})
	t.Run("OnlyHidden", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".DS_Store"), []byte("x"), fs.ModeFile))

		root, err := archiveModelRoot(dir)
		require.Error(t, err)
		assert.Empty(t, root)
	})
	t.Run("SingleDirectory", func(t *testing.T) {
		dir := t.TempDir()
		bundle := filepath.Join(dir, "bundle")
		require.NoError(t, os.MkdirAll(bundle, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "._ignored"), []byte("x"), fs.ModeFile))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "Thumbs.db"), []byte("x"), fs.ModeFile))

		root, err := archiveModelRoot(dir)
		require.NoError(t, err)
		assert.Equal(t, bundle, root)
	})
	t.Run("FlatArchive", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "variables"), fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "saved_model.pb"), []byte("x"), fs.ModeFile))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "variables", "variables.data"), []byte("x"), fs.ModeFile))

		root, err := archiveModelRoot(dir)
		require.NoError(t, err)
		assert.Equal(t, dir, root)
	})
	t.Run("MissingDir", func(t *testing.T) {
		root, err := archiveModelRoot(filepath.Join(t.TempDir(), "missing"))
		require.Error(t, err)
		assert.Empty(t, root)
	})
}

func TestInstallModelDir(t *testing.T) {
	t.Run("Fresh", func(t *testing.T) {
		parent := t.TempDir()
		workDir := filepath.Join(parent, "work")
		require.NoError(t, os.MkdirAll(workDir, fs.ModeDir))

		rootDir := filepath.Join(workDir, "extract")
		require.NoError(t, os.MkdirAll(rootDir, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(rootDir, "saved_model.pb"), []byte("new"), fs.ModeFile))

		targetDir := filepath.Join(parent, "facenet")
		require.NoError(t, installModelDir(rootDir, targetDir, workDir))

		data, err := os.ReadFile(filepath.Join(targetDir, "saved_model.pb"))
		require.NoError(t, err)
		assert.Equal(t, "new", string(data))
	})
	t.Run("ReplacesExisting", func(t *testing.T) {
		parent := t.TempDir()
		workDir := filepath.Join(parent, "work")
		require.NoError(t, os.MkdirAll(workDir, fs.ModeDir))

		rootDir := filepath.Join(workDir, "extract")
		require.NoError(t, os.MkdirAll(rootDir, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(rootDir, "saved_model.pb"), []byte("new"), fs.ModeFile))

		targetDir := filepath.Join(parent, "facenet")
		require.NoError(t, os.MkdirAll(targetDir, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(targetDir, "old.pb"), []byte("old"), fs.ModeFile))

		require.NoError(t, installModelDir(rootDir, targetDir, workDir))

		data, err := os.ReadFile(filepath.Join(targetDir, "saved_model.pb"))
		require.NoError(t, err)
		assert.Equal(t, "new", string(data))

		_, err = os.Stat(filepath.Join(targetDir, "old.pb"))
		assert.True(t, os.IsNotExist(err))

		old, err := os.ReadFile(filepath.Join(workDir, "previous", "old.pb"))
		require.NoError(t, err)
		assert.Equal(t, "old", string(old))
	})
	t.Run("RestoresOnFailure", func(t *testing.T) {
		parent := t.TempDir()
		workDir := filepath.Join(parent, "work")
		require.NoError(t, os.MkdirAll(workDir, fs.ModeDir))

		targetDir := filepath.Join(parent, "facenet")
		require.NoError(t, os.MkdirAll(targetDir, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(targetDir, "old.pb"), []byte("old"), fs.ModeFile))

		err := installModelDir(filepath.Join(workDir, "missing"), targetDir, workDir)
		require.Error(t, err)

		old, readErr := os.ReadFile(filepath.Join(targetDir, "old.pb"))
		require.NoError(t, readErr)
		assert.Equal(t, "old", string(old))
	})
}

func TestPullTensorFlow(t *testing.T) {
	archive := pullTestZip(t, map[string]string{
		"facenet/saved_model.pb":             "model",
		"facenet/variables/variables.data-0": "weights",
	})
	archiveSum := pullTestChecksum(archive)

	var requests atomic.Int32

	mux := http.NewServeMux()
	mux.HandleFunc("/facenet.zip", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write(archive)
	})
	mux.HandleFunc("/custom.tar.gz", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write(pullTestTar(t, []pullTestTarEntry{
			{Name: "saved_model.pb", Body: "flat-model"},
			{Name: "variables/variables.data-0", Body: "flat-weights"},
		}, true))
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	t.Run("FacenetZip", func(t *testing.T) {
		modelsPath := t.TempDir()
		model := &Model{Type: ModelTypeFace, Name: "facenet", TensorFlow: &tensorflow.ModelInfo{Url: server.URL + "/facenet.zip", SHA256: archiveSum}}
		opts := PullOptions{ModelsPath: modelsPath}

		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)
		require.Len(t, targets, 1)
		assert.Equal(t, filepath.Join(modelsPath, "facenet"), targets[0].Dir)

		before := requests.Load()
		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)
		assert.Equal(t, PullActionUpdated, results[0].Action)
		assert.Equal(t, PullProviderTensorFlow, results[0].Provider)
		assert.Contains(t, results[0].Message, "installed in")
		assert.Equal(t, before+1, requests.Load())

		data, err := os.ReadFile(filepath.Join(modelsPath, "facenet", "saved_model.pb"))
		require.NoError(t, err)
		assert.Equal(t, "model", string(data))

		weights, err := os.ReadFile(filepath.Join(modelsPath, "facenet", "variables", "variables.data-0"))
		require.NoError(t, err)
		assert.Equal(t, "weights", string(weights))

		marker, err := os.ReadFile(filepath.Join(modelsPath, "facenet", completionFileName))
		require.NoError(t, err)
		assert.Contains(t, string(marker), "facenet ")
		assert.Contains(t, string(marker), archiveSum)

		// Second pull skips the installed model.
		results = PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusSkipped, results[0].Status)
		assert.Equal(t, PullActionSkipped, results[0].Action)
		assert.Equal(t, "already installed", results[0].Message)

		// Forced pull downloads it again.
		forceOpts := opts
		forceOpts.Force = true
		results = PullModels(context.Background(), targets, forceOpts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)

		entries, err := os.ReadDir(modelsPath)
		require.NoError(t, err)

		for _, entry := range entries {
			assert.False(t, strings.HasPrefix(entry.Name(), ".pull-"), "temporary directory was not cleaned up")
		}
	})
	t.Run("FlatTarGzFromRepo", func(t *testing.T) {
		modelsPath := t.TempDir()
		model := &Model{Type: ModelTypeLabels, Name: "inception-v3-tensorflow2-classification-v2", TensorFlow: &tensorflow.ModelInfo{}}
		opts := PullOptions{ModelsPath: modelsPath, TFRepo: server.URL + "/tf/"}

		// The handler serves the flat archive at a fixed path, so point TFRepo at it via a custom model URL.
		model.TensorFlow.Url = server.URL + "/custom.tar.gz"

		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)
		require.Len(t, targets, 1)
		assert.Equal(t, filepath.Join(modelsPath, "inception-v3-tensorflow2-classification-v2"), targets[0].Dir)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)

		data, err := os.ReadFile(filepath.Join(modelsPath, "inception-v3-tensorflow2-classification-v2", "saved_model.pb"))
		require.NoError(t, err)
		assert.Equal(t, "flat-model", string(data))

		marker, err := os.ReadFile(filepath.Join(modelsPath, "inception-v3-tensorflow2-classification-v2", completionFileName))
		require.NoError(t, err)
		assert.Contains(t, string(marker), " -")

		// Without a checksum, the completion marker is enough to skip.
		results = PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusSkipped, results[0].Status)
	})
	t.Run("ChecksumMismatch", func(t *testing.T) {
		modelsPath := t.TempDir()
		model := &Model{Type: ModelTypeFace, Name: "facenet", TensorFlow: &tensorflow.ModelInfo{Url: server.URL + "/facenet.zip", SHA256: strings.Repeat("0", 64)}}
		opts := PullOptions{ModelsPath: modelsPath}

		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusError, results[0].Status)
		assert.Contains(t, results[0].Error, "checksum mismatch")
		assert.False(t, fs.PathExists(filepath.Join(modelsPath, "facenet")))
	})
	t.Run("ChecksumChangeReplaces", func(t *testing.T) {
		modelsPath := t.TempDir()
		model := &Model{Type: ModelTypeFace, Name: "facenet", TensorFlow: &tensorflow.ModelInfo{Url: server.URL + "/facenet.zip", SHA256: archiveSum}}
		opts := PullOptions{ModelsPath: modelsPath}

		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		require.Equal(t, PullStatusOk, results[0].Status)

		// Install a marker recorded for a different checksum: the model must be downloaded again.
		require.NoError(t, os.WriteFile(filepath.Join(modelsPath, "facenet", completionFileName), []byte("facenet 20260101 "+strings.Repeat("1", 64)+"\n"), fs.ModeFile))

		before := requests.Load()
		results = PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)
		assert.Equal(t, before+1, requests.Load())

		marker, err := os.ReadFile(filepath.Join(modelsPath, "facenet", completionFileName))
		require.NoError(t, err)
		assert.Contains(t, string(marker), archiveSum)
	})
	t.Run("RemovesStaleDirectoryWithoutMarker", func(t *testing.T) {
		modelsPath := t.TempDir()
		staleDir := filepath.Join(modelsPath, "facenet")
		require.NoError(t, os.MkdirAll(staleDir, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(staleDir, "stale.pb"), []byte("stale"), fs.ModeFile))

		model := &Model{Type: ModelTypeFace, Name: "facenet", TensorFlow: &tensorflow.ModelInfo{Url: server.URL + "/facenet.zip", SHA256: archiveSum}}
		opts := PullOptions{ModelsPath: modelsPath}
		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)

		_, err = os.Stat(filepath.Join(staleDir, "stale.pb"))
		assert.True(t, os.IsNotExist(err))
	})
	t.Run("CorruptArchiveKeepsExistingModel", func(t *testing.T) {
		modelsPath := t.TempDir()
		targetDir := filepath.Join(modelsPath, "facenet")
		require.NoError(t, os.MkdirAll(targetDir, fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(targetDir, "saved_model.pb"), []byte("keep"), fs.ModeFile))

		badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("not an archive"))
		}))
		defer badServer.Close()

		model := &Model{Type: ModelTypeFace, Name: "facenet", TensorFlow: &tensorflow.ModelInfo{Url: badServer.URL + "/facenet.zip"}}
		opts := PullOptions{ModelsPath: modelsPath, Force: true}
		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusError, results[0].Status)
		assert.Contains(t, results[0].Error, "unsupported archive format")

		data, err := os.ReadFile(filepath.Join(targetDir, "saved_model.pb"))
		require.NoError(t, err)
		assert.Equal(t, "keep", string(data))
	})
	t.Run("ZipTraversalEntriesSkipped", func(t *testing.T) {
		modelsPath := t.TempDir()
		archiveBytes := pullTestZip(t, map[string]string{
			"../escape.txt":      "bad",
			"__MACOSX/._model":   "bad",
			"bundle/saved_model": "ok",
		})

		traversalServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(archiveBytes)
		}))
		defer traversalServer.Close()

		model := &Model{Type: ModelTypeFace, Name: "facenet", TensorFlow: &tensorflow.ModelInfo{Url: traversalServer.URL + "/facenet.zip"}}
		opts := PullOptions{ModelsPath: modelsPath}
		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)

		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusOk, results[0].Status)

		data, err := os.ReadFile(filepath.Join(modelsPath, "facenet", "saved_model"))
		require.NoError(t, err)
		assert.Equal(t, "ok", string(data))

		_, err = os.Stat(filepath.Join(filepath.Dir(modelsPath), "escape.txt"))
		assert.True(t, os.IsNotExist(err))
	})
	t.Run("DryRunDoesNotDownload", func(t *testing.T) {
		modelsPath := t.TempDir()
		model := &Model{Type: ModelTypeFace, Name: "facenet", TensorFlow: &tensorflow.ModelInfo{Url: server.URL + "/facenet.zip", SHA256: archiveSum}}
		opts := PullOptions{ModelsPath: modelsPath, DryRun: true}

		targets, err := ResolvePullTargets(Models{model}, opts)
		require.NoError(t, err)

		before := requests.Load()
		results := PullModels(context.Background(), targets, opts)
		require.Len(t, results, 1)
		assert.Equal(t, PullStatusDryRun, results[0].Status)
		assert.Equal(t, PullActionUpdated, results[0].Action)
		assert.Equal(t, before, requests.Load())
		assert.False(t, fs.PathExists(filepath.Join(modelsPath, "facenet")))
	})
}

func TestPullParallelLimit(t *testing.T) {
	var active, maxActive atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		current := active.Add(1)

		for {
			observed := maxActive.Load()
			if current <= observed || maxActive.CompareAndSwap(observed, current) {
				break
			}
		}

		time.Sleep(20 * time.Millisecond)
		active.Add(-1)
		_, _ = w.Write([]byte("model"))
	}))
	defer server.Close()

	modelsPath := t.TempDir()
	opts := PullOptions{ModelsPath: modelsPath, ONNXRepo: server.URL + "/onnx/", Parallel: 2}

	models := Models{
		&Model{Type: ModelTypeLabels, Name: "model_a", ONNX: &onnx.ModelInfo{File: "model_a.onnx", SHA256: pullTestChecksum([]byte("model"))}},
		&Model{Type: ModelTypeLabels, Name: "model_b", ONNX: &onnx.ModelInfo{File: "model_b.onnx", SHA256: pullTestChecksum([]byte("model"))}},
		&Model{Type: ModelTypeLabels, Name: "model_c", ONNX: &onnx.ModelInfo{File: "model_c.onnx", SHA256: pullTestChecksum([]byte("model"))}},
		&Model{Type: ModelTypeLabels, Name: "model_d", ONNX: &onnx.ModelInfo{File: "model_d.onnx", SHA256: pullTestChecksum([]byte("model"))}},
	}

	targets, err := ResolvePullTargets(models, opts)
	require.NoError(t, err)

	results := PullModels(context.Background(), targets, opts)

	for _, result := range results {
		assert.Equal(t, PullStatusOk, result.Status)
	}

	assert.LessOrEqual(t, maxActive.Load(), int32(2))
	assert.GreaterOrEqual(t, maxActive.Load(), int32(1))
}

func TestPullModelsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	model := pullTestOllamaModel("tiny:latest", "http://127.0.0.1:9/api/generate")
	opts := PullOptions{ModelsPath: t.TempDir()}
	targets, err := ResolvePullTargets(Models{model}, opts)
	require.NoError(t, err)

	results := PullModels(ctx, targets, opts)
	require.Len(t, results, 1)
	assert.Equal(t, PullStatusError, results[0].Status)
	assert.Contains(t, results[0].Error, "canceled")
}

func TestContainsTarget(t *testing.T) {
	first := &PullTarget{Name: "a"}
	second := &PullTarget{Name: "b"}

	assert.True(t, containsTarget([]*PullTarget{first, second}, first))
	assert.False(t, containsTarget([]*PullTarget{first}, second))
	assert.False(t, containsTarget(nil, first))
}

func TestNewPullTarget(t *testing.T) {
	target, err := newPullTarget(nil, PullOptions{})
	require.NoError(t, err)
	assert.Nil(t, target)

	target, err = newPullTarget(&Model{Type: ModelTypeCaption, Engine: ollama.EngineName, Name: "tiny:latest"}, PullOptions{})
	require.NoError(t, err)
	require.NotNil(t, target)
	assert.Equal(t, PullProviderOllama, target.Provider)
	assert.Equal(t, "tiny:latest", target.Name)

	target, err = newPullTarget(&Model{Type: ModelTypeCaption, Engine: "openai", Model: "gpt-4o-mini", Service: Service{Uri: "https://api.example.com/v1/responses", RequestFormat: ApiFormatOpenAI}}, PullOptions{})
	require.NoError(t, err)
	assert.Equal(t, "openai", target.Provider)
	assert.Equal(t, "remote service model", target.Skip)
}

func TestNewOllamaTarget(t *testing.T) {
	model := pullTestOllamaModel("tiny:latest", "http://ollama:11434/api/generate")
	target, err := newOllamaTarget(&PullTarget{Model: model, Name: "tiny:latest"}, PullOptions{})
	require.NoError(t, err)
	assert.Equal(t, PullProviderOllama, target.Provider)
	assert.Equal(t, "http://ollama:11434", target.Endpoint)
	assert.Empty(t, target.Skip)

	cloud := &Model{Type: ModelTypeCaption, Engine: ollama.EngineName, Model: "minimax-m3:cloud"}
	cloud.ApplyEngineDefaults()
	target, err = newOllamaTarget(&PullTarget{Model: cloud}, PullOptions{})
	require.NoError(t, err)
	assert.Equal(t, "cloud model", target.Skip)

	missing := &Model{Type: ModelTypeCaption, Engine: ollama.EngineName}
	target, err = newOllamaTarget(&PullTarget{Model: missing, Name: "caption"}, PullOptions{})
	require.NoError(t, err)
	assert.Equal(t, "missing model identifier", target.Skip)

	_, err = newOllamaTarget(&PullTarget{Model: model}, PullOptions{OllamaURI: "ftp://bad"})
	require.Error(t, err)
}

func TestNewONNXTarget(t *testing.T) {
	modelsPath := t.TempDir()
	model := &Model{Type: ModelTypeLabels, Name: "model", ONNX: &onnx.ModelInfo{File: "model.onnx", SHA256: strings.Repeat("AB", 32)}}

	target, err := newONNXTarget(&PullTarget{Model: model, Name: "model"}, PullOptions{ModelsPath: modelsPath, ONNXRepo: "https://mirror.example/onnx/"})
	require.NoError(t, err)
	assert.Equal(t, PullProviderONNX, target.Provider)
	assert.Equal(t, filepath.Join(modelsPath, "model", "model.onnx"), target.File)
	assert.Equal(t, "https://mirror.example/onnx/model.onnx", target.URL)
	assert.Equal(t, strings.Repeat("ab", 32), target.Checksum)

	target, err = newONNXTarget(&PullTarget{Model: &Model{Type: ModelTypeLabels, ONNX: &onnx.ModelInfo{}}}, PullOptions{ModelsPath: modelsPath, ONNXRepo: DefaultONNXRepo})
	require.NoError(t, err)
	assert.Equal(t, "missing model name", target.Skip)

	_, err = newONNXTarget(&PullTarget{Model: model}, PullOptions{ModelsPath: modelsPath, ONNXRepo: "ftp://bad"})
	require.Error(t, err)
}

func TestNewTensorFlowTarget(t *testing.T) {
	modelsPath := t.TempDir()
	model := &Model{Type: ModelTypeFace, Name: "facenet", TensorFlow: &tensorflow.ModelInfo{Url: "https://example.com/facenet.zip", SHA256: strings.Repeat("AB", 32)}}

	target, err := newTensorFlowTarget(&PullTarget{Model: model, Name: "facenet"}, PullOptions{ModelsPath: modelsPath, TFRepo: DefaultTFRepo})
	require.NoError(t, err)
	assert.Equal(t, PullProviderTensorFlow, target.Provider)
	assert.Equal(t, filepath.Join(modelsPath, "facenet"), target.Dir)
	assert.Equal(t, "https://example.com/facenet.zip", target.URL)
	assert.Equal(t, strings.Repeat("ab", 32), target.Checksum)

	target, err = newTensorFlowTarget(&PullTarget{Model: &Model{Type: ModelTypeLabels, TensorFlow: &tensorflow.ModelInfo{}}}, PullOptions{ModelsPath: modelsPath, TFRepo: DefaultTFRepo})
	require.NoError(t, err)
	assert.Equal(t, "missing model name", target.Skip)

	badChecksum := &Model{Type: ModelTypeLabels, Name: "x", TensorFlow: &tensorflow.ModelInfo{SHA256: "bad"}}
	_, err = newTensorFlowTarget(&PullTarget{Model: badChecksum}, PullOptions{ModelsPath: modelsPath, TFRepo: DefaultTFRepo})
	require.Error(t, err)
}

func TestRunPullTarget(t *testing.T) {
	result := runPullTarget(context.Background(), &PullTarget{Name: "x", Provider: "mystery"}, PullOptions{Timeout: time.Second})
	assert.Equal(t, PullStatusError, result.Status)
	assert.Contains(t, result.Error, "unsupported pull provider mystery")

	// A canceled context reports a canceled pull.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	model := pullTestOllamaModel("tiny:latest", "http://127.0.0.1:9/api/generate")
	result = runPullTarget(ctx, &PullTarget{Name: "tiny:latest", Provider: PullProviderOllama, Model: model, Endpoint: "http://127.0.0.1:9"}, PullOptions{Timeout: time.Second})
	assert.Equal(t, PullStatusError, result.Status)
	assert.Contains(t, result.Error, "canceled")
}

func TestPullLocalModel(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "model.onnx")
	require.NoError(t, os.WriteFile(file, []byte("content"), fs.ModeFile))
	sum := pullTestChecksum([]byte("content"))

	target := &PullTarget{Name: "model", Provider: PullProviderONNX, File: file, Checksum: sum}
	skipped, message, err := pullLocalModel(context.Background(), target, PullOptions{})
	require.NoError(t, err)
	assert.True(t, skipped)
	assert.Equal(t, "already installed", message)
}

func TestDownloadModelArtifact(t *testing.T) {
	content := []byte("artifact")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(content)
	}))
	defer server.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "sub", "artifact.bin")

	var logged []string
	opts := PullOptions{RetryDelay: time.Millisecond, Logf: func(format string, args ...any) {
		logged = append(logged, fmt.Sprintf(format, args...))
	}}

	size, err := downloadModelArtifact(context.Background(), server.URL+"/artifact.bin", dest, pullTestChecksum(content), opts)
	require.NoError(t, err)
	assert.Equal(t, int64(len(content)), size)

	data, err := os.ReadFile(dest)
	require.NoError(t, err)
	assert.Equal(t, content, data)

	require.NotEmpty(t, logged)
	assert.Contains(t, logged[len(logged)-1], "downloaded artifact.bin")

	// A mismatched checksum returns an error without publishing the file.
	dest2 := filepath.Join(dir, "other.bin")
	_, err = downloadModelArtifact(context.Background(), server.URL+"/artifact.bin", dest2, strings.Repeat("0", 64), opts)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "checksum mismatch")
	_, statErr := os.Stat(dest2)
	assert.True(t, os.IsNotExist(statErr))
}

func TestOllamaPullAttempt(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"status":"success"}`))
		}))
		defer server.Close()

		require.NoError(t, ollamaPullAttempt(context.Background(), server.URL, "tiny:latest", ""))
	})
	t.Run("UnreachableRedactsCredentials", func(t *testing.T) {
		closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		closedURL := closed.URL
		closed.Close()

		base := strings.Replace(closedURL, "http://", "http://user:secret@", 1)
		err := ollamaPullAttempt(context.Background(), base, "tiny:latest", "")
		require.Error(t, err)
		assert.True(t, isRetryableError(err))
		assert.Contains(t, err.Error(), "not reachable")
		assert.NotContains(t, err.Error(), "secret")
	})
}

func TestOllamaUnreachableError(t *testing.T) {
	inner := errors.New("connection refused")
	err := &ollamaUnreachableError{uri: "http://user:secret@host:11434", err: inner}

	assert.Contains(t, err.Error(), "Ollama service not reachable at")
	assert.Contains(t, err.Error(), "--ollama-uri")
	assert.NotContains(t, err.Error(), "secret")
	assert.Equal(t, inner, err.Unwrap())
}

func TestDownloadStatusCode(t *testing.T) {
	code, ok := downloadStatusCode(&safe.StatusError{Code: 503})
	assert.True(t, ok)
	assert.Equal(t, 503, code)

	code, ok = downloadStatusCode(errors.New("unexpected status 404"))
	assert.True(t, ok)
	assert.Equal(t, 404, code)

	code, ok = downloadStatusCode(errors.New("connection refused"))
	assert.False(t, ok)
	assert.Equal(t, 0, code)

	code, ok = downloadStatusCode(errors.New("unexpected status"))
	assert.False(t, ok)
	assert.Equal(t, 0, code)
}
