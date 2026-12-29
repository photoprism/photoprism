package audit

import (
	"crypto/hmac"
	"encoding/binary"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"

	"github.com/photoprism/photoprism/internal/entity"
)

// canonicalVersion is the first byte of the canonical form of an entry, which changes with its other content.
const canonicalVersion = 1

// canonicalBytes returns the bytes of an entry that are signed: every column except row_hash in a fixed order, then
// the targets sorted by UID. Each value follows its length, so that no value can continue in the next one.
func canonicalBytes(e entity.AuditEvent, targets []entity.AuditEventTarget) []byte {
	size := 1024 + len(e.Path) + len(e.Message) + len(e.Data)

	for _, t := range targets {
		size += 16 + len(t.TargetUID) + len(t.Changes)
	}

	b := append(make([]byte, 0, size), canonicalVersion)

	for _, s := range []string{
		strconv.FormatUint(uint64(e.ID), 10), strconv.FormatInt(e.EventTime.Unix(), 10),
		e.UserUID, e.OwnerUID, e.UserName, e.UserRole, e.ClientUID, e.ClientName, e.AuthProvider, e.AuthMethod,
		e.SessionRef, e.Source, e.Endpoint, e.ClientIP, e.RemoteAddr, e.ForwardedFor, e.UserAgent,
		e.Channel, e.Action, e.Outcome, strconv.Itoa(e.Status), strconv.Itoa(int(e.Severity)),
		e.Path, e.Message, string(e.Data), e.PrevHash, e.KeyID, strconv.Itoa(len(targets)),
	} {
		b = appendValue(b, s)
	}

	sorted := slices.SortedFunc(slices.Values(targets), func(a, b entity.AuditEventTarget) int {
		return strings.Compare(a.TargetUID, b.TargetUID)
	})

	for _, t := range sorted {
		b = appendValue(b, t.TargetUID)
		b = appendValue(b, t.Changes)
	}

	return b
}

// appendValue appends a value to b after its length.
func appendValue[T ~string | ~[]byte](b []byte, v T) []byte {
	return append(binary.BigEndian.AppendUint64(b, uint64(len(v))), v...)
}

// rowHash returns the signature of an entry in hexadecimal form.
func rowHash(signer Signer, e entity.AuditEvent, targets []entity.AuditEventTarget) string {
	return hex.EncodeToString(signer.Sign(canonicalBytes(e, targets)))
}

// validHash reports whether the signature of an entry matches its content.
func validHash(signer Signer, e entity.AuditEvent, targets []entity.AuditEventTarget) bool {
	return e.KeyID == signer.KeyID() && hmac.Equal([]byte(e.RowHash), []byte(rowHash(signer, e, targets)))
}

// signItems returns the signed entries for the items. Their IDs follow lastID, and each entry is linked to the one
// before it, the first one to the hash prev. The items are not modified, as they may be in use after a timeout.
func signItems(signer Signer, items []*item, lastID uint, prev string) []entity.AuditEvent {
	events := make([]entity.AuditEvent, len(items))

	for i, it := range items {
		e := it.event
		e.ID = lastID + uint(i) + 1 //nolint:gosec // the index is not negative
		e.PrevHash = prev
		e.KeyID = signer.KeyID()
		e.RowHash = rowHash(signer, e, it.targets)
		events[i] = e
		prev = e.RowHash
	}

	return events
}
