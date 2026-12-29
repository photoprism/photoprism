package audit

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"time"

	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
)

const (
	// verifyRows is the number of entries read with one query.
	verifyRows = 500
	// maxBreaks is the number of breaks reported separately, further ones are reported as a single range.
	maxBreaks = 100
)

// Reasons why entries do not match the chain.
const (
	ReasonChanged = "changed" // The content does not match its signature.
	ReasonMissing = "missing" // Entries were removed.
	ReasonOrder   = "order"   // An entry does not follow the one before it.
	ReasonTail    = "tail"    // The last entries were removed.
	ReasonHead    = "head"    // The head row or file is missing, damaged, or was reset.
	ReasonKey     = "key"     // An entry was signed with another key.
)

// Break is a range of entries that does not match the chain. The IDs are 0 if no entry is known to be affected.
type Break struct {
	First, Last uint
	Reason      string
}

// Result reports the outcome of a check that could read the database.
type Result struct {
	Checked  uint64  // Entries checked.
	New      []Break // Breaks that are not recorded yet.
	Recorded []Break // Breaks from entries that record one.
	Restores []Break // Ranges lost by a restore or reset, from the entries that record it.
	Unclean  int     // Starts that follow no stop.
	Lost     uint64  // Entries that could not be written, from the entries that record it.
}

// Verify checks the signatures and the order of all entries without changing anything. An error means that they
// could not be checked, which is not a break.
func Verify(ctx context.Context) (Result, error) {
	r := current.Load()

	if r == nil {
		return Result{}, errOff
	}

	c, err := r.verify(ctx)

	return c.result, err
}

// Check verifies all entries, records breaks that were not recorded yet, and updates the integrity status.
func Check(ctx context.Context) (Result, error) {
	r := current.Load()

	if r == nil {
		return Result{}, errOff
	}

	r.checkMu.Lock()
	defer r.checkMu.Unlock()

	c, err := r.check(ctx)

	return c.result, err
}

// errOff is returned if recording is not switched on.
var errOff = errors.New("recording is not enabled")

// check implements Check for callers that hold checkMu.
func (r *recorder) check(ctx context.Context) (c *chainCheck, err error) {
	if c, err = r.verify(ctx); err != nil {
		return c, err
	}

	var items []*item

	heads := 0

	for _, b := range c.result.New {
		event.SystemError([]string{"audit", "found break", "%s", "entries %d to %d"}, b.Reason, b.First, b.Last)

		// The next write notices and records what differs from the head, also if it has no entries.
		if b.Reason == ReasonHead || b.Reason == ReasonTail {
			heads++
		} else {
			items = append(items, b.item(activity.ActionBreak, nil))
		}
	}

	// The breaks are recorded at once, so that nothing that follows a check can remove them first. If this fails, the
	// recording status reports it, and the next check finds them again.
	if len(c.result.New) > 0 {
		_ = r.write(items)
	}

	// Breaks that writers have recorded after the last entry that was checked count as well.
	r.setBreaks(len(c.trail.breaks)+len(items)+max(heads, r.breaksAfter(c.last)), c.result.Checked)

	return c, nil
}

// setBreaks updates the integrity status after a check of the number of entries that found n breaks.
func (r *recorder) setBreaks(n int, entries uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.status.Checked = true
	r.status.Entries = entries
	r.status.LastCheck = time.Now().UTC()
	r.status.Breaks = uint64(n) //nolint:gosec // not negative
	r.status.Integrity = n == 0
}

// dropBreaks updates the integrity status after the entries that record n breaks were removed.
func (r *recorder) dropBreaks(n int) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.status.Breaks -= min(uint64(n), r.status.Breaks) //nolint:gosec // not negative
	r.status.Integrity = r.status.Breaks == 0
}

// item returns the entry that records a range of entries, with other details.
func (b Break) item(action activity.Action, data map[string]any) *item {
	e := activity.Entry{
		Actor:    activity.Actor{Source: activity.SourceSystem},
		Channel:  activity.ChannelAudit,
		Action:   action,
		Outcome:  status.Failed,
		Severity: level.Error,
		Data:     map[string]any{},
	}

	if action != activity.ActionBreak {
		e.Outcome, e.Severity = status.Succeeded, level.Warning
	}

	for name, v := range data {
		if v != "" {
			e.Data[name] = v
		}
	}

	if b.Reason != "" {
		e.Data["reason"] = b.Reason
	}

	if b.Last > 0 {
		e.Data["first"], e.Data["last"] = b.First, b.Last
	}

	return newItem(e)
}

// recordedBreak is a break with the ID of the entry that records it.
type recordedBreak struct {
	Break
	id uint
}

// auditTrail holds what the entries about the log itself say. Only those with a valid signature count.
type auditTrail struct {
	removed     uint      // ID of the last entry removed by retention.
	removedHash string    // Hash of that entry.
	purgeID     uint      // ID of the last entry that records a removal by retention.
	purged      time.Time // Time of that entry.
	breaks      []recordedBreak
	restores    []Break
	lost        uint64 // Number of lost entries.
}

// add adds an entry with a valid signature.
func (a *auditTrail) add(e entity.AuditEvent) {
	var data struct {
		First  uint   `json:"first"`
		Last   uint   `json:"last"`
		Hash   string `json:"hash"`
		Reason string `json:"reason"`
	}

	// The first and last values of a gap are times.
	if activity.Action(e.Action) == activity.ActionGap {
		var lost struct {
			Count uint64 `json:"count"`
		}

		if json.Unmarshal(e.Data, &lost) == nil && activity.Channel(e.Channel) == activity.ChannelAudit {
			a.lost += lost.Count
		}

		return
	}

	// Without ranges, the data can be empty.
	if activity.Channel(e.Channel) != activity.ChannelAudit || len(e.Data) > 0 && json.Unmarshal(e.Data, &data) != nil {
		return
	}

	switch b := (Break{First: data.First, Last: data.Last, Reason: data.Reason}); activity.Action(e.Action) {
	case activity.ActionCheckpoint:
		if e.ID > a.purgeID {
			a.purgeID, a.purged = e.ID, e.EventTime.UTC()
		}

		// Checkpoints of two servers may not be in order.
		if data.Last > a.removed {
			a.removed, a.removedHash = data.Last, data.Hash
		}
	case activity.ActionBreak:
		a.breaks = append(a.breaks, recordedBreak{Break: b, id: e.ID})
	case activity.ActionRestore, activity.ActionReset:
		a.restores = append(a.restores, Break{First: data.First, Last: data.Last, Reason: e.Action})
	}
}

// purgedWithin reports whether retention has removed entries within the interval. A time ahead of the clock counts only
// within the tolerance, as it is wrong otherwise and would stop the retention.
func (a *auditTrail) purgedWithin(now time.Time, interval time.Duration) bool {
	age := now.Sub(a.purged)

	return a.purgeID > 0 && interval > 0 && age < interval && age > -clockTolerance
}

// known returns the ranges in which breaks with the reason are not reported again. A restore explains only that
// entries are missing.
func (a *auditTrail) known(reason string) []Break {
	result := make([]Break, 0, len(a.breaks)+len(a.restores))

	for _, b := range a.breaks {
		result = append(result, b.Break)
	}

	if reason == ReasonMissing || reason == ReasonTail {
		result = append(result, a.restores...)
	}

	return result
}

// readTrail reads the entries about the log itself.
func readTrail(db *gorm.DB, signer Signer) (result auditTrail, err error) {
	var events []entity.AuditEvent

	if err = db.Select(eventColumns()).Where("channel = ?", activity.ChannelAudit).
		Where("action IN (?)", []activity.Action{activity.ActionBreak, activity.ActionCheckpoint, activity.ActionRestore, activity.ActionReset}).
		Order("id").Find(&events).Error; err != nil {
		return result, err
	}

	for _, e := range events {
		if validHash(signer, e, nil) {
			result.add(e)
		}
	}

	return result, nil
}

// verify opens the key and checks all entries.
func (r *recorder) verify(ctx context.Context) (c *chainCheck, err error) {
	c = &chainCheck{}

	if !entity.HasDbProvider() {
		return c, errors.New("no database")
	}

	db := entity.UnscopedDb()

	if c.signer, err = r.openSigner(false); err != nil {
		// Without entries, there is no key either.
		if signed, dbErr := hasSigned(db); dbErr != nil {
			return c, dbErr
		} else if _, statErr := os.Lstat(headFileName(r.opt.KeysPath)); signed || !errors.Is(statErr, os.ErrNotExist) {
			return c, err
		}

		return c, nil
	}

	if c, err = r.verifyChain(ctx, db, c.signer); err != nil || len(c.result.New) == 0 {
		return c, err
	}

	// The tables may be replaced while they are read, so breaks are confirmed while no other process can do that.
	unlock, err := r.lockHeadFile(lockTimeout)

	if err != nil {
		return c, err
	}

	defer unlock()

	return r.verifyChain(ctx, db, c.signer)
}

// hole is a range of IDs without entries.
type hole struct {
	Break
	next string // Hash that the entry after the range names as the one before it.
}

// chainCheck compares entries in the order of their IDs.
type chainCheck struct {
	signer  Signer
	last    uint   // ID of the previous entry.
	hash    string // Hash stored for the previous entry.
	valid   bool   // The previous entry matches its signature.
	started bool   // A start entry was not followed by a stop entry yet.
	issues  []Break
	holes   []hole
	trail   auditTrail
	result  Result
}

// newChainCheck returns a check that starts after the entry with the ID and hash.
func newChainCheck(signer Signer, last uint, hash string) *chainCheck {
	return &chainCheck{signer: signer, last: last, hash: hash, valid: true}
}

// add checks an entry with its targets.
func (c *chainCheck) add(e entity.AuditEvent, targets []entity.AuditEventTarget) {
	c.result.Checked++

	valid := validHash(c.signer, e, targets)
	missing := e.ID > c.last+1

	switch {
	case !valid && e.KeyID != c.signer.KeyID():
		c.report(e.ID, e.ID, ReasonKey)
	case !valid:
		c.report(e.ID, e.ID, ReasonChanged)
	case !missing && c.valid && e.PrevHash != c.hash:
		// If the previous entry was changed, its stored hash is reported with it.
		c.report(e.ID, e.ID, ReasonOrder)
	}

	if missing {
		c.holes = append(c.holes, hole{Break: Break{First: c.last + 1, Last: e.ID - 1, Reason: ReasonMissing}, next: e.PrevHash})
	}

	if valid && activity.Channel(e.Channel) == activity.ChannelAudit {
		c.trail.add(e)

		switch activity.Action(e.Action) {
		case activity.ActionStart:
			if c.started {
				c.result.Unclean++
			}

			c.started = true
		case activity.ActionStop, activity.ActionRestore, activity.ActionReset:
			c.started = false
		}
	}

	c.last, c.hash, c.valid = e.ID, e.RowHash, valid
}

// skipRemoved ignores entries that a purge has removed while they were read, possibly without their targets. The purge
// has checked them itself.
func (c *chainCheck) skipRemoved(db *gorm.DB) error {
	trail, err := readTrail(db, c.signer)

	if err != nil {
		return err
	} else if trail.removed > c.trail.removed {
		c.trail.removed, c.trail.removedHash = trail.removed, trail.removedHash
	}

	if !slices.ContainsFunc(c.issues, func(b Break) bool { return b.Last <= c.trail.removed }) {
		return nil
	}

	var ids []uint

	if err = db.Model(&entity.AuditEvent{}).Where("id <= ?", c.trail.removed).Pluck("id", &ids).Error; err != nil {
		return err
	}

	found := make(map[uint]bool, len(ids))

	for _, id := range ids {
		found[id] = true
	}

	c.issues = slices.DeleteFunc(c.issues, func(b Break) bool { return b.Last <= c.trail.removed && !found[b.Last] })

	return nil
}

// report adds a break.
func (c *chainCheck) report(first, last uint, reason string) {
	c.issues = append(c.issues, Break{First: first, Last: last, Reason: reason})
}

// finish returns the breaks that neither the retention nor the entries about the log itself explain.
func (c *chainCheck) finish(trail *auditTrail) []Break {
	breaks := c.issues

	for _, h := range c.holes {
		if h.Last > trail.removed {
			breaks = append(breaks, Break{First: max(h.First, trail.removed+1), Last: h.Last, Reason: h.Reason})
		} else if h.Last == trail.removed && h.next != trail.removedHash && !inRanges(trail.known(ReasonOrder), h.Last) {
			// If the last removed entry was changed, its stored hash was reported with it.
			breaks = append(breaks, Break{First: h.Last + 1, Last: h.Last + 1, Reason: ReasonOrder})
		}
	}

	return newBreaks(breaks, trail)
}

// verifyChain checks all entries, and compares the last one with the head.
func (r *recorder) verifyChain(ctx context.Context, db *gorm.DB, signer Signer) (c *chainCheck, err error) {
	c = newChainCheck(signer, 0, "")

	if err = eachEvent(ctx, db, 0, func(e entity.AuditEvent, targets []entity.AuditEventTarget) bool {
		c.add(e, targets)
		return true
	}); err != nil {
		return c, err
	}

	// Entries may have been removed by retention while they were read.
	if err = c.skipRemoved(db); err != nil {
		return c, err
	}

	if err = c.checkHead(r, db); err != nil {
		return c, err
	}

	c.result.New = c.finish(&c.trail)
	c.result.Lost = c.trail.lost
	c.result.Restores = append(slices.Clone(c.trail.restores), c.result.Restores...)

	for _, b := range c.trail.breaks {
		c.result.Recorded = append(c.result.Recorded, b.Break)
	}

	return c, nil
}

// eachEvent calls f for the entries from the ID first with their targets, until it returns false.
func eachEvent(ctx context.Context, db *gorm.DB, first uint, f func(e entity.AuditEvent, targets []entity.AuditEventTarget) bool) error {
	for next := true; next; {
		if err := ctx.Err(); err != nil {
			return err
		}

		var events []entity.AuditEvent

		if err := db.Select(eventColumns()).Where("id >= ?", first).Order("id").Limit(verifyRows).Find(&events).Error; err != nil {
			return err
		} else if len(events) == 0 {
			return nil
		}

		if err := eachTargets(db.Where("event_id BETWEEN ? AND ?", events[0].ID, events[len(events)-1].ID), events, func(e entity.AuditEvent, targets []entity.AuditEventTarget) {
			next = next && f(e, targets)
		}); err != nil {
			return err
		}

		first = events[len(events)-1].ID + 1
	}

	return nil
}

// eachTargets calls f for each entry with its targets, which are read one entry at a time, as they can be large. The
// entries are sorted by ID, and stmt has a condition that includes their targets.
func eachTargets(stmt *gorm.DB, events []entity.AuditEvent, f func(e entity.AuditEvent, targets []entity.AuditEventTarget)) error {
	rows, err := stmt.Model(&entity.AuditEventTarget{}).Select("event_id", "target_uid", "changes").Order("event_id").Rows()

	if err != nil {
		return err
	}

	defer rows.Close()

	var next entity.AuditEventTarget

	found := false

	// read moves to the next target. One without changes has none or NULL, depending on how it was written.
	read := func() error {
		next = entity.AuditEventTarget{}

		if found = rows.Next(); !found {
			return rows.Err()
		}

		return rows.Scan(&next.EventID, &next.TargetUID, (*[]byte)(&next.Changes))
	}

	if err = read(); err != nil {
		return err
	}

	for _, e := range events {
		var targets []entity.AuditEventTarget

		for found && next.EventID <= e.ID {
			if next.EventID == e.ID {
				targets = append(targets, next)
			}

			if err = read(); err != nil {
				return err
			}
		}

		f(e, targets)
	}

	return nil
}

// checkHead compares the last entry with the head file and the head row.
func (c *chainCheck) checkHead(r *recorder, db *gorm.DB) error {
	// The row is read after the entries, so it names the last one of them, or one that was added since.
	h, err := r.compareHeads(c.signer)

	if err != nil {
		return err
	}

	if h.head.EventID >= c.last {
		if found, foundErr := hasEvent(db, h.head.EventID, h.head.RowHash); foundErr != nil {
			return foundErr
		} else if found {
			h.lastID, h.lastHash = h.head.EventID, h.head.RowHash
		}
	}

	if !h.isKey() {
		return unavailableError("entries were signed with key %s, not with %s", clean.DisplayRunes(h.head.KeyID, 16), h.keyID)
	} else if err = h.findFile(db, c.signer); err != nil {
		return err
	}

	b, ok := h.compare()

	switch {
	case ok:
	case h.file.Marker != nil:
		// The restore was not recorded yet.
		c.result.Restores = append(c.result.Restores, Break{First: b.First, Last: b.Last, Reason: string(h.file.Marker.Action)})
	default:
		c.issues = append(c.issues, b)
	}

	return nil
}

// newBreaks returns the parts of the breaks that are not in a known range, with neighboring ones of the same reason
// joined. Breaks without a range are kept once.
func newBreaks(breaks []Break, trail *auditTrail) (result []Break) {
	var ranges []Break

	for _, b := range breaks {
		known := trail.known(b.Reason)

		if b.Last > 0 {
			ranges = append(ranges, subtractRanges(b, known)...)
		} else if !slices.Contains(result, b) && (b.Reason == ReasonHead || !slices.Contains(known, b)) {
			// A head that does not match is corrected when it is recorded, so it is a new one.
			result = append(result, b)
		}
	}

	slices.SortFunc(ranges, func(a, b Break) int {
		return cmp.Or(cmp.Compare(a.First, b.First), cmp.Compare(a.Last, b.Last))
	})

	var joined []Break

	for _, b := range ranges {
		if n := len(joined); n > 0 && b.First <= joined[n-1].Last+1 &&
			(b.Reason == joined[n-1].Reason || b.Last <= joined[n-1].Last) {
			joined[n-1].Last = max(joined[n-1].Last, b.Last)
		} else {
			joined = append(joined, b)
		}
	}

	if len(joined) > maxBreaks {
		joined[maxBreaks-1].Last = joined[len(joined)-1].Last
		joined = joined[:maxBreaks]
	}

	return append(result, joined...)
}

// subtractRanges returns the parts of a range that are in none of the known ones.
func subtractRanges(b Break, known []Break) []Break {
	result := []Break{b}

	for _, k := range known {
		if k.Last == 0 {
			continue
		}

		var rest []Break

		for _, part := range result {
			if k.Last < part.First || k.First > part.Last {
				rest = append(rest, part)
				continue
			}

			if part.First < k.First {
				rest = append(rest, Break{First: part.First, Last: k.First - 1, Reason: part.Reason})
			}

			if part.Last > k.Last {
				rest = append(rest, Break{First: k.Last + 1, Last: part.Last, Reason: part.Reason})
			}
		}

		result = rest
	}

	return result
}

// inRanges reports whether the ID is in one of the ranges.
func inRanges(ranges []Break, id uint) bool {
	return slices.ContainsFunc(ranges, func(b Break) bool { return b.Last > 0 && id >= b.First && id <= b.Last })
}
