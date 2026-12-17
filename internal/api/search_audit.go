package api

import (
	"golang.org/x/time/rate"

	"github.com/photoprism/photoprism/internal/event"
)

// albumsSearchWarning, photosSearchWarning and placesSearchWarning limit the audit warnings about failed searches and
// invalid search forms to one per interval and resource, since any session that may search can send one per request.
var (
	albumsSearchWarning = &rate.Sometimes{Interval: event.RateLimitWarnInterval}
	photosSearchWarning = &rate.Sometimes{Interval: event.RateLimitWarnInterval}
	placesSearchWarning = &rate.Sometimes{Interval: event.RateLimitWarnInterval}
)
