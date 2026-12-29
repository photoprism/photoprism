package audit

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// checkAll returns the outcome of CheckEntries by ID, and the data and changes of the entries.
func checkAll(t *testing.T, events []entity.AuditEvent) (result map[uint]Signature, values map[uint]string) {
	t.Helper()

	result, values = map[uint]Signature{}, map[uint]string{}

	require.NoError(t, CheckEntries(entity.UnscopedDb(), events, func(e entity.AuditEvent, targets []entity.AuditEventTarget, s Signature) {
		assert.NotContains(t, result, e.ID, "called twice")
		result[e.ID] = s

		for _, target := range targets {
			assert.Equal(t, e.ID, target.EventID)
			values[e.ID] += target.TargetUID + string(target.Changes)
		}

		values[e.ID] += string(e.Data)
	}))

	return result, values
}

func TestCheckEntries(t *testing.T) {
	// record adds entries, the second of which has several targets, and returns them, the latest one first.
	record := func(t *testing.T) []entity.AuditEvent {
		resetLog(t)
		Configure(testOptions(t))

		for i := range 5 {
			e := testEntry(fmt.Sprintf("a%d", i))

			if i == 1 {
				e.Targets = append(e.Targets, activity.Target{UID: "fs6sg6bw45bnlqdw"}, activity.Target{UID: "as6sg6bxpogaaba7", Changes: changes.Changes{"Title": {New: "b"}}})
				e.Data = map[string]any{"count": 3}
			} else if i == 2 {
				e.Targets = nil
			}

			activity.Record(e)
		}

		events := findEvents(t)
		require.Len(t, events, 5)
		slices.Reverse(events)

		return events
	}

	valid := map[uint]Signature{1: SignatureValid, 2: SignatureValid, 3: SignatureValid, 4: SignatureValid, 5: SignatureValid}

	// with returns the valid outcomes with another one for the entry with the ID 2.
	with := func(s Signature) map[uint]Signature {
		return map[uint]Signature{1: SignatureValid, 2: s, 3: SignatureValid, 4: SignatureValid, 5: SignatureValid}
	}

	t.Run("Empty", func(t *testing.T) {
		result, _ := checkAll(t, nil)
		assert.Empty(t, result)
	})
	t.Run("Valid", func(t *testing.T) {
		events := record(t)
		result, values := checkAll(t, events)
		assert.Equal(t, valid, result)
		assert.Contains(t, values[2], `{"count":3}`)
		assert.Contains(t, values[2], "fs6sg6bw45bnlqdw")
		assert.Equal(t, uint(5), events[0].ID, "the order of the caller is kept")

		// Only some entries, with others in between.
		result, _ = checkAll(t, []entity.AuditEvent{events[4], events[1]})
		assert.Equal(t, map[uint]Signature{1: SignatureValid, 4: SignatureValid}, result)
	})
	t.Run("EachColumn", func(t *testing.T) {
		record(t)

		stmt := &gorm.Statement{DB: entity.UnscopedDb()}
		require.NoError(t, stmt.Parse(&entity.AuditEvent{}))

		for _, name := range stmt.Schema.DBNames {
			if name == "id" {
				continue
			}

			event := entity.AuditEvent{}
			require.NoError(t, entity.UnscopedDb().Where("id = 2").First(&event).Error)

			value := any(gorm.Expr("'x'"))

			switch name {
			case "event_time":
				value = event.EventTime.AddDate(0, 0, 1)
			case "status", "severity":
				value = 99
			case "data":
				value = []byte(`{"count":4}`)
			}

			require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEvent{}).Where("id = 2").UpdateColumn(name, value).Error, name)
			result, _ := checkAll(t, findEvents(t))
			assert.Equal(t, with(SignatureChanged), result, name)
			require.NoError(t, entity.UnscopedDb().Save(&event).Error)
		}

		result, _ := checkAll(t, findEvents(t))
		assert.Equal(t, valid, result, "everything is restored")
	})
	t.Run("Targets", func(t *testing.T) {
		for name, change := range map[string]func(db *gorm.DB) error{
			"Changed": func(db *gorm.DB) error {
				return db.Model(&entity.AuditEventTarget{}).Where("event_id = 2 AND target_uid = 'as6sg6bxpogaaba7'").UpdateColumn("changes", []byte(`{}`)).Error
			},
			"Added": func(db *gorm.DB) error {
				return db.Create(&entity.AuditEventTarget{EventID: 2, TargetUID: "ps6sg6be2lvl0y11"}).Error
			},
			"Removed": func(db *gorm.DB) error {
				return db.Where("event_id = 2 AND target_uid = 'fs6sg6bw45bnlqdw'").Delete(&entity.AuditEventTarget{}).Error
			},
		} {
			events := record(t)
			require.NoError(t, change(entity.UnscopedDb()), name)
			result, _ := checkAll(t, events)
			assert.Equal(t, with(SignatureChanged), result, name)
		}
	})
	t.Run("InvalidJSON", func(t *testing.T) {
		events := record(t)
		require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEventTarget{}).Where("event_id = 2 AND target_uid = 'as6sg6bxpogaaba7'").UpdateColumn("changes", []byte(`{"Title":`)).Error)
		result, values := checkAll(t, events)
		assert.Equal(t, with(SignatureChanged), result)
		assert.Contains(t, values[2], "as6sg6bxpogaaba7")
		assert.Equal(t, 1, strings.Count(values[2], `{"Title":`), "only that of the other target")

		// Values without a key are not checked, but never passed on if they are invalid.
		require.NoError(t, entity.UnscopedDb().Model(&entity.AuditEvent{}).Where("id = 2").UpdateColumn("data", []byte(`<b>`)).Error)
		Disable()
		result, values = checkAll(t, findEvents(t))
		assert.Equal(t, map[uint]Signature{1: SignatureUnchecked, 2: SignatureChanged, 3: SignatureUnchecked, 4: SignatureUnchecked, 5: SignatureUnchecked}, result)
		assert.NotContains(t, values[2], "<b>")
	})
	t.Run("OtherKey", func(t *testing.T) {
		record(t)
		opt := testOptions(t)
		opt.Signer = func(bool) (Signer, error) { return testSigner("other"), nil }
		Disable()
		Configure(opt)
		result, _ := checkAll(t, findEvents(t))
		assert.Equal(t, map[uint]Signature{1: SignatureChanged, 2: SignatureChanged, 3: SignatureChanged, 4: SignatureChanged, 5: SignatureChanged}, result)
	})
	t.Run("NoKey", func(t *testing.T) {
		record(t)
		opt := testOptions(t)
		opt.Signer = func(create bool) (Signer, error) {
			assert.False(t, create, "a key must not be created")
			return nil, errors.New("no key")
		}
		Disable()
		Configure(opt)
		result, _ := checkAll(t, findEvents(t))
		assert.Equal(t, map[uint]Signature{1: SignatureUnchecked, 2: SignatureUnchecked, 3: SignatureUnchecked, 4: SignatureUnchecked, 5: SignatureUnchecked}, result)
	})
	t.Run("RemovedMeanwhile", func(t *testing.T) {
		// The entries were read before the retention has removed them.
		events := record(t)
		require.NoError(t, entity.UnscopedDb().Where("event_id <= 2").Delete(&entity.AuditEventTarget{}).Error)
		require.NoError(t, entity.UnscopedDb().Where("id <= 2").Delete(&entity.AuditEvent{}).Error)
		result, _ := checkAll(t, events)
		assert.Equal(t, map[uint]Signature{3: SignatureValid, 4: SignatureValid, 5: SignatureValid}, result)
	})
	t.Run("DatabaseError", func(t *testing.T) {
		events := record(t)
		name := "test:fail_audit_targets_" + rnd.Base36(8)
		failed := atomic.Bool{}
		db := entity.UnscopedDb()
		require.NoError(t, db.Callback().Row().Before("gorm:row").Register(name, func(db *gorm.DB) {
			failed.Store(true)
			_ = db.AddError(errLost)
		}))
		t.Cleanup(func() { _ = db.Callback().Row().Remove(name) })
		assert.ErrorIs(t, CheckEntries(db, events, func(entity.AuditEvent, []entity.AuditEventTarget, Signature) {}), errLost)
		assert.True(t, failed.Load())
	})
}

func TestValidJSON(t *testing.T) {
	for value, valid := range map[string]bool{"": true, "{}": true, `{"a":[1,null]}`: true, "null": true, "{": false, "a": false, "{}{}": false} {
		data := json.RawMessage(value)
		assert.Equal(t, valid, validJSON(&data), value)

		if valid {
			assert.Equal(t, value, string(data))
		} else {
			assert.Nil(t, data)
		}
	}
}
