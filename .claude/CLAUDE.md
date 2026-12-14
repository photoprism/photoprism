# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository. Detailed rules are in `.claude/rules/*.md` files organized by topic.

## Build Commands

Run `make help` for an overview of the most common targets, and `make list` to list all of them. Key commands:

**Backend (Go):**
- `make build-go` — build the `photoprism` binary (develop mode)
- `make build-all` — build backend + frontend
- `go build ./...` — compile all Go packages

**Frontend (Vue 3):**
- `make build-js` — production build of the frontend
- `make watch-js` — watch mode for frontend development (Ctrl+C to stop)

**Dependencies:**
- `make dep` — install all dependencies (TensorFlow models, ONNX models, JS packages)
- `make dep-go` — download the Go modules and build all packages. Run it after every pull or upgrade that changes `go.mod` or `go.sum`: gopls loads packages without network access and keeps failing until the modules are in the cache, and GoLand needs them too
- `make dep-js` — install JS dependencies only (`npm ci`). The `photoprism/develop` image and the repo `Makefile` both set `NPM_CONFIG_IGNORE_SCRIPTS=true`, so install scripts are skipped automatically; when running npm directly in an env without that default, pass `--ignore-scripts`. Rebuild native addons with `npm rebuild --ignore-scripts=false <pkg>` — a bare `npm rebuild` no-ops wherever the env default is active.

**Docker dev environment:**
- `make docker-build` — build local Docker image
- `docker compose up` — start dev environment (app at http://localhost:2342/)
- `make terminal` — open shell in dev container

## Testing

**Run all tests:**
- `make test` — runs the JS and Go tests on SQLite and the shell script tests (`make test-sh`); it does not cover MariaDB. Its Go half sweeps `./pkg/... ./internal/... ./.../internal/...`, so the editions' `internal/` packages **are** included; what it leaves out is MariaDB and each edition's own `make -C <edition> test` extras
- `make test-go` — the Go tests on SQLite (~3-15 min), without the opt-in `integration` build tag
- `make test-integration` — the same run plus the `integration` matrices (Insta360 stacking, import and reconciliation); run it when changing those areas
- `make test-mariadb` — the same Go suite against MariaDB (~5-20 min)
- `make test-postgres` — the same Go suite against the optional PostgreSQL service (experimental)
- `make test-js` — frontend unit tests (Vitest)
- `make test-short` — short Go tests in parallel (~3-5 min); skips heavy tests that `make test-go` covers, such as indexer, importer and worker runs, database transfers and resets, and schema migrations on a database server. Its `-timeout 10m` applies per package, and under full-suite load `internal/api` (~4.5 min) comes closest to it

Go runs packages concurrently, so wall-clock time depends on the core count, on how warm the build cache is, and on what else is using the host. Treat the ranges as orders of magnitude.

**Run targeted Go tests:**
```bash
go test ./internal/api -run 'TestFunctionName' -count=1
go test ./internal/photoprism -run 'TestMediaFile_' -count=1
go test ./internal/entity/... -count=1 -tags="slow,develop"
```

**Run targeted JS tests:**
- `make vitest-watch` — Vitest in watch mode
- `make vitest-coverage` — Vitest with coverage report

**Run the Go tests against MariaDB:**
- `make test-mariadb` runs the suite against MariaDB instead of SQLite. Each package gets its own database (`testdb_<pkg>_<hash>`), and the target resets them via `reset-mariadb-testdb` before it starts.
- The editions are not covered by the root target and each need their own run: `make -C plus test-mariadb`, `make -C pro test-mariadb`, `make -C portal test-mariadb`.
- For a targeted run, export the same `PHOTOPRISM_TEST_DRIVER` and `PHOTOPRISM_TEST_DSN` that `run-test-mariadb` sets in the `Makefile`, then call `go test` on the packages you want.
- PostgreSQL (experimental) works the same way: `make test-postgres` and `make -C <edition> test-postgres` run against the optional `postgres` compose service, and `make reset-postgres-testdb` drops their databases.

**Reset test databases:**
- `make reset-testdb` — the one to reach for: deletes the SQLite test database files, including the `-journal`, `-wal` and `-shm` sidecars, and drops the MariaDB databases the Go tests use.
- `make reset-mariadb-testdb` — drops the MariaDB test databases only. `make test-mariadb` runs it automatically; call it by hand after a targeted or interrupted MariaDB run.
- `make reset-sqlite` — removes the SQLite test files only.

**Subset targets:** `make test-pkg`, `make test-api`, `make test-entity`, `make test-commands`, `make test-photoprism`, `make test-ai`

## Formatting & Linting

Available targets: `make fmt` (everything), `make fmt-go`, `make fmt-js`, `make fmt-swag` / `make swag` (Swagger), `make lint-go`, `make lint-js`, `make lint-sh`. Detailed conventions live in `.claude/rules/go-code-style.md` and `.claude/rules/frontend-rules.md`.

When creating or editing shell scripts, run `shellcheck <file>` and resolve warnings. `make lint-sh` runs it over every script under `scripts/dist/`, which ship in the container images, and `scripts/test/`, so those are gated rather than left to the habit. When editing Markdown files that contain tables, format them with `npx --yes markdown-table-formatter <filename>`.

The curated `make help` overviews are maintained by hand in a `HELP_TEXT` block per Makefile. After renaming or removing a target, run `make check-make-help` (also part of `make lint`) to confirm that no overview still advertises it.

## Continuous Integration

**GitHub Actions is not enabled for this repository.** The workflow files under `.github/workflows/` do not execute, so pushes and pull requests produce no check runs. Treat them as dormant configuration: do not diagnose the absence of runs as a broken workflow, do not propose enabling Actions, and do not add workflows or bot configuration that assumes they will run. Ask a maintainer before changing anything under `.github/workflows/`.

The `make` targets above are the authoritative build, format, and test gate — run them locally and report the output rather than relying on a hosted runner.

## Schema Migrations

If a change touches database schema, check migrations:
```bash
go run cmd/photoprism/photoprism.go migrations ls
go run cmd/photoprism/photoprism.go migrations run
# or via Makefile:
make migrate
```

Migration files live in `internal/entity/migrate/`.

## Architecture Overview

PhotoPrism is a self-hosted photo management app. The backend is Go, the frontend is Vue 3 + Vuetify 4, and the database is MariaDB or SQLite (via GORM), with experimental PostgreSQL support.

### Backend (`internal/`, `pkg/`, `cmd/`)

| Package                 | Purpose                                                                                                                                                                                             |
|-------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `internal/photoprism`   | **Core application logic**: indexing originals, metadata extraction, thumbnail generation, import/stacking, converter orchestration (FFmpeg/ImageMagick/ExifTool). Entry point for workers and CLI. |
| `internal/entity`       | **Database models** (GORM): Photo, File, Album, Label, Face, User, Session, etc. Contains fixtures for tests and migration helpers.                                                                 |
| `internal/entity/query` | Database query helpers used by the API and core packages.                                                                                                                                           |
| `internal/api`          | **REST API handlers** (Gin): thin handlers that validate input, enforce ACL/auth, delegate to services. Annotated with Swagger comments.                                                            |
| `internal/server`       | HTTP server setup, routing (Gin engine), WebDAV, static assets, middleware wiring. Routes are registered in `routes.go`.                                                                            |
| `internal/config`       | Application configuration: CLI flags, env vars, client config sent to the frontend.                                                                                                                 |
| `internal/workers`      | Background workers: indexing scheduler, metadata sync, sharing, backup, vision jobs.                                                                                                                |
| `internal/commands`     | CLI command implementations (`github.com/urfave/cli/v2`).                                                                                                                                           |
| `internal/auth`         | Authentication: ACL (`auth/acl`), JWT (`auth/jwt`), OIDC (`auth/oidc`), session management.                                                                                                         |
| `internal/form`         | Request form/binding structs for the API layer.                                                                                                                                                     |
| `internal/meta`         | Metadata extraction from EXIF, XMP, JSON sidecars.                                                                                                                                                  |
| `internal/ffmpeg`       | FFmpeg/transcoding helpers.                                                                                                                                                                         |
| `internal/thumb`        | Thumbnail generation helpers.                                                                                                                                                                       |
| `internal/ai`           | AI/vision model integration (TensorFlow, ONNX).                                                                                                                                                     |
| `internal/service`      | Services: maps geocoding, hub (membership), cluster, WebDAV client, CIDR helpers.                                                                                                                   |
| `internal/event`        | Event bus for structured logging and audit events.                                                                                                                                                  |
| `pkg/`                  | Standalone, reusable packages: `fs`, `geo`, `media`, `txt`, `clean`, `rnd`, `i18n`, `http`, `time`, etc. No dependency on `internal/`.                                                              |

**Request flow:** HTTP request → Gin middleware (auth, rate limiting) → `internal/api` handler → `internal/photoprism` or `internal/entity` → response.

**Audit logging convention** (`event.AuditInfo/Warn/Err`): slices must follow the pattern **Who → What → Outcome**:
- Who: `ClientIP(c)` + actor context (`"session %s"`, `"user %s"`)
- What: resource constant + action segments
- Outcome: single token like `status.Succeeded`, `status.Failed`, `status.Denied`, `status.Error(err)`

### Frontend (`frontend/`)

Vue 3 app using the Options API and Vuetify 4.

| Directory                 | Purpose                                                                                         |
|---------------------------|-------------------------------------------------------------------------------------------------|
| `frontend/src/model/`     | Client-side models mirroring API responses (Photo, Album, File, User, etc.)                     |
| `frontend/src/app/`       | App bootstrap, routing (`routes.js`), and the `$session` reactive singleton                     |
| `frontend/src/page/`      | Page-level components                                                                           |
| `frontend/src/component/` | Reusable UI components                                                                          |
| `frontend/src/common/`    | Shared utilities, the API client (`$api`), and reactive singletons (`$config`, `$view`, `$log`) |
| `frontend/src/locales/`   | i18n translation files                                                                          |
| `frontend/tests/`         | Vitest unit tests + TestCafe acceptance tests                                                   |

State management uses reactive singleton modules in `src/common/` and `src/app/`, not Vuex or Pinia. Frontend code-style, formatting, testing, translation, and Playwright rules live in `.claude/rules/frontend-rules.md`.

### API Conventions

- REST API v1 base path: `/api/v1/` (configured via `conf.BaseUri()`)
- Authentication: Bearer token (`Authorization` header) or `X-Auth-Token` header
- Pagination: `count`, `offset`, `limit` parameters (new list endpoints: default 100, max 1000; most existing searches accept up to 100000)
- After adding/changing API handlers, regenerate Swagger docs: `make fmt-go swag-fmt swag`
- New routes must be registered in `internal/server/routes.go`

### Config & Flags

Verify config option names before using them:
```bash
./photoprism --help
./photoprism show config-options
./photoprism show config-yaml
```

### Verify Before Propagating

Before promoting a claim from `CLAUDE.md`, `AGENTS.md`, a memory entry, or another spec into a new rule, spec, code comment, or commit message, verify it against the current code (grep imports, list directories, read the cited file). Stale documentation silently turns into stale rules and stale specs that future sessions will trust. When the claim names a package, function, file, or framework, the cost of one grep is much smaller than the cost of repeating an error across multiple files.

### Detailed Rules

Topic-specific conventions live under `.claude/rules/` and are loaded alongside this file:

- `code-comments.md` — shared JS/Go doc comment rules (length cap, what to omit); referenced by both style files.
- `go-code-style.md`, `go-testing.md` — Go style, package boundaries, test patterns, fixtures.
- `frontend-rules.md` — JS/Vue code style, formatting, dependencies, tests, Playwright, translations.
- `commit-and-docs-style.md` — commit-message format, GitHub issue templates, spec heading style.
- `safety-and-security.md` — Git/data safety, destructive commands, file I/O and archive-extraction policies, HTTP download helpers.
- `api-and-config.md`, `cluster-operations.md`, `import-index-download.md`, `build-and-runtime.md`, `sources-of-truth.md` — domain-specific guidance.
