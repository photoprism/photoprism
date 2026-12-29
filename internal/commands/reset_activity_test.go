package commands

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/audit"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/pkg/fs"
)

// activitySigner signs with a key that is not secret.
type activitySigner struct{}

// Sign returns the signature of data.
func (activitySigner) Sign(data []byte) []byte {
	h := hmac.New(sha256.New, []byte("test"))
	h.Write(data)

	return h.Sum(nil)
}

// KeyID returns the fingerprint of the key.
func (activitySigner) KeyID() string { return "test" }

// TestResetIndexDb_Activity checks that a reset either keeps recorded activity or records that it was removed.
func TestResetIndexDb_Activity(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	c := resetConfigAndOpenDB(t)

	// Removes entries that other tests have left in a shared database.
	activitytest.Start(t)

	keysPath := t.TempDir()
	tables := []string{entity.AuditEvent{}.TableName(), entity.AuditEventTarget{}.TableName(), entity.AuditEventHead{}.TableName()}

	require.NoError(t, os.WriteFile(filepath.Join(keysPath, fs.AuditKeyFile), []byte("test"), fs.ModeSecretFile))
	audit.Configure(audit.Options{KeysPath: keysPath, Signer: func(bool) (audit.Signer, error) { return activitySigner{}, nil }})

	t.Cleanup(func() {
		audit.Disable()

		for _, name := range tables {
			delete(entity.KeepTables, name)
		}
	})

	verify := func() audit.Result {
		result, err := audit.Verify(context.Background())

		require.NoError(t, err)

		return result
	}

	for range 3 {
		activity.Record(activity.Entry{Channel: activity.ChannelDelete, Action: activity.ActionDelete})
	}

	for _, name := range tables {
		entity.KeepTables[name] = true
	}

	resetIndexDb(c)

	// The accounts and pictures that were removed and the new password of the admin follow the entries that were kept.
	assert.Equal(t, audit.Result{Checked: 6}, verify())

	var rows []entity.AuditEvent
	require.NoError(t, entity.UnscopedDb().Where("id > 3").Order("id").Find(&rows).Error)
	require.Len(t, rows, 3)
	assert.Equal(t, []string{"account/delete", "delete/delete", "account/password"},
		[]string{rows[0].Channel + "/" + rows[0].Action, rows[1].Channel + "/" + rows[1].Action, rows[2].Channel + "/" + rows[2].Action})

	for _, name := range tables {
		delete(entity.KeepTables, name)
	}

	resetIndexDb(c)
	assert.Equal(t, audit.Result{Checked: 2, Restores: []audit.Break{{First: 1, Last: 6, Reason: "reset"}}}, verify())
}
