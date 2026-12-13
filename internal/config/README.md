## PhotoPrism — Config Package

**Last Updated:** December 12, 2026

### Overview

PhotoPrism’s [runtime configuration](https://docs.photoprism.app/developer-guide/configuration/) is managed by this package. Fields are defined in [`options.go`](options.go) and then initialized with values from command-line flags, [environment variables](https://docs.photoprism.app/getting-started/config-options/), and [optional YAML files](https://docs.photoprism.app/getting-started/config-files/) (`storage/config/*.yml`).

Client config values are derived from the runtime configuration and exposed to the frontend via `GET /api/v1/config`. This includes a `storageNamespace` value (SHA-256 hash of `SiteUrl`) used by the browser to scope namespaced browser-storage keys on shared domains.

### Standard Files & Directories

Shared storage/configuration names are defined in `pkg/fs/const.go`, including the storage
serial, signing-key file, key directory, cluster credential files, storage markers, and
the `options`, `defaults`, `settings`, and `hub` configuration basenames. `fs.ConfigFilePath`
retains `.yml`/`.yaml` selection for these basenames.
Configuration helpers retain ownership of path resolution, generation, permissions, and
persistence. Transfer reservations are a separate policy in `pkg/fs/reserved.go`; they do
not prevent trusted internal configuration helpers from managing their own files.

### Storage Namespace & Legacy Session Compatibility

- `storageNamespace` is deterministic per `SiteUrl` (`SHA-256(SiteUrl)`) and is used by the frontend storage wrappers to isolate data on shared domains.
- The preferred frontend/browser contract uses namespaced keys in the format `pp:<storageNamespace>:<key>`, with `pp:root:` as the fallback prefix when no namespace is available.
- Frontend reads namespaced keys first and then falls back to selected legacy global keys; when a legacy value is found, it is migrated to the active namespace on read.
- New mobile or web-view integrations should write the namespaced `session` preference flag plus both namespaced `session.token` and `session.id` keys when pre-populating authentication data.
- Writing only a token is not enough to restore an authenticated user session in current frontend logic, because session restore requires both token and session id.
- A namespaced `localStorage["pp:<storageNamespace>:session"]` value of `"true"` selects namespaced `sessionStorage` for the active session. Any other value uses namespaced `localStorage`.
- The OIDC callback bridge still honors the legacy unnamespaced `localStorage["session"] === "true"` preference during migration, but new integrations should not depend on that fallback.
- Older compatibility keys (`authToken` / `sessionId`) are only auto-migrated when both are present.

### Sources & Precedence

PhotoPrism loads configuration in the following order:

1. **Built-in defaults** defined in this package.
2. **`defaults.yml`** — optional configuration defaults. PhotoPrism first checks `/etc/photoprism/defaults.yml` (or `.yaml`). If that file is missing or empty, it automatically falls back to `storage/config/defaults.yml` (respecting `.yml` / `.yaml` as well) under `PHOTOPRISM_CONFIG_PATH`. See [`defaults.yml`](https://docs.photoprism.app/getting-started/config-files/defaults/) if you package PhotoPrism for other environments and need to override the compiled defaults.
3. **Environment variables** prefixed with `PHOTOPRISM_…` and specified in [`flags.go`](flags.go) along with the CLI flags. This is the primary override mechanism in container environments.
4. **`options.yml`** — user-level configuration stored under `storage/config/options.yml` (or another directory controlled by `PHOTOPRISM_CONFIG_PATH`). Values here override both defaults and environment variables, see [`options.yml`](https://docs.photoprism.app/getting-started/config-files/).
5. **CLI flags** (for example `photoprism --cache-path=/tmp/cache`). Flags always win when a conflict exists.

The `PHOTOPRISM_CONFIG_PATH` variable controls where PhotoPrism looks for YAML files (defaults to `storage/config`).

> Any change to configuration (flags, env vars, YAML files) requires a restart. The Go process reads options during startup and does not watch for changes.

### Startup Memory Limits

At package initialization, `env.DetectMemory()` (`pkg/env`) detects the memory available to PhotoPrism: the host's total memory, or a lower container memory limit read from cgroup v2 (`memory.max`) or cgroup v1 (`memory.limit_in_bytes`) on Linux, including limits set on parent groups that are visible to the process. A limit of `max`, a missing or unreadable file, and any other platform leave the host value in place, so a read error never reports less memory than the host has. The detected value and its source (`host`, `cgroup v2`, or `cgroup v1`) are stored in `TotalMem` and `TotalMemSource`, and the startup debug log reports them with the number of usable CPUs.

The detected value is an upper bound rather than a guarantee: limits set above the root of a private cgroup namespace, such as Kubernetes pod-level limits or nested containers, are not visible, and `memory.high` and swap limits are not read. Free memory under a limit counts inactive page cache (`inactive_file` in `memory.stat`) as free, as `docker stats` and the kubelet do, but never exceeds the host free memory, which excludes page cache.

The detected memory decides all memory-based defaults:

- Less than 128 MB stops the startup, even in unsafe mode.
- Less than `MinMem` (1 GB) enables low-memory limits that disable face detection and recognition, TensorFlow models, and RAW indexing and conversion. `PHOTOPRISM_UNSAFE=true` or `--unsafe` bypasses them; `--unsafe=false` takes precedence over the environment variable. This early check runs before YAML configuration is loaded.
- Less than `RecommendedMem` (3 GB) limits indexing to one worker.
- Half of it (`DecodeMemoryPercent`) is the most memory a single image decode may be estimated to need (`DecodeLimitBytes`, assigned to `fs.MaxDecodeBytes` by `Config.Propagate`), or 4 GiB when nothing is detected. A larger decode is refused before any pixel data is read, and decodes estimated above 32 MiB share that budget. It is not an option, and `resolution-limit: -1` does not disable it.
- Less than 1 GiB of free memory, which a container limit lowers to the headroom left below it, limits libvips to one worker (`thumb.Init`); the libvips operation cache is disabled.
- A container limit also sets Go's soft memory limit to `env.GoMemoryLimitPercent` (90%) of it (`env.SetGoMemoryLimit`, stored in `GoMemLimit` and logged at info level once at startup unless `PHOTOPRISM_PROD` is set, while the detected resources are logged at debug level), so the garbage collector works harder near the limit. It is left unchanged when `GOMEMLIMIT` is set to a non-empty value, including `off`, when the program has already set a limit, and when the memory was read from the host. The limit covers memory the Go runtime manages, not memory allocated by libvips, ONNX Runtime, TensorFlow or subprocesses, which still count toward the container limit. Each process sets it once at startup; `GOMEMLIMIT=off` disables it if the detected limit reads low.

CPU-based defaults, such as the indexing workers, the database connection pool, and the ONNX thread counts, use `env.CPUs()`, which is `runtime.GOMAXPROCS(0)` capped at `runtime.NumCPU()` and follows a container CPU quota on Linux. Neither the CPU count nor the detected memory is a config option. A `GOMAXPROCS` environment variable lowers `env.CPUs()` like a CPU quota; `GOMEMLIMIT` replaces only Go's soft memory limit and does not change the detected memory or the defaults derived from it.

### HTTP Hardening Defaults

- `PHOTOPRISM_HTTP_HEADER_TIMEOUT` / `--http-header-timeout` configures `http.Server.ReadHeaderTimeout` and defaults to `15s`.
- `PHOTOPRISM_HTTP_HEADER_BYTES` / `--http-header-bytes` configures `http.Server.MaxHeaderBytes` and defaults to `1048576` (1 MiB).
- `PHOTOPRISM_HTTP_IDLE_TIMEOUT` / `--http-idle-timeout` configures `http.Server.IdleTimeout` and defaults to `180s`.
- `ReadTimeout` and `WriteTimeout` remain disabled globally so large uploads/downloads are not interrupted by a one-size-fits-all timeout.

### Inspect Before Editing

Before changing environment variables or YAML files, run `photoprism config | grep -i <flag>` to confirm the current value of a flag, such as `site-url`, or `site` to show all related values:

```bash
photoprism config | grep -i site
```

Example output:

| Name        | Value                     |
|:------------|:--------------------------|
| site-url    | https://app.localssl.dev/ |
| site-https  | true                      |
| site-domain | app.localssl.dev          |
| site-author | @photoprism_app           |
| site-title  | PhotoPrism                |

### Test Database Setup

Tests that install connection-local GORM callbacks can create a `NewIsolatedTestConfig` and call
`OpenTestDb` before `Init` or `RegisterDb`. This opens the connection without replacing the global
entity database provider or loading fixtures, so callbacks can be configured before background
writers use it. Normal initialization reuses the prepared connection. If setup is abandoned before
registration, close the returned handle directly and discard the config rather than clearing
another config's provider or reusing the closed connection.

### CLI Reference

- `photoprism help` (or `photoprism --help`) lists all subcommands and global flags.
- `photoprism show config` (alias `photoprism config`) renders every active option along with its current value. Pass `--json`, `--md`, `--tsv`, or `--csv` to change the output format. Portal-only rows (`portal-proxy`, `portal-proxy-uri`, `portal-config-path`, `portal-theme-path`) are included only when `node-role` is set to `portal`.
- `photoprism show config-options` prints the description and default value for each option. Use this when updating [`flags.go`](flags.go).
- `photoprism show config-yaml` displays the configuration keys and their expected types in the [same structure that the YAML files use](https://docs.photoprism.app/getting-started/config-files/). It is a read-only helper meant to guide you when editing files under `storage/config`.
- Additional `show` subcommands document search filters, metadata tags, and supported thumbnail sizes; see [`internal/commands/show.go`](../commands/show.go) for the complete list.
- Pro/Portal builds additionally expose `PHOTOPRISM_THEME_URL` / `--theme-url` (hidden in CE/Plus), which can bootstrap `config/theme/` from a secure ZIP download when no theme files are present yet. HTTP Basic credentials in the URL are supported for protected artifact endpoints and are redacted in config reports.
