package backup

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
	"github.com/photoprism/photoprism/internal/photoprism/get"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/log/status"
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

// TestRestoreDatabase_Activity checks that recorded activity is consistent after a restore, whether or not the backup
// contains its tables.
func TestRestoreDatabase_Activity(t *testing.T) {
	c := get.Config()

	if _, err := prepareRestore(c); err != nil {
		t.Skipf("restore client unavailable: %s", err)
	}

	models := []any{&entity.AuditEvent{}, &entity.AuditEventTarget{}, &entity.AuditEventHead{}}
	dropTables := func() { require.NoError(t, c.Db().Migrator().DropTable(models...)) }
	createTables := func() {
		for _, model := range models {
			require.NoError(t, entity.CreateTable(c.Db(), model))
		}

		require.NoError(t, entity.CreateAuditEventHead(c.Db()))
	}

	keysPath := t.TempDir()

	require.NoError(t, os.WriteFile(filepath.Join(keysPath, fs.AuditKeyFile), []byte("test"), fs.ModeSecretFile))
	audit.Configure(audit.Options{KeysPath: keysPath, Signer: func(bool) (audit.Signer, error) { return activitySigner{}, nil }})

	t.Cleanup(func() {
		audit.Disable()
		dropTables()
		createTables()
	})

	record := func(n int) {
		for range n {
			activity.Record(activity.Entry{Channel: activity.ChannelUpload, Action: activity.ActionUpload, Outcome: status.Succeeded,
				Targets: []activity.Target{{UID: "ps6sg6be2lvl0yh7"}}})
		}
	}

	// dump creates a backup and returns its filename.
	dump := func(t *testing.T) string {
		t.Helper()

		fileName := filepath.Join(t.TempDir(), "index.sql")

		require.NoError(t, Database("", fileName, false, true, 0))

		return fileName
	}

	verify := func(t *testing.T) audit.Result {
		t.Helper()

		result, err := audit.Verify(context.Background())

		require.NoError(t, err)

		return result
	}

	t.Run("WithTables", func(t *testing.T) {
		record(3)
		fileName := dump(t)
		record(2)
		require.NoError(t, RestoreDatabase("", fileName, false, true))
		audit.Flush()
		record(1)
		assert.Equal(t, audit.Result{Checked: 5, Restores: []audit.Break{{First: 4, Last: 5, Reason: "restore"}}}, verify(t))
	})
	t.Run("WithoutTables", func(t *testing.T) {
		// A backup from before the tables existed leaves them as they are.
		var before int64

		require.NoError(t, c.Db().Model(&entity.AuditEvent{}).Count(&before).Error)

		var events []entity.AuditEvent
		var targets []entity.AuditEventTarget
		var heads []entity.AuditEventHead

		require.NoError(t, c.Db().Find(&events).Error)
		require.NoError(t, c.Db().Find(&targets).Error)
		require.NoError(t, c.Db().Find(&heads).Error)
		dropTables()

		fileName := dump(t)

		createTables()
		require.NoError(t, c.Db().Create(&events).Error)
		require.NoError(t, c.Db().Create(&targets).Error)
		require.NoError(t, c.Db().Save(&heads).Error)
		require.NoError(t, RestoreDatabase("", fileName, false, true))
		audit.Flush()

		result := verify(t)

		assert.Empty(t, result.New)
		assert.EqualValues(t, before+1, result.Checked, "the entries have been kept, and the restore was recorded")
		assert.Len(t, result.Restores, 2)
		assert.Zero(t, result.Restores[1].Last)
	})
	t.Run("Failed", func(t *testing.T) {
		before := verify(t)
		fileName := filepath.Join(t.TempDir(), "index.sql.gz")

		require.NoError(t, os.WriteFile(fileName, []byte("\x1f\x8b no backup"), fs.ModeBackupFile))
		require.Error(t, RestoreDatabase("", fileName, false, true))
		audit.Flush()
		assert.Equal(t, before, verify(t))
	})
}
