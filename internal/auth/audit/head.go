package audit

import (
	"bytes"
	"crypto/hmac"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// headFilePrefix precedes the content of the head file when it is signed, so that it is not mistaken for an entry.
const headFilePrefix = "photoprism audit head v1\n"

// headFileMaxSize limits how much of the head file is read.
const headFileMaxSize = 256 * 1024

// maxHeadLead is how far the head row can be ahead of all other sources before its ID is considered invalid.
const maxHeadLead = 1000000

// headFile names the last entry outside the database. It also holds what the next writer has to record, so that both
// always belong to the same state. It contains no secrets.
type headFile struct {
	ID     uint    `json:"id"`
	Hash   string  `json:"hash"`
	KeyID  string  `json:"key"`
	Gaps   []gap   `json:"gaps,omitempty"`
	Marker *marker `json:"marker,omitempty"`
	Sig    string  `json:"sig,omitempty"`
}

// marker announces that the database is about to be replaced. The entry that records it names its ID.
type marker struct {
	ID     string          `json:"id"`
	Action activity.Action `json:"action"` // ActionRestore or ActionReset.
	Time   time.Time       `json:"time"`
}

// newMarker returns a marker for the action.
func newMarker(action activity.Action) *marker {
	return &marker{ID: rnd.Base36(12), Action: action, Time: time.Now().UTC().Truncate(time.Second)}
}

// headState tells whether the head file could be used.
type headState int

const (
	headMissing headState = iota // There is no head file.
	headInvalid                  // The content is damaged or was not signed with this key.
	headValid
)

// headFileName returns the name of the head file in the keys folder.
func headFileName(keysPath string) string {
	return filepath.Join(keysPath, fs.AuditHeadFile)
}

// signature returns the signature of the content.
func (h headFile) signature(signer Signer) (string, error) {
	h.Sig = ""

	b, err := activity.EncodeJSON(h)

	if err != nil {
		return "", err
	}

	return hex.EncodeToString(signer.Sign(append([]byte(headFilePrefix), b...))), nil
}

// readHead returns the content of the head file. An error means that it is not known whether it is valid.
func readHead(keysPath string, signer Signer) (h headFile, state headState, err error) {
	f, err := os.Open(headFileName(keysPath))

	if errors.Is(err, os.ErrNotExist) {
		return h, headMissing, nil
	} else if err != nil {
		return h, headInvalid, unavailableError("failed to open the head file (%w)", err)
	}

	defer f.Close()

	b, err := io.ReadAll(io.LimitReader(f, headFileMaxSize))

	if err != nil {
		return h, headInvalid, unavailableError("failed to read the head file (%w)", err)
	} else if err = json.Unmarshal(bytes.TrimSpace(b), &h); err != nil {
		return headFile{}, headInvalid, nil
	}

	if sig, sigErr := h.signature(signer); sigErr != nil || !hmac.Equal([]byte(h.Sig), []byte(sig)) {
		return headFile{}, headInvalid, nil
	}

	return h, headValid, nil
}

// writeHead signs and replaces the head file. The new file is readable by the server also if a command creates it as
// another user, and one that replaces another keeps its mode and, where the process may, its owner.
func writeHead(keysPath string, signer Signer, h headFile) (err error) {
	if h.Sig, err = h.signature(signer); err != nil {
		return err
	}

	b, err := activity.EncodeJSON(h)

	if err != nil {
		return err
	}

	name := headFileName(keysPath)
	f, err := fs.OpenStageFileMode(name, fs.ModeConfigFile)

	if err != nil {
		return err
	}

	staged := f.Name()
	published := false

	defer func() {
		_ = f.Close()

		if !published {
			_ = os.Remove(staged)
		}
	}()

	mode := fs.ModeConfigFile

	if info, statErr := os.Stat(name); statErr == nil {
		mode = info.Mode().Perm()

		if owner, ok := info.Sys().(*syscall.Stat_t); ok {
			_ = f.Chown(int(owner.Uid), int(owner.Gid))
		}
	}

	_ = f.Chmod(mode)

	// Without a sync, which not every file system supports, the file could be empty after a power failure.
	if _, err = f.Write(append(b, '\n')); err != nil {
		return err
	} else if err = f.Sync(); err != nil && !errors.Is(err, errors.ErrUnsupported) && !errors.Is(err, syscall.EINVAL) {
		return err
	} else if err = f.Close(); err != nil {
		return err
	} else if err = fs.PublishFile(staged, name, true); err != nil {
		return err
	}

	published = true

	return nil
}

// lockKeys locks the key file, which only its owner can open, for other processes that write entries or the head
// file, and returns a function that unlocks it. Without support for locks, nothing is locked: the head row still
// serializes the writers, but lost entries that two processes report at the same time may be counted only once.
func lockKeys(keysPath string, timeout time.Duration) (unlock func(), err error) {
	name := filepath.Join(keysPath, fs.AuditKeyFile)

	// Network file systems require write access for an exclusive lock.
	f, err := os.OpenFile(name, os.O_RDWR, 0) //nolint:gosec // path is computed from the config directory

	if err != nil && !errors.Is(err, os.ErrNotExist) {
		f, err = os.Open(name) //nolint:gosec // path is computed from the config directory
	}

	if err != nil {
		return nil, unavailableError("failed to open the signing key (%w)", err)
	}

	fd := int(f.Fd()) //nolint:gosec // File descriptors fit into an int.

	for deadline := time.Now().Add(timeout); ; time.Sleep(10 * time.Millisecond) {
		switch err = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); {
		case err == nil:
			// Closing the file releases the lock.
			return func() { _ = f.Close() }, nil
		case errors.Is(err, syscall.EINTR):
			continue
		case !errors.Is(err, syscall.EWOULDBLOCK):
			_ = f.Close()
			return func() {}, nil
		case time.Now().After(deadline):
			_ = f.Close()
			return nil, unavailableError("the signing key is locked by another process")
		}
	}
}

// headCheck compares the head file and the head row with the last entry in the database.
type headCheck struct {
	keyID     string // ID of the current key.
	file      headFile
	state     headState
	fileFound bool // The entry that the file names exists, or its absence is explained.
	head      entity.AuditEventHead
	lastID    uint
	lastHash  string
	lastKeyID string
}

// findFile checks whether the entry that the head file names exists, was removed by retention, or is in the range of
// a recorded break or restore.
func (h *headCheck) findFile(db *gorm.DB, signer Signer) (err error) {
	switch {
	case h.state != headValid || h.file.ID == 0:
		h.fileFound = true
	case h.file.ID == h.lastID:
		h.fileFound = h.file.Hash == h.lastHash
	default:
		h.fileFound, err = hasEvent(db, h.file.ID, h.file.Hash)
	}

	if err != nil || h.fileFound {
		return err
	}

	trail, err := readTrail(db, signer)

	if err != nil {
		return err
	}

	h.fileFound = h.file.ID <= trail.removed || inRanges(trail.known(ReasonTail), h.file.ID)

	return nil
}

// isKey reports whether the entries were signed with the current key as far as this is known. A head file that was
// signed with it proves this, whatever the database says.
func (h *headCheck) isKey() bool {
	return h.state == headValid && h.file.ID > 0 ||
		h.lastID == 0 && h.head.KeyID == "" ||
		h.head.KeyID == h.keyID || h.lastID > 0 && h.lastKeyID == h.keyID
}

// isNew reports whether nothing was recorded yet.
func (h *headCheck) isNew() bool {
	return h.state == headMissing && h.lastID == 0 && h.head.EventID == 0
}

// headID returns the ID that the head row names, or 0 if it is not plausible.
func (h *headCheck) headID() uint {
	if h.head.EventID > max(h.lastID, h.file.ID)+maxHeadLead {
		return 0
	}

	return h.head.EventID
}

// compare reports whether the head file, the head row, and the last entry match, and otherwise returns the break.
func (h *headCheck) compare() (b Break, ok bool) {
	switch {
	case h.isNew():
		return b, true
	case !h.fileFound && h.file.ID <= h.lastID:
		return Break{First: h.file.ID, Last: h.file.ID, Reason: ReasonTail}, false
	case !h.fileFound:
		return Break{First: h.lastID + 1, Last: max(h.file.ID, h.headID()), Reason: ReasonTail}, false
	case h.headID() > h.lastID:
		return Break{First: h.lastID + 1, Last: h.headID(), Reason: ReasonTail}, false
	case h.state != headValid, h.head.EventID != h.lastID, h.head.RowHash != h.lastHash, h.lastID > 0 && h.head.KeyID != h.keyID:
		return Break{Reason: ReasonHead}, false
	}

	return b, true
}

// item returns the entry that has to be written before all others, or nil if everything matches, and the break if it
// records one. A marker explains the difference, and is dropped if a reset has not removed the entries.
func (h *headCheck) item() (*item, *Break) {
	b, ok := h.compare()

	switch m := h.file.Marker; {
	case m == nil && ok:
		return nil, nil
	case m == nil:
		return b.item(activity.ActionBreak, map[string]any{"hash": h.file.Hash}), &b
	case m.Action == activity.ActionReset && ok && h.lastID > 0:
		return nil, nil
	default:
		return Break{First: b.First, Last: b.Last}.item(m.Action, map[string]any{"ids": []string{m.ID}, "hash": h.file.Hash}), nil
	}
}

// nextID returns the ID of the next entry. The IDs continue after a restore or reset, so that each is used only once.
func (h *headCheck) nextID() uint {
	return max(h.lastID, h.headID(), h.file.ID) + 1
}
