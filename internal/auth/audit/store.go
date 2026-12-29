package audit

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/fs"
)

const (
	// targetRows is the number of targets inserted with one statement.
	targetRows = 250
	// targetBytes is the size at which a statement takes no further target.
	targetBytes = 1 << 20
)

// lockTimeout is how long a writer waits for another process that writes entries.
var lockTimeout = 10 * time.Second

// transaction runs f in a transaction. Tests replace it.
var transaction = func(db *gorm.DB, f func(tx *gorm.DB) error) error {
	return db.Transaction(f)
}

// attempt is a batch whose transaction failed after its entries were signed, so that it may have been committed.
type attempt struct {
	batch  []*item
	n      int      // Number of entries, including those for a break and for lost entries.
	after  uint     // ID of the last entry before the attempt.
	id     uint     // ID of the last entry of the attempt.
	hash   string   // Hash of that entry.
	broken *Break   // Break that the attempt recorded, if any.
	gaps   []string // IDs of the gaps that the attempt recorded.
}

// commitBatch signs and writes a batch in one transaction, together with the entries for a break or for lost entries,
// if any, and then updates the head file. It returns the number of entries that were written.
func commitBatch(r *recorder, batch []*item) (n int, err error) {
	if !entity.HasDbProvider() {
		return 0, unavailableError("no database")
	}

	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%v (panic)", p)
		}
	}()

	signer, err := r.openSigner(true)

	if err != nil {
		return 0, err
	}

	unlock, err := r.lockHeadFile(lockTimeout)

	if err != nil {
		return 0, err
	}

	defer unlock()

	// Lost entries of this process, which stay the same until it is known whether they were recorded.
	gaps := r.sealGaps()

	// The IDs of gaps and markers that do not have to be recorded any longer.
	done := make(map[string]bool)

	var (
		next *attempt
		head headFile
	)

	err = transaction(entity.UnscopedDb(), func(tx *gorm.DB) error {
		h := headCheck{keyID: signer.KeyID()}

		if h.head, err = lockHead(tx); err != nil {
			return err
		}

		// With the lock, the outcome of the last attempt is known, and no other process writes the head file.
		after, last := uint(math.MaxUint32), r.attempt

		if last != nil {
			found, foundErr := hasEvent(tx, last.id, last.hash)

			if foundErr != nil {
				return foundErr
			}

			if r.attempt = nil; found {
				n += last.n
				r.stored(last)
			}

			after = last.after
		}

		// Entries of an attempt that was committed are not written again.
		batch = slices.DeleteFunc(slices.Clone(batch), func(it *item) bool {
			return it.stored || it.obsolete != nil && it.obsolete(tx)
		})

		if h.lastID, h.lastHash, h.lastKeyID, err = lastEvent(tx); err != nil {
			return err
		} else if h.file, h.state, after, err = r.loadHead(signer, after); err != nil {
			return err
		} else if !h.isKey() {
			return r.wrongKey(h.head.KeyID, signer)
		} else if err = h.findFile(tx, signer); err != nil {
			return err
		}

		// What the head file announces may have been recorded by a process that ended before it updated the file.
		if gaps = joinGaps(h.file.Gaps, gaps); len(gaps) > 0 || h.file.Marker != nil {
			if done, err = recordedIDs(tx, signer, after); err != nil {
				return err
			}

			if gaps = withoutGaps(gaps, done); h.file.Marker != nil && done[h.file.Marker.ID] {
				h.file.Marker = nil
			}
		}

		attempted := &attempt{batch: batch, after: h.lastID, gaps: gapIDs(gaps)}

		var items []*item

		if it, broken := h.item(); it != nil {
			items = append(items, it)
			attempted.broken = broken
		}

		if it := gapItem(gaps); it != nil {
			items = append(items, it)
		}

		for _, id := range attempted.gaps {
			done[id] = true
		}

		// A marker is either recorded now or obsolete.
		if m := h.file.Marker; m != nil {
			done[m.ID] = true
		}

		items = append(items, batch...)
		head = headFile{ID: h.lastID, Hash: h.lastHash, KeyID: signer.KeyID()}

		if len(items) == 0 {
			return nil
		}

		firstID := h.nextID()

		switch {
		case uint64(firstID)+uint64(len(items)) > math.MaxUint32:
			return unavailableError("no event id left")
		case h.isNew():
			// If the process ends after the first commit, the head file must not be missing.
			if err = writeHead(r.opt.KeysPath, signer, headFile{KeyID: signer.KeyID()}); err != nil {
				return unavailableError("failed to create the head file (%w)", err)
			}
		case h.state != headValid && !fs.PathWritable(r.opt.KeysPath):
			// The break would be recorded again with every write.
			return unavailableError("the head file is missing or damaged and cannot be written")
		}

		events := signItems(signer, items, firstID-1, h.lastHash)

		if err = insertItems(tx, events, items); err != nil {
			return err
		}

		head.ID, head.Hash = events[len(events)-1].ID, events[len(events)-1].RowHash

		if err = updateHead(tx, head); err != nil {
			return err
		}

		// From here on, an error does not tell whether the transaction was committed.
		attempted.n, attempted.id, attempted.hash = len(items), head.ID, head.Hash
		next = attempted

		return nil
	})

	switch {
	case err != nil && next != nil:
		r.attempt = next

		return n, unavailableError("failed to commit (%w)", err)
	case err != nil:
		return n, err
	case next != nil:
		n += next.n
		r.stored(next)
	}

	r.removeGaps(done)
	r.setGapSaved(false)
	r.publishHead(signer, head, done)

	return n, nil
}

// stored marks the entries of an attempt as written.
func (r *recorder) stored(a *attempt) {
	for _, it := range a.batch {
		it.stored = true
	}

	r.settle(a.batch)

	recorded := make(map[string]bool, len(a.gaps))

	for _, id := range a.gaps {
		recorded[id] = true
	}

	r.removeGaps(recorded)

	if a.broken != nil {
		// It precedes all other entries of the attempt.
		r.addBreak(*a.broken, a.id-uint(a.n)+1) //nolint:gosec // not negative
	}
}

// lockHeadFile locks the head file for other processes, and for others in this process that do not hold the lock.
func (r *recorder) lockHeadFile(timeout time.Duration) (unlock func(), err error) {
	release, err := lockKeys(r.opt.KeysPath, timeout)

	if err != nil {
		return nil, err
	}

	r.locked.Store(true)

	return func() {
		r.locked.Store(false)
		release()
	}, nil
}

// loadHead returns the content of the head file, or what could not be written to it, and the ID after which entries
// may have recorded what it announces, which is not above the given one.
func (r *recorder) loadHead(signer Signer, after uint) (file headFile, state headState, from uint, err error) {
	r.fileMu.Lock()
	defer r.fileMu.Unlock()

	return r.readHead(signer, after)
}

// readHead implements loadHead for callers that hold fileMu.
func (r *recorder) readHead(signer Signer, after uint) (file headFile, state headState, from uint, err error) {
	file, state, err = readHead(r.opt.KeysPath, signer)

	if state == headValid {
		after = min(after, file.ID)
	}

	if u := r.unpublishedHead(); u != nil && (state != headValid || file.ID <= u.ID) {
		file.ID, file.Hash, file.KeyID = u.ID, u.Hash, u.KeyID
		state, err = headValid, nil
	}

	return file, state, after, err
}

// compareHeads returns the head row, the head file, and the last entry without locking them. They are read in this
// order, since the first head file is written before the first entry is stored.
func (r *recorder) compareHeads(signer Signer) (h headCheck, err error) {
	db := entity.UnscopedDb()
	h.keyID = signer.KeyID()

	if h.head, err = findHead(db); err != nil {
		return h, err
	} else if h.file, h.state, _, err = r.loadHead(signer, 0); err != nil {
		return h, err
	}

	h.lastID, h.lastHash, h.lastKeyID, err = lastEvent(db)

	return h, err
}

// publishHead updates the head file, unless it is up to date. What is announced in it is kept unless it is done, as
// another process may have added it. The ID does not decrease. If the file cannot be written, the next write tries it
// again.
func (r *recorder) publishHead(signer Signer, head headFile, done map[string]bool) {
	r.fileMu.Lock()
	defer r.fileMu.Unlock()

	file, state, _, err := r.readHead(signer, 0)

	if err != nil || state != headValid {
		// Without entries, there is nothing to name.
		if head.ID == 0 {
			return
		}
	} else {
		head.Gaps = withoutGaps(file.Gaps, done)

		if file.Marker != nil && !done[file.Marker.ID] {
			head.Marker = file.Marker
		}

		if file.ID > head.ID {
			head.ID, head.Hash = file.ID, file.Hash
		}

		if r.unpublishedHead() == nil && file.ID == head.ID && file.Hash == head.Hash &&
			len(file.Gaps) == len(head.Gaps) && file.Marker == head.Marker {
			return
		}
	}

	r.saveHead(signer, head)
}

// saveHead writes the head file and keeps the content if that fails. The caller holds fileMu.
func (r *recorder) saveHead(signer Signer, head headFile) bool {
	err := writeHead(r.opt.KeysPath, signer, head)

	r.mu.Lock()
	defer r.mu.Unlock()

	if err != nil {
		r.unpublished, r.headErr = &head, fmt.Errorf("failed to write the head file (%w)", err)
		return false
	}

	r.unpublished, r.headErr = nil, nil

	return true
}

// saveGap adds lost entries to the head file, so that they are recorded by the next writer if this process does not
// write again. Otherwise, they are kept in memory.
func (r *recorder) saveGap() {
	if !r.hasGap() {
		return
	}

	// A write that waits for the database holds the lock for this process.
	if !r.locked.Load() {
		unlock, err := r.lockHeadFile(closeGrace)

		if err != nil {
			return
		}

		defer unlock()
	}

	signer, err := r.openSigner(false)

	if err != nil {
		return
	}

	r.fileMu.Lock()
	defer r.fileMu.Unlock()

	file, state, _, err := r.readHead(signer, 0)

	// Without a valid file, the next writer has to notice that it is missing.
	if err != nil || state != headValid || r.unpublishedHead() != nil {
		return
	}

	gaps, saved := r.sealGaps(), make(map[string]bool)

	for _, id := range gapIDs(gaps) {
		saved[id] = true
	}

	file.Gaps = addGaps(file.Gaps, gaps)

	if err = writeHead(r.opt.KeysPath, signer, file); err != nil {
		return
	}

	r.removeGaps(saved)
	r.setGapSaved(true)
}

// unpublishedHead returns the content that could not be written to the head file, if any.
func (r *recorder) unpublishedHead() *headFile {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.unpublished
}

// headError returns the reason why the head file could not be written, if any.
func (r *recorder) headError() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.headErr
}

// openSigner returns the signer, and opens it first if necessary. The key is created only by a server, and only if
// create is true and nothing was signed yet.
func (r *recorder) openSigner(create bool) (Signer, error) {
	if signer := r.openedSigner(); signer != nil {
		return signer, nil
	} else if r.opt.Signer == nil {
		return nil, unavailableError("no signing key")
	}

	// The database is queried without the lock, as others need the signer while a query does not return.
	if create = create && r.running(); create {
		signed, err := hasSigned(entity.UnscopedDb())

		if err != nil {
			return nil, err
		}

		create = !signed
	}

	r.signerMu.Lock()
	defer r.signerMu.Unlock()

	if r.signer != nil {
		return r.signer, nil
	}

	signer, err := r.opt.Signer(create)

	if err != nil {
		return nil, unavailableError("failed to open the signing key (%w)", err)
	} else if signer == nil {
		return nil, unavailableError("no signing key")
	}

	r.signer = signer

	return signer, nil
}

// openedSigner returns the signer, or nil if it was not opened yet.
func (r *recorder) openedSigner() Signer {
	r.signerMu.Lock()
	defer r.signerMu.Unlock()

	return r.signer
}

// wrongKey returns the error for entries that were signed with another key, and lets the next attempt open the key
// again, as it may have been restored.
func (r *recorder) wrongKey(keyID string, signer Signer) error {
	r.signerMu.Lock()
	defer r.signerMu.Unlock()

	r.signer = nil

	return unavailableError("entries were signed with key %s, not with %s", clean.DisplayRunes(keyID, 16), signer.KeyID())
}

// hasSigned reports whether entries were signed before.
func hasSigned(db *gorm.DB) (bool, error) {
	id, _, _, err := lastEvent(db)

	if err != nil || id > 0 {
		return id > 0, err
	}

	head, err := findHead(db)

	return head.EventID > 0 || head.KeyID != "", err
}

// columnNames returns the names of the columns of a model. Queries name them, so that other columns a table may have
// are not read.
func columnNames(model any) []string {
	s, err := schema.Parse(model, &sync.Map{}, schema.NamingStrategy{})

	if err != nil {
		panic(err)
	}

	return s.DBNames
}

var (
	// eventColumns returns the columns of an entry.
	eventColumns = sync.OnceValue(func() []string { return columnNames(&entity.AuditEvent{}) })
	// headColumns returns the columns of the head row.
	headColumns = sync.OnceValue(func() []string { return columnNames(&entity.AuditEventHead{}) })
)

// lastEvent returns the ID, hash, and key ID of the last entry, or an ID of 0 if there is none.
func lastEvent(db *gorm.DB) (id uint, hash, keyID string, err error) {
	var events []entity.AuditEvent

	if err = db.Select("id", "row_hash", "key_id").Order("id DESC").Limit(1).Find(&events).Error; err != nil || len(events) == 0 {
		return 0, "", "", err
	}

	return events[0].ID, events[0].RowHash, events[0].KeyID, nil
}

// hasEvent reports whether the entry with the ID and hash exists.
func hasEvent(db *gorm.DB, id uint, hash string) (bool, error) {
	var ids []uint

	err := db.Model(&entity.AuditEvent{}).Where("id = ?", id).Where("row_hash = ?", hash).Pluck("id", &ids).Error

	return len(ids) > 0, err
}

// recordedIDs returns the IDs of the gaps and markers that entries after the given ID have recorded.
func recordedIDs(db *gorm.DB, signer Signer, after uint) (map[string]bool, error) {
	var events []entity.AuditEvent

	if err := db.Select(eventColumns()).Where("channel = ?", activity.ChannelAudit).
		Where("action IN (?)", []activity.Action{activity.ActionGap, activity.ActionRestore, activity.ActionReset}).
		Where("id > ?", after).Find(&events).Error; err != nil {
		return nil, err
	}

	result := make(map[string]bool)

	for _, e := range events {
		var data struct {
			IDs []string `json:"ids"`
		}

		if validHash(signer, e, nil) && json.Unmarshal([]byte(e.Data), &data) == nil {
			for _, id := range data.IDs {
				result[id] = true
			}
		}
	}

	return result, nil
}

// findHead returns the head row, or an empty one if it is missing.
func findHead(db *gorm.DB) (head entity.AuditEventHead, err error) {
	err = db.Select(headColumns()).Where("id = ?", entity.AuditEventHeadID).Limit(1).Find(&head).Error

	return head, err
}

// lockHead locks the head row until the end of the transaction, which serializes writers, and returns it. It is
// created if it is missing.
func lockHead(tx *gorm.DB) (head entity.AuditEventHead, err error) {
	for range 2 {
		res := tx.Model(&entity.AuditEventHead{}).Where("id = ?", entity.AuditEventHeadID).
			UpdateColumn("writes", gorm.Expr("writes + 1"))

		if res.Error != nil {
			return head, res.Error
		} else if res.RowsAffected > 0 {
			return findHead(tx)
		}

		if err = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&entity.AuditEventHead{ID: entity.AuditEventHeadID}).Error; err != nil {
			return head, err
		}
	}

	return head, errors.New("head row not found")
}

// updateHead stores the last entry in the head row.
func updateHead(tx *gorm.DB, head headFile) error {
	return tx.Model(&entity.AuditEventHead{}).Where("id = ?", entity.AuditEventHeadID).
		UpdateColumns(entity.Values{"event_id": head.ID, "row_hash": head.Hash, "key_id": head.KeyID}).Error
}

// insertItems inserts the entries for the items with their targets.
func insertItems(tx *gorm.DB, events []entity.AuditEvent, items []*item) error {
	var targets []entity.AuditEventTarget

	for i, it := range items {
		for _, t := range it.targets {
			t.EventID = events[i].ID
			targets = append(targets, t)
		}
	}

	if err := tx.Create(&events).Error; err != nil {
		return err
	}

	for len(targets) > 0 {
		n, size := 0, 0

		for n < len(targets) && n < targetRows && (n == 0 || size+len(targets[n].Changes) <= targetBytes) {
			size += len(targets[n].Changes)
			n++
		}

		part := targets[:n]

		if err := tx.Create(&part).Error; err != nil {
			return err
		}

		targets = targets[n:]
	}

	return nil
}
