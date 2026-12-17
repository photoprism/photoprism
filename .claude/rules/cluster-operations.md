## Cluster Operations

- Keep bootstrap decoupled: avoid importing `internal/service/cluster/node/*` from `internal/config` or the cluster root; nodes talk to the Portal over HTTP(S) using constants from `internal/service/cluster/const.go`.
- Portal validation accepts HTTP site and callback URLs only for loopback or cluster-internal hosts (`*.svc`, a `.svc.` label, `*.local`, `*.internal`); everything else must use HTTPS. Neither may carry user info or a fragment, and a site URL also takes no query. Advertise URLs accept HTTP or HTTPS for any host.
- Theme endpoint: `GET /api/v1/cluster/theme` streams a zip from `conf.PortalThemePath()`; nodes reinstall when `app.js` is missing or the Portal reports another theme version, through `cluster.InstallTheme`, and always use the header helpers in `pkg/http/header`.
- Registration flow: send `rotate=true` only for MySQL/MariaDB nodes without credentials; treat 3xx (never followed, `cluster.NewPortalClient`) and 400/401/403/404/409/421 as terminal and retry 429, 5xx and network errors (the access token request uses the same policy); persist only newly generated secrets or DB settings.
- The Bearer token is the only credential a registration carries. A node mutating its own registration exchanges its client credentials for an access token (`clusterRegisterToken`, `node.OAuthAccessToken`); a first join, or an exchange the CLI sees refused (not redirected), uses the join token. Node bootstrap does not retry with the join token - it runs unattended. Identifiers in the body select a record and are checked against the caller, never trusted as proof of ownership.
- The `cluster nodes` commands manage the registry of a Portal and refuse to run on any other node. `cluster nodes rotate` changes the registry directly, because the register endpoint accepts only a node's own access token; an instance rotates and saves its own credentials with `cluster register --rotate-secret --write-config` and `cluster register --rotate --write-config` (database).

### Registry & DTOs

- Use the client-backed registry (`NewClientRegistryWithConfig`) — the file-backed version is legacy.
- Nodes are keyed by UUID v7 (`/api/v1/cluster/nodes/{uuid}`); registry interface is UUID-first (`Get`, `FindByNodeUUID`, `FindByClientID`, `RotateSecret`, `DeleteAllByUUID`). CLI lookups resolve `uuid → ClientID → name`.
- DTOs normalize `Database.{Name,User,Driver,RotatedAt}`; `ClientSecret` is exposed only during creation/rotation. `nodes rm --all-ids` cleans duplicate client rows. `ClientData` no longer stores `NodeUUID`.
- Admin responses may include `AdvertiseUrl`/`Database`; client/user sessions stay redacted.
- Registry files live under `conf.PortalConfigPath()/nodes/` (mode 0600).

### Provisioner & DSN

- Database/user names use UUID-based HMACs (`<prefix>d<hmac11>`, `<prefix>u<hmac11>`; prefix defaults to `cluster_`).
- `BuildDSN` accepts a `driver` but falls back to MySQL format with a warning when unsupported. For Postgres, extend `BuildDSN` and `provisioner.DatabaseDriver` handling and the instance-side allowlist in `ValidateClusterDatabaseUpdate` / `clusterDatabaseDSN` (`internal/config/config_cluster.go`), add validations, and return `driver=postgres` consistently in API and CLI output.

### Sessions & Redaction

- Admin session (full view): `AuthenticateAdmin(app, router)`.
- User session: create a non-admin test user (role=guest), set a password, then `AuthenticateUser`.
- Client session (redacted internal fields; `SiteUrl` visible):
  ```go
  s, _ := entity.AddClientSession("test-client", conf.SessionMaxAge(), "cluster", authn.GrantClientCredentials, nil)
  token := s.AuthToken()
  r := AuthenticatedRequest(app, http.MethodGet, "/api/v1/cluster/nodes", token)
  ```
- Admins see `AdvertiseUrl` and `Database`; client/user sessions don't. `SiteUrl` is safe for all roles. Client config includes `storageNamespace` (SHA-256 of `SiteUrl`) for browser storage scoping.

### Preflight Checklist

- `go build ./...`
- `make fmt-go swag-fmt swag`
- `go test ./internal/service/cluster/registry -count=1`
- `go test ./internal/api -run 'Cluster' -count=1`
- `go test ./internal/commands -run 'ClusterRegister|ClusterNodesRotate' -count=1`
- Tooling: `make swag` may fetch modules — confirm network access before running.
