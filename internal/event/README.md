## PhotoPrism — Event System

**Last Updated:** December 15, 2026

### Overview

`internal/event` provides a lightweight pub/sub hub for in-process notifications. It underpins logging hooks, UI notifications, and domain events (entities created/updated/deleted/archived/restored). The package aliases the `hub` library to keep a stable interface while exposing simple helpers for common topics.

### Usage

Publish a custom event:
```go
event.Publish("photos.updated", event.Data{"ids": []string{"p1", "p2"}})
```

Publish localized notifications:
```go
event.SuccessMsg(i18n.MsgIndexingCompletedIn, elapsed)
event.Warn("low disk space")
```

The `*Msg` helpers (`SuccessMsg`/`ErrorMsg`/`InfoMsg`/`WarnMsg`) publish a structured payload
`Data{"message", "messageId", "messageParams"}`: `message` is the server-rendered string in the
instance locale, `messageId` is the untranslated source string (`i18n.Source(id)`), and
`messageParams` are the substitution values. The Web UI renders the notification from `messageId` +
`messageParams` in each user's current UI language; `message` is a fallback. The accompanying log
line is written with `i18n.Lower(id, params...)`, so server logs stay English in any locale. Use
`PublishSuccessMsg` to publish without a log line when the caller logs a more specific one. The plain
`Success`/`Error`/`Info`/`Warn` string forms publish only `message` and are **not** localized —
reserve them for already-translated or non-user-facing text.

Subscribe to topics:
```go
sub := event.Subscribe("photos.*")
defer event.Unsubscribe(sub)
for msg := range sub.Receiver {
    fmt.Printf("topic=%s payload=%v\n", msg.Name, msg.Fields)
}
```

Log hook (used by default logger):
```go
hook := event.NewHook(event.SharedHub())
log.AddHook(hook)
```

The hook publishes each entry as `log.<level>` for the live log and the errors view. In the published message, every run of 32 or more hex digits is masked except for its first three digits, e.g. `2ca***` (`clean.MaskHashes`), while the console output keeps the full text. `notify.*` messages are masked the same way; `event.Audit*` is not.

Entity events (content-channel payloads carry only identity strings — UIDs/slugs — never entity bodies):
```go
event.EntitiesUpdated("photos", []string{photo.PhotoUID})
event.EntitiesDeleted("labels", []string{label.LabelUID})
```

Background workers that change many entities batch their events, so a fast run sends one event per 50 entities while a slow one still notifies about once per entity. A batch publishes when 50 identities are pending or 2 seconds have passed since its last publish:
```go
batch := event.NewEntityBatch("photos", event.EntityUpdated)
defer batch.Flush()

for _, photo := range photos {
    batch.FlushDue()
    // ... save the photo ...
    batch.Add(photo.PhotoUID)
}

batch.Flush()
```

Throttled logging writes a message that any caller can trigger on every request at its level at most once per interval and at debug level otherwise, so a repeated failure stays visible without a line per request; the other occurrences appear only where the log level includes debug, and audit entries at debug level are not stored. Except for the last group below, which keeps its own, the helpers take the `rate.Sometimes` that limits their message, usually a package-level variable with only `Interval: event.RateLimitWarnInterval` set: a nil `s` never writes the message above debug, and a zero `rate.Sometimes` does so once for its lifetime. Messages that share a `rate.Sometimes` share its budget, so give each family of messages, such as the outcomes of one handler, its own variable, and keep a message that reports a fault the caller cannot cause, such as a database error, out of a family the caller can trigger, or log its cause on a line without a throttle:
```go
var videoRefusedWarning = &rate.Sometimes{Interval: event.RateLimitWarnInterval}
var placesReverseError = &rate.Sometimes{Interval: event.RateLimitWarnInterval}

event.WarnSometimes(log, videoRefusedWarning, "video: invalid format")
event.SystemErrorSometimes(placesReverseError, []string{"places", "resolve location", "%s"}, clean.Error(err))
```

`WarnSometimes` and `log.Logf` with the shared logger (`event.Log`) reach the log in the web UI and the errors view, which users other than admins may read in some editions, so their message carries no value the caller sent; the cause of a database, file system or remote error goes to `SystemErrorSometimes` or `SystemWarnSometimes`, which write to the console.

- `SometimesLevel(s, level)` returns `level` when `s` runs and `logrus.DebugLevel` otherwise or for a nil `s`; the helpers below use it, and `log.Logf(event.SometimesLevel(s, logrus.ErrorLevel), ...)` uses it directly.
- `WarnSometimes(l, s, format, args...)` logs to `l` as a warning or at debug level; it does nothing for a nil logger and leaves `s` unused.
- `AuditWarnSometimes(s, ev, args...)`, `SystemWarnSometimes` and `SystemErrorSometimes` pass warning (error for `SystemErrorSometimes`) or debug level to `Audit` or `System`. Since `Audit` records and publishes only entries at info level or above, a throttled audit entry is stored at most once per interval. `AuditWarnSometimes` writes an audit entry only, so nothing is printed where audit logs are not enabled; use `SystemWarnSometimes` for a message operators of every edition should see.
- `RateLimitExceeded(clientIp, endpoint, details...)`, `CrossSiteRefused(clientIp, endpoint)` and `AuditThrottled(name, ev, args...)` keep their own `rate.Sometimes` per name, with `RateLimitWarnInterval`, so the name must be a constant, never a value from the request; `HostNotAllowed(clientIp, host)` keeps one for all hosts. The `details` and the host are printed as they are, so the caller cleans them (`clean.Log`). All but `AuditThrottled` record an audit entry where audit logs are enabled, and write the same line to the system log when the audit log does not print it, such as without audit logs or below its level; `AuditThrottled` writes an audit entry only.

### Package Layout (Code Map)

- Hub aliases & helpers: `hub.go`, `format.go`, `time.go`
- Logging hook: `log.go`
- Publish helpers: `publish.go`, `publish_entities.go`, `entity_batch.go`
- Throttled logging: `sometimes.go` (`SometimesLevel`), `warn_sometimes.go` (`WarnSometimes`), `audit.go` (`AuditWarnSometimes`), `system.go` (`SystemWarnSometimes`, `SystemErrorSometimes`), `rate_limit_exceeded.go` (`RateLimitExceeded`, `HostNotAllowed`, `CrossSiteRefused`, `AuditThrottled`)
- Tests: package-level tests alongside sources

### Related Packages

- `internal/photoprism` — core indexing/import flows that emit events.
- `internal/server` — HTTP layer that may consume event notifications.
- `internal/ai/vision` & `internal/ffmpeg` — emit log events via the shared logger.
- External hub library: `github.com/leandro-lugaresi/hub`

### Testing

- Lint: `golangci-lint run ./internal/event/...`
- Unit tests: `go test ./internal/event/...` (lightweight)

### Notes

- Use `SharedHub()` for process-wide subscriptions; `NewHub()` when isolating tests.
- Topic separator is `.`; message separator for rendering is ` › `.
- Keep notifications human-readable; payloads should be small to avoid blocking subscribers.
