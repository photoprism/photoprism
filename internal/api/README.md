## API Package Guide

**Last Updated:** December 29, 2026

### Overview

The API package exposes PhotoPrism’s HTTP endpoints via Gin handlers. Each file under `internal/api` contains the handlers, request/response DTOs, and Swagger annotations for a specific feature area. Handlers remain thin: they validate input, enforce security or ACL checks, and delegate domain work to services in `internal/photoprism`, `internal/service`, or other internal packages. Keep exported types aligned with the REST schema and avoid embedding business logic directly in handlers.

The Swagger annotations in this package generate the public API reference. It is generated from source code under continuous development, so it may list fields, parameters, and endpoints that are not part of a release or are reserved for planned features. Only functionality described in the User Guide or the release notes is supported.

### Routing & Wiring

- Register handlers in `internal/server/routes.go` by attaching them to the proper router group (for example `APIv1`, which `internal/server/start.go` creates with `router.Group(conf.BaseUri(config.ApiUri), APIMiddleware(conf))`).
- Group endpoints by resource to match existing patterns: sessions, cluster, photos, labels, files, downloads, metadata, and technical routes.
- Keep cross-cutting concerns in the router middleware of `internal/server` (`Security`, `Logger`, `Recovery`) and the shared limiter stacks (`limiter.Auth`, `limiter.Login`), so handlers stay focused on request handling.
- Use `conf.BaseUri()` when constructing route prefixes so configuration overrides propagate consistently.
- When new endpoints require feature toggles set at startup, gate them in the router rather than inside the handler so disabled routes remain undiscoverable. The Delete, Archive, Share, Edit and Batch Edit switches in *Settings > General* can change at runtime, so the handlers check them with `featureSwitch.Disabled` (`features.go`), after authorization and before the request body is read; `featureGates` lists those endpoints. The public share entry points are the exception: the `/s` routes check `featureShare.Enabled` through `shareDisabled` and redirect like an unknown link, and `CreateSession` refuses a share token without credentials after reading the body; they have no `Auth` call and are not in `featureGates`.

### Handler Implementation Patterns

- An action that changes or hands out content, an account, access, or the configuration must be recorded through `internal/event/activity`, and every new route classified in `routeActivity` (`internal/server/routes_activity_test.go`), with the reason if it records nothing; see `internal/event/activity/README.md`.
- Accept and return JSON using the shared response helpers. Set `header.ContentTypeJSON` and ensure responses include proper cache headers (`no-store` for sensitive payloads).
- Parse parameters with Gin binding and validate inputs before delegating work. For complex payloads, define dedicated request structs with validation tags.
- Use the shared download helpers (`safe.Download`, `avatar.SafeDownload`) when calling outward HTTP APIs to inherit timeout, size, and SSRF protections.
- Query and persist data through the corresponding services or repositories; avoid ad-hoc SQL or GORM usage in handlers when dedicated functions exist elsewhere.
- Surface pagination consistently with `count`, `offset`, and `limit` following the defaults for new list endpoints (100, max 1000; most existing searches accept up to 100000). Validate `offset >= 0` and clamp `count` to the allowed range.
- When responses need role-specific fields, build DTOs that redact sensitive data for non-admin roles so the handler stays deterministic.
- **Error responses:** answer with an `i18n` message through the `Abort*` helpers or `Error`, never with `err.Error()`, and give the same answer for a missing object as for one the session may not see: reads answer 404 for both; mutations keyed by the object's own UID check permission before the lookup, and those that reach a picture only through a file or marker lookup answer 404 for both (`findSessionFile`), and routes under `/photos/:uid/files/:file_uid` also answer 404 for a file of another photo (`findPhotoFile`). A validation error the caller can correct goes in `details` through `AbortWithDetails(c, code, id, err)`, only when the validation or the request body decoder wrote the message, so it names nothing beyond the request and the fields it expects. A failed search goes through `abortSearchFailed`, which shows the text of a filter or search error that describes the request and answers anything else with the generic message. Protocol-defined bodies, such as the OAuth `error`/`error_description` fields, the Vision API errors and the cluster registration reasons read by nodes, keep their own format and follow the same rules for what they contain. Internal causes are logged, not returned: `logErr` and `Error` write the cause to the log, which the web UI shows to users allowed to read it, so a cause only an operator acts on, such as a database, file system, remote or configuration error, goes to the console with `systemErr`. A failure any caller can repeat on every request is logged with `event.WarnSometimes`, whose message carries none of the values the caller sent, or at debug level.
- **JSON field casing:** use **TitleCase** field names (`UUID`, `Name`, `SiteUrl`, `CreatedAt`) for request/response bodies that correspond to a database entity (mirroring the entity/model, e.g. the cluster `Node` and `ClusterInstance` DTOs), and **camelCase** (`storageNamespace`, `redirectUri`) for generated or artificial payloads that do not map to a specific entity — client config, session responses, and action/RPC bodies. A filtered or computed projection of an entity stays TitleCase; an action payload that operates on an entity stays camelCase but MAY TitleCase the single identity field that mirrors the entity (e.g. a `UUID`).

### Security & Middleware

- Stored YAML exports use `File.Exportable` after download and row admission, consistently for by-hash, primary-photo, selection ZIP, and album ZIP downloads. Registered readers and files-only read credentials retain access; visitors and write-only credentials do not. Archive sidecar settings do not override this eligibility.
- Generated photo YAML requires both `AccessAll` and effective photo-view permission, including credential scope. Row visibility is checked before complete metadata is serialized; export checks do not change stored sidecars.
- Authenticate and admit requests with `Auth`, `AuthAny`, `AuthAccess` or `AuthDownload` (`api_auth.go`, `auth_tokens.go`), then decide what the request may do on the session's permissions (`Session.Grants`, `GrantsAny`, `GrantsAll`, `Denies`), never from role names. These read the roles; a decision about a resource other than the admitted one also checks the credential scope (`SeesAnyDetail`, `SeesFullDetail`, `SeesPrivatePeople`); `acl.ParseRole` parses roles, and `acl.ScopePermits` and `acl.ScopeAttrPermits` check scopes.
- Preview endpoints admit requests with `InvalidPreviewToken` (`auth_tokens.go`). The `photoprism_session` cookie (`session_cookie.go`) is accepted as a credential only for preview requests in session mode (`preview-access: session`), never as general authentication; `authAny` and sign-out also read it to refresh or expire it.
- Bound request bodies before parsing JSON or multipart payloads. Use `LimitRequestBodyBytes(...)` with a route-appropriate cap before `BindJSON(...)` / `ShouldBindJSON(...)`, detect `IsRequestBodyTooLarge(err)`, and return `413 Request Entity Too Large` via `AbortRequestTooLarge(...)`. Parse multipart uploads with `multipartForm(c)`, which keeps at most `MaxMultipartMemoryBytes` of file data in memory and writes the rest to a temporary file, and `defer RemoveMultipartForm(f)` right after a successful parse, so that those files do not outlive the request. The router also removes the form of the request it passed in and of the one left in `c.Request` when the request ends (`RemoveMultipartForms` in `internal/server`). A GET handler that passes the request to code reading form values calls `c.Request.ParseForm()` first, so the values come from the URL query.
- Bind search forms with `c.MustBindWith(&frm, QueryForm)` (`query_binding.go`), also in the editions as `api.QueryForm`: it reads the URL query only, never the request body, and refuses a query that cannot be parsed, as `binding.Form` does.
- Keep new JSON binding sites on the shared request-limit path by running `make check-api-request-limits` (also included in `make lint`) after adding or refactoring API handlers in the root repo or private overlays.
- List `413` in the `@Failure` annotation of every handler that can answer it; `make check-api-failure-codes` (also included in `make lint`) reports a Swagger-documented handler that does not.
- Never log secrets or tokens. Prefer structured logging through `event.Log` and redact sensitive values before logging.
- Enforce rate limiting with the shared limiters (`limiter.Auth`, `limiter.Login`, `limiter.Places` for place search and reverse lookups, `limiter.Download` for single downloads through `DownloadLimitExceeded` and for archive creation through `ArchiveLimitExceeded`, whose 429 carries a `Retry-After` header that refusals by the authentication limiters never send, and `limiter.Authorize` for the OAuth authorize endpoint, unknown share links on the `/s` pages, client metadata fetches, the token endpoint's client checks, and refresh tokens whose grant no longer exists at the token and revoke endpoints) and respond with `limiter.AbortJSON` (`limiter.AbortRetryJSON` for `limiter.Download`) to maintain consistent 429 JSON payloads.
- Derive client IPs through `api.ClientIP` and extract bearer tokens with `header.BearerToken` or the helper setters. Use constant-time comparison for tokens and secrets.
- For downloads or proxy endpoints, validate URLs against allowed schemes (`http`, `https`) and reject private or loopback addresses unless explicitly required.
- **Upload file checks (`UploadCheckFile`)** — every saved upload, including files extracted from ZIP archives, is checked for a supported type and extension, including whether RAW content matches its extension (`MediaFile.CheckType` with `fs.CheckRawContent`: a `.dng` needs the DNGVersion tag, other RAW extensions must not have a media type the detector derives from plain text, such as JSON or XML), the RAW setting, the total upload size, and the resolution limit: images whose dimensions exceed `PHOTOPRISM_RESOLUTION_LIMIT` are rejected and removed before screening. The dimensions are read from the file header, so they cost no pixel decoding: from the header of the format detected from the content where the Go decoders read it, otherwise by `MediaFile.Megapixels` from the header of the file type, as at indexing, which covers HEIC/HEIF, AVIF, JPEG XL, PSD and the BMP and TIFF encodings the Go decoders do not support. For RAW files, videos and image sequences, the limit applies to the previews created from them.
- **Upload-time NSFW screening (`users_upload.go`)** — when `PHOTOPRISM_UPLOAD_NSFW=false` (the default), the upload handler runs `vision.DetectNSFWUpload` against temporary fit_720 renditions of every supported visual file (one per file, and for RAW files each preview indexing may show, each classified separately; a video is screened at the offset its preview is taken from, using an ExifTool export created within half the preview budget and reused by the import, and at every preview offset when its duration stays unknown; rendered with libvips for the image formats it reads, and from converter previews otherwise, with converters bounded by `photoprism.UploadPreviewTimeout`, i.e. 1 minute or a shorter positive `PHOTOPRISM_CONVERT_TIMEOUT`, while a libvips rendition may wait up to 3 minutes for decode memory; a preview that cannot be created in time or within the decode limits leaves the file undecided) and deletes the files of the request before they reach `originals/` only when a file is unsafe (`403`); a request that ends before its files were screened removes them as well. If an enabled detector cannot decide, the handler logs a warning and admits the upload. The check is skipped entirely when `PHOTOPRISM_UPLOAD_NSFW=true` or no detector is configured, including `PHOTOPRISM_NSFW_MODEL=none` and `PHOTOPRISM_NSFW_MODEL=labels`. See [`internal/ai/nsfw/README.md`](../ai/nsfw/README.md) for the full NSFW call graph and flag matrix. `ProcessUserUpload` (`users_upload_screened.go`) applies the same checks and screening to staged files that have no screening record before it imports the batch; the records are kept in memory, so files are normally screened once.

### Photo Coordinates

`PUT /api/v1/photos/{uid}` and `POST /api/v1/batch/photos/edit` answer 400 when a request sets a latitude beyond ±90 or a longitude beyond ±180, using `geo.CoordinatesInRange`. It accepts the minor overshoot that `geo.NormalizeCoordinateBounds` clips, and both endpoints store such values clipped to the limits.

- `PUT /api/v1/photos/{uid}` checks the resulting position once the request changes either coordinate, so changing one coordinate of a position stored out of range is refused as well. A request that leaves both coordinates unchanged can still change other fields.
- `POST /api/v1/batch/photos/edit` checks the coordinates it sets before loading the selection; a coordinate it does not set is not checked.

### Photo Label Updates

`PUT /api/v1/photos/{uid}/label/{id}` accepts optional `Uncertainty` and optional nested `Label.Name`.
The route selects the assignment; other submitted fields are ignored. Omitted or null uncertainty
keeps both the stored uncertainty and source unchanged. Explicit uncertainty must be an integer
from 0 through 100; out-of-range values return 400 before name or assignment writes. Explicit
acceptance (`Uncertainty: 0`) sets the manual source; other values preserve the source.

Assignment edits require photo-update authority and photo visibility. Supplying a name additionally
requires label-update authority, including credential scope, before any data is written. Name
validation and derived slugs follow the shared label naming rules. Renaming does not merge label
IDs or move assignments, and an existing canonical slug stays stable. A name that another active
label already has, compared case-insensitively, is refused with 409; `PUT /api/v1/labels/{uid}` does the same.

Assignment writes and name writes are separate operations. Photo metadata refreshes keep loaded
label assignments available for the response without saving those assignments again. Write errors
are logged and returned through generic error responses.

### Web Upload Formats

Web uploads accept supported media and enabled ZIP archives. The permitted sidecar types
are XMP, plain text (`.txt`), and Markdown (`.md`, `.markdown`). Text and Markdown can be
indexed as associated files, but their contents do not supply photo metadata. YAML, JSON,
XML, AAE, and NFO sidecars are not accepted through this endpoint, including for admins.
`UploadAllow` may narrow this policy but cannot enable other sidecars.
ZIP entries whose names do not join safely are skipped and listed in the log, and archives inside
archives are not extracted. When a batch is processed, files whose names differ only in case from
another file in the same folder are removed, with an audit warning.

The same policy applies before direct writes, before archive extraction, during saved-file
validation, and before importing a staged batch. Processing removes disallowed staged
sidecars; traversal or removal errors return 400 before import starts. Staged symbolic
links are not supported: a batch that contains one is rejected and its staging folder removed,
while other preparation errors keep the batch so that processing can be retried. Upload paths exclude the administrative names documented in [pkg/fs](../../pkg/fs/README.md),
including `.github`, `.forgejo`, `.local`, and `_netrc`, at any depth, matched case-insensitively, along with
the suffixes in `pkg/fs.ReservedPathSuffixes`. ZIP entry checks
apply to files and directories before extraction. Files and ZIP entries with a file or folder name that
`clean.PortableName` rejects or that `fs.FileNameHidden` reports as hidden are also refused, with backslashes in entry
names treated as separators; the other files of the upload are still accepted. Other import sources and WebDAV retain their format policies.

Staged batches are eligible for cleanup once the batch directory and every entry in it
have been unchanged for longer than `upload-maxage` (7 days by default, from one day to 100 years; `-1`
keeps them), including batches awaiting a processing retry. Age is measured with the storage's own
clock, read from the `.upload-purge` file that each cleanup run creates anew in the users storage folder.
Upload-batch removal is deferred while upload or processing requests are active, and a batch is
checked again when a request for it ran since the cleanup scan; removal logs a warning with the number of
staged files removed with them, and a batch whose removal has been delayed by requests for more than a day
is reported in a warning at most once a day. Uploads and their processing do not wait for indexing, for the import worker or for imports from the command line, but processing answers 503 while a running index is being canceled. Processing a batch waits for the running upload requests of that batch, and at most `upload-workers` uploads are processed at the same time (2 by default, at most the number of CPUs, and 1 below the recommended memory; `-1` disables the limit): further processing requests wait for a free slot and answer 503 if the client disconnects first. The files of a request that did not run stay staged, and the web app offers to retry it after a 500, 503 or 507 response and after a proxy timeout (502, 504). The import worker and imports from the command line are not limited.
Files directly in the upload root, including avatar staging, are not batch cleanup targets.

Processing a batch adds its files to requested albums only if the session belongs to a registered user
with permission and scope to create or upload to albums; otherwise the files are imported without albums
and an audit warning is logged. It adds them to at most 100 albums: titles resolve among the user's
own albums or create a new one, and album UIDs must name regular albums the session can see.
When the import cannot run, refuses files, or cannot move some of them to the originals folder,
processing answers 503 (busy, e.g. while indexing is being canceled or a faces migration runs), 507
(insufficient storage), or 500 instead of success and keeps the files that were not imported staged,
so the same session can retry with the same token.
Processing only looks up an existing batch and never creates it; it answers 404 if there is none,
for example after cleanup removed it or a previous request imported it.

### Audit Logging

- Emit security events via `event.Audit*` (`AuditInfo`, `AuditWarn`, `AuditErr`, `AuditDebug`, and `AuditWarnSometimes`, which warns at most as often as its `rate.Sometimes` runs and logs at debug level otherwise) and always build the slice as **Who → What → Outcome**.  
  - **Who:** `ClientIP(c)` followed by the most specific actor context (`"session %s"`, `"client %s"`, `"user %s"`).  
  - **What:** Resource constant plus action segments (for example, `string(acl.ResourceCluster)`, `"node", "%s"`). Place extra context such as counts or error placeholders in separate segments before the outcome.  
  - **Outcome:** End with a single token such as `status.Succeeded`, `status.Failed`, `status.Denied`, or `status.Error(err)` when the sanitized error message should be the outcome; nothing comes after it.
- Sign-in, sign-out and failed password re-confirmation outcomes use `event.SessionInfo`, `SessionWarn` or `SessionErr` with an `event.SessionEvent`, never `event.Audit*`: the helper renders a fixed line and prints it once in every edition, through the audit log where it is enabled and its level admits the entry, and through the system log otherwise. `Action` and `Method` are constants, and the outcome is a constant or a status value.
- `CreateSession` and `OAuthToken` refuse a request with credentials that the browser marks as cross-site (`header.CrossSiteNotAllowed`, unless `cors-origin` allows its origin; for the token endpoint every request with a client secret or HTTP Basic credentials and every grant other than a public `authorization_code` or `refresh_token` form, `oauthTokenCredentials`) with `AbortForbidden` before the credentials are checked or `limiter.Login` is charged, and `OIDCRedirect` refuses a callback that is not a top-level document navigation (`header.NotDocumentNavigation`); a refusal is not a sign-in outcome, so it writes no session line, only the throttled `event.CrossSiteRefused` warning.
- While `cors-origin` is set, `CreateSession` accepts only a request body of type `application/json` and answers any other content type with `400` (`ErrUnsupportedContentType`) before the body is read; without it, the body is decoded as JSON whatever its type. The OAuth endpoints keep their encodings (`BindOAuthRequest`).
- Prefer existing helpers (`ClientIP`, `clean.Log`, `clean.LogQuote`, `clean.Error`) instead of formatting values manually, and avoid inline `=` expressions.
- Example patterns:
  ```go
  event.AuditInfo([]string{
      ClientIP(c),
      "session %s",
      string(acl.ResourceCluster),
      "node", "%s",
      status.Deleted,
  }, s.RefID, uuid)

  event.AuditErr([]string{
      clientIp,
      "session %s",
      string(acl.ResourceCluster),
      "download theme",
      status.Error(err),
  }, refID)
  ```

### User-Visible Notifications vs Audit Log

`event.AuditInfo` / `AuditWarn` / `AuditErr` write to the audit log and broadcast on `audit.log.<level>` — the toast component on the frontend does NOT subscribe to that channel, so an audit entry alone produces no UI feedback. To raise a red or green toast in the browser, publish on the `notify.*` channel via `event.ErrorMsg(id, …)` (red) or `event.SuccessMsg(id, …)` / `event.PublishSuccessMsg(id, …)` (green); the plain `event.Error(msg)` / `event.Success(msg)` string forms are not translatable and are reserved for already-resolved dynamic text.

The two helpers have distinct subscribers; choose based on who the message is for:

- **Short endpoints whose response the frontend reads** (single-shot CRUD, login, settings updates). The calling component renders the response, so `AuditErr` plus an HTTP error is enough — the UI gets the error string from the response body.
- **Long-running endpoints that the UI drives via the event hub** (`POST /api/v1/index`, `POST /api/v1/import/*path`, and similar). The frontend cancels the in-flight HTTP request on the first `index.*` / `import.*` wire event, so the response body is invisible in normal operation. In-flight failures that need a specific toast MUST be published via `event.ErrorMsg(...)` on `notify.error`; an HTTP error alone produces the API client's error toast with the response message, followed by the page's generic fallback toast, which the index and import pages skip for a `409` (or nothing, if the cancel has already fired).
- **Forensic events that don't need UI surfacing** (ACL denials, internal aborts whose user-visible signal comes from a sibling channel). `AuditErr` alone is the right call. Rate limit refusals use `event.RateLimitExceeded(clientIp, endpoint)`, which warns at most once per minute per endpoint, logs at debug level otherwise, and writes a system message where audit logs are not enabled; other routine refusals of unauthenticated requests use `event.AuditDebug` as well.

When in doubt, ask: "after this handler returns, what does the user see?" If the answer is "the frontend will read the response", `AuditErr` covers it. If the answer is "the page is already subscribed to wire events and the response is discarded", publish on `notify.*` as well.

```go
// Forensic audit only — frontend will read the response body and render the error.
event.AuditErr([]string{ClientIP(c), "session %s", "delete album", status.Failed}, s.RefID)
AbortBadRequest(c, err)

// Forensic audit + specific red toast — needed when the request was already canceled by the wire.
event.AuditErr([]string{ClientIP(c), "session %s", "index files", status.Failed}, s.RefID)
event.ErrorMsg(i18n.ErrIndexingFailed)
```

### Swagger Documentation

- Annotate handlers with Swagger comments that include full `/api/v1/...` paths, request/response schemas, and security definitions. Only annotate routes that are externally accessible.
- Regenerate docs after adding or updating handlers: `make fmt-go swag-fmt swag`. This formats Go files, normalizes annotations, and updates `internal/api/swagger.json`. Do not edit the generated JSON manually.
- When adding new DTOs, keep field names aligned with the JSON schema and update client documentation if serialized names change.
- Use enum annotations sparingly and ensure they reflect actual runtime constraints to avoid misleading generated clients.

### Testing Strategy

- Build tests around `NewApiTest()` for a fresh Gin router and the package's shared config. Capture and restore the config options, fixture rows, files, and cache entries a test changes.
- Wrap requests with helper functions (for example, `PerformRequestJSON`, `PerformAuthenticatedRequest`) to capture status codes, headers, and payloads. Assert headers using constants from `pkg/http/header`.
- The package `TestMain` initializes the shared fixture database. Tests that need a second DB-backed config use an isolated test config and restore both `get.Config()` and the entity DB provider in `t.Cleanup`.
- Stub external dependencies (`httptest.Server`) for remote calls and set `AllowPrivate=true` explicitly when the test server binds to loopback addresses.
- Structure tests with table-driven subtests (`t.Run("CaseName", ...)`) and use PascalCase names. Provide cleanup functions (`t.Cleanup`) to remove temporary files or databases created during tests.
- Do not run `internal/api` tests in parallel. These suites share fixture files, temporary assets, and database state, so parallel `go test` invocations can cause false failures and readonly/fixture-conflict errors.

### Focused Test Runs

- Fast iteration: `go test ./internal/api -run '<Package|HandlerName>' -count=1`
- Cluster endpoints: `go test ./internal/api -run 'Cluster' -count=1`
- Downloads and zip streaming: `go test ./internal/api -run 'Download|Archive' -count=1`
- Combined CLI and API validation: pair `go test ./internal/commands -run 'Cluster' -count=1` with the matching API suite to ensure DTOs remain compatible.
- Keep focused `internal/api` runs sequential. Do not launch multiple `go test ./internal/api ...` commands at the same time.

### Preflight Checklist

- Format and regenerate documentation: `make fmt-go swag-fmt swag`
- Compile backend: `go build ./...`
- Execute targeted API suites: `go test ./internal/api -run '<Name>' -count=1`
- Run integration-heavy checks before release: `go test ./internal/service/cluster/registry -count=1` alongside relevant API routes to confirm cluster DTOs stay aligned.
- Verify that `photoprism show commands --json` reflects any new API-driven flags or outputs when CLI exposure changes.
