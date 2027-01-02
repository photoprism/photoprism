package entity

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/photoprism/photoprism/pkg/rnd"
)

// InviteUID is the UID prefix for album invites.
const InviteUID = byte('v')

// InvitePrefix for RefID.
const InvitePrefix = "invite"

// Invite represents a single-use email invite to an album. Unlike secret
// Links, invites create a user account on accept and are never usable as
// public share URLs; unlike direct UserShares, they target an email
// address instead of a registered user.
type Invite struct {
	UID       string     `gorm:"type:bytes;size:42;primaryKey;" json:"UID"`
	ShareUID  string     `gorm:"type:bytes;size:42;index;" json:"ShareUID"`
	Email     string     `gorm:"size:255;index;" json:"Email"`
	TokenHash string     `gorm:"type:bytes;size:64;uniqueIndex;" json:"-"`
	ExpiresAt time.Time  `json:"ExpiresAt"`
	UsedAt    *time.Time `json:"UsedAt,omitempty"`
	CreatedBy string     `gorm:"type:bytes;size:42;index" json:"CreatedBy,omitempty"`
	RefID     string     `gorm:"type:bytes;size:16;" json:"-" yaml:"-"`
	CreatedAt time.Time  `json:"CreatedAt"`
	AcceptUrl string     `gorm:"-" json:"AcceptUrl,omitempty"`
}

// TableName returns the entity table name.
func (Invite) TableName() string {
	return "invites"
}

// BeforeCreate assigns a RefID if needed before inserting a new row.
func (m *Invite) BeforeCreate(tx *gorm.DB) error {
	if rnd.InvalidRefID(m.RefID) {
		m.RefID = rnd.RefID(InvitePrefix)
		tx.Statement.SetColumn("RefID", m.RefID)
	}

	return nil
}

// hashInviteToken returns the hex-encoded SHA-256 of a raw invite token.
func hashInviteToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// NewInvite creates an album invite for email and returns it with the raw
// single-use token. Only the token hash is stored.
func NewInvite(shareUID, email string, expiresAt time.Time, createdBy string) (*Invite, string, error) {
	if shareUID == "" {
		return nil, "", errors.New("auth: invite share uid required")
	}

	addr, err := mail.ParseAddress(strings.TrimSpace(email))

	if err != nil || addr.Address == "" {
		return nil, "", errors.New("auth: invite email invalid")
	}

	token := make([]byte, 24)

	if _, err := rand.Read(token); err != nil {
		return nil, "", fmt.Errorf("auth: %s", err)
	}

	raw := hex.EncodeToString(token)

	m := &Invite{
		UID:       rnd.GenerateUID(InviteUID),
		ShareUID:  shareUID,
		Email:     addr.Address,
		TokenHash: hashInviteToken(raw),
		ExpiresAt: expiresAt,
		CreatedBy: createdBy,
		CreatedAt: Now(),
	}

	return m, raw, nil
}

// FindInviteByToken returns the invite matching the raw token or nil.
func FindInviteByToken(raw string) *Invite {
	if raw == "" {
		return nil
	}

	m := &Invite{}

	if err := UnscopedDb().Where("token_hash = ?", hashInviteToken(raw)).First(m).Error; err != nil {
		return nil
	}

	// Compare in constant time so the stored hash does not leak through timing.
	if subtle.ConstantTimeCompare([]byte(m.TokenHash), []byte(hashInviteToken(raw))) != 1 {
		return nil
	}

	return m
}

// FindAlbumInvites returns the invites of an album, newest first.
func FindAlbumInvites(shareUID string) ([]Invite, error) {
	rows := []Invite{}

	if shareUID == "" {
		return rows, nil
	}

	if err := UnscopedDb().Where("share_uid = ?", shareUID).Order("created_at DESC").Find(&rows).Error; err != nil {
		return rows, err
	}

	return rows, nil
}

// Expired reports whether the invite has expired.
func (m *Invite) Expired() bool {
	if m == nil {
		return true
	}

	return !m.ExpiresAt.IsZero() && Now().After(m.ExpiresAt)
}

// Used reports whether the invite was already consumed.
func (m *Invite) Used() bool {
	return m != nil && m.UsedAt != nil
}

// Consume marks the invite used exactly once; concurrent accepts cannot
// both win because the update only matches unused rows.
func (m *Invite) Consume() error {
	if m == nil {
		return errors.New("auth: invite is nil")
	} else if m.Used() {
		return errors.New("auth: invite already used")
	} else if m.Expired() {
		return errors.New("auth: invite expired")
	}

	used := TimeStamp()
	res := UnscopedDb().Model(&Invite{}).Where("uid = ? AND used_at IS NULL", m.UID).Update("used_at", used)

	if res.Error != nil {
		return res.Error
	} else if res.RowsAffected == 0 {
		return errors.New("auth: invite already used")
	}

	m.UsedAt = used

	return nil
}

// Create inserts the invite into the database.
func (m *Invite) Create() error {
	return Db().Create(m).Error
}

// Delete permanently deletes the invite.
func (m *Invite) Delete() error {
	if m == nil {
		return fmt.Errorf("entity is nil")
	} else if m.UID == "" {
		return fmt.Errorf("uid not set")
	}

	return UnscopedDb().Delete(m).Error
}
