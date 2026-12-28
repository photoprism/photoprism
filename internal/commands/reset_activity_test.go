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

	"github.com/photoprism/photoprism/internal/auth/activity"
	"github.com/photoprism/photoprism/internal/entity"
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
	keysPath := t.TempDir()
	tables := []string{entity.AuditEvent{}.TableName(), entity.AuditEventTarget{}.TableName(), entity.AuditEventHead{}.TableName()}

	require.NoError(t, os.WriteFile(filepath.Join(keysPath, fs.AuditKeyFile), []byte("test"), fs.ModeSecretFile))
	activity.Configure(activity.Options{KeysPath: keysPath, Signer: func(bool) (activity.Signer, error) { return activitySigner{}, nil }})

	t.Cleanup(func() {
		activity.Disable()

		for _, name := range tables {
			delete(entity.KeepTables, name)
		}
	})

	verify := func() activity.Result {
		result, err := activity.Verify(context.Background())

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
	assert.Equal(t, activity.Result{Checked: 3}, verify(), "the entries have been kept")

	for _, name := range tables {
		delete(entity.KeepTables, name)
	}

	resetIndexDb(c)
	assert.Equal(t, activity.Result{Checked: 1, Restores: []activity.Break{{First: 1, Last: 3, Reason: "reset"}}}, verify())
}
