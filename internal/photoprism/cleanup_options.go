package photoprism

import "github.com/photoprism/photoprism/internal/auth/activity"

// CleanUpOptions controls cleanup worker behavior.
type CleanUpOptions struct {
	Dry   bool
	Actor activity.Actor // Who has started it, to record removed pictures.
}
