package audit

import (
	"context"
	"errors"
	"slices"
	"time"

	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/status"
)

const (
	// purgeLimit is the time span of entries that a purge removes at most, so that a wrong clock or setting is
	// noticed before all of them are gone.
	purgeLimit = 7 * 24 * time.Hour
	// purgeRows is the number of entries removed in one transaction.
	purgeRows = 1000
	// clockTolerance is how far the time of an entry can be ahead of the clock.
	clockTolerance = 24 * time.Hour
	// purgeInterval is the time after which Daily removes entries again, so that restarts do not lift the limit.
	purgeInterval = 20 * time.Hour
	// DefaultRetentionDays is the retention period in days if none is configured, which is about 6 months.
	DefaultRetentionDays = 183
	// maxRetentionDays limits the retention period, as a longer one does not fit into a duration.
	maxRetentionDays = 36500
)

// ValidRetentionDays returns the retention period in days that applies to a configured value, which is -1 if entries
// are kept forever. Any other value below 1 results in the default, and one above the maximum in the maximum.
func ValidRetentionDays(days int) int {
	switch {
	case days == -1:
		return days
	case days < 1:
		return DefaultRetentionDays
	default:
		return min(days, maxRetentionDays)
	}
}

// RetentionPeriod returns the value of Options.Retention for a configured number of days.
func RetentionPeriod(days int) time.Duration {
	return time.Duration(ValidRetentionDays(days)) * 24 * time.Hour
}

// purgeRange is a range of entries that a purge removes.
type purgeRange struct {
	First, Last uint
	Hash        string // Hash of the last entry.
	Count       uint64
	From, To    time.Time
}

// Purge checks all entries like Check, and then removes those that are older than the retention period, starting with
// the oldest one and at most 7 days of them per call. The entry it writes first lets the remaining ones be checked
// without those that are gone. Entries that were changed since the check are not removed.
func Purge(ctx context.Context, now time.Time) (removed int64, err error) {
	r := current.Load()

	if r == nil {
		return 0, errOff
	}

	r.checkMu.Lock()
	defer r.checkMu.Unlock()

	return r.purge(ctx, now, 0)
}

// Daily checks all entries, and removes expired ones like Purge unless this was done within the last 20 hours. It can
// therefore run after each start as well, and in several servers that share a database. Errors are logged. While recording
// is disabled, it does nothing unless there are expired entries about other things than the log itself.
func Daily(ctx context.Context) error {
	r := current.Load()

	if r == nil {
		return errOff
	}

	return r.daily(ctx)
}

// daily implements Daily. If another check is running, e.g. the one after the start, there is nothing left to do.
func (r *recorder) daily(ctx context.Context) error {
	if !r.checkMu.TryLock() {
		return nil
	}

	defer r.checkMu.Unlock()

	expired, err := true, error(nil)

	if r.opt.Disabled {
		expired, err = r.hasExpired(time.Now())
	}

	if expired {
		_, err = r.purge(ctx, time.Now(), purgeInterval)
	}

	if err != nil && ctx.Err() == nil && r.ctx.Err() == nil {
		event.SystemWarn([]string{"audit", "daily check failed", "%s"}, clean.Error(err))
	}

	return err
}

// hasExpired reports whether there are expired entries about other things than the log itself, so that the entry that a
// purge writes does not lead to another one in the end.
func (r *recorder) hasExpired(now time.Time) (bool, error) {
	if r.opt.Retention <= 0 || !entity.HasDbProvider() {
		return false, nil
	}

	var ids []uint

	err := entity.UnscopedDb().Model(&entity.AuditEvent{}).Where("event_time < ? AND channel <> ?", now.UTC().Add(-r.opt.Retention), activity.ChannelAudit).
		Limit(1).Pluck("id", &ids).Error

	return len(ids) > 0, err
}

// purge checks all entries, and then removes expired ones unless this was done within the interval, for callers that
// hold checkMu. It stops when the recorder is closed.
func (r *recorder) purge(ctx context.Context, now time.Time, interval time.Duration) (removed int64, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(r.ctx, cancel)()

	c, err := r.check(ctx)

	if err != nil || r.opt.Retention <= 0 || c.result.Checked == 0 {
		return 0, err
	}

	db := entity.UnscopedDb()

	// The breaks that were found are among the recorded ones now.
	trail, err := readTrail(db, c.signer)

	if err != nil {
		return 0, err
	}

	// Entries that an interrupted purge has left behind.
	if removed, err = r.removeExpired(ctx, db, &trail, trail.removed); err != nil {
		return removed, err
	} else if trail.purgedWithin(now, interval) {
		return removed, nil
	}

	p, err := findExpired(ctx, db, c.signer, &trail, now.UTC(), r.opt.Retention)

	// Another process that shares the database may have removed entries in the meantime.
	outdated := func(tx *gorm.DB) bool {
		latest, trailErr := readTrail(tx, c.signer)
		return trailErr == nil && latest.purgeID != trail.purgeID
	}

	if errors.Is(err, errChanged) && outdated(db) {
		return removed, nil
	} else if err != nil || p.Count == 0 {
		return removed, err
	}

	it := p.item(r.opt.Retention)
	it.obsolete = outdated

	// A server that is stopping leaves the rest to the next one.
	if err = ctx.Err(); err != nil {
		return removed, err
	} else if err = r.write([]*item{it}); err != nil {
		return removed, err
	} else if !r.isStored(it) {
		return removed, nil
	}

	n, err := r.removeExpired(ctx, db, &trail, p.Last)

	return removed + n, err
}

// removeExpired removes the entries up to the ID last, which an entry has to name before, and logs their number. The
// integrity recovers once the last recorded break is removed.
func (r *recorder) removeExpired(ctx context.Context, db *gorm.DB, trail *auditTrail, last uint) (removed int64, err error) {
	if removed, err = removeEvents(ctx, db, last); removed > 0 {
		event.SystemInfo([]string{"audit", "removed %d entries up to id %d"}, removed, last)
	}

	if err != nil {
		return removed, err
	}

	n := len(trail.breaks)
	trail.breaks = slices.DeleteFunc(trail.breaks, func(b recordedBreak) bool { return b.id <= last })
	r.dropBreaks(n - len(trail.breaks))

	return removed, nil
}

// item returns the entry that is written before the range is removed.
func (p purgeRange) item(retention time.Duration) *item {
	return newItem(activity.Entry{
		Actor:   activity.Actor{Source: activity.SourceSystem},
		Channel: activity.ChannelAudit,
		Action:  activity.ActionCheckpoint,
		Outcome: status.Succeeded,
		Data: map[string]any{
			"first":     p.First,
			"last":      p.Last,
			"hash":      p.Hash,
			"count":     p.Count,
			"from":      p.From.UTC().Format(time.RFC3339),
			"to":        p.To.UTC().Format(time.RFC3339),
			"retention": retentionDays(retention),
		},
	})
}

// retentionDays returns the retention period in days, or -1 if entries are kept forever.
func retentionDays(d time.Duration) int {
	if d <= 0 {
		return -1
	}

	return int(d / (24 * time.Hour))
}

// errChanged is returned if entries do not match the chain although a check has just recorded all breaks.
var errChanged = errors.New("entries were changed since the last check")

// findExpired returns the entries from the oldest one to the last one before the first entry that is kept. An entry
// with a time in the future, or one that does not match its signature, does not end the range, but is removed only if
// older ones follow it.
func findExpired(ctx context.Context, db *gorm.DB, signer Signer, trail *auditTrail, now time.Time, retention time.Duration) (p purgeRange, err error) {
	expired := now.Add(-retention)
	future := now.Add(clockTolerance)

	var (
		first       uint
		count       uint64
		oldest      time.Time
		from, until time.Time
	)

	c := newChainCheck(signer, trail.removed, trail.removedHash)
	c.valid = !inRanges(trail.known(ReasonOrder), trail.removed)

	err = eachEvent(ctx, db, trail.removed+1, func(e entity.AuditEvent, targets []entity.AuditEventTarget) bool {
		c.add(e, targets)

		if count++; count == 1 {
			first = e.ID
		}

		if !c.valid {
			return true
		}

		t := e.EventTime.UTC()

		// The limit follows the oldest time, as the first entry can have a wrong one.
		if oldest.IsZero() || t.Before(oldest) {
			oldest = t
		}

		if from.IsZero() || t.Before(from) {
			from = t
		}

		if t.After(until) {
			until = t
		}

		if t.Before(expired) && t.Before(oldest.Add(purgeLimit)) {
			p = purgeRange{First: first, Last: e.ID, Hash: e.RowHash, Count: count, From: from, To: until}
			return true
		}

		return !t.Before(future)
	})

	if err != nil {
		return purgeRange{}, err
	} else if p.Count > 0 && len(c.finish(trail)) > 0 {
		return purgeRange{}, errChanged
	}

	return p, nil
}

// errNotRemoved is returned if the database reports no error, but the entries still exist.
var errNotRemoved = errors.New("the database has not removed expired entries")

// removeEvents removes the entries up to the ID last with their targets.
func removeEvents(ctx context.Context, db *gorm.DB, last uint) (removed int64, err error) {
	var (
		until uint
		batch int64
	)

	for last > 0 {
		if err = ctx.Err(); err != nil {
			return removed, err
		}

		var ids []uint

		if err = db.Model(&entity.AuditEvent{}).Where("id > 0 AND id <= ?", last).Order("id").Limit(purgeRows).Pluck("id", &ids).Error; err != nil {
			return removed, err
		} else if len(ids) == 0 {
			return removed, nil
		} else if ids[0] <= until {
			return removed - batch, errNotRemoved
		}

		until = ids[len(ids)-1]

		if err = entity.RetryLock("remove audit events", func() error {
			return db.Transaction(func(tx *gorm.DB) error {
				if txErr := tx.Where("event_id <= ?", until).Delete(&entity.AuditEventTarget{}).Error; txErr != nil {
					return txErr
				}

				return tx.Where("id <= ?", until).Delete(&entity.AuditEvent{}).Error
			})
		}); err != nil {
			return removed, err
		}

		batch = int64(len(ids))
		removed += batch
	}

	return removed, nil
}
