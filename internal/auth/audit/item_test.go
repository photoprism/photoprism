package audit

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/clean"
)

// longEntry returns an entry with the same text in every field.
func longEntry(s string) activity.Entry {
	return activity.Entry{
		Actor: activity.Actor{
			UserUID: s, UserName: s, UserRole: s, ClientUID: s, ClientName: s, AuthProvider: s, AuthMethod: s,
			SessionRef: s, Source: s, Endpoint: s, ClientIP: s, RemoteAddr: s, ForwardedFor: s, UserAgent: s,
		},
		OwnerUID: s,
		Channel:  activity.Channel(s),
		Action:   activity.Action(s),
		Outcome:  s,
		Status:   200,
		Path:     s,
		Message:  s,
		Data:     map[string]any{"name": s, s: 1},
		Targets:  []activity.Target{{UID: s, Changes: changes.Changes{s: {Old: s, New: 1, NewSrc: s}}}},
	}
}

// TestNewItem_Fits checks that every text fits its column and is returned by the database as it was signed.
func TestNewItem_Fits(t *testing.T) {
	stmt := &gorm.Statement{DB: entity.UnscopedDb()}

	require.NoError(t, stmt.Parse(&entity.AuditEvent{}))

	for name, s := range map[string]string{
		"Long":      strings.Repeat("東京 x ", 2000),
		"Control":   strings.Repeat("a\x00b\r\n\tc\x7f\u202ed ", 500),
		"Invalid":   strings.Repeat("\xff\xfe\x80 abc", 500),
		"Escapes":   strings.Repeat(`\x41 '"\ %s ? `, 500),
		"Separator": strings.Repeat("a › b \u2028", 500),
		"Emoji":     strings.Repeat("🏔️", 2000),
		"Short":     " x ",
		"Empty":     "",
	} {
		t.Run(name, func(t *testing.T) {
			resetLog(t)
			captureLog(t)

			it := newItem(longEntry(s))
			rv := reflect.ValueOf(it.event)

			for _, f := range stmt.Schema.Fields {
				var v string

				switch column := rv.FieldByName(f.Name); column.Kind() {
				case reflect.String:
					v = column.String()
				case reflect.Slice:
					v = string(column.Bytes())
				default:
					continue
				}

				assert.True(t, utf8.ValidString(v), f.Name)
				assert.NotContains(t, v, "\x00", f.Name)
				assert.NotContains(t, v, "\n", f.Name)
				assert.Equal(t, clean.Display(v), v, f.Name)

				if f.DataType == schema.Bytes {
					assert.LessOrEqual(t, len(v), f.Size, f.Name)
				} else {
					assert.LessOrEqual(t, utf8.RuneCountInString(v), f.Size, f.Name)
				}
			}

			n, err := commitBatch(newRecorder(testOptions(t)), []*item{it})

			require.NoError(t, err)
			require.Equal(t, 1, n)

			found := findEvents(t)

			require.Len(t, found, 1)
			assert.True(t, it.event.EventTime.Equal(found[0].EventTime))

			targets := findTargets(t, found[0].ID)

			assert.True(t, validHash(testSigner("test"), found[0], targets))

			found[0].EventTime, found[0].ID = it.event.EventTime, it.event.ID
			found[0].KeyID, found[0].RowHash = "", ""
			assert.Equal(t, it.event, found[0])
			require.Len(t, targets, len(it.targets))

			for i := range targets {
				assert.Equal(t, it.targets[i].TargetUID, targets[i].TargetUID)
				assert.Equal(t, string(it.targets[i].Changes), string(targets[i].Changes))
			}
		})
	}
}

func TestEventItem(t *testing.T) {
	t.Run("Time", func(t *testing.T) {
		e := activity.Event{Time: time.Date(2026, 12, 28, 9, 0, 0, 999, time.UTC)}

		assert.Equal(t, time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC), eventItem(e).event.EventTime)
		assert.Equal(t, 999, e.Time.Nanosecond())
	})
	t.Run("Targets", func(t *testing.T) {
		it := eventItem(activity.Event{Size: 7, Targets: []activity.EventTarget{{UID: "a", Changes: "{}", Fields: []string{"Title"}}, {UID: "b"}}})

		assert.Equal(t, []entity.AuditEventTarget{{TargetUID: "a", Changes: []byte("{}")}, {TargetUID: "b"}}, it.targets)
		assert.Equal(t, [][]string{{"Title"}, nil}, it.fields)
		assert.Equal(t, 7, it.size)
	})
	t.Run("NoTargets", func(t *testing.T) {
		it := eventItem(activity.Event{Targets: []activity.EventTarget{}})

		assert.Nil(t, it.targets)
		assert.Nil(t, it.fields)
	})
}

func TestNewItem(t *testing.T) {
	assert.Equal(t, "a", newItem(activity.Entry{Path: "a"}).event.Path)
	t.Run("Copies", func(t *testing.T) {
		// A short part of a long value must not refer to it.
		long := strings.Repeat("a", 100000)
		begin := uintptr(unsafe.Pointer(unsafe.StringData(long))) //nolint:gosec // compares addresses only
		rv := reflect.ValueOf(newItem(longEntry(long)).event)

		for i := range rv.NumField() {
			if f := rv.Field(i); f.Kind() == reflect.String && f.Len() > 0 {
				p := uintptr(unsafe.Pointer(unsafe.StringData(f.String()))) //nolint:gosec // compares addresses only
				assert.False(t, p >= begin && p < begin+uintptr(len(long)), rv.Type().Field(i).Name)
			}
		}
	})
}

func TestItem_OmitValues(t *testing.T) {
	entry := testEntry("omit")
	entry.Targets[0].Changes = changes.Changes{"Title": {Old: "before-value", New: strings.Repeat("a", 100)}}

	e := activity.NewEvent(entry)
	targets := slices.Clone(e.Targets)
	it := eventItem(e)
	size, n := it.size, len(it.targets[0].Changes)

	it.omitValues()
	assert.JSONEq(t, `{"Title":{"changed":true,"omitted":true}}`, string(it.targets[0].Changes))
	assert.Equal(t, size-n+len(it.targets[0].Changes), it.size)
	assert.Equal(t, targets, e.Targets, "the event is not changed, as others may use it")

	// Values that are shorter than the note that they are left out are kept.
	entry.Targets[0].Changes = changes.Changes{"Favorite": {Old: false, New: true}}
	it = newItem(entry)
	it.omitValues()
	assert.JSONEq(t, `{"Favorite":{"old":false,"new":true}}`, string(it.targets[0].Changes))
}

func TestRawJSON(t *testing.T) {
	assert.Nil(t, rawJSON(""))
	assert.Equal(t, json.RawMessage("{}"), rawJSON("{}"))
}
