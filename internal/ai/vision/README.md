## PhotoPrism — Vision Package

**Last Updated:** January 2, 2027

### Overview

`internal/ai/vision` provides the shared model registry, request builders, and parsers that power PhotoPrism’s caption, label, face, NSFW, and future generate workflows. It reads `vision.yml`, normalizes models, and dispatches calls to local ONNX/TensorFlow engines or remote services:

- **ONNX Runtime (built-in labels and NSFW)** — fixed-taxonomy classifiers run locally with per-model preprocessing and checksum validation.
- **TensorFlow (transitional)** — FaceNet remains local until its separate ONNX migration is completed.
- **Ollama** — local or proxied multimodal LLMs. See [`ollama/README.md`](ollama/README.md) for tuning and schema details. The engine defaults to `${OLLAMA_BASE_URL}/api/generate`, with `OLLAMA_BASE_URL` defaulting to `http://ollama:11434` and trailing slashes trimmed; set `OLLAMA_BASE_URL=https://ollama.com` to opt into cloud defaults. The default model is `OLLAMA_MODEL` if set, otherwise `gemma4:latest` (self-hosted) or `minimax-m3:cloud` (cloud), and reasoning is disabled by default (`Service.Think: "false"`) so thinking-capable models do not leak reasoning into results. That flag is a correctness guard rather than a performance one — a reasoning build still generates the reasoning and bills the tokens for it, so prefer a non-reasoning tag (for example `qwen3-vl:4b-instruct` over `qwen3-vl:4b`) where one exists.
- **OpenAI** — cloud Responses API. See [`openai/README.md`](openai/README.md) for prompts, schema variants, and header requirements. The engine defaults to `${OPENAI_BASE_URL}/responses`, with `OPENAI_BASE_URL` defaulting to `https://api.openai.com/v1`. A query in a base URL, such as `?api-version=...` for Azure OpenAI or an access token for a gateway, is moved to the end of the request URL, e.g. `https://host/v1?token=abc` sends to `https://host/v1/responses?token=abc`. Prefer `Service.Key` or `OPENAI_API_KEY` for credentials, as the provider and proxies may log request URLs. Its default model is `OPENAI_MODEL` if set, otherwise `gpt-6-luna`. A model configured in `vision.yml` always takes precedence, and `photoprism vision save` writes the resolved default model into the file.

Faces are the one type this registry does not own. A `face` entry in `vision.yml` schedules nothing - `PHOTOPRISM_FACE_RUN` decides when detection and embedding run, and a `Run` value on that entry is read and reported as ignored - and *which* model turns a crop into a vector is settled per instance by `PHOTOPRISM_FACE_MODEL`, which is detected once and recorded in `options.yml`. `Model.FaceModel()` returns that embedder before it looks at the `vision.yml` entry, and `nil` when embeddings are off (`PHOTOPRISM_FACE_MODEL=none`), when the configured weights are missing or license-refused, or while a library the model cannot read has embedding work paused. `MigrationFaceModel()` is the one caller exempt from the last gate, because `photoprism faces migrate` is what resolves that mismatch.

**A custom face model in `vision.yml` is therefore deprecated.** `PHOTOPRISM_FACE_MODEL` is authoritative; a custom entry is still loaded while no embedding model is active, logs a deprecation warning, and has its vectors recorded under its own name rather than the configured model's. Unlike a caption or label model, every face model needs code that knows its preprocessing contract — channel order, normalization, input geometry, alignment mode — so there is nothing useful to point at a different artifact here. The registry, thresholds, and provenance columns live in [`internal/ai/face`](../face/README.md).

**A face entry with a service endpoint still needs the `PHOTOPRISM_FACE_MODEL` weights installed locally.** The endpoint computes the vectors, but they belong to the model in force: their width is checked against its dimensions, they are dropped if the response names a model they cannot be compared with, and they are recorded under its name. If no model is in force, because `FACE_MODEL` is `none`, `auto` finds no installed weights, or the named weights are missing or license-refused, embeddings are off and no request is sent. `photoprism faces status` then reports embeddings as disabled, and the recognition row of `photoprism vision ls` reads Disabled.

### Configuration

#### Models

The `vision.yml` file is usually kept in the `storage/config` directory (override with `PHOTOPRISM_VISION_YAML`). It defines a list of models under `Models:`. Key fields are captured below. If a type is omitted entirely, PhotoPrism will auto-append the built-in defaults (labels, nsfw, face, caption) so placeholder stanzas are not needed. An `nsfw` entry that uses the Ollama or OpenAI request format, which returns no NSFW scores, is replaced with the built-in detector when the file is loaded, keeping its `Run` setting, and a warning is written to the system log; to flag NSFW content with these engines, use a `labels` model with `PHOTOPRISM_NSFW_MODEL=labels`. The label confidence floor defaults to 20%; an explicit valid `Thresholds.Confidence` value takes precedence. The `Thresholds` block is optional; missing values fall back to defaults, as do out-of-range `Confidence` and `Topicality` values and an `NSFW` value of `0` or less, while `NSFW`, `NSFWUpload`, and `NSFWIndex` values above `100` are treated as `100`.

Custom label and NSFW classifiers are ONNX-only. Local `labels` and `nsfw` entries written for the retired TensorFlow models are mapped to the default ONNX models when the file is loaded:

- An entry named `nasnet` (labels) or `nsfw` (NSFW), in any letter case, with no `Engine` or with `Engine: tensorflow` or `local`, and without an `ONNX` block or ONNX-only settings such as `Reduction`, `DefaultThreshold`, or `LabelFile`, is replaced with the default model and logged at info level.
- Any other local entry that declares `TensorFlow` is replaced with the default model as well, with a warning that names the replaced model.
- The entry keeps its position in the list as well as its `Run` and `Disabled` values, so `PHOTOPRISM_LABELS_MODEL=auto` and `PHOTOPRISM_NSFW_MODEL=auto` select the installed default model, and a disabled entry stays disabled.
- Entries with their own service endpoint or a remote engine, such as Ollama or OpenAI, are never mapped; TensorFlow settings left on them are ignored. An entry that declares `TensorFlow` but has neither a local engine nor a service, for example because of a misspelled `Engine`, is disabled with a warning.

Run `photoprism vision save --force` to write the mapped configuration back to `vision.yml`.

| Field                   | Default                              | Notes                                                                                                 |
|:------------------------|:-------------------------------------|:------------------------------------------------------------------------------------------------------|
| `Type` (required)       | —                                    | `labels`, `caption`, `face`, `nsfw`, `generate`. Drives routing & scheduling.                         |
| `Name`                  | derived from type/version            | Display name and identifier fallback; case is preserved. Local model paths use a lower-case form.     |
| `Model`                 | `""`                                 | Identifier override (sanitized); precedence: `Service.Model` → `Model` → `Name`.                      |
| `Version`               | `latest` (non-OpenAI)                | OpenAI payloads omit version.                                                                         |
| `Engine`                | inferred from service/alias          | Aliases set formats, file scheme, resolution. Explicit `Service` values still win.                    |
| `Run`                   | `auto`                               | See Run modes table below; ignored for `Type: face`, which follows `PHOTOPRISM_FACE_RUN`.             |
| `Default`               | `false`                              | Select the built-in model for a type.                                                                 |
| `Disabled`              | `false`                              | Registered but inactive.                                                                              |
| `Resolution`            | model-specific / 720 (Ollama/OpenAI) | Local ONNX geometry comes from its description or graph.                                              |
| `System` / `Prompt`     | engine defaults                      | Override prompts per model.                                                                           |
| `Format`                | `""`                                 | Response hint (`json`, `text`, `markdown`).                                                           |
| `Normalize`             | engine default                       | Label name normalization; see the table below. Labels models only.                                    |
| `Schema` / `SchemaFile` | engine defaults / empty              | Inline vs file JSON schema (labels).                                                                  |
| `TensorFlow`            | nil                                  | Local TensorFlow model info for FaceNet; labels and NSFW entries are mapped or ignore it (see above). |
| `ONNX`                  | nil                                  | Shared local ONNX artifact and preprocessing description.                                             |
| `LabelFile`             | `labels.txt`                         | Custom vocabulary; registered ImageNet models use the embedded vocabulary.                            |
| `CanonicalOrder`        | `false`                              | Require canonical ImageNet-1k order and reject a background offset.                                   |
| `Reduction`             | —                                    | NSFW output reduction: `softmax-unsafe`, `sigmoid-unsafe`, or `neutral-complement`.                   |
| `UnsafeClassIndex`      | —                                    | Required for `softmax-unsafe`; an explicit `0` is valid.                                              |
| `NeutralClassIndex`     | —                                    | Required for `neutral-complement`; an explicit `0` is valid.                                          |
| `DefaultThreshold`      | model-specific                       | Custom NSFW fallback as a probability above 0 and at most 1; otherwise `0.98`.                        |
| `Options`               | nil                                  | Sampling/settings merged with engine defaults.                                                        |
| `Service`               | nil                                  | Remote endpoint config (see below).                                                                   |
| `Path`                  | derived from model name              | Local artifact directory or ONNX file, relative to the configured models path.                        |

#### Label Name Normalization

Language models return label names in whatever shape their prompt encourages, so PhotoPrism canonicalizes them before they are stored. `Normalize` selects how:

| Value         | Result for `ferris wheel` | Behavior                                                                                                                                 |
|:--------------|:--------------------------|:-----------------------------------------------------------------------------------------------------------------------------------------|
| *(unset)*     | engine default            | `phrase` for hosted models, `single-word` otherwise.                                                                                     |
| `single-word` | `Ferris`                  | Collapse to the first token that resolves against the label vocabulary, or to the first token.                                           |
| `phrase`      | `Ferris Wheel`            | Keep the phrase, matching it — and its singular form — against the vocabulary as a whole first, so `sea lions` still becomes `Sea Lion`. |
| `false`       | `Ferris Wheel`            | Keep the name the model returned. No vocabulary name mapping at all, so `carousel` stays `Carousel` instead of becoming `Theme Park`.    |

`off`, `none`, `no`, and `disabled` are accepted as aliases of `false`.

Only the name depends on the mode. Confidence and topicality thresholds, categories, and priorities are applied identically in all three, including `false` — a label whose name matches a vocabulary rule still inherits that rule's threshold, so low-value names such as `background` are dropped in every mode. A plural is looked up in its singular form for the rule in every mode, so `backgrounds` is dropped exactly as `background` is, while `false` still stores the plural the model returned. What does change beyond that is which rule is found: `ski-lift` inherits the stricter `ski` threshold when it collapses to `Ski`, and the global threshold when it is kept as `Ski Lift`.

The defaults differ because the failure modes do. A model counts as hosted when a non-OpenAI request carries the `cloud` version tag — which holds even when a local instance proxies the request — when `Engine: openai` is set and it is one of OpenAI's own identifiers (`gpt-*`, `o1`/`o3`/`o4`), or when its endpoint is the Ollama Cloud host. OpenAI-compatible requests keep any tag inside the identifier, so `:cloud` is not split off for them. Every signal is read from the model, so a configuration that reaches both a local instance and a hosted service classifies each entry on its own. An OpenAI-compatible local server such as vLLM, llama.cpp, or LM Studio runs open-weight models under their own names and is treated as self-hosted.

Hosted models only use a compound when the subject has one — across a 16-image benchmark the multi-word labels they returned were `ferris wheel`, `amusement park`, `roller coaster`, and `ski-lift`, every one of which the default mangles. Models small enough to run on an 8 GB GPU mix real compounds with filler such as `city_name` and `photo list`, which is what `single-word` keeps in check.

This matters most outside English, where a compound subject is usually two words. **A name written in a non-Latin script is therefore never collapsed, whatever the mode says.** The vocabulary is English, so splitting `حمار وحشي` (zebra) into tokens has nothing to resolve against and only changes the subject to `حمار` (donkey); the same holds for `גלגל ענק` (ferris wheel) and `גלגל` (wheel). The check is on the script rather than the language, because a Latin-script name can still resolve — Spanish `noria gigante` keeps the head noun `Noria` — and a name mixing scripts keeps whatever the mode does, so `single-word` resolves `شاطئ beach` to `Beach` through the vocabulary while `phrase` keeps both tokens.

Phrase mode pairs with a system prompt that does not demand single-word nouns — see `LabelSystemSimple` in the Ollama engine. It cannot repair a model that concatenates instead (`ferriswheel` stays `Ferriswheel`).

#### Run Modes

| Value           | When it runs                                                                                 | Recommended use                                                                                             |
|:----------------|:---------------------------------------------------------------------------------------------|:------------------------------------------------------------------------------------------------------------|
| `auto`          | Local NSFW and default labels during index; other models via metadata (not NSFW) or schedule | Default; recommended for most setups.                                                                       |
| `manual`        | Only when explicitly invoked (CLI/API)                                                       | Experiments and diagnostics.                                                                                |
| `on-index`      | During indexing + manual                                                                     | Fast local models.                                                                                          |
| `newly-indexed` | Metadata worker after indexing + manual                                                      | External/Ollama/OpenAI without slowing import.                                                              |
| `on-demand`     | Manual, metadata worker, and scheduled jobs                                                  | Broad coverage without index path.                                                                          |
| `on-schedule`   | Scheduled jobs + manual                                                                      | Nightly/cron-style runs.                                                                                    |
| `always`        | Indexing, metadata, scheduled, manual                                                        | Troubleshooting only: forces runs in every context, so a classifier can run both during and after indexing. |
| `never`         | Never executes                                                                               | Keep definition without running it.                                                                         |

`auto` is the default when `Run` is omitted, except for the built-in caption model, which uses `manual`. Use `always` only to troubleshoot or deliberately force a model, not for regular operation.

> **Note:** For performance reasons, `on-index` is only supported for built-in local models.

#### Model Options

The model `Options` adjust model parameters such as temperature, top-p, and schema constraints when using [Ollama](ollama/README.md) or [OpenAI](openai/README.md). Rows are ordered exactly as defined in `vision/model_options.go`.

| Option             | Engines        | Default             | Description                                                                                       |
|:-------------------|:---------------|:--------------------|:--------------------------------------------------------------------------------------------------|
| `Temperature`      | Ollama, OpenAI | engine default      | Controls randomness with a value between `0.01` and `2.0`; not used for OpenAI's GPT-5 and GPT-6. |
| `TopK`             | Ollama         | engine default      | Limits sampling to the top K tokens to reduce rare or noisy outputs.                              |
| `TopP`             | Ollama, OpenAI | engine default      | Nucleus sampling; keeps the smallest token set whose cumulative probability ≥ `p`.                |
| `MinP`             | Ollama         | engine default      | Drops tokens whose probability mass is below `p`, trimming the long tail.                         |
| `TypicalP`         | Ollama         | engine default      | Keeps tokens with typicality under the threshold; combine with TopP/MinP for flow.                |
| `TfsZ`             | Ollama         | engine default      | Tail free sampling parameter; lower values reduce repetition.                                     |
| `Seed`             | Ollama         | random per run      | Fix for reproducible outputs; unset for more variety between runs.                                |
| `NumKeep`          | Ollama         | engine default      | How many tokens to keep from the prompt before sampling starts.                                   |
| `RepeatLastN`      | Ollama         | engine default      | Number of recent tokens considered for repetition penalties.                                      |
| `RepeatPenalty`    | Ollama         | engine default      | Multiplier >1 discourages repeating the same tokens or phrases.                                   |
| `PresencePenalty`  | OpenAI         | engine default      | Increases the likelihood of introducing new tokens by penalizing existing ones.                   |
| `FrequencyPenalty` | OpenAI         | engine default      | Penalizes tokens in proportion to their frequency so far.                                         |
| `PenalizeNewline`  | Ollama         | engine default      | Whether to apply repetition penalties to newline tokens.                                          |
| `Stop`             | Ollama, OpenAI | engine default      | Array of stop sequences (e.g., `["\\n\\n"]`).                                                     |
| `Mirostat`         | Ollama         | engine default      | Enables Mirostat sampling (`0` off, `1/2` modes).                                                 |
| `MirostatTau`      | Ollama         | engine default      | Controls surprise target for Mirostat sampling.                                                   |
| `MirostatEta`      | Ollama         | engine default      | Learning rate for Mirostat adaptation.                                                            |
| `NumPredict`       | Ollama         | engine default      | Ollama-specific max output tokens; synonymous intent with `MaxOutputTokens`.                      |
| `MaxOutputTokens`  | Ollama, OpenAI | engine default      | Upper bound on generated tokens; adapters raise low values to defaults.                           |
| `ForceJson`        | Ollama, OpenAI | engine default      | Forces structured output when enabled.                                                            |
| `SchemaVersion`    | Ollama, OpenAI | derived from schema | Override when coordinating schema migrations.                                                     |
| `CombineOutputs`   | OpenAI         | engine default      | Controls whether multi-output models combine results automatically.                               |
| `Detail`           | OpenAI         | engine default      | Controls OpenAI vision detail level (`low`, `high`, `auto`).                                      |
| `NumCtx`           | Ollama, OpenAI | engine default      | Context window length (tokens).                                                                   |
| `NumThread`        | Ollama         | runtime auto        | Caps CPU threads for local engines.                                                               |
| `NumBatch`         | Ollama         | engine default      | Batch size for prompt processing.                                                                 |
| `NumGpu`           | Ollama         | engine default      | Number of GPUs to distribute work across.                                                         |
| `MainGpu`          | Ollama         | engine default      | Primary GPU index when multiple GPUs are present.                                                 |
| `LowVram`          | Ollama         | engine default      | Enable VRAM-saving mode; may reduce performance.                                                  |
| `VocabOnly`        | Ollama         | engine default      | Load vocabulary only for quick metadata inspection.                                               |
| `UseMmap`          | Ollama         | engine default      | Memory map model weights instead of fully loading them.                                           |
| `UseMlock`         | Ollama         | engine default      | Lock model weights in RAM to reduce paging.                                                       |
| `Numa`             | Ollama         | engine default      | Enable NUMA-aware allocations when available.                                                     |

#### Model Service

Configures the endpoint URL, method, format, and authentication for [Ollama](ollama/README.md), [OpenAI](openai/README.md), and other engines that perform remote HTTP requests:

| Field                              | Default                                  | Notes                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
|:-----------------------------------|:-----------------------------------------|:----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `Uri`                              | required for remote                      | Endpoint base. Empty sends requests to `PHOTOPRISM_VISION_URI` if set, and keeps the model local (ONNX) otherwise. A model without a `Uri` whose `RequestFormat` is not `vision`, `images`, or `url` has no service either way, and its requests fail with a warning; to send such requests to the shared service, set `Uri: ${PHOTOPRISM_VISION_URI}/caption` (or `/labels`, `/nsfw`) and `Key: ${PHOTOPRISM_VISION_KEY}` when both are set as environment variables. Engine aliases fill `${OLLAMA_BASE_URL}/api/generate` (Ollama) or `${OPENAI_BASE_URL}/responses` (OpenAI). |
| `Method`                           | `POST`                                   | Override verb if provider needs it.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| `Key`                              | `""`                                     | Bearer token; prefer env expansion (OpenAI: `OPENAI_API_KEY`, Ollama: `OLLAMA_API_KEY`).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `Username` / `Password`            | `""`                                     | Injected as basic auth when URI lacks userinfo.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `Model`                            | `""`                                     | Endpoint-specific override; wins over model/name.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `Org` / `Project`                  | `""`                                     | OpenAI headers (org/proj IDs).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| `Tier`                             | `""`                                     | OpenAI service tier sent as top-level `service_tier` in the request body (e.g. `flex` for cheaper, slower processing). OpenAI-only; supports `${ENV}` expansion. Omitted when empty (OpenAI default `auto`).                                                                                                                                                                                                                                                                                                                                                                      |
| `Think`                            | `""` (Ollama engine: `"false"`)          | Optional reasoning hint passed as `think` in service requests. The Ollama engine defaults it to `"false"` (reasoning off); re-enable with `"true"`. Supports levels like `low`, `medium`, `high`; string values `true`/`false` are normalized to JSON booleans on output. Omitted when empty.                                                                                                                                                                                                                                                                                     |
| `RequestFormat` / `ResponseFormat` | set by engine alias                      | Explicit values win over alias defaults.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `FileScheme`                       | set by engine alias (`data` or `base64`) | Controls image transport.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |
| `Disabled`                         | `false`                                  | Disable the endpoint without removing the model.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |

> **Authentication:** The `Service` fields (`Uri`, `Key`, `Username`, `Password`, `Model`, `Org`, `Project`, `Tier`, `Think`) support `${ENV_VAR}` expansion; the top-level `Model` and `Name` do not. `Service.Model` expands only variables whose names end in `_MODEL`, and `Service.Uri` only those ending in `_URL`, `_URI`, or `_HOST`, e.g. `${OLLAMA_BASE_URL}/api/generate`. Any other variable in these two fields is not expanded and a warning reports it, naming the variable if it is set, never its value, and again on the first labels, NSFW, or caption run of each model that uses it: the model ID then resolves as if the variable were unset, and the URI is treated as one that does not resolve. The value of an expanded `Service.Uri` variable that ends the path part, i.e. follows the `//` of the URI and is followed by `/`, `?`, `#`, or nothing, has its fragment dropped and its query moved to the end of the URI, after a query the URI has itself; other values are expanded as written. Names are case-sensitive, and shell default values such as `${OLLAMA_BASE_URL:-http://ollama:11434}` are not supported. `Service.Key` sets `Authorization: Bearer <token>`; `Username`/`Password` injects HTTP basic authentication into the service URI when it is not already present. When `Service.Key` is empty, PhotoPrism defaults to `OPENAI_API_KEY` (OpenAI engine) or `OLLAMA_API_KEY` (Ollama engine), also honoring their `_FILE` counterparts. Requests to the OpenAI API (`api.openai.com`) or Ollama Cloud (`ollama.com`) are not sent without a key: they fail with `<service> service request failed (missing api key)`, and a warning naming the model is written to the system log once. The shared `PHOTOPRISM_VISION_KEY` is only sent when a model's requests go to `PHOTOPRISM_VISION_URI`, i.e. its `Service` is disabled or its `Uri` is blank; a model with a blank `Uri` and an enabled `Service` sends its own `Key` there instead if it has one. A model with its own endpoint sends its own `Key` or none, so set `Key: ${PHOTOPRISM_VISION_KEY}` to reuse the shared key when it is supplied through that variable. Only an instance with `PHOTOPRISM_VISION_API` enabled accepts the key, and it compares it as written, while outgoing requests send it with environment variables expanded. A warning is logged at startup if the key as used contains characters other than ASCII letters and digits, single spaces, and `"-+/=#$@:;_.`, which are removed from access tokens, or is longer than 4096 bytes, and if it contains `$` while the Vision API is enabled. While the Vision API is disabled, the key is refused with 401 like any other token. Remove `PHOTOPRISM_VISION_URI` from the instances that call a service before disabling its Vision API, since requests that keep failing authentication can be rate-limited there, which can also block sign-ins from the same address. A wrong key in access-token or app-password format, such as 48 hexadecimal characters, counts against the authentication rate limit like an invalid access token, and requests from an address that is over that limit are refused. A wrong key in another format is not counted, so such a key must be long and random, for example at least 32 random letters and digits. A `Uri` that expands to an empty string, for example because the variable it names is not set, leaves the model without a service: its requests are not sent to `PHOTOPRISM_VISION_URI`, a warning is logged once, and once more on the first labels, NSFW, or caption run of the model, and labels, NSFW, and caption requests for that model fail with `service uri of <type> model <name> does not resolve`, while face embeddings are computed locally. These warnings, the warnings about refused variables, and NSFW model initialization warnings are written to the system log. Service redirects are not followed, so configure the final URL. Key and schema file paths must reference readable regular files (directories are ignored/rejected).

> **Errors:** A failed request returns an error that names the service format and HTTP status, e.g. `openai service request failed (status 400)`, `(status 307, redirect not followed)` for a redirect, whose target is written to the system log without userinfo and with its query masked, `(invalid service uri)` for a URI that is not a valid request URL, or `(timeout)` / `(connection error)` if no response was received, and a response that cannot be parsed returns `<format> service returned an invalid response (status 200)`. The response text or error cause is written to the system log on the console only, clipped to 4 KiB before quoting. A failed Ollama or OpenAI request returns the same error, with a warning from status 400 that is logged once per engine, model, and status until a request succeeds, and repeats go to the debug level. Invalid labels from an Ollama model are likewise logged once per model until its labels parse again. These warnings name the model and its engine, e.g. `ollama` for an Ollama model that uses `RequestFormat: openai`, and for status 404 with the OpenAI request format, suggest checking the model name and service URI. When the Vision API serves a request that fails, the log view shows only `vision: <request> request failed (details in system log)`; the error text goes to the system log with URI userinfo and queries redacted on a best-effort basis.

> **Retries:** The shared service client retries transient `HTTP 429` responses (rate limiting, `flex`-tier capacity pressure) with bounded exponential backoff — `ServiceMaxRetries` attempts, `ServiceRetryDelay` base delay, capped at `ServiceRetryMaxDelay` — honoring a `Retry-After` header when present (also capped at `ServiceRetryMaxDelay`, so a provider asking for a longer pause is retried sooner and may fail through to the next worker pass) and keeping the total within `ServiceTimeout`. Other error statuses stay terminal, so the item is only reattempted on the next worker pass.

### Field Behavior & Precedence

- Model identifier resolution order: `Service.Model` → `Model` → `Name`. `Model.GetModel()` returns `(id, name, version)`: Ollama receives `name:version`, OpenAI-compatible services receive the identifier verbatim (colons included), and other engines receive `name` plus a separate `Version`. Without an `Engine`, `RequestFormat: openai` or `ollama` selects the matching behavior.
- Env expansion runs for all `Service` credentials and for `Service.Model` (variables ending in `_MODEL` only), but not for the top-level `Model` or `Name` fields; empty or disabled models return empty identifiers.
- `Org`, `Project`, and `Tier` apply to the OpenAI engine, including models without an `Engine` that set `RequestFormat: openai`.
- Model names are limited to 64 ASCII characters, and OpenAI identifiers as a whole. A longer one is shortened, and a warning is written to the system log once per shortened name. The tag of an Ollama model, e.g. `:latest` or one written in the name, is kept and limited on its own.
- Options merging: engine defaults fill missing fields; explicit values always win. Temperature is capped at `MaxTemperature`.
- Authentication: `Service.Key` sets `Authorization: Bearer <token>`; `Username`/`Password` inject HTTP basic auth into the service URI when not already present. `Username`, `Password`, and `Key` are never serialized to JSON, and `photoprism vision ls` prints the endpoint with the password redacted, so a shared terminal transcript or report does not carry it.
- Reasoning control: `Service.Think` maps to `ApiRequest.Think` and is serialized only when non-empty (`omitempty`). The Ollama engine defaults it to `"false"` via its engine alias (applied when `Service.Think` is empty), so reasoning is off out of the box; other engines leave it empty. During JSON encoding, `"true"` / `"false"` are converted to boolean `true` / `false`; other non-empty values are sent as strings.
- Label name normalization: `Normalize` resolves as explicit value → `phrase` when `Model.IsCloud()` → `EngineInfo.DefaultNormalize` → `single-word`, at read time rather than at load, so a changed engine default reaches configurations that never set the field. It is applied to the response and never sent to the service. An unrecognized value is reported once when `vision.yml` is loaded and then treated as unset.

### Minimal Examples

#### Built-in Local Defaults

```yaml
Models:
  - Type: labels
    Default: true
    Run: auto

  - Type: nsfw
    Default: true
    Run: auto

  - Type: face
    Default: true
```

#### Ollama Labels

```yaml
Models:
  - Type: labels
    Model: gemma4:latest
    Engine: ollama
    Run: newly-indexed
    Service:
      Uri: ${OLLAMA_BASE_URL}/api/generate
```

To keep compound names such as `ferris wheel` instead of collapsing them, relax the system prompt and switch the normalization together — one without the other has no effect:

```yaml
Models:
  - Type: labels
    Model: gemma4:latest
    Engine: ollama
    Run: newly-indexed
    Normalize: phrase
    System: |
      You are a PhotoPrism vision model. Output concise JSON that matches the schema.
    Service:
      Uri: ${OLLAMA_BASE_URL}/api/generate
```

More Ollama guidance: [`internal/ai/vision/ollama/README.md`](ollama/README.md).

#### OpenAI Captions

```yaml
Models:
  - Type: caption
    Model: gpt-6-luna
    Engine: openai
    Run: newly-indexed
    Service:
      Uri: https://api.openai.com/v1/responses
      Org: ${OPENAI_ORG}
      Project: ${OPENAI_PROJECT}
      Key: ${OPENAI_API_KEY}
```

More OpenAI guidance: [`internal/ai/vision/openai/README.md`](openai/README.md).

#### Custom ONNX Labels

```yaml
Models:
  - Type: labels
    Name: custom_21k
    Engine: onnx
    Path: custom_21k
    LabelFile: labels-imagenet21k.txt
    ONNX:
      File: custom_21k.onnx
      Output:
        Logits: true
```

### Custom ONNX Label Models — What’s Supported

- Scope: Fixed-taxonomy local classification (`labels`). Use Ollama or OpenAI for captions and open-vocabulary labels.
- Location & paths: Models are loaded from the models path, `PHOTOPRISM_MODELS_PATH`, which defaults to `assets/models` (`/opt/photoprism/assets/models` in the Docker images). If `Path` is empty, the model is loaded from `<models path>/<name>` (lowercased, underscores). If `Path` is set, it is resolved relative to the models path; absolute paths are not supported.
- Expected files: One `.onnx` graph and the exact label file declared by `LabelFile`. The output width must equal the number of labels.
- Preprocessing: Declare geometry, layout, color order, mean/std, resize/crop convention, and interpolation in `ONNX.Input` or embedded `photoprism.*` metadata. Mean and standard-deviation arrays follow tensor channel order after `ColorOrder` is applied. `Resolution` remains an explicit override for graphs with dynamic spatial axes.
- Output: One tensor is required. Declare `ONNX.Output.Logits`; omitted output semantics default to raw logits with a warning.
- Sources: Labels produced by local ONNX models are recorded with source `image`; overriding the source isn’t supported yet.
- Config file: `vision.yml` is the conventional name; the loader also accepts `.yaml`.

### Labels Model Selection

`PHOTOPRISM_LABELS_MODEL` accepts `auto` and `none`; model names belong in `vision.yml`. A registered `Type: labels` entry loads pinned artifact metadata, while custom and remote entries retain their configuration. `Default: true` or an absent entry chooses the first installed classifier. Explicit user disablement is preserved. The deprecated `PHOTOPRISM_DISABLE_CLASSIFICATION` applies unless `PHOTOPRISM_LABELS_MODEL` is set to `auto` or `none`; an unsupported value does not override it. `photoprism config` and `photoprism vision status` list it only while it is set, marked as ignored when `PHOTOPRISM_LABELS_MODEL` overrides it. Alternative label models run after indexing unless `Run: on-index` is configured.

Missing artifacts and initialization failures do not change saved disablement. Initialization failures are cached until restart; startup warnings name the download command for missing registered artifacts.

### CLI Quick Reference

- List models: `photoprism vision ls` (shows resolved IDs, engines, the ONNX execution provider of local models, options, run mode, effective enabled status, artifact installation status). Text and Markdown output has two tables: `VISION MODELS` lists the configured models except local face entries, and `FACE DETECTION & RECOGNITION` lists the detector `PHOTOPRISM_FACE_DETECTOR` selects and the embedding model `PHOTOPRISM_FACE_MODEL` selects, with their role, the `PHOTOPRISM_FACE_RUN` schedule, and the option that selects them. A face entry with a service endpoint stays in the first table, and the recognition row then names the `face-model` its vectors are recorded under. `--csv`, `--tsv`, and `--json` return one flat list with an `Option` column (`vision-yaml`, `face-detector`, or `face-model`).
- Download models: `photoprism vision pull` fetches every model configured in `vision.yml`. Ollama models are pulled through `POST /api/pull` at the service base URL from `Service.Uri`, `OLLAMA_BASE_URL`, or `--ollama-uri`. ONNX artifacts download from `--onnx-repo` (default `https://dl.photoprism.app/onnx/models/`) and are verified against `ONNX.SHA256`. TensorFlow entries use `TensorFlow.Url` when set, otherwise `--tf-repo` (default `https://dl.photoprism.app/tensorflow/models/`) with `<Name>.tar.gz`, while the built-in FaceNet entry downloads the registry archive; archives are extracted to `<models path>/<Name>/` and recorded with a `version.txt` completion marker. `TensorFlow.SHA256` can hold the archive checksum. Entries with a completion marker, a matching ONNX checksum, or an up-to-date artifact are skipped unless `--force` is passed. `--models` selects entries by name, ID, or type, `--dry-run` prints the plan without network or filesystem changes, `--json` prints one result per model with `model`, `type`, `provider`, `action`, `status`, `message`, and `error`, and `--checksum` overrides the checksum for a single local model. `--parallel`, `--timeout`, and `--retries` bound concurrent pulls, the per-model timeout, and retries of transient failures; remote service and cloud models are skipped with the reason shown. The command exits non-zero when any requested model fails.
- Check status: `photoprism vision status` (`config` is an alias) states which model generates labels, NSFW flags, and captions, when it runs, and whether uploads are screened, followed by the related options and the NSFW thresholds in effect. `photoprism config` lists the `labels-model` and `nsfw-model` options as set, without the models they select.
- Run a model: `photoprism vision run -m labels --count 5` (`--force` replaces existing data where the model supports it and the source priority is equal or higher). A requested model that cannot run is skipped with the reason, for example `detect-nsfw is off` for `-m nsfw`.
- Remove generated data: `photoprism vision reset -m labels -s image --yes`. Both commands process all pictures matching the filter unless `--count` limits them. The matches are collected page by page before any picture is changed, so pictures that stop matching the filter as they are processed, as with `caption:false` or `label:` filters, do not shift later pages.
- Validate config: `photoprism vision ls --json` to confirm env-expanded values without triggering calls.

### When to Choose Each Engine

- **ONNX Runtime**: fast, offline fixed-taxonomy labels and face models with one shared native runtime.
- **TensorFlow**: transitional local FaceNet support until its ONNX migration lands.
- **Ollama**: private, GPU/CPU-hosted multimodal LLMs; best for richer captions/labels without cloud traffic.
- **OpenAI**: highest quality reasoning and multimodal support; requires API key and network access.

### NSFW Detection

NSFW is wired through the same model registry as labels, captions, and faces. `PHOTOPRISM_NSFW_MODEL` chooses `auto`, `none`, or `labels`. In `auto` mode, a `Type: nsfw` entry in `vision.yml` selects a registered detector, custom ONNX graph, or remote endpoint; `Default: true` or an absent entry selects the first installed registered detector. Use `Run: auto` for a local NSFW detector: it then runs inline during indexing and in manual runs, but not in scheduled vision runs, so run `photoprism vision run -m nsfw` once after enabling detection for an existing library, changing the detector, or fixing a broken configuration. Such a run checks every picture that is neither private nor archived and marks those it flags as private again, including pictures that were made public by hand (see [`internal/ai/nsfw/README.md`](../nsfw/README.md#model-selection) for the options). A detector with a service - a custom NSFW model with its own `Uri`, or with `PHOTOPRISM_VISION_URI` set any model without its own `Uri` other than the default - runs with `auto` only in scheduled and manual runs, never during or after indexing; scheduled runs require `PHOTOPRISM_VISION_SCHEDULE` and follow `PHOTOPRISM_VISION_FILTER`, so set `Run: on-index` for it to check new pictures inline. With `PHOTOPRISM_VISION_URI` set, the default detector is sent to that service, which must provide NSFW detection, and then runs during indexing and in scheduled runs. A `Default: true` entry is replaced with the registered detector. An explicit `Run` value takes precedence.

There is also a fast-path: when `Type: labels` is served by an LLM, PhotoPrism can ask the labels call to include `nsfw` + `nsfw_confidence` in the same response. This is gated by the package-level global `DetectNSFWLabels`, set from `config.go` when `PHOTOPRISM_DETECT_NSFW=true` and `PHOTOPRISM_NSFW_MODEL=labels`. It disables dedicated detection and upload screening; startup system warnings explain unscreened uploads when `PHOTOPRISM_UPLOAD_NSFW=false` and unavailable detection when the labels model cannot produce NSFW fields.

The indexer, metadata worker, and vision worker apply label-derived NSFW flags only in `labels` mode with `PHOTOPRISM_DETECT_NSFW=true`. Other modes ignore NSFW fields even when a custom prompt requests them. Dedicated detection runs only in `auto` mode with `PHOTOPRISM_DETECT_NSFW=true`, during indexing as well as in scheduled and manual vision runs.

`DetectNSFW` returns one `nsfw.Result` per image, and a result that no detector decided is `unavailable` rather than safe — including when the batch never ran, when a remote service returns fewer results than images, and when a single local file could not be read. Callers must act on `Status`, never on the class scores alone. `Thresholds.NSFWUpload` and `Thresholds.NSFWIndex` independently control the dedicated detector for uploads and indexing; when omitted, `0`, or `-1`, they select the detector's calibrated threshold. `Thresholds.NSFW` applies only to labels models in the Ollama/OpenAI fast path and never to the dedicated detector; it defaults to `75` when omitted or not positive. Explicit thresholds range from `1` through `100`, and larger values are treated as `100`. Remote detector results without local calibration use the package fallback of `75`. A custom dedicated detector without `DefaultThreshold` uses the package fallback of `0.98`. See [`internal/ai/nsfw/README.md`](../nsfw/README.md) for the result contract, the full call graph, and the user-facing matrix at [docs.photoprism.app/user-guide/ai/nsfw/](https://docs.photoprism.app/user-guide/ai/nsfw/).

### Model Unload on Idle

PhotoPrism keeps local ONNX and TensorFlow models resident for the lifetime of the process, and a config reload keeps an unchanged model loaded unless `vision.yml` lists the models, to avoid repeated load costs. Closing a model is final, so a future “model unload on idle” mode would release the idle model and load a new instance on the next request. The trade-off is higher latency and CPU overhead on that request, so it is not enabled today.

### Troubleshooting

- If face model initialization fails with `Read less bytes than requested` (often followed by `invalid face model configuration` in `GenerateFaceEmbeddings` tests), reinstall the local FaceNet assets:
  - `rm -f /tmp/photoprism/facenet.zip`
  - `rm -rf assets/models/facenet`
  - `make dep-models` (or `scripts/dist/download-models.sh facenet`)
  - Re-run: `go test ./internal/ai/face -run TestNet -count=1` and `go test ./internal/ai/vision -run TestGenerateFaceEmbeddings -count=1`

### Related Docs

- Ollama specifics: [`internal/ai/vision/ollama/README.md`](ollama/README.md)
- OpenAI specifics: [`internal/ai/vision/openai/README.md`](openai/README.md)
- REST API reference: https://docs.photoprism.dev/
- Developer guide (Vision): https://docs.photoprism.app/developer-guide/api/
