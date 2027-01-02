package workers

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-co-op/gocron/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
)

// replaceActivityCheck replaces the check of the audit events until the test ends.
func replaceActivityCheck(t *testing.T, retry time.Duration, f func(ctx context.Context) error) {
	t.Helper()

	previous, delay := checkActivity, activityRetry
	checkActivity, activityRetry = f, retry

	t.Cleanup(func() { checkActivity, activityRetry = previous, delay })
}

func TestActivitySchedule(t *testing.T) {
	for range 200 {
		assert.Regexp(t, `^[1-5]?[0-9] [1-4] \* \* \*$`, activitySchedule())
	}
}

func TestScheduleActivity(t *testing.T) {
	scheduler, err := gocron.NewScheduler()
	require.NoError(t, err)

	previous := Scheduler
	Scheduler = scheduler

	t.Cleanup(func() {
		_ = scheduler.Shutdown()
		Scheduler = previous
		cancelActivity = func() {}
		delete(Jobs, "audit")
	})

	t.Run("Off", func(t *testing.T) {
		require.False(t, audit.Enabled())
		require.NoError(t, scheduleActivity())
		assert.NotContains(t, Jobs, "audit")
	})
	t.Run("OtherRecorder", func(t *testing.T) {
		activity.SetRecorder(func(activity.Event) {})
		t.Cleanup(func() { activity.SetRecorder(nil) })
		require.NoError(t, scheduleActivity())
		assert.NotContains(t, Jobs, "audit")
	})
	t.Run("Disabled", func(t *testing.T) {
		activitytest.Start(t).SetDisabled(true)

		done := make(chan struct{})
		replaceActivityCheck(t, time.Hour, func(ctx context.Context) error {
			<-ctx.Done()
			close(done)
			return nil
		})
		require.NoError(t, scheduleActivity())
		assert.Contains(t, Jobs, "audit")
		cancelActivity()

		// Nothing else removes expired entries after the start. The check stops with the workers.
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("the check did not run")
		}

		delete(Jobs, "audit")
	})
	t.Run("On", func(t *testing.T) {
		activitytest.Start(t)

		done := make(chan error, 1)

		replaceActivityCheck(t, time.Hour, func(ctx context.Context) error {
			<-ctx.Done()
			done <- ctx.Err()
			return ctx.Err()
		})

		require.NoError(t, scheduleActivity())
		require.Contains(t, Jobs, "audit")

		// The job runs the check, which stops with the workers.
		scheduler.Start()
		require.NoError(t, Jobs["audit"].RunNow())
		cancelActivity()

		select {
		case err := <-done:
			assert.ErrorIs(t, err, context.Canceled)
		case <-time.After(10 * time.Second):
			t.Fatal("the check did not run")
		}

		// The job has ended before the function it calls is restored.
		require.NoError(t, scheduler.StopJobs())
	})
}

func TestRunActivityCheck(t *testing.T) {
	failed := errors.New("test")

	t.Run("Success", func(t *testing.T) {
		n := 0
		replaceActivityCheck(t, time.Millisecond, func(context.Context) error { n++; return nil })
		RunActivityCheck(context.Background())
		assert.Equal(t, 1, n)
	})
	t.Run("Retry", func(t *testing.T) {
		n := 0
		replaceActivityCheck(t, time.Millisecond, func(context.Context) error {
			if n++; n == 1 {
				return failed
			}

			return nil
		})
		RunActivityCheck(context.Background())
		assert.Equal(t, 2, n)
	})
	t.Run("GiveUp", func(t *testing.T) {
		n := 0
		replaceActivityCheck(t, time.Millisecond, func(context.Context) error { n++; return failed })
		RunActivityCheck(context.Background())
		assert.Equal(t, activityAttempts, n)
	})
	t.Run("Canceled", func(t *testing.T) {
		n := 0
		ctx, cancel := context.WithCancel(context.Background())
		replaceActivityCheck(t, time.Hour, func(context.Context) error { n++; cancel(); return failed })
		RunActivityCheck(ctx)
		assert.Equal(t, 1, n)
	})
}

// TestStart_Activity checks that the check is scheduled with the workers and stops with them.
func TestStart_Activity(t *testing.T) {
	previous := Scheduler

	t.Cleanup(func() {
		Scheduler = previous
		cancelActivity = func() {}

		for _, name := range []string{"audit", "backup", "index", "vision"} {
			delete(Jobs, name)
		}
	})

	activitytest.Start(t)

	started, stopped := make(chan struct{}), make(chan struct{})

	replaceActivityCheck(t, time.Hour, func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	})

	conf := config.NewMinimalTestConfig(t.TempDir())
	conf.Options().WakeupInterval = config.MaxWakeupInterval

	Start(conf)
	require.Contains(t, Jobs, "audit")
	require.NoError(t, Jobs["audit"].RunNow())

	// wait fails unless the channel is closed soon.
	wait := func(c chan struct{}, msg string) {
		select {
		case <-c:
		case <-time.After(10 * time.Second):
			t.Fatal(msg)
		}
	}

	wait(started, "the check did not start")
	Shutdown()
	wait(stopped, "the check did not stop")
}
