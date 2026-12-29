package entity

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AuditEventHeadID is the ID of the only row in the audit_events_head table.
const AuditEventHeadID = 1

// AuditEventHead represents the single row that names the last AuditEvent. Every writer updates it first,
// which serializes the writers and assigns the IDs.
type AuditEventHead struct {
	ID      uint   `gorm:"primaryKey;autoIncrement:false;size:32;" json:"-" yaml:"-"` // Always AuditEventHeadID.
	EventID uint   `gorm:"size:32;" json:"-" yaml:"-"`                                // ID of the last event.
	RowHash string `gorm:"type:bytes;size:64;" json:"-" yaml:"-"`                     // Signature of the last event.
	KeyID   string `gorm:"type:bytes;size:16;" json:"-" yaml:"-"`                     // Fingerprint of the key that signed the last event.
	Writes  uint   `gorm:"size:32;" json:"-" yaml:"-"`                                // Increased by every writer to lock the row.
}

// TableName returns the entity table name.
func (AuditEventHead) TableName() string {
	return "audit_events_head"
}

// CreateAuditEventHead creates the head row unless it or any event exists. Events without a head row are left
// as they are, since the next writer has to record that it is missing.
func CreateAuditEventHead(db *gorm.DB) error {
	if db == nil {
		return errors.New("database not connected")
	}

	var ids []uint

	if err := db.Model(&AuditEvent{}).Limit(1).Pluck("id", &ids).Error; err != nil {
		return err
	} else if len(ids) > 0 {
		return nil
	}

	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&AuditEventHead{ID: AuditEventHeadID}).Error
}
