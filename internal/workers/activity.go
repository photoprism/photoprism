package workers

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/event"
)

// activityAttempts is the number of times that a check of the audit events is tried.
const activityAttempts = 3

var (
	// activityRetry is the time after which a check of the audit events that has failed is tried again.
	activityRetry = time.Hour
	// checkActivity checks the audit events and removes expired ones, replaced in tests.
	checkActivity = audit.Daily
	// cancelActivity stops a check that is running.
	cancelActivity context.CancelFunc = func() {}
)

// activitySchedule returns the cron expression for the daily check of the audit events, at a random time between 1 and
// 5 o'clock, as several instances can share a database server.
func activitySchedule() string {
	return fmt.Sprintf("%d %d * * *", rand.IntN(60), 1+rand.IntN(4)) //nolint:gosec // non-cryptographic randomness for scheduling
}

// scheduleActivity schedules the daily check of the audit events if they are recorded. If recording is disabled, it removes
// expired ones, now as well, since audit.Start does nothing then.
func scheduleActivity() error {
	if !audit.Configured() {
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancelActivity = cancel

	if audit.Disabled() {
		go event.Safe(func() { RunActivityCheck(ctx) })
	}

	return NewJob("audit", activitySchedule(), func() { event.Safe(func() { RunActivityCheck(ctx) }) })
}

// RunActivityCheck checks the audit events and removes expired ones, and tries again later if this fails, e.g. while the
// database is not available.
func RunActivityCheck(ctx context.Context) {
	for i := 1; ; i++ {
		if err := checkActivity(ctx); err == nil || i == activityAttempts {
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(activityRetry):
		}
	}
}
