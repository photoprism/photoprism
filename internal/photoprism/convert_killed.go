package photoprism

import (
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/proc"
)

// convertKilledWarning limits the warnings about converters that ended by a SIGKILL.
var convertKilledWarning = &rate.Sometimes{Interval: event.RateLimitWarnInterval}

func init() {
	proc.Killed = logConverterKilled
}

// logConverterKilled logs that the named converter ended by a SIGKILL that PhotoPrism did not send, as a warning
// at most once per interval and at debug level otherwise.
func logConverterKilled(name string) {
	event.WarnSometimes(log, convertKilledWarning, "convert: %s was stopped by the system and may have run out of memory", name)
}
