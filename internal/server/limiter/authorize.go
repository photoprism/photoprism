package limiter

import (
	"golang.org/x/time/rate"
)

// Default authorization rate-limit parameters.
const (
	DefaultAuthorizeInterval = DefaultAuthInterval // average interval between counted requests
	DefaultAuthorizeLimit    = DefaultAuthLimit    // burst limit of counted requests
)

// Authorize limits OAuth authorization requests, failed client checks, client metadata fetches and unknown share links
// per client IP. It is separate from Auth, so these requests cannot affect the authentication of existing sessions.
var Authorize = NewLimit(rate.Every(DefaultAuthorizeInterval), DefaultAuthorizeLimit)
