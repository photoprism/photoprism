package event

import (
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/pkg/log/dummy"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// RateLimitWarnInterval is how often RateLimitExceeded records a refusal of the same endpoint as a warning.
const RateLimitWarnInterval = time.Minute

// rateLimitWarnings holds a rate.Sometimes per endpoint name; the names are constants, so it stays small.
var rateLimitWarnings sync.Map

// RateLimitExceeded records that a request from clientIp to endpoint was refused over a rate limit, as a warning at
// most once per RateLimitWarnInterval for each endpoint and at debug level otherwise, in the system log where audit
// logs are not enabled. The endpoint must be a constant name, since each one keeps a throttle.
func RateLimitExceeded(clientIp, endpoint string, details ...string) {
	level := throttledLevel(endpoint)

	ev, args := []string{clientIp, "%s"}, []any{endpoint}

	for _, d := range details {
		ev, args = append(ev, "%s"), append(args, d)
	}

	auditOrSystem(level, append(ev, status.RateLimited), args...)
}

// HostNotAllowed records that a request from clientIp named a host the server does not answer for, as a warning
// at most once per RateLimitWarnInterval and at debug level otherwise, in the system log where audit logs are not
// enabled. The host is printed as it is, so the caller cleans it.
func HostNotAllowed(clientIp, host string) {
	auditOrSystem(throttledLevel("host not allowed"), []string{clientIp, "host %s", status.Denied}, host)
}

// CrossSiteRefused records that a request from clientIp to endpoint was refused because the browser marked it as
// cross-site, as a warning at most once per RateLimitWarnInterval for each endpoint and at debug level otherwise, in
// the system log where audit logs are not enabled. The endpoint must be a constant name, since each one keeps a throttle.
func CrossSiteRefused(clientIp, endpoint string) {
	auditOrSystem(throttledLevel("cross-site "+endpoint), []string{clientIp, "%s", "cross-site request", status.Denied}, endpoint)
}

// AuditThrottled records an audit entry as a warning at most once per RateLimitWarnInterval for the name, and at
// debug level otherwise. The name must be a constant, since each one keeps a throttle.
func AuditThrottled(name string, ev []string, args ...any) {
	Audit(throttledLevel("audit "+name), ev, args...)
}

// throttledLevel returns the warning level the first time and then once per RateLimitWarnInterval for the name,
// and the debug level otherwise.
func throttledLevel(name string) logrus.Level {
	s, ok := rateLimitWarnings.Load(name)

	if !ok {
		s, _ = rateLimitWarnings.LoadOrStore(name, &rate.Sometimes{Interval: RateLimitWarnInterval})
	}

	level := logrus.DebugLevel

	s.(*rate.Sometimes).Do(func() { level = logrus.WarnLevel })

	return level
}

// auditOrSystem records an audit entry where audit logs are enabled, and writes the line once, see auditOnce.
func auditOrSystem(level logrus.Level, ev []string, args ...any) {
	auditOnce(auditEnabled(), level, ev, args...)
}

// auditOnce calls Audit if record is true and writes the same line, prefix included, to the system log when the
// audit logger does not print it, so it appears at most once and one parser reads it in every edition.
func auditOnce(record bool, level logrus.Level, ev []string, args ...any) {
	if len(ev) == 0 {
		return
	}

	if record {
		Audit(level, ev, args...)
	}

	if auditPrints(level) || SystemLog == nil {
		return
	}

	SystemLog.Log(level, AuditPrefix+Format(ev, args...))
}

// auditPrints reports whether Audit prints an entry of the level, which needs an enabled audit logger that admits it.
func auditPrints(level logrus.Level) bool {
	l := AuditLog

	return auditLogger(l) && l.IsLevelEnabled(level)
}

// auditEnabled reports whether audit events are logged, which an edition turns on by replacing the dummy logger.
func auditEnabled() bool {
	return auditLogger(AuditLog)
}

// auditLogger reports whether l is an audit logger that prints, which neither nil nor the dummy logger does.
func auditLogger(l Logger) bool {
	if l == nil {
		return false
	}

	_, isDummy := l.(*dummy.Logger)

	return !isDummy
}

// ResetRateLimitWarnings lets the next refusal of every endpoint be recorded as a warning again, as in tests.
func ResetRateLimitWarnings() {
	rateLimitWarnings.Clear()
}
