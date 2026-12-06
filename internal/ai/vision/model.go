package vision

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gopkg.in/yaml.v2"

	"github.com/photoprism/photoprism/internal/ai/classify"
	"github.com/photoprism/photoprism/internal/ai/face"
	"github.com/photoprism/photoprism/internal/ai/nsfw"
	"github.com/photoprism/photoprism/internal/ai/onnx"
	"github.com/photoprism/photoprism/internal/ai/tensorflow"
	"github.com/photoprism/photoprism/internal/ai/vision/ollama"
	"github.com/photoprism/photoprism/internal/ai/vision/openai"
	visionschema "github.com/photoprism/photoprism/internal/ai/vision/schema"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/http/scheme"
)

var modelMutex = sync.Mutex{}

const labelSchemaEnvVar = "PHOTOPRISM_VISION_LABEL_SCHEMA_FILE"

// Default model version strings.
var (
	VersionLatest = "latest"
	VersionMobile = "mobile"
	Version3B     = "3b"
	VersionCloud  = "cloud"
)

// Model represents a computer vision model configuration.
type Model struct {
	Type              ModelType             `yaml:"Type,omitempty" json:"type,omitempty"`
	Default           bool                  `yaml:"Default,omitempty" json:"default,omitempty"`
	Model             string                `yaml:"Model,omitempty" json:"model,omitempty"`
	Name              string                `yaml:"Name,omitempty" json:"name,omitempty"`
	Version           string                `yaml:"Version,omitempty" json:"version,omitempty"`
	Engine            ModelEngine           `yaml:"Engine,omitempty" json:"engine,omitempty"`
	Run               RunType               `yaml:"Run,omitempty" json:"Run,omitempty"` // "auto", "never", "manual", "always", "newly-indexed", "on-schedule"
	System            string                `yaml:"System,omitempty" json:"system,omitempty"`
	Prompt            string                `yaml:"Prompt,omitempty" json:"prompt,omitempty"`
	Format            string                `yaml:"Format,omitempty" json:"format,omitempty"`
	Normalize         NormalizeType         `yaml:"Normalize,omitempty" json:"normalize,omitempty"` // "single-word", "phrase", or "false"
	Schema            string                `yaml:"Schema,omitempty" json:"schema,omitempty"`
	SchemaFile        string                `yaml:"SchemaFile,omitempty" json:"schemaFile,omitempty"`
	Resolution        int                   `yaml:"Resolution,omitempty" json:"resolution,omitempty"`
	TensorFlow        *tensorflow.ModelInfo `yaml:"TensorFlow,omitempty" json:"tensorflow,omitempty"`
	ONNX              *onnx.ModelInfo       `yaml:"ONNX,omitempty" json:"onnx,omitempty"`
	LabelFile         string                `yaml:"LabelFile,omitempty" json:"labelFile,omitempty"`
	CanonicalOrder    bool                  `yaml:"CanonicalOrder,omitempty" json:"canonicalOrder,omitempty"`
	Reduction         nsfw.Reduction        `yaml:"Reduction,omitempty" json:"reduction,omitempty"`
	UnsafeClassIndex  *int                  `yaml:"UnsafeClassIndex,omitempty" json:"unsafeClassIndex,omitempty"`
	NeutralClassIndex *int                  `yaml:"NeutralClassIndex,omitempty" json:"neutralClassIndex,omitempty"`
	DefaultThreshold  float32               `yaml:"DefaultThreshold,omitempty" json:"defaultThreshold,omitempty"`
	Options           *ModelOptions         `yaml:"Options,omitempty" json:"options,omitempty"`
	Service           Service               `yaml:"Service,omitempty" json:"service"`
	Path              string                `yaml:"Path,omitempty" json:"-"`
	Disabled          bool                  `yaml:"Disabled,omitempty" json:"disabled,omitempty"`
	DisabledByMode    bool                  `yaml:"-" json:"-"` // DisabledByMode applies an option override excluded from saved configuration.
	classifyErr       error
	classifyModel     *classify.Model
	faceModel         face.Embedder
	nsfwModel         *nsfw.Model
	nsfwErr           error
	schemaOnce        sync.Once
	schema            string
}

// Models represents a set of computer vision models.
type Models []*Model

// Clone returns model copies with independent lazy state.
func (m Models) Clone() Models {
	result := make(Models, len(m))
	for i, model := range m {
		result[i] = model.Clone()
	}

	return result
}

// GetModel returns the normalized model identifier, name, and version strings
// used in service requests. Callers can always destructure the tuple because
// nil receivers return empty values.
func (m *Model) GetModel() (model, name, version string) {
	if m == nil {
		return "", "", ""
	}

	// Sanitize the configured values without lowercasing: upstream catalogs
	// (Ollama tags, Hugging Face IDs served by OpenAI-compatible endpoints)
	// match identifiers verbatim, so case must round-trip from vision.yml.
	version = clean.Type(m.Version)

	// Build a base name from the highest-priority override:
	// 1) Service-specific override (expanded for env vars)
	// 2) Model-specific override
	// 3) Declarative model name
	// The name is shortened only once the version is split off, so a tag is not cut.
	serviceModel := m.Service.GetModel()
	switch {
	case serviceModel != "":
		name = serviceModel
	case hasModelId(m.Model):
		name = m.Model
	default:
		name = m.Name
	}

	// Return if no model is configured.
	if !hasModelId(name) {
		return "", "", ""
	}

	engine := m.requestEngine()

	// OpenAI-compatible servers match identifiers verbatim, colons included.
	if engine == openai.EngineName {
		name = cleanModelId(name)
		return name, name, ""
	}

	// Split "name:version" strings so callers can access versioned models
	// without repeating parsing logic at each call site.
	if before, after, found := strings.Cut(name, ":"); found && hasModelId(before) && hasModelId(after) {
		name = before
		version = cleanModelId(after)
	}

	// Default to "latest" when no version was set.
	if version == "" {
		version = VersionLatest
	}

	name = cleanModelId(name)

	switch engine {
	case ollama.EngineName:
		return strings.Join([]string{name, version}, ":"), name, version
	default:
		return name, name, version
	}
}

// requestEngine returns the configured engine, or the engine implied by the service request
// format if none is set. Unlike EngineName, it does not resolve the endpoint.
func (m *Model) requestEngine() string {
	if m == nil {
		return ""
	}

	if engine := strings.TrimSpace(strings.ToLower(m.Engine)); engine != "" {
		return engine
	}

	switch m.Service.EndpointRequestFormat() {
	case ApiFormatOpenAI:
		return openai.EngineName
	case ApiFormatOllama:
		return ollama.EngineName
	default:
		return ""
	}
}

// IsCloud reports whether the model runs as a cloud service rather than on local hardware.
// Each signal comes from the model, never from an engine-wide default, so a configuration that
// reaches both a local instance and a cloud service classifies each entry on its own.
func (m *Model) IsCloud() bool {
	if m == nil {
		return false
	}

	_, name, version := m.GetModel()

	// The "cloud" tag marks a model even when a local instance proxies the request.
	if version == VersionCloud {
		return true
	}

	// OpenAI-compatible local servers run open-weight models under their own names.
	if m.Engine == openai.EngineName && openai.IsCloudModel(name) {
		return true
	}

	uri, _ := m.Endpoint()

	return ollama.IsCloudUrl(uri)
}

// IsDefault reports whether the model refers to one of the built-in defaults.
// Nil receivers return false.
func (m *Model) IsDefault() bool {
	if m == nil {
		return false
	}

	if m.Default {
		return true
	}

	switch m.Type {
	case ModelTypeLabels:
		return m.ONNX != nil && m.Name == DefaultLabelModel.Name
	case ModelTypeNsfw:
		return m.ONNX != nil && m.Name == NsfwModel.Name
	case ModelTypeFace:
		return m.TensorFlow != nil && m.Name == FacenetModel.Name
	}

	return false
}

// IsLegacy reports whether the model is a local labels or NSFW model for the TensorFlow runtime,
// either declared with a TensorFlow block or named after a retired built-in TensorFlow model
// without settings that only apply to ONNX models. Nil receivers return false.
func (m *Model) IsLegacy() bool {
	if m == nil || m.ONNX != nil {
		return false
	}

	legacyName, ok := legacyModelNames[m.Type]

	// A legacy entry without a Uri is mapped regardless of its request format, so it keeps a local model.
	if !ok || m.Service.UriUnresolved() && !m.Service.UriMissing() {
		return false
	} else if uri, _ := m.Service.Endpoint(); uri != "" {
		return false
	}

	// Engines such as Ollama or OpenAI provide their own endpoint and are never mapped.
	engine := strings.ToLower(strings.TrimSpace(m.Engine))

	switch {
	case m.TensorFlow != nil:
		return engine == "" || engine == EngineTensorFlow || engine == EngineONNX || engine == EngineLocal
	case !strings.EqualFold(strings.TrimSpace(m.Name), legacyName):
		return false
	default:
		return (engine == "" || engine == EngineTensorFlow || engine == EngineLocal) && !m.hasOnnxSettings()
	}
}

// hasService reports whether the model is meant to use a service, either through an endpoint, an
// unresolved service URI, or an engine that provides a default endpoint.
func (m *Model) hasService() bool {
	if m == nil {
		return false
	} else if m.Service.UriUnresolved() {
		return true
	} else if uri, _ := m.Endpoint(); uri != "" {
		return true
	}

	info, ok := EngineInfoFor(m.Engine)

	return ok && info.Uri != ""
}

// hasOnnxSettings reports whether the model sets options that only apply to ONNX models.
func (m *Model) hasOnnxSettings() bool {
	return m.Reduction != "" || m.UnsafeClassIndex != nil || m.NeutralClassIndex != nil ||
		m.DefaultThreshold != 0 || m.LabelFile != "" || m.CanonicalOrder
}

// Endpoint returns the remote service request method and endpoint URL. Nil
// receivers return empty strings.
func (m *Model) Endpoint() (uri, method string) {
	if m == nil {
		return uri, method
	}

	if uri, method = m.Service.Endpoint(); uri != "" && method != "" {
		return uri, method
	} else if m.Service.UriUnresolved() {
		m.warnUnresolvedUri()
		return "", ""
	} else if ServiceUri == "" {
		return "", ""
	} else if serviceType := clean.TypeLowerUnderscore(m.Type); serviceType == "" {
		return "", ""
	} else {
		return fmt.Sprintf("%s/%s", ServiceUri, serviceType), ServiceMethod
	}
}

// unresolvedUriWarned holds the models whose unresolved service URI was logged.
var unresolvedUriWarned sync.Map

// firstRunWarned holds the models whose configuration warnings were logged again when they first ran.
var firstRunWarned sync.Map

// firstRunMutex makes concurrent first runs wait until the warnings of the model were cleared.
var firstRunMutex sync.Mutex

// warnKey returns the key under which the configuration warnings of the model are logged once.
func (m *Model) warnKey() string {
	return m.Type + "/" + m.Name + "/" + m.Model + "/" + m.Service.Uri
}

// warnModel records a model configuration warning in the system log.
func warnModel(format string, args ...any) {
	event.SystemWarn([]string{"vision", "%s"}, fmt.Sprintf(format, args...))
}

// warnUnresolvedUri reports once per model that its service URI does not resolve.
func (m *Model) warnUnresolvedUri() {
	if _, warned := unresolvedUriWarned.LoadOrStore(m.warnKey(), struct{}{}); !warned {
		warnModel("%s, so no service is used", m.unresolvedUriErrText())
	}
}

// warnOnFirstRun lets the configuration warnings of the model be recorded once more when it first runs,
// so they are recorded again once the server is running.
func (m *Model) warnOnFirstRun() {
	key := m.warnKey()

	if _, done := firstRunWarned.Load(key); done {
		return
	}

	firstRunMutex.Lock()
	defer firstRunMutex.Unlock()

	if _, done := firstRunWarned.Load(key); done {
		return
	}

	unresolvedUriWarned.Delete(key)
	forgetRefusedEnv("Service.Uri", m.Service.Uri)
	forgetRefusedEnv("Service.Model", m.Service.Model)
	firstRunWarned.Store(key, struct{}{})
}

// unresolvedUriErr returns an error, and logs a warning once, if the model's service URI does not
// resolve after expanding environment variables.
func (m *Model) unresolvedUriErr() error {
	if m == nil {
		return nil
	}

	m.warnOnFirstRun()

	if !m.Service.UriUnresolved() {
		return nil
	}

	m.warnUnresolvedUri()

	return m.unresolvedUriErrText()
}

// unresolvedUriErrText returns the error for a model whose service URI does not resolve or is missing.
func (m *Model) unresolvedUriErrText() error {
	name, _, _ := m.GetModel()

	if m.Service.UriMissing() && strings.TrimSpace(m.Engine) != "" {
		return fmt.Errorf("%s model %s needs a service uri for the %s request format",
			clean.Log(m.Type), clean.Log(name), clean.Log(m.Service.RequestFormat))
	} else if m.Service.UriMissing() {
		return fmt.Errorf("%s model %s needs a service uri or an engine for the %s request format",
			clean.Log(m.Type), clean.Log(name), clean.Log(m.Service.RequestFormat))
	}

	return fmt.Errorf("service uri of %s model %s does not resolve", clean.Log(m.Type), clean.Log(name))
}

// ApplyService updates the ApiRequest with service-specific
// values when configured.
func (m *Model) ApplyService(apiRequest *ApiRequest) {
	if m == nil || apiRequest == nil {
		return
	}

	apiRequest.Engine = m.EngineName()

	if m.requestEngine() == openai.EngineName {
		apiRequest.Org = m.Service.EndpointOrg()
		apiRequest.Project = m.Service.EndpointProject()
		apiRequest.Tier = m.Service.EndpointTier()
	}

	if think := m.Service.EndpointThink(); think != "" {
		apiRequest.Think = think
	}
}

// EndpointKey returns the access token for the endpoint that Endpoint resolves
// to. A model's own key is sent to its own endpoint, or to the shared service if
// the model has no Uri; the shared service key is only sent to the shared service.
func (m *Model) EndpointKey() (key string) {
	if m == nil {
		return ""
	}

	if uri, method := m.Service.Endpoint(); uri != "" && method != "" {
		return m.Service.EndpointKey()
	} else if uri, _ = m.Endpoint(); uri == "" {
		return ""
	} else if strings.TrimSpace(m.Service.Uri) == "" {
		if key = m.Service.EndpointKey(); key != "" {
			return key
		}
	}

	ensureEnv()

	return strings.TrimSpace(expandEnv(ServiceKey))
}

// EndpointFileScheme returns the endpoint API request file scheme type. Nil
// receivers fall back to the global default scheme.
func (m *Model) EndpointFileScheme() (fileScheme scheme.Type) {
	if m == nil {
		return ""
	}

	if fileScheme = m.Service.EndpointFileScheme(); fileScheme != "" {
		return fileScheme
	}

	return ServiceFileScheme
}

// EndpointRequestFormat returns the endpoint API request format. Nil receivers
// fall back to the global default format.
func (m *Model) EndpointRequestFormat() (format ApiFormat) {
	if m == nil {
		return ""
	}

	if format = m.Service.EndpointRequestFormat(); format != "" {
		return format
	}

	return ServiceRequestFormat
}

// EndpointResponseFormat returns the endpoint API response format. Nil
// receivers fall back to the global default format.
func (m *Model) EndpointResponseFormat() (format ApiFormat) {
	if m == nil {
		return ""
	}

	if format = m.Service.EndpointResponseFormat(); format != "" {
		return format
	}

	return ServiceResponseFormat
}

// GetPrompt returns the configured model prompt, using engine defaults when
// none is specified. Nil receivers return an empty string.
func (m *Model) GetPrompt() string {
	if m == nil {
		return ""
	}

	if m.Prompt != "" {
		return m.Prompt
	}

	if defaults := m.engineDefaults(); defaults != nil {
		if prompt := defaults.UserPrompt(m); prompt != "" {
			return prompt
		}
	}

	switch m.Type {
	case ModelTypeCaption:
		return ollama.CaptionPrompt
	case ModelTypeLabels:
		return ollama.LabelPromptDefault
	default:
		return ""
	}
}

// PromptContains returns true if the prompt contains the specified substring.
func (m *Model) PromptContains(s string) bool {
	if s == "" {
		return false
	}

	return strings.Contains(m.GetSystemPrompt()+m.GetPrompt(), s)
}

// GetSystemPrompt returns the configured system prompt, falling back to
// engine defaults when none is specified. Nil receivers return an empty
// string.
func (m *Model) GetSystemPrompt() string {
	if m == nil {
		return ""
	}

	if m.System != "" {
		return m.System
	}

	if defaults := m.engineDefaults(); defaults != nil {
		if system := defaults.SystemPrompt(m); system != "" {
			return system
		}
	}

	switch m.Type {
	case ModelTypeLabels:
		return ollama.LabelSystem
	default:
		return ""
	}
}

// GetFormat returns the configured response format or a sensible default. Nil
// receivers return an empty string.
func (m *Model) GetFormat() string {
	if m == nil {
		return ""
	}

	if f := strings.TrimSpace(strings.ToLower(m.Format)); f != "" {
		return f
	}

	if m.Type == ModelTypeLabels && m.EndpointResponseFormat() == ApiFormatOllama {
		return FormatJSON
	}

	return ""
}

// GetSource returns the default entity src based on the model configuration.
func (m *Model) GetSource() string {
	if m == nil {
		return entity.SrcAuto
	}

	switch m.EngineName() {
	case ollama.EngineName:
		return entity.SrcOllama
	case openai.EngineName:
		return entity.SrcOpenAI
	}

	switch m.EndpointRequestFormat() {
	case ApiFormatOllama:
		return entity.SrcOllama
	case ApiFormatOpenAI:
		return entity.SrcOpenAI
	}

	return entity.SrcImage
}

// GetOptions returns the API request options, applying engine defaults on
// demand. Nil receivers return nil.
func (m *Model) GetOptions() *ModelOptions {
	if m == nil {
		return nil
	}

	var engineDefaults *ModelOptions
	if defaults := m.engineDefaults(); defaults != nil {
		engineDefaults = cloneOptions(defaults.Options(m))
	}

	if m.Options == nil {
		switch m.Type {
		case ModelTypeLabels, ModelTypeCaption, ModelTypeGenerate:
			if engineDefaults == nil {
				engineDefaults = &ModelOptions{}
			}
			normalizeOptions(engineDefaults)
			m.Options = engineDefaults
			return m.Options
		default:
			return nil
		}
	}

	mergeOptionDefaults(m.Options, engineDefaults)
	normalizeOptions(m.Options)

	return m.Options
}

func mergeOptionDefaults(target, defaults *ModelOptions) {
	if target == nil || defaults == nil {
		return
	}

	if target.TopP <= 0 && defaults.TopP > 0 {
		target.TopP = defaults.TopP
	}

	if target.Temperature <= 0 && defaults.Temperature > 0 {
		target.Temperature = defaults.Temperature
	}

	if len(target.Stop) == 0 && len(defaults.Stop) > 0 {
		target.Stop = append([]string(nil), defaults.Stop...)
	}

	if target.MaxOutputTokens <= 0 && defaults.MaxOutputTokens > 0 {
		target.MaxOutputTokens = defaults.MaxOutputTokens
	}

	if strings.TrimSpace(target.Detail) == "" && strings.TrimSpace(defaults.Detail) != "" {
		target.Detail = strings.TrimSpace(defaults.Detail)
	}

	if !target.ForceJson && defaults.ForceJson {
		target.ForceJson = true
	}

	if target.SchemaVersion == "" && defaults.SchemaVersion != "" {
		target.SchemaVersion = defaults.SchemaVersion
	}

	if target.CombineOutputs == "" && defaults.CombineOutputs != "" {
		target.CombineOutputs = defaults.CombineOutputs
	}
}

func normalizeOptions(opts *ModelOptions) {
	if opts == nil {
		return
	}

	if opts.Temperature > MaxTemperature {
		opts.Temperature = MaxTemperature
	}
}

func cloneOptions(opts *ModelOptions) *ModelOptions {
	if opts == nil {
		return nil
	}

	clone := *opts

	if len(opts.Stop) > 0 {
		clone.Stop = append([]string(nil), opts.Stop...)
	}

	return &clone
}

// EngineName returns the normalized engine identifier or infers one from the
// request configuration. Nil receivers return an empty string.
func (m *Model) EngineName() string {
	if m == nil {
		return ""
	}

	if engine := strings.TrimSpace(strings.ToLower(m.Engine)); engine != "" {
		return engine
	}

	uri, method := m.Endpoint()
	if uri != "" && method != "" {
		format := m.EndpointRequestFormat()
		switch format {
		case ApiFormatOllama:
			return ollama.EngineName
		case ApiFormatOpenAI:
			return openai.EngineName
		case ApiFormatVision, "":
			return EngineVision
		default:
			return strings.ToLower(format)
		}
	}

	if m.TensorFlow != nil {
		return EngineTensorFlow
	}

	if m.ONNX != nil {
		return EngineONNX
	}

	return EngineLocal
}

// ApplyEngineDefaults normalizes the engine name and applies registered engine
// defaults (formats, schemes, resolution) when these are not explicitly configured.
func (m *Model) ApplyEngineDefaults() {
	if m == nil {
		return
	}

	engine := strings.TrimSpace(strings.ToLower(m.Engine))

	if engine == "" {
		return
	}

	if info, ok := EngineInfoFor(engine); ok {
		if !hasModelId(m.Model) && !hasModelId(m.Name) {
			m.Model = info.DefaultModel
		}

		if strings.TrimSpace(m.Service.Uri) == "" {
			m.Service.Uri = info.Uri
		}

		if strings.TrimSpace(m.Service.RequestFormat) == "" {
			m.Service.RequestFormat = info.RequestFormat
		}

		if strings.TrimSpace(m.Service.ResponseFormat) == "" {
			m.Service.ResponseFormat = info.ResponseFormat
		}

		if strings.TrimSpace(m.Service.FileScheme) == "" && info.FileScheme != "" {
			m.Service.FileScheme = info.FileScheme
		}

		if m.Resolution <= 0 && info.DefaultResolution > 0 {
			m.Resolution = info.DefaultResolution
		}

		if strings.TrimSpace(m.Service.Key) == "" && info.DefaultKey != "" {
			m.Service.Key = info.DefaultKey
		}

		if strings.TrimSpace(m.Service.Think) == "" && info.DefaultThink != "" {
			m.Service.Think = info.DefaultThink
		}
	}

	m.Engine = engine
}

// SchemaTemplate returns the model-specific JSON schema template, if any. Nil
// receivers return an empty string.
func (m *Model) SchemaTemplate() string {
	if m == nil {
		return ""
	}

	m.schemaOnce.Do(func() {
		var schemaText string

		if m.Type == ModelTypeLabels {
			if envFile := strings.TrimSpace(os.Getenv(labelSchemaEnvVar)); envFile != "" {
				if schemaFromFile, err := readSchemaFile(envFile); err != nil {
					warnSchemaFile(m.Type, envFile, err)
				} else {
					schemaText = schemaFromFile
				}
			}
		}

		if schemaText == "" && strings.TrimSpace(m.Schema) != "" {
			schemaText = m.Schema
		}

		if schemaText == "" && strings.TrimSpace(m.SchemaFile) != "" {
			if schemaFromFile, err := readSchemaFile(m.SchemaFile); err != nil {
				warnSchemaFile(m.Type, m.SchemaFile, err)
			} else {
				schemaText = schemaFromFile
			}
		}

		m.schema = strings.TrimSpace(schemaText)

		if m.schema == "" && m.Type == ModelTypeLabels {
			if defaults := m.engineDefaults(); defaults != nil {
				m.schema = strings.TrimSpace(defaults.SchemaTemplate(m))
			}

			if m.schema == "" {
				m.schema = visionschema.LabelsJson(m.PromptContains("nsfw"))
			}
		}
	})

	return m.schema
}

// warnSchemaFile logs that a schema file could not be read, with its name and the error only in the system log.
func warnSchemaFile(modelType ModelType, fileName string, err error) {
	log.Warnf("vision: failed to read the schema file of the %s model (details in system log)", clean.Log(modelType))
	event.SystemWarn([]string{"vision", "failed to read schema file %s", "%s"}, clean.Log(fileName), clean.Error(err))
}

// readSchemaFile resolves and reads a schema file path from config or env.
func readSchemaFile(filePath string) (string, error) {
	path := fs.Abs(filePath)
	if path == "" {
		path = filePath
	}

	path = filepath.Clean(path)

	if path == "" {
		return "", fmt.Errorf("schema path is empty")
	}

	if _, err := fs.StatFile(path); err != nil {
		return "", err
	}

	// #nosec G304,G703 schema path is validated with Clean + fs.StatFile and comes from trusted config/env.
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}

	return string(data), nil
}

func (m *Model) engineDefaults() EngineDefaults {
	if m == nil {
		return nil
	}

	if engine, ok := EngineFor(m.EndpointRequestFormat()); ok {
		return engine.Defaults
	}

	if info, ok := EngineInfoFor(m.EngineName()); ok {
		if engine, ok := EngineFor(info.RequestFormat); ok {
			return engine.Defaults
		}
	}
	return nil
}

// SchemaInstructions returns a helper string that can be appended to prompts.
// Nil receivers return an empty string.
func (m *Model) SchemaInstructions() string {
	if m == nil {
		return ""
	}

	if schema := m.SchemaTemplate(); schema != "" {
		return fmt.Sprintf("Return JSON that matches this schema:\n%s", schema)
	}

	return ""
}

// ClassifyModel returns the matching classify model instance, if any. Nil
// receivers return nil.
func (m *Model) ClassifyModel() *classify.Model {
	if m == nil {
		return nil
	}

	// Use mutex to prevent models from being loaded and
	// initialized twice by different indexing workers.
	modelMutex.Lock()
	defer modelMutex.Unlock()

	// Return the existing model instance if it has already been created.
	if m.classifyModel != nil {
		return m.classifyModel
	}
	if m.classifyErr != nil {
		return nil
	}

	switch {
	case m.Name == "":
		log.Warnf("vision: missing name, model instance cannot be created")
		return nil
	case classify.FindModel(classify.ModelName(m.Name)) != nil:
		// Load and initialize a registered ONNX image classification model.
		if model := classify.NewRegisteredModel(GetModelsPath(), classify.ModelName(m.Name), OnnxProvider, m.Disabled); model == nil {
			return nil
		} else if err := model.Init(); err != nil {
			m.classifyErr = err
			log.Warnf("vision: %s (init %s model; fix or install it, then restart PhotoPrism)", err, clean.Log(m.Name))
			return nil
		} else {
			m.classifyModel = model
		}
	default:
		// Set model path from model name if no path is configured.
		if m.Path == "" {
			m.Path = clean.Path(clean.TypeLowerUnderscore(m.Name))
		}

		if m.ONNX == nil {
			m.ONNX = &onnx.ModelInfo{}
		}

		if m.ONNX.Input == nil && m.Resolution > 0 {
			m.ONNX.Input = &onnx.Input{Width: m.Resolution, Height: m.Resolution}
		} else if m.ONNX.Input != nil && m.Resolution > 0 {
			if m.ONNX.Input.Width <= 0 {
				m.ONNX.Input.Width = m.Resolution
			}
			if m.ONNX.Input.Height <= 0 {
				m.ONNX.Input.Height = m.Resolution
			}
		}

		modelPath := filepath.Join(GetModelsPath(), clean.Path(m.Path))
		modelDir := modelPath
		if !strings.EqualFold(filepath.Ext(modelPath), ".onnx") {
			modelDir = modelPath
			if m.ONNX.File == "" {
				m.ONNX.File = filepath.Base(m.Path) + ".onnx"
			}
			modelPath = m.ONNX.FilePath(modelDir)
		} else {
			modelDir = filepath.Dir(modelPath)
		}

		labelFile := m.LabelFile
		if labelFile == "" {
			labelFile = "labels.txt"
		}
		if !filepath.IsAbs(labelFile) {
			labelFile = filepath.Join(modelDir, labelFile)
		}

		// Try to load a custom ONNX model based on the configuration values.
		if model := classify.NewModel(classify.Settings{
			Name:           classify.ModelName(m.Name),
			ModelPath:      modelPath,
			LabelPath:      labelFile,
			Info:           m.ONNX,
			CanonicalOrder: m.CanonicalOrder,
			Provider:       OnnxProvider,
			Disabled:       m.Disabled,
		}); model == nil {
			return nil
		} else if err := model.Init(); err != nil {
			m.classifyErr = err
			log.Warnf("vision: %s (init %s; fix or install it, then restart PhotoPrism)", err, m.Path)
			return nil
		} else {
			m.classifyModel = model
		}
	}

	return m.classifyModel
}

// FaceModel returns the matching face recognition model instance, if any. Nil
// receivers return nil.
func (m *Model) FaceModel() face.Embedder {
	if m == nil {
		return nil
	}

	// FACE_MODEL=none turns embedding generation off, so no model may be loaded.
	if face.EmbeddingsDisabled() {
		return nil
	}

	// A library whose stored vectors were produced by another model has to be migrated
	// rather than added to, so nothing is embedded until it is. DetectFaces then returns
	// its faces without embeddings instead of failing.
	if face.EmbeddingsBlocked() {
		return nil
	}

	return m.faceEmbedder()
}

// MigrationFaceModel returns the face embedding model instance for a migration, the one caller
// the gates above do not apply to: it writes every vector in its own target's space, so a gate
// against mixing spaces would only stop the work that resolves the mismatch.
func (m *Model) MigrationFaceModel() face.Embedder {
	if m == nil {
		return nil
	}

	return m.faceEmbedder()
}

// faceEmbedder returns the face embedding model instance, loading it when needed.
func (m *Model) faceEmbedder() face.Embedder {
	// An ONNX embedding model selected with FACE_MODEL takes precedence: vision.yml
	// only schedules when faces are processed, while the model itself is per instance.
	if embedder := face.ActiveEmbedder(); embedder != nil {
		return embedder
	}

	// Use mutex to prevent models from being loaded and
	// initialized twice by different indexing workers.
	modelMutex.Lock()
	defer modelMutex.Unlock()

	// Return the existing model instance if it has already been created.
	if m.faceModel != nil {
		return m.faceModel
	}

	switch m.Name {
	case "":
		log.Warnf("vision: missing name, model instance cannot be created")
		return nil
	case FacenetModel.Name, "facenet":
		// Load and initialize the FaceNet embedding model.
		if model := face.NewModel(face.ModelFaceNet, GetFacenetModelPath(), GetCachePath(), m.Resolution, m.TensorFlow, m.Disabled); model == nil {
			return nil
		} else if err := model.Init(); err != nil {
			log.Errorf("vision: %s (init %s)", err, m.Path)
			return nil
		} else {
			m.faceModel = model
		}
	default:
		// FACE_MODEL is authoritative for which model produces embeddings, and every
		// supported one needs code that knows its preprocessing contract, so there is
		// nothing useful to configure per installation here. Loading it anyway keeps an
		// existing vision.yml working, but its vectors are recorded under the configured
		// model's name rather than this one.
		log.Warnf("vision: custom face model %s in vision.yml is deprecated, select a model with PHOTOPRISM_FACE_MODEL instead",
			clean.Log(m.Name))

		// Set model path from model name if no path is configured.
		if m.Path == "" {
			m.Path = clean.Path(clean.TypeLowerUnderscore(m.Name))
		}

		// Set default thumbnail resolution if no tags are configured.
		if m.Resolution <= 0 {
			m.Resolution = DefaultResolution
		}

		if m.TensorFlow == nil {
			m.TensorFlow = &tensorflow.ModelInfo{}
		}

		// Try to load custom model based on the configuration values.
		if model := face.NewModel(face.NormalizeModelName(m.Name), GetModelPath(m.Path), GetCachePath(), m.Resolution, m.TensorFlow, m.Disabled); model == nil {
			return nil
		} else if err := model.Init(); err != nil {
			log.Errorf("vision: %s (init %s)", err, m.Path)
			return nil
		} else {
			m.faceModel = model
		}
	}

	return m.faceModel
}

// NsfwModel returns the matching nsfw model instance, if any. Nil receivers
// return nil.
func (m *Model) NsfwModel() *nsfw.Model {
	if m == nil {
		return nil
	}

	// Use mutex to prevent models from being loaded and
	// initialized twice by different indexing workers.
	modelMutex.Lock()
	defer modelMutex.Unlock()

	// Return the existing model instance if it has already been created.
	if m.nsfwModel != nil {
		return m.nsfwModel
	}

	// Cache initialization failure separately from the operator-controlled Disabled setting.
	if m.nsfwErr != nil {
		return nil
	}

	switch {
	case m.Name == "":
		warnModel("missing name, model instance cannot be created")
		return nil
	case nsfw.FindModel(nsfw.ModelName(m.Name)) != nil:
		// Load and initialize a registered ONNX detector.
		model := nsfw.NewRegisteredModel(GetModelsPath(), nsfw.ModelName(m.Name), OnnxProvider, m.Disabled)

		if err := model.Init(); err != nil {
			m.nsfwErr = err
			warnModel("%s (init %s model; fix or install it, then restart PhotoPrism)", clean.Error(err), clean.Log(m.Name))
			return nil
		}

		log.Infof("vision: initialized %s nsfw model at index threshold %.4f and upload threshold %.4f",
			clean.Log(m.Name), resolvedNSFWThreshold(model), resolvedNSFWUploadThreshold(model))
		m.nsfwModel = model
	default:
		// Set model path from model name if no path is configured.
		if m.Path == "" {
			m.Path = clean.Path(clean.TypeLowerUnderscore(m.Name))
		}

		if m.ONNX == nil {
			m.ONNX = &onnx.ModelInfo{}
		}
		if m.ONNX.Input == nil && m.Resolution > 0 {
			m.ONNX.Input = &onnx.Input{Width: m.Resolution, Height: m.Resolution}
		}
		modelPath := filepath.Join(GetModelsPath(), clean.Path(m.Path))
		if !strings.EqualFold(filepath.Ext(modelPath), ".onnx") {
			if m.ONNX.File == "" {
				m.ONNX.File = filepath.Base(m.Path) + ".onnx"
			}
			modelPath = m.ONNX.FilePath(modelPath)
		}

		unsafeClassIndex := 0
		neutralClassIndex := 0
		if m.UnsafeClassIndex != nil {
			unsafeClassIndex = *m.UnsafeClassIndex
		} else if m.Reduction == nsfw.ReductionSoftmaxUnsafe {
			m.nsfwErr = fmt.Errorf("nsfw: unsafe class index is required for %s", m.Reduction)
			warnModel("%s (init %s)", clean.Error(m.nsfwErr), clean.Log(m.Path))
			return nil
		}
		if m.NeutralClassIndex != nil {
			neutralClassIndex = *m.NeutralClassIndex
		} else if m.Reduction == nsfw.ReductionNeutralComplement {
			m.nsfwErr = fmt.Errorf("nsfw: neutral class index is required for %s", m.Reduction)
			warnModel("%s (init %s)", clean.Error(m.nsfwErr), clean.Log(m.Path))
			return nil
		}

		// Try to load a custom ONNX model based on the configuration values.
		model := nsfw.NewModel(nsfw.Settings{Name: nsfw.ModelName(m.Name), ModelPath: modelPath,
			Info: m.ONNX, Reduction: m.Reduction, UnsafeClassIndex: unsafeClassIndex,
			NeutralClassIndex: neutralClassIndex, DefaultThreshold: m.DefaultThreshold,
			Provider: OnnxProvider, Disabled: m.Disabled})

		if err := model.Init(); err != nil {
			m.nsfwErr = err
			warnModel("%s (init %s; fix or install it, then restart PhotoPrism)", clean.Error(err), clean.Log(m.Path))
			return nil
		}

		log.Infof("vision: initialized %s nsfw model at index threshold %.4f and upload threshold %.4f",
			clean.Log(m.Name), resolvedNSFWThreshold(model), resolvedNSFWUploadThreshold(model))
		m.nsfwModel = model
	}

	return m.nsfwModel
}

// resolvedNSFWThreshold returns the indexing operating point or the model fallback.
func resolvedNSFWThreshold(model *nsfw.Model) float32 {
	return resolvedNSFWThresholdFor(model, nsfwThresholdIndex)
}

// resolvedNSFWUploadThreshold returns the upload operating point or the model fallback.
func resolvedNSFWUploadThreshold(model *nsfw.Model) float32 {
	return resolvedNSFWThresholdFor(model, nsfwThresholdUpload)
}

// resolvedNSFWThresholdFor resolves a caller-specific override or the model fallback.
func resolvedNSFWThresholdFor(model *nsfw.Model, context nsfwThresholdContext) float32 {
	if threshold, configured := nsfwThreshold(context); configured {
		return threshold
	}

	return model.DefaultThreshold()
}

// ReusableFor reports whether the model can stay in place of other: both have the same saved
// configuration, and this one has no recorded load error, so it keeps the sessions it loaded.
// Process-wide inputs such as the models path, the execution provider and the artifact are not compared.
func (m *Model) ReusableFor(other *Model) bool {
	if m == nil || other == nil {
		return false
	}

	// The loaders write the load error and, for custom models, exported fields under this lock.
	modelMutex.Lock()
	failed := m.classifyErr != nil || m.nsfwErr != nil
	current, err := yaml.Marshal(m)
	modelMutex.Unlock()

	if failed || err != nil {
		return false
	}

	wanted, err := yaml.Marshal(other)

	return err == nil && bytes.Equal(current, wanted)
}

// Clone returns a copy of the model with its own lazily derived state. Nil receivers return nil.
//
// The schema is reset rather than carried over, so a clone derives one from its own fields instead
// of inheriting whatever was computed for the model it came from.
func (m *Model) Clone() *Model {
	if m == nil {
		return nil
	}

	c := Model{
		Type:             m.Type,
		Default:          m.Default,
		Model:            m.Model,
		Name:             m.Name,
		Version:          m.Version,
		Engine:           m.Engine,
		Run:              m.Run,
		System:           m.System,
		Prompt:           m.Prompt,
		Format:           m.Format,
		Normalize:        m.Normalize,
		Schema:           m.Schema,
		SchemaFile:       m.SchemaFile,
		Resolution:       m.Resolution,
		TensorFlow:       m.TensorFlow,
		ONNX:             m.ONNX,
		LabelFile:        m.LabelFile,
		CanonicalOrder:   m.CanonicalOrder,
		Reduction:        m.Reduction,
		DefaultThreshold: m.DefaultThreshold,
		Options:          cloneOptions(m.Options),
		Service:          m.Service,
		Path:             m.Path,
		Disabled:         m.Disabled,
	}
	if m.UnsafeClassIndex != nil {
		index := *m.UnsafeClassIndex
		c.UnsafeClassIndex = &index
	}
	if m.NeutralClassIndex != nil {
		index := *m.NeutralClassIndex
		c.NeutralClassIndex = &index
	}
	if m.TensorFlow != nil {
		tensorFlowInfo := *m.TensorFlow
		tensorFlowInfo.Tags = append([]string(nil), m.TensorFlow.Tags...)
		if m.TensorFlow.Input != nil {
			input := *m.TensorFlow.Input
			input.Intervals = append([]tensorflow.Interval(nil), m.TensorFlow.Input.Intervals...)
			for i := range input.Intervals {
				if input.Intervals[i].Mean != nil {
					mean := *input.Intervals[i].Mean
					input.Intervals[i].Mean = &mean
				}
				if input.Intervals[i].StdDev != nil {
					stdDev := *input.Intervals[i].StdDev
					input.Intervals[i].StdDev = &stdDev
				}
			}
			input.Shape = append([]tensorflow.ShapeComponent(nil), m.TensorFlow.Input.Shape...)
			tensorFlowInfo.Input = &input
		}
		if m.TensorFlow.Output != nil {
			output := *m.TensorFlow.Output
			tensorFlowInfo.Output = &output
		}
		c.TensorFlow = &tensorFlowInfo
	}
	if m.ONNX != nil {
		onnxInfo := *m.ONNX
		if m.ONNX.Input != nil {
			input := *m.ONNX.Input
			onnxInfo.Input = &input
		}
		if m.ONNX.Output != nil {
			output := *m.ONNX.Output
			if m.ONNX.Output.Logits != nil {
				logits := *m.ONNX.Output.Logits
				output.Logits = &logits
			}
			onnxInfo.Output = &output
		}
		c.ONNX = &onnxInfo
	}

	return &c
}
