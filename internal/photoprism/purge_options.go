package photoprism

import (
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/fs"
)

// PurgeOptions controls behavior of the purge worker.
type PurgeOptions struct {
	Path   string
	Ignore fs.Done
	Dry    bool
	Hard   bool
	Force  bool
	Actor  activity.Actor // Who has started it, to record permanently removed pictures.
}
