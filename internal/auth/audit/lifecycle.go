package audit

import (
	"errors"
	"os"
	"time"

	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/log/status"
)

// systemItem returns an entry about the log itself.
func systemItem(action activity.Action, data map[string]any) *item {
	return newItem(activity.Entry{
		Actor:   activity.Actor{Source: activity.SourceSystem},
		Channel: activity.ChannelAudit,
		Action:  action,
		Outcome: status.Succeeded,
		Data:    data,
	})
}

// start starts the writer of a server, records the start, and runs the daily check in the background, as a server that is
// not up at night has no other. An error is reported by the recording status, and the writer tries again.
func (r *recorder) start() error {
	if err := r.setRunning(); err != nil {
		return err
	}

	err := r.startupCheck()

	if err != nil {
		r.failed(err)
	}

	r.record(systemItem(activity.ActionStart, map[string]any{"retention": retentionDays(r.opt.Retention), "readonly": r.opt.ReadOnly}))

	go func() {
		defer close(r.done)

		r.run()
		r.stop()
	}()

	r.background.Go(func() { event.Safe(func() { _ = r.daily(r.ctx) }) })

	return err
}

// startupCheck opens the key, which is created if nothing was signed yet, and checks that the tables can be read.
func (r *recorder) startupCheck() error {
	if !entity.HasDbProvider() {
		return unavailableError("no database")
	} else if err := fs.MkdirAll(r.opt.KeysPath); err != nil {
		return unavailableError("failed to create the keys folder (%w)", err)
	}

	signer, err := r.openSigner(true)

	if err != nil {
		return err
	}

	h, err := r.compareHeads(signer)

	if err != nil {
		return err
	} else if !h.isKey() {
		return r.wrongKey(h.head.KeyID, signer)
	}

	return entity.UnscopedDb().Select("event_id").Limit(1).Find(&[]entity.AuditEventTarget{}).Error
}

// stop records that the server has stopped, unless close has given up waiting.
func (r *recorder) stop() {
	it := systemItem(activity.ActionStop, nil)

	for !r.isAbandoned() {
		if err := r.write([]*item{it}); err == nil || !unavailable(err) {
			break
		}

		time.Sleep(retryDelay)
	}

	r.saveGap()
}

// isAbandoned reports whether close has given up waiting for the writer.
func (r *recorder) isAbandoned() bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.abandoned
}

// Replace announces that the tables are about to be replaced by a restore or removed by a reset, so that the entries
// that are gone afterwards are not mistaken for a break. No other process can write entries until the returned function
// is called with the outcome. If the announcement fails, this is logged, and the tables can be replaced nevertheless. While
// recording is disabled, it is recorded once recording is enabled again.
func Replace(action activity.Action) (done func(err error)) {
	r := current.Load()

	if r == nil {
		return func(error) {}
	}

	signer, err := r.openSigner(false)

	if err != nil && r.opt.Disabled && errors.Is(err, os.ErrNotExist) && !fs.FileExists(headFileName(r.opt.KeysPath)) {
		// Nothing was recorded with this keys folder.
		return func(error) {}
	} else if err != nil {
		return r.replaceUnsigned(action, err)
	}

	// Breaks from before are recorded as such, and an outdated head file is updated. This fails if there are no tables.
	if !r.opt.Disabled && hasTables(entity.UnscopedDb()) {
		_ = r.write(nil)
	}

	unlock, err := r.lockHeadFile(lockTimeout)

	if err == nil {
		if err = r.announce(signer, action); err != nil {
			unlock()
		}
	}

	if err != nil {
		event.SystemWarn([]string{"audit", "failed to announce a %s", "%s"}, string(action), clean.Error(err))
		return func(error) {}
	}

	return func(replaceErr error) {
		defer unlock()

		if replaceErr != nil {
			r.withdraw(signer)
		}
	}
}

// hasTables reports whether the tables exist.
func hasTables(db *gorm.DB) bool {
	return db.Migrator().HasTable(&entity.AuditEvent{}) && db.Migrator().HasTable(&entity.AuditEventHead{})
}

// replaceUnsigned returns the function that Replace returns if the key cannot be opened. If it is missing, nothing is
// left that was signed after a reset, so the head file is removed and the server starts with a new key.
func (r *recorder) replaceUnsigned(action activity.Action, reason error) (done func(err error)) {
	if action != activity.ActionReset || !errors.Is(reason, os.ErrNotExist) {
		event.SystemWarn([]string{"audit", "failed to announce a %s", "%s"}, string(action), clean.Error(reason))
		return func(error) {}
	}

	return func(err error) {
		if err != nil {
			return
		} else if signed, signedErr := hasSigned(entity.UnscopedDb()); signedErr != nil || signed {
			return
		}

		if removeErr := os.Remove(headFileName(r.opt.KeysPath)); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			event.SystemWarn([]string{"audit", "failed to remove the head file", "%s"}, clean.Error(removeErr))
		} else {
			event.SystemWarn([]string{"audit", "removed the head file", "the server starts with a new key"})
		}
	}
}

// announce adds a marker to the head file. Without tables, e.g. in a new database, the file alone tells what is gone. A
// reset also replaces a missing or damaged one, as it removes all entries.
func (r *recorder) announce(signer Signer, action activity.Action) (err error) {
	h := headCheck{keyID: signer.KeyID()}

	if db := entity.UnscopedDb(); !hasTables(db) {
		h.file, h.state, _, err = r.loadHead(signer, 0)
	} else if h, err = r.compareHeads(signer); err == nil {
		err = h.findFile(db, signer)
	}

	if err != nil {
		return err
	}

	// A break from before that could not be recorded must not be explained by what follows.
	if _, ok := h.compare(); !ok && h.lastID+h.head.EventID > 0 && action != activity.ActionReset {
		return errors.New("the entries do not match the head file")
	}

	switch {
	case h.state == headValid && h.fileFound && h.lastID > h.file.ID:
		// The last writer has not updated the file.
		h.file.ID, h.file.Hash = h.lastID, h.lastHash
	case h.state == headValid:
	case action == activity.ActionReset, h.isNew():
		h.file = headFile{ID: max(h.lastID, h.headID()), Hash: h.lastHash, KeyID: signer.KeyID()}
	default:
		return errors.New("the head file is missing or damaged")
	}

	h.file.Marker = newMarker(action)

	r.fileMu.Lock()
	defer r.fileMu.Unlock()

	return writeHead(r.opt.KeysPath, signer, h.file)
}

// withdraw removes the marker if the entries were not replaced. Otherwise, it stays for the next writer.
func (r *recorder) withdraw(signer Signer) {
	h, err := r.compareHeads(signer)

	if err != nil || h.state != headValid || h.file.Marker == nil {
		return
	} else if err = h.findFile(entity.UnscopedDb(), signer); err != nil {
		return
	} else if _, ok := h.compare(); !ok {
		return
	}

	r.fileMu.Lock()
	defer r.fileMu.Unlock()

	h.file.Marker = nil

	_ = writeHead(r.opt.KeysPath, signer, h.file)
}

// Flush records what other processes or Replace have announced, without waiting for another entry.
func Flush() {
	if r := enabled(); r != nil {
		_ = r.write(nil)
	}
}
