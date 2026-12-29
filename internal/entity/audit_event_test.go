package entity

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
)

func TestAuditEvent_TableName(t *testing.T) {
	assert.Equal(t, "audit_events", AuditEvent{}.TableName())
	assert.Contains(t, Entities, AuditEvent{}.TableName())
	assert.NotContains(t, TransferLogTables, AuditEvent{}.TableName())
}

// TestAuditEvent_Schema pins that IDs are not generated, and the columns of the indexes.
func TestAuditEvent_Schema(t *testing.T) {
	db := UnscopedDb()
	expected := map[any]map[string]string{
		&AuditEvent{}: {
			"idx_audit_events_event_time":     "event_time",
			"idx_audit_events_user_time":      "user_uid,event_time",
			"idx_audit_events_client_time":    "client_uid,event_time",
			"idx_audit_events_client_name":    "client_name",
			"idx_audit_events_owner_uid":      "owner_uid",
			"idx_audit_events_client_ip":      "client_ip",
			"idx_audit_events_channel_action": "channel,action",
		},
		&AuditEventTarget{}: {"idx_audit_events_targets_target_uid": "target_uid"},
		&AuditEventHead{}:   {},
	}

	for model, indexes := range expected {
		stmt := &gorm.Statement{DB: db}

		require.NoError(t, stmt.Parse(model))

		found := map[string]string{}

		for _, idx := range stmt.Schema.ParseIndexes() {
			cols := make([]string, len(idx.Fields))

			for i, f := range idx.Fields {
				cols[i] = f.DBName
			}

			found[idx.Name] = strings.Join(cols, ",")

			assert.Empty(t, idx.Class, idx.Name)
			assert.True(t, db.Migrator().HasIndex(model, idx.Name), idx.Name)
		}

		assert.Equal(t, indexes, found)
	}

	for _, model := range []any{&AuditEvent{}, &AuditEventTarget{}, &AuditEventHead{}} {
		stmt := &gorm.Statement{DB: db}

		require.NoError(t, stmt.Parse(model))

		for _, f := range stmt.Schema.PrimaryFields {
			assert.False(t, f.AutoIncrement, "%s.%s", stmt.Schema.Table, f.DBName)
		}
	}
}

// TestAuditEvent_FullSize checks that values of the maximum size are stored completely.
func TestAuditEvent_FullSize(t *testing.T) {
	const id = 4294960002

	db := UnscopedDb()
	stmt := &gorm.Statement{DB: db}

	require.NoError(t, stmt.Parse(&AuditEvent{}))

	want := AuditEvent{ID: id, EventTime: Now()}
	rv := reflect.ValueOf(&want).Elem()

	for _, f := range stmt.Schema.Fields {
		if f.IndirectFieldType.Kind() == reflect.Slice {
			rv.FieldByName(f.Name).SetBytes(bytes.Repeat([]byte("a"), f.Size))
			continue
		} else if f.IndirectFieldType.Kind() != reflect.String {
			continue
		}

		// The size of a binary column is measured in bytes, that of a text column in characters.
		if f.DataType == schema.Bytes {
			rv.FieldByName(f.Name).SetString(strings.Repeat("a", f.Size))
		} else {
			rv.FieldByName(f.Name).SetString(strings.Repeat("🏔", f.Size))
		}
	}

	require.Len(t, want.Data, 4096)
	t.Cleanup(func() { require.NoError(t, db.Where("id = ?", uint(id)).Delete(&AuditEvent{}).Error) })
	require.NoError(t, db.Create(&want).Error)

	var found AuditEvent

	require.NoError(t, db.Where("id = ?", uint(id)).Take(&found).Error)
	found.EventTime = want.EventTime
	assert.Equal(t, want, found)
}

// TestAuditEvent_RoundTrip checks that every column returns exactly what was stored, as the signature of a row
// is computed again from what the database returns.
func TestAuditEvent_RoundTrip(t *testing.T) {
	const id = 4294960001

	db := UnscopedDb()

	t.Cleanup(func() {
		require.NoError(t, db.Where("event_id = ?", uint(id)).Delete(&AuditEventTarget{}).Error)
		require.NoError(t, db.Where("id = ?", uint(id)).Delete(&AuditEvent{}).Error)
	})

	text := " Zürich 東京 🏔️ \\x41 \\\\ 'quoted' \"double\" %s ? "

	event := AuditEvent{
		ID:           id,
		EventTime:    Now(),
		UserUID:      "uqxetse3cy5eo9z2",
		OwnerUID:     "uqxc08w3d0ej2283",
		UserName:     strings.Repeat("東", 200),
		UserRole:     "manager",
		ClientUID:    "cs5cpu17n6gj2qo5",
		ClientName:   text,
		AuthProvider: "local",
		AuthMethod:   "2fa",
		SessionRef:   "sessabcdefghijkl",
		Source:       "web",
		Endpoint:     "POST /api/v1/users/:uid/upload/:token",
		ClientIP:     "2001:db8:ffff:ffff:ffff:ffff:192.168.100.200",
		RemoteAddr:   "192.0.2.1",
		ForwardedFor: "192.0.2.1, 198.51.100.7",
		UserAgent:    text,
		Channel:      "upload",
		Action:       "upload",
		Outcome:      status.Succeeded,
		Status:       200,
		Severity:     level.Info,
		Path:         "2026/12/" + text,
		Message:      strings.Repeat("ü", 1024),
		Data:         []byte(`{"files":2,"name":"\u0000 <b>&</b> \\ \" 東京"}`),
		PrevHash:     strings.Repeat("a", 64),
		RowHash:      strings.Repeat("b", 64),
		KeyID:        "0123456789abcdef",
	}

	// About 100 KB of characters that JSON and SQL escape.
	caption := strings.Repeat("\\ \" ' \n \t \x00 \u2028 <&> ü 東 🏔️ ", 3000)
	changes, err := json.Marshal(map[string]any{"Caption": map[string]any{"new": caption, "old": 53.5461}})

	require.NoError(t, err)
	require.Greater(t, len(changes), 100000)

	targets := AuditEventTargets{
		{EventID: id, TargetUID: "ps6sg6be2lvl0yh7", Changes: changes},
		{EventID: id, TargetUID: "camera/12"},
	}

	// The transaction pins that a batch stores rows as single statements do.
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err = tx.Create(&AuditEvents{event}).Error; err != nil {
			return err
		}

		return tx.Create(&targets).Error
	}))

	var found AuditEvent

	require.NoError(t, db.Where("id = ?", uint(id)).Take(&found).Error)
	assert.True(t, event.EventTime.Equal(found.EventTime), "%s != %s", event.EventTime, found.EventTime)

	found.EventTime = event.EventTime
	assert.Equal(t, event, found)

	var stored AuditEventTargets

	require.NoError(t, db.Where("event_id = ?", uint(id)).Order("target_uid").Find(&stored).Error)
	require.Len(t, stored, 2)
	assert.Equal(t, "camera/12", stored[0].TargetUID)
	assert.Empty(t, stored[0].Changes)
	assert.Equal(t, "ps6sg6be2lvl0yh7", stored[1].TargetUID)
	assert.True(t, bytes.Equal(changes, stored[1].Changes), "changes must be returned byte for byte")
}
