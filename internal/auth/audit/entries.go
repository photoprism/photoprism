package audit

import (
	"cmp"
	"encoding/json"
	"slices"

	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
)

// Signature tells whether the content of a stored entry matches its signature.
type Signature string

// Outcomes of the check of a signature.
const (
	SignatureValid     Signature = "valid"
	SignatureChanged   Signature = "changed"
	SignatureUnchecked Signature = "unchecked" // The key is not available.
)

// CheckEntries calls f for each entry with all of its targets and the outcome of the check of its signature, in no
// particular order. The entries must have been read with all columns. The targets are read one entry at a time, as they
// can be large, and values that are not valid JSON are left out. Entries that were removed
// meanwhile with their targets are skipped.
//
// Valid signatures do not prove that no other entry is missing, which only Verify and Check do.
func CheckEntries(db *gorm.DB, events []entity.AuditEvent, f func(e entity.AuditEvent, targets []entity.AuditEventTarget, s Signature)) error {
	var signer Signer

	if r := current.Load(); r != nil {
		// Without the key, the entries are shown as not checked.
		signer, _ = r.openSigner(false)
	}

	changed, err := checkEntries(db, signer, events, func(e entity.AuditEvent, targets []entity.AuditEventTarget, s Signature) bool {
		if s == SignatureChanged {
			return false
		}

		f(e, targets, s)

		return true
	})

	if err != nil || len(changed) == 0 {
		return err
	}

	// The retention may have removed an entry, or its targets, after it was read.
	var again []entity.AuditEvent

	if err = db.Select(eventColumns()).Where("id IN ?", changed).Find(&again).Error; err != nil {
		return err
	}

	_, err = checkEntries(db, signer, again, func(e entity.AuditEvent, targets []entity.AuditEventTarget, s Signature) bool {
		f(e, targets, s)
		return true
	})

	return err
}

// checkEntries calls f for each entry like CheckEntries, and returns the IDs of those for which it returns false.
func checkEntries(db *gorm.DB, signer Signer, events []entity.AuditEvent, f func(e entity.AuditEvent, targets []entity.AuditEventTarget, s Signature) bool) (skipped []uint, err error) {
	if len(events) == 0 {
		return nil, nil
	}

	events = slices.SortedFunc(slices.Values(events), func(a, b entity.AuditEvent) int { return cmp.Compare(a.ID, b.ID) })
	ids := make([]uint, len(events))

	for i := range events {
		ids[i] = events[i].ID
	}

	err = eachTargets(db.Where("event_id IN ?", ids), events, func(e entity.AuditEvent, targets []entity.AuditEventTarget) {
		s := SignatureUnchecked

		if signer != nil {
			s = SignatureChanged

			if validHash(signer, e, targets) {
				s = SignatureValid
			}
		}

		if !validJSON(&e.Data) {
			s = SignatureChanged
		}

		for i := range targets {
			if !validJSON(&targets[i].Changes) {
				s = SignatureChanged
			}
		}

		if !f(e, targets, s) {
			skipped = append(skipped, e.ID)
		}
	})

	return skipped, err
}

// validJSON reports whether the value is empty or valid JSON, and removes it otherwise.
func validJSON(data *json.RawMessage) bool {
	if len(*data) == 0 || json.Valid(*data) {
		return true
	}

	*data = nil

	return false
}
