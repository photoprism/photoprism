package vision

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dustin/go-humanize"

	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/ai/vision/ollama"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	httpclient "github.com/photoprism/photoprism/pkg/http/client"
	"github.com/photoprism/photoprism/pkg/http/header"
	"github.com/photoprism/photoprism/pkg/http/safe"
)

// Pull provider identifiers reported in pull results.
const (
	// PullProviderOllama identifies models pulled through the Ollama API.
	PullProviderOllama = ollama.EngineName
	// PullProviderONNX identifies local ONNX model artifacts.
	PullProviderONNX = EngineONNX
	// PullProviderTensorFlow identifies local TensorFlow model archives.
	PullProviderTensorFlow = EngineTensorFlow
	// PullProviderRemote identifies models served by a remote endpoint that need no download.
	PullProviderRemote = "remote"
)

// Pull action names reported in pull results.
const (
	// PullActionPulled indicates an Ollama model was pulled.
	PullActionPulled = "pulled"
	// PullActionUpdated indicates a local model artifact was downloaded and installed.
	PullActionUpdated = "updated"
	// PullActionSkipped indicates a model needed no action.
	PullActionSkipped = "skipped"
)

// Pull status values reported in pull results.
const (
	// PullStatusOk indicates the model is available after the pull.
	PullStatusOk = "ok"
	// PullStatusSkipped indicates no action was taken.
	PullStatusSkipped = "skipped"
	// PullStatusDryRun indicates an action was planned but not executed.
	PullStatusDryRun = "dry-run"
	// PullStatusError indicates the model could not be pulled.
	PullStatusError = "error"
)

// Default model repository locations and pull settings.
const (
	// DefaultTFRepo is the default base URL for TensorFlow model archives without a direct URL.
	DefaultTFRepo = "https://dl.photoprism.app/tensorflow/models/"
	// DefaultONNXRepo is the default base URL for ONNX model artifacts.
	DefaultONNXRepo = "https://dl.photoprism.app/onnx/models/"
	// DefaultPullParallel is the default number of concurrent pulls.
	DefaultPullParallel = 2
	// DefaultPullTimeout is the default timeout per model.
	DefaultPullTimeout = 30 * time.Minute
	// DefaultPullRetries is the default number of retries after a transient failure.
	DefaultPullRetries = 2
)

const (
	// defaultFacenetArchive is the registry archive of the built-in FaceNet TensorFlow model.
	defaultFacenetArchive = "https://dl.photoprism.app/tensorflow/facenet.zip"
	// completionFileName records a successfully installed archive inside its model directory.
	completionFileName = "version.txt"
	// maxModelDownloadBytes limits a single model artifact download.
	maxModelDownloadBytes = int64(8) << 30
	// maxArchiveUnpackedBytes limits the total size extracted from a model archive.
	maxArchiveUnpackedBytes = int64(8) << 30
	// maxOllamaResponseBytes limits the Ollama pull response body.
	maxOllamaResponseBytes = int64(4) << 20
	// maxOllamaErrorBytes limits the Ollama error body read for a message.
	maxOllamaErrorBytes = int64(64) << 10
	// defaultPullRetryDelay is the initial backoff between pull retries.
	defaultPullRetryDelay = time.Second
	// maxPullRetryDelay caps a single backoff wait between pull retries.
	maxPullRetryDelay = 30 * time.Second
)

// pullLogMu serializes progress log calls made from concurrent pulls.
var pullLogMu sync.Mutex

// PullOptions configures how "photoprism vision pull" resolves and fetches models.
type PullOptions struct {
	ModelsPath string
	OllamaURI  string
	TFRepo     string
	ONNXRepo   string
	Force      bool
	DryRun     bool
	Parallel   int
	Timeout    time.Duration
	Retries    int
	RetryDelay time.Duration
	Checksum   string
	Selected   []string
	Logf       func(format string, args ...any)
}

// withDefaults returns a copy of the options with unset values replaced by defaults.
func (o PullOptions) withDefaults() PullOptions {
	if o.TFRepo == "" {
		o.TFRepo = DefaultTFRepo
	}

	if o.ONNXRepo == "" {
		o.ONNXRepo = DefaultONNXRepo
	}

	if o.Parallel <= 0 {
		o.Parallel = DefaultPullParallel
	}

	if o.Timeout <= 0 {
		o.Timeout = DefaultPullTimeout
	}

	if o.Retries < 0 {
		o.Retries = 0
	}

	if o.RetryDelay <= 0 {
		o.RetryDelay = defaultPullRetryDelay
	}

	return o
}

// logf writes a progress line through the configured logger, if any.
func (o PullOptions) logf(format string, args ...any) {
	if o.Logf == nil {
		return
	}

	pullLogMu.Lock()
	defer pullLogMu.Unlock()

	o.Logf(format, args...)
}

// PullTarget describes one configured model that a pull fetches or skips.
type PullTarget struct {
	Model     *Model
	Name      string
	ModelType ModelType
	Provider  string
	URL       string
	File      string
	Dir       string
	Checksum  string
	Endpoint  string
	Skip      string
}

// PullResult describes the outcome for one pull target.
type PullResult struct {
	Model    string `json:"model"`
	Type     string `json:"type,omitempty"`
	Provider string `json:"provider"`
	Action   string `json:"action"`
	Status   string `json:"status"`
	Message  string `json:"message,omitempty"`
	Error    string `json:"error,omitempty"`
}

// retryableError marks a failure that a retry may resolve.
type retryableError struct {
	err error
}

// Error returns the message of the wrapped error.
func (e *retryableError) Error() string {
	return e.err.Error()
}

// Unwrap returns the wrapped error.
func (e *retryableError) Unwrap() error {
	return e.err
}

// ollamaUnreachableError reports that the Ollama service could not be reached.
type ollamaUnreachableError struct {
	uri string
	err error
}

// Error returns an actionable message naming the redacted service URI.
func (e *ollamaUnreachableError) Error() string {
	return fmt.Sprintf("Ollama service not reachable at %s: %s (start the service or pass --ollama-uri)",
		redactURL(e.uri), clean.Error(e.err))
}

// Unwrap returns the underlying network error.
func (e *ollamaUnreachableError) Unwrap() error {
	return e.err
}

// ParsePullModels parses a comma-separated list of model names into a unique slice.
func ParsePullModels(s string) []string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}

	result := make([]string, 0, strings.Count(s, ",")+1)

	for item := range strings.SplitSeq(s, ",") {
		if item = strings.TrimSpace(item); item != "" && !containsFold(result, item) {
			result = append(result, item)
		}
	}

	return result
}

// containsFold reports whether values contains want, ignoring case.
func containsFold(values []string, want string) bool {
	for _, value := range values {
		if strings.EqualFold(value, want) {
			return true
		}
	}

	return false
}

// ResolvePullTargets turns the configured models into pull targets and applies the selection
// and checksum overrides from the options.
func ResolvePullTargets(models Models, opts PullOptions) ([]*PullTarget, error) {
	opts = opts.withDefaults()

	targets := make([]*PullTarget, 0, len(models))

	for _, model := range models {
		if model == nil {
			continue
		}

		target, err := newPullTarget(model, opts)

		if err != nil {
			return nil, err
		} else if target != nil {
			targets = append(targets, target)
		}
	}

	selected := make([]*PullTarget, 0, len(opts.Selected))

	for _, wanted := range opts.Selected {
		matched := false

		for _, target := range targets {
			if pullTargetMatches(target, wanted) {
				matched = true

				if !containsTarget(selected, target) {
					selected = append(selected, target)
				}
			}
		}

		if !matched {
			return nil, fmt.Errorf("vision: model %q is not configured", wanted)
		}
	}

	if len(opts.Selected) > 0 {
		filtered := make([]*PullTarget, 0, len(selected))

		for _, target := range targets {
			if containsTarget(selected, target) {
				filtered = append(filtered, target)
			}
		}

		targets = filtered
	}

	if opts.Checksum != "" {
		checksum, err := normalizeChecksum(opts.Checksum)

		if err != nil {
			return nil, err
		} else if len(targets) != 1 {
			return nil, errors.New("vision: --checksum requires exactly one selected model")
		} else if targets[0].Skip != "" || !isLocalPullProvider(targets[0].Provider) {
			return nil, errors.New("vision: --checksum is only supported for local model downloads")
		}

		targets[0].Checksum = checksum
	}

	return targets, nil
}

// containsTarget reports whether targets holds target.
func containsTarget(targets []*PullTarget, target *PullTarget) bool {
	for _, candidate := range targets {
		if candidate == target {
			return true
		}
	}

	return false
}

// pullTargetMatches reports whether a target answers to the requested model name or type.
func pullTargetMatches(target *PullTarget, wanted string) bool {
	if target == nil || wanted == "" {
		return false
	}

	candidates := []string{target.Name, string(target.ModelType)}
	if target.Model != nil {
		candidates = append(candidates, target.Model.Name, target.Model.Model, string(target.Model.Type))
		if id, name, _ := target.Model.GetModel(); id != "" {
			candidates = append(candidates, id, name)
		}
	}

	for _, candidate := range candidates {
		if candidate != "" && strings.EqualFold(candidate, wanted) {
			return true
		}
	}

	return false
}

// isLocalPullProvider reports whether the provider downloads a local artifact.
func isLocalPullProvider(provider string) bool {
	return provider == PullProviderONNX || provider == PullProviderTensorFlow
}

// newPullTarget builds the pull target for one configured model. It returns nil for nil models.
func newPullTarget(model *Model, opts PullOptions) (*PullTarget, error) {
	if model == nil {
		return nil, nil
	}

	target := &PullTarget{
		Model:     model,
		Name:      pullTargetName(model),
		ModelType: model.Type,
	}

	engine := strings.ToLower(strings.TrimSpace(model.EngineName()))

	if engine == PullProviderOllama || model.requestEngine() == PullProviderOllama {
		return newOllamaTarget(target, opts)
	}

	uri, method := model.Endpoint()

	if uri != "" && method != "" || model.Service.UriUnresolved() {
		target.Provider = engine
		if target.Provider == "" || target.Provider == EngineLocal {
			target.Provider = PullProviderRemote
		}
		target.Skip = "remote service model"
		return target, nil
	}

	switch {
	case model.ONNX != nil:
		return newONNXTarget(target, opts)
	case model.TensorFlow != nil:
		return newTensorFlowTarget(target, opts)
	default:
		target.Provider = engine
		if target.Provider == "" || target.Provider == EngineLocal {
			target.Provider = PullProviderRemote
		}
		target.Skip = "no downloadable artifact configured"
		return target, nil
	}
}

// pullTargetName returns the identifier shown for a model in pull results.
func pullTargetName(model *Model) string {
	if model == nil {
		return ""
	}

	if id, _, _ := model.GetModel(); id != "" {
		return id
	} else if name := strings.TrimSpace(model.Name); name != "" {
		return name
	} else if model.Path != "" {
		return clean.Path(model.Path)
	}

	return string(model.Type)
}

// newOllamaTarget fills the target fields for an Ollama model.
func newOllamaTarget(target *PullTarget, opts PullOptions) (*PullTarget, error) {
	target.Provider = PullProviderOllama

	id, _, _ := target.Model.GetModel()
	if id == "" {
		target.Skip = "missing model identifier"
		return target, nil
	}

	target.Name = id

	if target.Model.IsCloud() {
		target.Skip = "cloud model"
		return target, nil
	}

	base, err := ollamaBaseURL(target.Model, opts.OllamaURI)

	if err != nil {
		return nil, err
	}

	target.Endpoint = base

	return target, nil
}

// newONNXTarget fills the target fields for a local ONNX model.
func newONNXTarget(target *PullTarget, opts PullOptions) (*PullTarget, error) {
	target.Provider = PullProviderONNX

	file, err := onnxModelFile(target.Model, opts.ModelsPath)

	if errors.Is(err, errMissingModelName) {
		target.Skip = "missing model name"
		return target, nil
	} else if err != nil {
		return nil, err
	}

	checksum, err := normalizeChecksum(target.Model.ONNX.SHA256)

	if err != nil {
		return nil, err
	}

	downloadURL, err := joinRepoURL(opts.ONNXRepo, filepath.Base(file))

	if err != nil {
		return nil, err
	}

	target.URL = downloadURL
	target.File = file
	target.Checksum = checksum

	return target, nil
}

// newTensorFlowTarget fills the target fields for a local TensorFlow model.
func newTensorFlowTarget(target *PullTarget, opts PullOptions) (*PullTarget, error) {
	target.Provider = PullProviderTensorFlow

	dir, err := archiveModelDir(target.Model, opts.ModelsPath)

	if errors.Is(err, errMissingModelName) {
		target.Skip = "missing model name"
		return target, nil
	} else if err != nil {
		return nil, err
	}

	checksum, err := normalizeChecksum(target.Model.TensorFlow.SHA256)

	if err != nil {
		return nil, err
	}

	downloadURL, err := tensorflowArchiveURL(target.Model, opts.TFRepo)

	if err != nil {
		return nil, err
	}

	target.URL = downloadURL
	target.Dir = dir
	target.Checksum = checksum

	return target, nil
}

// errMissingModelName indicates that a local model has neither a name nor a path.
var errMissingModelName = errors.New("missing model name")

// localModelRel returns the relative model directory configured for a local model.
func localModelRel(model *Model) string {
	if model == nil {
		return ""
	}

	rel := strings.TrimSpace(model.Path)
	if rel == "" && strings.TrimSpace(model.Name) != "" {
		rel = clean.TypeLowerUnderscore(model.Name)
	}

	return clean.Path(rel)
}

// onnxModelFile returns the path of the ONNX artifact the loader expects for a model.
func onnxModelFile(model *Model, modelsPath string) (string, error) {
	if model == nil || model.ONNX == nil {
		return "", errMissingModelName
	}

	rel := localModelRel(model)
	if rel == "" {
		return "", errMissingModelName
	}

	if !strings.EqualFold(filepath.Ext(rel), ".onnx") {
		fileName := filepath.Base(rel) + ".onnx"

		if model.ONNX.File != "" {
			fileName = model.ONNX.File
		}

		rel = filepath.Join(rel, fileName)
	}

	return fs.SafeJoin(modelsPath, rel)
}

// archiveModelDir returns the destination directory for an extracted TensorFlow model.
func archiveModelDir(model *Model, modelsPath string) (string, error) {
	if model == nil {
		return "", errMissingModelName
	}

	rel := strings.TrimSpace(model.Path)
	if rel == "" && strings.TrimSpace(model.Name) != "" {
		rel = clean.Path(model.Name)
	}

	rel = clean.Path(rel)
	if rel == "" {
		return "", errMissingModelName
	}

	if strings.EqualFold(filepath.Ext(rel), ".onnx") {
		rel = strings.TrimSuffix(rel, filepath.Ext(rel))
	}

	return fs.SafeJoin(modelsPath, rel)
}

// tensorflowArchiveURL returns the archive URL for a TensorFlow model.
func tensorflowArchiveURL(model *Model, repo string) (string, error) {
	if model == nil || model.TensorFlow == nil {
		return "", errors.New("vision: missing TensorFlow model configuration")
	}

	if raw := strings.TrimSpace(model.TensorFlow.Url); raw != "" {
		direct := strings.TrimSpace(ExpandEnv(raw))

		if direct == "" {
			return "", errors.New("vision: TensorFlow archive URL does not resolve")
		}

		return validateRepoURL(direct, "TensorFlow archive")
	}

	name := strings.TrimSpace(model.Name)
	if name == "" {
		return "", errMissingModelName
	}

	if model.Type == ModelTypeFace && name == face.ModelFaceNet {
		if repo == "" || strings.TrimRight(repo, "/") == strings.TrimRight(DefaultTFRepo, "/") {
			return defaultFacenetArchive, nil
		}

		return joinRepoURL(repo, name+".zip")
	}

	return joinRepoURL(repo, name+".tar.gz")
}

// validateRepoURL checks that raw is an absolute HTTP(S) URL and returns it without surrounding space.
func validateRepoURL(raw, kind string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)

	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("vision: invalid %s URL %s", kind, redactURL(raw))
	}

	return raw, nil
}

// joinRepoURL resolves name below the repository base URL.
func joinRepoURL(base, name string) (string, error) {
	base = strings.TrimSpace(base)
	u, err := url.Parse(base)

	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("vision: invalid repository URL %s", redactURL(base))
	}

	u.Path = strings.TrimRight(u.Path, "/") + "/" + name
	u.RawPath = ""
	u.Fragment = ""

	return u.String(), nil
}

// ollamaBaseURL returns the base URL of the Ollama service a model is pulled from.
func ollamaBaseURL(model *Model, override string) (string, error) {
	if override = strings.TrimSpace(override); override != "" {
		return normalizeBaseURL(override)
	}

	if model != nil {
		if uri, _ := model.Endpoint(); uri != "" {
			return normalizeBaseURL(uri)
		}
	}

	ensureEnv()

	if base := strings.TrimSpace(os.Getenv(ollama.BaseUrlEnv)); base != "" {
		return normalizeBaseURL(base)
	}

	return normalizeBaseURL(ollama.DefaultBaseUrl)
}

// normalizeBaseURL strips API paths, queries, and fragments from a service URL.
func normalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)

	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("vision: invalid Ollama URI %s", redactURL(raw))
	}

	p := strings.TrimRight(u.Path, "/")

	if i := strings.Index(p, "/api/"); i >= 0 {
		p = p[:i]
	} else if strings.HasSuffix(p, "/api") {
		p = strings.TrimSuffix(p, "/api")
	}

	u.Path = strings.TrimRight(p, "/")
	u.RawPath = ""
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""

	return strings.TrimRight(u.String(), "/"), nil
}

// redactURL returns a URL suitable for logs and errors, hiding credentials and sensitive query values.
func redactURL(raw string) string {
	if raw == "" {
		return ""
	}

	if redacted := clean.UriRedacted(clean.Uri(raw)); redacted != "" {
		return redacted
	}

	return "?"
}

// normalizeChecksum validates an optional SHA-256 checksum and returns it in lowercase.
func normalizeChecksum(raw string) (string, error) {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if raw == "" {
		return "", nil
	}

	if len(raw) != 64 {
		return "", fmt.Errorf("vision: invalid SHA-256 checksum %q", raw)
	} else if _, err := hex.DecodeString(raw); err != nil {
		return "", fmt.Errorf("vision: invalid SHA-256 checksum %q", raw)
	}

	return raw, nil
}

// PullModels fetches all targets and returns one result per target in input order.
func PullModels(ctx context.Context, targets []*PullTarget, opts PullOptions) []PullResult {
	opts = opts.withDefaults()

	results := make([]PullResult, len(targets))
	sem := make(chan struct{}, opts.Parallel)
	var wg sync.WaitGroup

	for i, target := range targets {
		if target == nil {
			results[i] = PullResult{Action: PullActionSkipped, Status: PullStatusError, Error: "invalid pull target"}
			continue
		}

		if target.Skip != "" {
			results[i] = skippedPullResult(target, target.Skip)
			continue
		}

		if opts.DryRun {
			results[i] = planPullTarget(target, opts)
			continue
		}

		wg.Add(1)

		go func(index int, t *PullTarget) {
			defer wg.Done()

			sem <- struct{}{}
			defer func() { <-sem }()

			results[index] = runPullTarget(ctx, t, opts)
		}(i, target)
	}

	wg.Wait()

	return results
}

// skippedPullResult returns the result for a target that needs no download.
func skippedPullResult(target *PullTarget, reason string) PullResult {
	result := PullResult{
		Model:    target.Name,
		Type:     string(target.ModelType),
		Provider: target.Provider,
		Action:   PullActionSkipped,
		Status:   PullStatusSkipped,
		Message:  reason,
	}

	if result.Model == "" {
		result.Model = result.Type
	}

	return result
}

// planPullTarget describes what a pull would do without touching the network or filesystem.
func planPullTarget(target *PullTarget, opts PullOptions) PullResult {
	if isPullTargetInstalled(target, opts) {
		result := skippedPullResult(target, "already installed")
		result.Status = PullStatusDryRun
		return result
	}

	result := PullResult{
		Model:    target.Name,
		Type:     string(target.ModelType),
		Provider: target.Provider,
		Action:   PullActionUpdated,
		Status:   PullStatusDryRun,
	}

	if target.Provider == PullProviderOllama {
		result.Action = PullActionPulled
	}

	return result
}

// isPullTargetInstalled reports whether a local target is already installed and verified.
func isPullTargetInstalled(target *PullTarget, opts PullOptions) bool {
	if opts.Force || target == nil {
		return false
	}

	switch target.Provider {
	case PullProviderONNX:
		if !fs.FileExistsNotEmpty(target.File) {
			return false
		}

		return target.Checksum == "" || checksumMatches(target.File, target.Checksum)
	case PullProviderTensorFlow:
		return archiveInstalled(target.Dir, target.Checksum)
	default:
		return false
	}
}

// checksumMatches reports whether the file has the expected SHA-256 checksum.
func checksumMatches(fileName, expected string) bool {
	if expected == "" {
		return false
	}

	actual := fs.Sha256(fileName)

	return actual != "" && strings.EqualFold(actual, expected)
}

// archiveInstalled reports whether a model directory has a completion marker matching the checksum.
func archiveInstalled(dir, checksum string) bool {
	marker := filepath.Join(dir, completionFileName)

	if !fs.FileExistsNotEmpty(marker) {
		return false
	} else if checksum == "" {
		return true
	}

	data, err := os.ReadFile(marker) //nolint:gosec // marker path is inside the configured models directory
	if err != nil {
		return false
	}

	return strings.Contains(strings.ToLower(string(data)), strings.ToLower(checksum))
}

// runPullTarget executes one pull target and converts the outcome into a result.
func runPullTarget(ctx context.Context, target *PullTarget, opts PullOptions) PullResult {
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	result := PullResult{
		Model:    target.Name,
		Type:     string(target.ModelType),
		Provider: target.Provider,
		Action:   PullActionUpdated,
	}

	if target.Provider == PullProviderOllama {
		result.Action = PullActionPulled
	}

	var (
		skipped bool
		message string
		err     error
	)

	switch target.Provider {
	case PullProviderOllama:
		opts.logf("vision: pulling ollama model %s from %s", target.Name, redactURL(target.Endpoint))
		message, err = pullOllama(ctx, target, opts)
	case PullProviderONNX, PullProviderTensorFlow:
		opts.logf("vision: downloading %s model %s from %s", target.Provider, target.Name, redactURL(target.URL))
		skipped, message, err = pullLocalModel(ctx, target, opts)
	default:
		err = fmt.Errorf("unsupported pull provider %s", target.Provider)
	}

	if err != nil {
		var netErr net.Error

		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) ||
			(errors.As(err, &netErr) && netErr.Timeout()) {
			err = fmt.Errorf("timed out after %s", opts.Timeout)
		} else if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
			err = errors.New("canceled")
		}

		result.Status = PullStatusError
		result.Error = err.Error()

		return result
	}

	if skipped {
		result.Action = PullActionSkipped
		result.Status = PullStatusSkipped
		result.Message = message

		return result
	}

	result.Status = PullStatusOk
	result.Message = message

	return result
}

// pullLocalModel downloads a local ONNX artifact or TensorFlow archive.
func pullLocalModel(ctx context.Context, target *PullTarget, opts PullOptions) (skipped bool, message string, err error) {
	if target.Provider == PullProviderONNX {
		return pullONNX(ctx, target, opts)
	}

	return pullTensorFlow(ctx, target, opts)
}

// pullONNX downloads and verifies an ONNX model file.
func pullONNX(ctx context.Context, target *PullTarget, opts PullOptions) (bool, string, error) {
	if isPullTargetInstalled(target, opts) {
		return true, "already installed", nil
	}

	size, err := downloadModelArtifact(ctx, target.URL, target.File, target.Checksum, opts)

	if err != nil {
		return false, "", err
	}

	return false, fmt.Sprintf("saved to %s (%s)", target.File, humanize.Bytes(uint64(size))), nil
}

// pullTensorFlow downloads, verifies, and extracts a TensorFlow model archive.
func pullTensorFlow(ctx context.Context, target *PullTarget, opts PullOptions) (bool, string, error) {
	if isPullTargetInstalled(target, opts) {
		return true, "already installed", nil
	}

	parentDir := filepath.Dir(target.Dir)

	if err := fs.MkdirAll(parentDir); err != nil {
		return false, "", err
	}

	workDir, err := os.MkdirTemp(parentDir, ".pull-")

	if err != nil {
		return false, "", err
	}

	defer func() {
		_ = os.RemoveAll(workDir)
	}()

	archivePath := filepath.Join(workDir, "archive")
	size, err := downloadModelArtifact(ctx, target.URL, archivePath, target.Checksum, opts)

	if err != nil {
		return false, "", err
	}

	extractDir := filepath.Join(workDir, "extract")

	if err = fs.MkdirAll(extractDir); err != nil {
		return false, "", err
	}

	if err = extractArchive(archivePath, extractDir); err != nil {
		return false, "", fmt.Errorf("cannot extract archive: %w", err)
	}

	rootDir, err := archiveModelRoot(extractDir)

	if err != nil {
		return false, "", err
	}

	marker := fmt.Sprintf("%s %s %s\n", target.Name, time.Now().UTC().Format("20060102"), checksumOrDash(target.Checksum))

	if err = os.WriteFile(filepath.Join(rootDir, completionFileName), []byte(marker), fs.ModeFile); err != nil {
		return false, "", err
	}

	if err = installModelDir(rootDir, target.Dir, workDir); err != nil {
		return false, "", err
	}

	return false, fmt.Sprintf("installed in %s (%s)", target.Dir, humanize.Bytes(uint64(size))), nil
}

// checksumOrDash returns the checksum, or a dash when none is recorded.
func checksumOrDash(checksum string) string {
	if checksum == "" {
		return "-"
	}

	return checksum
}

// installModelDir moves a staged model directory into place, restoring the previous one on failure.
func installModelDir(rootDir, targetDir, workDir string) error {
	var backupDir string

	if fs.PathExists(targetDir) {
		backupDir = filepath.Join(workDir, "previous")

		if err := os.Rename(targetDir, backupDir); err != nil {
			return fmt.Errorf("cannot replace %s: %w", targetDir, err)
		}
	}

	if err := os.Rename(rootDir, targetDir); err != nil {
		if backupDir != "" {
			_ = os.Rename(backupDir, targetDir)
		}

		return fmt.Errorf("cannot install %s: %w", targetDir, err)
	}

	return nil
}

// downloadModelArtifact downloads a file, verifies its checksum, and publishes it at dest.
func downloadModelArtifact(ctx context.Context, rawURL, dest, checksum string, opts PullOptions) (int64, error) {
	if err := fs.MkdirAll(filepath.Dir(dest)); err != nil {
		return 0, err
	}

	workDir, err := os.MkdirTemp(filepath.Dir(dest), ".pull-")

	if err != nil {
		return 0, err
	}

	defer func() {
		_ = os.RemoveAll(workDir)
	}()

	staged := filepath.Join(workDir, "artifact")
	start := time.Now()

	if err = downloadWithRetries(ctx, rawURL, staged, opts); err != nil {
		return 0, err
	}

	if checksum != "" {
		actual := fs.Sha256(staged)

		if actual == "" {
			return 0, fmt.Errorf("checksum verification failed for %s", filepath.Base(dest))
		} else if !strings.EqualFold(actual, checksum) {
			return 0, fmt.Errorf("checksum mismatch for %s: expected %s, got %s",
				filepath.Base(dest), checksum, actual)
		}
	}

	size, err := fileSize(staged)

	if err != nil {
		return 0, err
	}

	if err = fs.PublishFile(staged, dest, true); err != nil {
		return 0, err
	}

	if elapsed := time.Since(start); elapsed > 0 {
		rate := float64(size) / elapsed.Seconds()
		opts.logf("vision: downloaded %s (%s) in %s (%s/s)",
			filepath.Base(dest), humanize.Bytes(uint64(size)), elapsed.Round(time.Millisecond), humanize.Bytes(uint64(rate)))
	}

	return size, nil
}

// fileSize returns the size of a regular file in bytes.
func fileSize(fileName string) (int64, error) {
	info, err := os.Stat(fileName)

	if err != nil {
		return 0, err
	}

	return info.Size(), nil
}

// downloadWithRetries downloads rawURL to dest, retrying transient failures.
func downloadWithRetries(ctx context.Context, rawURL, dest string, opts PullOptions) error {
	return retryPull(ctx, opts, func() error {
		if err := ctx.Err(); err != nil {
			return err
		}

		timeout := time.Duration(0)

		if deadline, ok := ctx.Deadline(); ok {
			if remaining := time.Until(deadline); remaining <= 0 {
				return context.DeadlineExceeded
			} else {
				timeout = remaining
			}
		}

		// Private addresses stay allowed because operators may host their models on an internal mirror.
		err := safe.Download(dest, rawURL, &safe.Options{
			Timeout:      timeout,
			MaxSizeBytes: maxModelDownloadBytes,
			AllowPrivate: true,
		})

		if err == nil {
			return nil
		}

		if code, ok := downloadStatusCode(err); ok {
			if code == http.StatusTooManyRequests || code >= http.StatusInternalServerError {
				return &retryableError{err: fmt.Errorf("download failed (HTTP %d)", code)}
			}

			return fmt.Errorf("download failed (HTTP %d)", code)
		}

		if errors.Is(err, safe.ErrSizeExceeded) || errors.Is(err, safe.ErrSchemeNotAllowed) ||
			errors.Is(err, safe.ErrPrivateIP) || errors.Is(err, safe.ErrRedirect) {
			return fmt.Errorf("download failed: %w", err)
		}

		var urlErr *url.Error

		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}

		return &retryableError{err: fmt.Errorf("download failed: %w", err)}
	})
}

// downloadStatusCode extracts the HTTP status code from a download error, if it is a status error.
func downloadStatusCode(err error) (int, bool) {
	var statusErr *safe.StatusError

	if errors.As(err, &statusErr) {
		return statusErr.Code, true
	}

	const prefix = "unexpected status "

	if msg := err.Error(); strings.HasPrefix(msg, prefix) {
		if code, convErr := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(msg, prefix))); convErr == nil {
			return code, true
		}
	}

	return 0, false
}

// retryPull runs fn, retrying retryable failures with exponential backoff.
func retryPull(ctx context.Context, opts PullOptions, fn func() error) error {
	attempts := opts.Retries + 1

	var err error

	for attempt := 0; attempt < attempts; attempt++ {
		if err = fn(); err == nil {
			return nil
		} else if !isRetryableError(err) || attempt == attempts-1 {
			return err
		} else if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}

		delay := opts.RetryDelay << attempt

		if delay > maxPullRetryDelay || delay <= 0 {
			delay = maxPullRetryDelay
		}

		timer := time.NewTimer(delay)

		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}

	return err
}

// isRetryableError reports whether a pull failure may succeed when retried.
func isRetryableError(err error) bool {
	if err == nil {
		return false
	}

	var retryErr *retryableError
	if errors.As(err, &retryErr) {
		return true
	}

	var unreachable *ollamaUnreachableError

	return errors.As(err, &unreachable)
}

// ollamaPullMessage is one JSON object of an Ollama pull response.
type ollamaPullMessage struct {
	Status string `json:"status"`
	Error  string `json:"error"`
	Done   bool   `json:"done"`
}

// pullOllama triggers an Ollama model pull and waits for it to finish.
func pullOllama(ctx context.Context, target *PullTarget, opts PullOptions) (string, error) {
	tag := target.Name

	var key string

	if target.Model != nil {
		key = target.Model.EndpointKey()
	}

	err := retryPull(ctx, opts, func() error {
		return ollamaPullAttempt(ctx, target.Endpoint, tag, key)
	})

	if err != nil {
		return "", err
	}

	return "", nil
}

// ollamaPullAttempt performs a single Ollama API pull request.
func ollamaPullAttempt(ctx context.Context, base, tag, key string) error {
	modelKey := "model"

	resp, err := postOllamaPull(ctx, base, tag, modelKey, key)

	if err != nil {
		return err
	}

	// Older Ollama versions accept only "name", so retry once with that key on a bad request.
	if resp.StatusCode == http.StatusBadRequest {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxOllamaErrorBytes))
		_ = resp.Body.Close()

		resp, err = postOllamaPull(ctx, base, tag, "name", key)

		if err != nil {
			return err
		} else if resp.StatusCode == http.StatusBadRequest {
			defer func() {
				_ = resp.Body.Close()
			}()

			retryBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxOllamaErrorBytes))

			if len(retryBody) == 0 {
				retryBody = body
			}

			return fmt.Errorf("ollama pull %s failed (HTTP %d): %s", tag, http.StatusBadRequest, ollamaErrorText(retryBody))
		}
	}

	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxOllamaErrorBytes))
		msg := ollamaErrorText(body)
		pullErr := fmt.Errorf("ollama pull %s failed (HTTP %d): %s", tag, resp.StatusCode, msg)

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError {
			return &retryableError{err: pullErr}
		}

		return pullErr
	}

	return parseOllamaPullResponse(resp.Body, tag)
}

// postOllamaPull sends one POST /api/pull request with the given JSON field name for the tag.
func postOllamaPull(ctx context.Context, base, tag, field, key string) (*http.Response, error) {
	payload, err := json.Marshal(map[string]any{
		field:    tag,
		"stream": false,
	})

	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/pull", bytes.NewReader(payload))

	if err != nil {
		return nil, fmt.Errorf("invalid Ollama URI %s", redactURL(base))
	}

	header.SetContentType(req, header.ContentTypeJson)

	if key != "" {
		header.SetAuthorization(req, key)
	}

	client := &http.Client{
		CheckRedirect: httpclient.NoRedirect,
	}

	resp, err := client.Do(req)

	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}

		var urlErr *url.Error

		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}

		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return nil, &retryableError{err: err}
		}

		return nil, &ollamaUnreachableError{uri: base, err: err}
	}

	return resp, nil
}

// ollamaErrorText extracts a short error message from an Ollama response body.
func ollamaErrorText(body []byte) string {
	if len(body) == 0 {
		return "no error message"
	}

	var parsed struct {
		Error string `json:"error"`
	}

	if json.Unmarshal(body, &parsed) == nil && strings.TrimSpace(parsed.Error) != "" {
		return parsed.Error
	}

	text := strings.TrimSpace(string(body))
	if len(text) > 200 {
		text = text[:200]
	}

	if text == "" {
		return "no error message"
	}

	return text
}

// parseOllamaPullResponse reads the JSON or NDJSON response of a pull request until it reports success.
func parseOllamaPullResponse(body io.Reader, tag string) error {
	dec := json.NewDecoder(io.LimitReader(body, maxOllamaResponseBytes))
	done := false
	messages := 0

	for {
		var msg ollamaPullMessage

		if err := dec.Decode(&msg); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return &retryableError{err: fmt.Errorf("ollama pull %s returned an invalid response: %w", tag, err)}
		}

		messages++

		if msg.Error != "" {
			return fmt.Errorf("ollama pull %s failed: %s", tag, msg.Error)
		}

		if msg.Done || strings.EqualFold(msg.Status, "success") {
			done = true
		}
	}

	if messages == 0 {
		return fmt.Errorf("ollama pull %s returned an empty response", tag)
	} else if !done {
		return fmt.Errorf("ollama pull %s did not complete", tag)
	}

	return nil
}

// archiveKind detects the archive format from its magic bytes.
func archiveKind(fileName string) (string, error) {
	f, err := os.Open(fileName) //nolint:gosec // archive path is a file created by this package
	if err != nil {
		return "", err
	}

	defer func() {
		_ = f.Close()
	}()

	buf := make([]byte, 512)
	n, err := io.ReadFull(f, buf)

	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", err
	}

	switch {
	case n >= 4 && bytes.Equal(buf[:4], []byte{'P', 'K', 3, 4}):
		return "zip", nil
	case n >= 2 && buf[0] == 0x1f && buf[1] == 0x8b:
		return "targz", nil
	case n >= 262 && string(buf[257:262]) == "ustar":
		return "tar", nil
	default:
		return "", errors.New("unsupported archive format")
	}
}

// extractArchive extracts a zip or tar archive into destDir.
func extractArchive(archivePath, destDir string) error {
	kind, err := archiveKind(archivePath)

	if err != nil {
		return err
	}

	switch kind {
	case "zip":
		_, _, err = fs.Unzip(archivePath, destDir, maxArchiveUnpackedBytes, maxArchiveUnpackedBytes)
		return err
	case "tar":
		return extractTarArchive(archivePath, destDir, false)
	case "targz":
		return extractTarArchive(archivePath, destDir, true)
	default:
		return errors.New("unsupported archive format")
	}
}

// archiveEntryPath validates an archive entry name and returns its destination path below baseDir.
func archiveEntryPath(baseDir, name string) (string, error) {
	if name == "" || strings.ContainsRune(name, 0) || strings.Contains(name, "\\") {
		return "", errors.New("invalid archive entry name")
	}

	cleaned := path.Clean(name)

	if cleaned == "." || cleaned == ".." || path.IsAbs(cleaned) || strings.HasPrefix(cleaned, "../") {
		return "", errors.New("invalid archive entry path")
	} else if len(cleaned) >= 2 && cleaned[1] == ':' {
		return "", errors.New("invalid archive entry path")
	} else if fs.HasReservedComponent(cleaned) {
		return "", errors.New("reserved archive entry path")
	}

	for _, part := range strings.Split(cleaned, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasPrefix(part, "__") {
			return "", errors.New("hidden archive entry path")
		}
	}

	dest, err := fs.SafeJoin(baseDir, filepath.FromSlash(cleaned))

	if err != nil {
		return "", err
	}

	base := filepath.Clean(baseDir)

	if rel, relErr := filepath.Rel(base, dest); relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("invalid archive entry path")
	}

	return dest, nil
}

// extractTarArchive extracts a tar or tar.gz archive into destDir, skipping unsafe and special entries.
func extractTarArchive(archivePath, destDir string, compressed bool) error {
	f, err := os.Open(archivePath) //nolint:gosec // archive path is a file created by this package
	if err != nil {
		return err
	}

	defer func() {
		_ = f.Close()
	}()

	var reader io.Reader = f

	if compressed {
		gz, gzErr := gzip.NewReader(f)

		if gzErr != nil {
			return gzErr
		}

		defer func() {
			_ = gz.Close()
		}()

		reader = gz
	}

	tr := tar.NewReader(reader)
	entries := 0
	var total int64

	for {
		hdr, nextErr := tr.Next()

		if errors.Is(nextErr, io.EOF) {
			break
		} else if nextErr != nil {
			return nextErr
		}

		entries++

		if fs.MaxUnzipEntries > 0 && entries > fs.MaxUnzipEntries {
			return fmt.Errorf("archive exceeds %d entries", fs.MaxUnzipEntries)
		}

		dest, pathErr := archiveEntryPath(destDir, hdr.Name)

		if pathErr != nil {
			continue
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err = fs.MkdirAll(dest); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err = fs.MkdirAll(filepath.Dir(dest)); err != nil {
				return err
			}

			remaining := maxArchiveUnpackedBytes - total

			if remaining <= 0 {
				return errors.New("archive exceeds the maximum unpacked size")
			}

			out, openErr := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fs.ModeFile)

			if openErr != nil {
				return openErr
			}

			written, copyErr := io.Copy(out, io.LimitReader(tr, remaining+1))
			closeErr := out.Close()

			if copyErr != nil {
				return copyErr
			} else if closeErr != nil {
				return closeErr
			} else if written > remaining {
				return errors.New("archive exceeds the maximum unpacked size")
			}

			total += written
		default:
			// Symbolic links and device entries are not needed by model archives.
			continue
		}
	}

	return nil
}

// archiveModelRoot returns the directory holding the model files after extraction.
func archiveModelRoot(extractDir string) (string, error) {
	entries, err := os.ReadDir(extractDir)

	if err != nil {
		return "", err
	}

	visible := make([]os.DirEntry, 0, len(entries))

	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "._") || name == "Thumbs.db" {
			continue
		}

		visible = append(visible, entry)
	}

	if len(visible) == 0 {
		return "", errors.New("archive is empty")
	} else if len(visible) == 1 && visible[0].IsDir() {
		return filepath.Join(extractDir, visible[0].Name()), nil
	}

	return extractDir, nil
}
