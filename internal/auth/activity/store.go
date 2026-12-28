package activity

import (
	"errors"
	"fmt"
	"math"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/photoprism/photoprism/internal/entity"
)

const (
	// targetRows is the number of targets inserted with one statement.
	targetRows = 250
	// targetBytes is the size at which a statement takes no further target.
	targetBytes = 1 << 20
)

// commitBatch writes a batch in one transaction, together with the entry for lost ones, if any.
func commitBatch(r *recorder, batch []*item) (n int, err error) {
	if !entity.HasDbProvider() {
		return 0, unavailableError("no database")
	}

	g := r.takeGap()

	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%v (panic)", p)
		}

		if err != nil {
			r.addGap(g)
		}
	}()

	if g.Count > 0 {
		batch = append([]*item{g.item()}, batch...)
	}

	err = entity.UnscopedDb().Transaction(func(tx *gorm.DB) error {
		head, headErr := lockHead(tx)

		if headErr != nil {
			return headErr
		} else if len(batch) == 0 {
			return nil
		}

		// The head row may be missing or outdated next to existing entries.
		var ids []uint

		if idErr := tx.Model(&entity.AuditEvent{}).Order("id DESC").Limit(1).Pluck("id", &ids).Error; idErr != nil {
			return idErr
		} else if len(ids) > 0 {
			head.EventID = max(head.EventID, ids[0])
		}

		if uint64(head.EventID)+uint64(len(batch)) > math.MaxUint32 {
			return unavailableError("no event id left")
		}

		// The items are not modified, as they may be in use once close has given them up.
		events := make([]entity.AuditEvent, len(batch))

		for i, it := range batch {
			head.EventID++
			events[i] = it.event
			events[i].ID = head.EventID
		}

		if insertErr := insertItems(tx, events, batch); insertErr != nil {
			return insertErr
		}

		return updateHead(tx, head)
	})

	if err != nil {
		return 0, err
	}

	return len(batch), nil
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
			return head, tx.Where("id = ?", entity.AuditEventHeadID).Take(&head).Error
		}

		if err = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&entity.AuditEventHead{ID: entity.AuditEventHeadID}).Error; err != nil {
			return head, err
		}
	}

	return head, errors.New("head row not found")
}

// updateHead stores the last event in the head row.
func updateHead(tx *gorm.DB, head entity.AuditEventHead) error {
	return tx.Model(&entity.AuditEventHead{}).Where("id = ?", entity.AuditEventHeadID).
		UpdateColumns(entity.Values{"event_id": head.EventID, "row_hash": head.RowHash, "key_id": head.KeyID}).Error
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
