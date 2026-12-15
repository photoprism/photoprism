package event

import (
	"golang.org/x/time/rate"
)

// WarnSometimes logs a message to l at warning level when s runs, and at debug level otherwise, so a failure that
// any caller can repeat on every request is reported once per interval without being dropped.
func WarnSometimes(l Logger, s *rate.Sometimes, format string, args ...any) {
	if l == nil {
		return
	}

	warn := false

	if s != nil {
		s.Do(func() { warn = true })
	}

	if warn {
		l.Warnf(format, args...)
	} else {
		l.Debugf(format, args...)
	}
}
