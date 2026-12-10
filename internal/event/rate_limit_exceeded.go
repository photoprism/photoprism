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
// most once per RateLimitWarnInterval for each endpoint and at debug level otherwise, or as a system message where
// audit logs are not enabled. The endpoint must be a constant name, since each one keeps a throttle.
func RateLimitExceeded(clientIp, endpoint string, details ...string) {
	s, ok := rateLimitWarnings.Load(endpoint)

	if !ok {
		s, _ = rateLimitWarnings.LoadOrStore(endpoint, &rate.Sometimes{Interval: RateLimitWarnInterval})
	}

	level := logrus.DebugLevel

	s.(*rate.Sometimes).Do(func() { level = logrus.WarnLevel })

	// A system message names its category first and passes the address as an argument.
	audit := auditEnabled()
	ev, args := []string{clientIp, "%s"}, []any{endpoint}

	if !audit {
		ev, args = []string{"limiter", "%s", "%s"}, []any{clientIp, endpoint}
	}

	for _, d := range details {
		ev, args = append(ev, "%s"), append(args, d)
	}

	ev = append(ev, status.RateLimited)

	if audit {
		Audit(level, ev, args...)
	} else {
		System(level, ev, args...)
	}
}

// auditEnabled reports whether audit events are logged, which an edition turns on by replacing the dummy logger.
func auditEnabled() bool {
	if AuditLog == nil {
		return false
	}

	_, isDummy := AuditLog.(*dummy.Logger)

	return !isDummy
}

// ResetRateLimitWarnings lets the next refusal of every endpoint be recorded as a warning again, as in tests.
func ResetRateLimitWarnings() {
	rateLimitWarnings.Clear()
}
