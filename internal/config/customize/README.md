## PhotoPrism — Customize Package

**Last Updated:** January 2, 2027

### Overview

The `customize` package defines user-facing configuration defaults for PhotoPrism’s Web UI, search, maps, imports, indexing, and feature flags. The settings are assembled by `NewDefaultSettings()` / `NewSettings()` and serialized through YAML so they can be stored or loaded at runtime.

### Feature Defaults

- Feature flags live in `FeatureSettings` and are initialized via `DefaultFeatures`.
- `Export` (the Lightbox Export dialog) is enabled by default and can be turned off under Settings > General. Missing YAML fields keep the default; explicit `Export: false` and `Export: true` values survive save/load. It is independent of the Download setting and its content filters.
- `NewFeatures()` returns a copy of `DefaultFeatures`, letting callers mutate per-request or per-user state without modifying the shared defaults.

### Label Sources

- `Labels.Sources` selects the texts that assign labels to pictures: `Title`, `Caption`, `Subject`, and `Keywords`. All are enabled by default, also if `settings.yml` has no `Labels` section or the section or a value is empty (`loadLabelSources`). Invalid values also keep their defaults, and the other settings are still loaded.
- `Settings.Propagate()` publishes the sources with `SetActiveLabelSources`, and `internal/entity` reads them with `ActiveLabelSources`, which is safe while the settings are saved. Labels are not changed by saving, see "Photo Labels From Texts" in `internal/entity/README.md`.

### Environment Overrides

- Set `PHOTOPRISM_DISABLE_FEATURES` to turn specific features off by default. It applies to features that `settings.yml` does not store yet; a stored value takes precedence.  
- The value may be comma- or space-separated (case-insensitive); hyphens/underscores are ignored.  
- Tokens are inflected so singular/plural variants match (for example, `albums`, `album`, or `Album` all disable the Albums flag).

### Per-Role & Per-Scope Gating

- `Settings.ApplyACL(rules, role)` and `Settings.ApplyScope(scope)` filter selected feature flags for each session. Export requires both `photos.access_all` and `photos.download` grants (`acl.ExportPermissions`) and a scope that `acl.ScopePermitsExport` accepts, the rule the download endpoints share, and the frontend's `canExport(config)` reads the resulting `features.export` flag. The downloads the dialog starts are authorized by the download and thumbnail endpoints like any other. While downloads are disabled, the single-file download endpoints still serve sessions that may export (`exportEligible` in `internal/api/download_policy.go`); turn Export off as well to stop them.
- `ApplyACL` leaves `Audit` as it is for all roles, since admins save all features together. The web interface checks the permission `audit`/`view` as well.
- The `Account` and `AppPasswords` flags require permission (and scope) to update the password (`ResourcePassword`/`ActionUpdate`), so a share-token visitor without an account does not see the account or app-password affordances.
- This per-session gating shapes only the client config the Web UI reads; server-side enforcement of disabled app passwords uses the global `AppPasswords` flag via `Config.DisableAppPasswords()`.

### Settings Lifecycle

- `NewDefaultSettings()` seeds UI, search, maps, imports, indexing, stacking, labels, templates, downloads, and features from the defaults in this package.  
- `Settings.Load()` / `Save()` round-trip YAML configuration files.  
- `Settings.Propagate()` ensures required defaults (language, timezone, start page, map style) remain populated after loading, and publishes the label sources.
- `UISettings.MarshalJSON` applies `clean.LocaleAlias` to `Language`, so client configs and settings responses send `ckb` for a stored `ku`; the stored YAML value is unchanged.

### Testing

- Unit tests cover feature default copying, environment-based disabling, scope application, and ACL interactions.  
- Run `go test ./internal/config/customize/...` or the lints via `golangci-lint run ./internal/config/customize/...`.
