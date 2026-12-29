## API & Config Changes

- Respect precedence: `options.yml` overrides CLI/env values, which override defaults.
- Adding a new option: update `internal/config/options.go` (yaml/flag tags), register in `internal/config/flags.go`, expose a getter, surface it in `*config.Report()`, and write generated values back to `options.yml`. Use `CliTestContext` in `internal/config/test.go` to exercise new flags.
- Flag defaults: `DocDefault` feeds both the generated reference and `--help` — `flags.go`'s `init()` calls `Flags.ApplyDocDefaults()`, which copies it into `DefaultText` when that is empty. An option whose getter reads `0` as "derive it" should therefore carry a `DocDefault` naming the number that actually applies, rather than a word like `detector` or a `Value:` that would change its zero-value semantics. Setting `Value:` stays right when the constant *is* the default (`face-size`, `face-overlap`, `session-maxage`); use `DocDefault` when the default is resolved at runtime (`face-score`, `face-cluster-dist`).
- Never interpolate a runtime-mutable package var into a `Usage` string. `Flags` is built at package init, so a var that `Config.Propagate` later reassigns (e.g. `ttl.DownloadToken`) would freeze whatever it held at init and silently drift. Interpolate a `const` instead (e.g. `ttl.DownloadTokenDefaultAge`, `ttl.DownloadTokenMinAge`), so a bound stated in the help text cannot diverge from the one that is enforced.
- Usage strings are read in a long `--help` listing, by people and agents scanning for what is relevant: keep them about as long as the existing ones (median about 60 characters, most under 100), and state the operational consequence of enabling an option rather than only what it sets. An important consequence may make one a little longer; everything else belongs in the docs. Examples:
  - `` session cache duration in `SECONDS` (60-3600) `` — the common, compact form.
  - `disables metadata extraction with ExifTool (required for full Video, Live Photo, and XMP support)` — the consequence in parentheses.
  - `` shared static `TOKEN` for permanent download URLs (leave blank to accept signed tokens only) `` — what an empty value means.
  - `disables HTTPS/TLS even if the site URL starts with https:// and a certificate or TLS email is configured` — an important consequence justifies the extra length.
- Adding a `customize.FeatureSettings` flag: a new field defaults to `true` via reflection (`features_default.go`) and can be turned off by default through `PHOTOPRISM_DISABLE_FEATURES`, which applies only while `settings.yml` does not store the flag yet — no new CLI option needed. It cascades: update the full-struct literals in `internal/config/customize/{acl,scope}_test.go` and `internal/config/client_config_test.go` (the longest field name re-aligns every literal via gofmt), and `testdata/settings.yml` self-updates via `TestSettings_Save`. If the flag is only meaningful for accounts/roles, gate it per-session in `customize.Settings.ApplyACL` / `ApplyScope` (e.g. `Account`/`AppPasswords` require `ResourcePassword`/`ActionUpdate`); that shapes the Web UI client config only — enforce server-side behavior on the global flag: in API handlers through a `featureSwitch` and its `featureGates` entry in `internal/api/features.go`, elsewhere through a `Config.DisableX()` helper.
- Identify an app-password credential by its session, not its token: `(*entity.Session).IsApplication()` (auth provider `application`) covers every grant that mints one (`password`/`session`/`cli`). The token format and grant type vary, so don't gate on `rnd.IsAppPassword` or `GrantType`.
- For `options.yml` writes, prefer config-owned persistence helpers: `Config.SaveOptionsPatch(...)` for generic merges, `Config.SaveClusterOptionsUpdate(...)` for cluster-managed metadata.
- Use `pkg/fs.ConfigFilePath` for config filenames so existing `.yml` files stay valid and new installs can adopt `.yaml` transparently.
- Use the public accessors on `*config.Config` (e.g. `JWKSUrl()`, `SetJWKSUrl()`) instead of mutating `Config.Options()` directly; reserve raw option tweaks for test fixtures.
- New metadata sources (e.g. `SrcOllama`, `SrcOpenAI`) must be defined in both `internal/entity/src.go` and the frontend lookup tables (`frontend/src/common/util.js`).
- Config init order: load `settings.yml` (`c.initSettings()`), run `Ext(StageBoot).Boot(c)`, connect/register the DB, then `Ext(StageInit).Init(c)`. Register a boot-stage extension with `config.Register(config.StageBoot, ...)`.
- Favor explicit CLI flags: check `c.cliCtx.IsSet("<flag>")` before overriding user-supplied values.
- Database helpers: reuse `conf.Db()` / `conf.Database*()`, avoid GORM `WithContext`, quote MySQL identifiers, and reject unsupported drivers early.

## Handler Conventions

- Reuse limiter stacks (`limiter.Auth`, `limiter.Login`) and `limiter.AbortJSON` for 429s. Lean on `api.ClientIP`, `header.BearerToken`, and `Abort*` helpers.
- Bound the request body before anything reads it: `LimitRequestBodyBytes(c, Max<Domain>RequestBytes)` is per-handler, there is no global middleware, and form parsing (`c.PostForm`, `ParseForm`) reads the body of a POST, PUT or PATCH request just as `ShouldBind` does (gin's `c.PostForm` and `FormFile` read a multipart body on any method). Pair it with an `IsRequestBodyTooLarge(err)` branch returning `AbortRequestTooLarge`, and add `413` to the handler's `@Failure` list; `make check-api-failure-codes`, part of `make lint`, reports a Swagger-documented handler that can answer 413 but omits it. On an unauthenticated endpoint, charge the rate limiter before the body is read, so a request that never reaches a credential check is not free to repeat.
- Authorize a handler with the action it performs (`Auth(c, resource, acl.ActionView)`), never with access levels alone: the `read` and `write` scope modifiers grant every `access_*` permission and differ only in their actions. When the handler also needs an access level, use `AuthAccess(c, resource, action, acl.Permissions{acl.AccessAll, ...})`, which checks the action like `Auth` and then requires any of the access levels for the client and owner roles. A read whose role check needs a write action (`ActionManage`, `ActionManageOwn`, `ActionShare`) passes the read action and the write action as the permission: `AuthAccess(c, resource, acl.ActionView, acl.Permissions{acl.ActionManage})`.
- Decide what a session may see, search or do from its permissions (`Auth`, `AuthAccess`, `sess.Grants`, `sess.Denies`, `sess.SeesFullDetail`, `sess.SeesPrivatePeople`), never from role names: editions and instances grant the same role different permissions, and a role that gains or loses a permission must change behavior without a code change. Check a role name only where the role itself is the subject, such as listing, assigning or validating roles.
- Record an action that changes or hands out content, an account, access, or the configuration through `internal/event/activity`, and classify every new route in `routeActivity` and every new command in `commandActivity`, also those of an edition; the tests that compare the lists with what exists fail otherwise.
- Compare secrets with constant-time checks; set `Cache-Control: no-store` on sensitive responses.
- Register routes in `internal/server/routes.go`. New list endpoints default `count=100` (max 1000) and `offset≥0`; document parameters explicitly.
- Set portal mode via `PHOTOPRISM_NODE_ROLE=portal` plus `PHOTOPRISM_JOIN_TOKEN` when needed.

## API Shape Checklist

When renaming or adding fields:
- Field casing: **TitleCase** (`UUID`, `Name`, `SiteUrl`) for fields backed by a DB entity (mirror the entity/model), **camelCase** (`storageNamespace`, `redirectUri`) for generated/artificial payloads (client config, session, action/RPC bodies). A filtered/computed entity projection stays TitleCase; an action payload stays camelCase but MAY TitleCase its single entity-identity field (e.g. `UUID`). See the related specs for details.
- Update DTOs in `internal/service/cluster/response.go` and any mappers.
- Update handlers and regenerate Swagger: `make fmt-go swag-fmt swag`.
- Update tests (search/replace old field names) and examples in `specs/`.
- Quick grep: `rg -n 'oldField|newField' -S` across code, tests, and specs.

## Session & Auth Caches

- Account updates through `User.Save` invalidate only that user's session and WebDAV caches via `entity.FlushUserSessionCache`.
- Capture `CurrentAuthCacheGeneration` before authentication lookup and pass it to `CacheWebDAVUser`; never capture it only at insertion or refresh the generation on an older session object.
- Use the entity cache helpers for WebDAV authentication; keep cache eviction separate from persisted credential revocation and preserve process-local semantics.
- Frequent read-only checks that must not count as activity, such as the preview session check, use `entity.PeekSession`: it neither updates `last_active` nor adds a session to the cache, and it refuses audience sessions like `FindSession`.
- A copy of a session or account kept outside of these caches, such as the account of an open WebSocket connection, needs a way to be refreshed (`wsRefreshUser`) or a short lifetime, so that a changed role or account state takes effect.
- Where this lives: `internal/entity/auth_session_cache.go`, `auth_user_cache.go`, `auth_cache_generation.go`.

## Testing Helpers

- Isolate config paths with `t.TempDir()`; reuse `NewConfig`, `CliTestContext`, and `NewApiTest()` harnesses.
- Authenticate via `AuthenticateAdmin`, `AuthenticateUser`, or `OAuthToken`. Toggle auth with `conf.SetAuthMode(config.AuthModePasswd)`.
- Prefer OAuth client tokens over non-admin fixtures for negative permission checks.

## Roles & ACL

- Map roles via the shared tables: users through `acl.ParseRole(s)` / `acl.UserRoles[...]`, clients through `acl.ClientRoles[...]`.
- Treat `RoleAliasNone` ("none") and an empty string as `RoleNone`; default unknown client roles to `RoleClient`.
- Build CLI role help from the registered role map (never hand-maintained literals) so each edition lists exactly the roles it accepts: `commands.UserRoleUsageFor(<map>)` / `Roles.CliUsageString()`, passing CE `acl.UserRoles` or an edition's own static `auth.UserRoles` (reference the edition map directly, not the runtime-reassigned `acl.UserRoles`, to avoid the init-order trap; Portal's map includes `cluster_admin`). For federatable / cluster-instance contexts (LDAP, OIDC group→role, cluster grants) use `acl.ClusterInstanceRolesCliUsageString()` — it excludes `cluster_admin`/`visitor`. `pkg/txt.JoinOr` renders the "a, b, or c" style.
- For JWT/client scope checks, use the shared helpers (`acl.ScopePermits` / `acl.ScopeAttrPermits`).
