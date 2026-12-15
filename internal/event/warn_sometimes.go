package event

import (
	"github.com/sirupsen/logrus"
	"golang.org/x/time/rate"
)

// WarnSometimes logs a message to l at warning level when s runs, and at debug level otherwise, so a failure that
// any caller can repeat on every request is reported once per interval without being dropped.
func WarnSometimes(l Logger, s *rate.Sometimes, format string, args ...any) {
	if l == nil {
		return
	}

	l.Logf(SometimesLevel(s, logrus.WarnLevel), format, args...)
}
