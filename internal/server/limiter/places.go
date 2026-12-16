package limiter

import (
	"time"

	"golang.org/x/time/rate"
)

// Default places rate-limit parameters.
const (
	DefaultPlacesInterval = 500 * time.Millisecond // average interval between place requests
	DefaultPlacesLimit    = 60                     // burst limit of place requests
)

// Places limits place searches and reverse lookups per client network (two per second on average, with a burst
// of 60 by default).
var Places = NewLimit(rate.Every(DefaultPlacesInterval), DefaultPlacesLimit)
