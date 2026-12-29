package activity

import (
	"fmt"
	"reflect"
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
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/log/level"
)

// longEntry returns an entry with the same text in every field.
func longEntry(s string) Entry {
	return Entry{
		Actor: Actor{
			UserUID: s, UserName: s, UserRole: s, ClientUID: s, ClientName: s, AuthProvider: s, AuthMethod: s,
			SessionRef: s, Source: s, Endpoint: s, ClientIP: s, RemoteAddr: s, ForwardedFor: s, UserAgent: s,
		},
		OwnerUID: s,
		Channel:  Channel(s),
		Action:   Action(s),
		Outcome:  s,
		Status:   200,
		Path:     s,
		Message:  s,
		Data:     map[string]any{"name": s, s: 1},
		Targets:  []Target{{UID: s, Changes: changes.Changes{s: {Old: s, New: 1, NewSrc: s}}}},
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
				if f.IndirectFieldType.Kind() != reflect.String {
					continue
				}

				v := rv.FieldByName(f.Name).String()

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
			assert.True(t, it.event == found[0], "%.2000v", found[0])
			require.Len(t, targets, len(it.targets))

			for i := range targets {
				assert.Equal(t, it.targets[i].TargetUID, targets[i].TargetUID)
				assert.Equal(t, string(it.targets[i].Changes), string(targets[i].Changes))
			}
		})
	}
}

func TestNewItem(t *testing.T) {
	t.Run("Time", func(t *testing.T) {
		zone := time.FixedZone("test", 3600)
		it := newItem(Entry{Time: time.Date(2026, 12, 28, 10, 0, 0, 999, zone)})

		assert.Equal(t, time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC), it.event.EventTime)
	})
	t.Run("Severity", func(t *testing.T) {
		assert.Equal(t, level.Info, newItem(Entry{}).event.Severity)
		assert.Equal(t, level.Warning, newItem(Entry{Severity: level.Warning}).event.Severity)
	})
	t.Run("Status", func(t *testing.T) {
		assert.Equal(t, 0, newItem(Entry{Status: -1}).event.Status)
		assert.Equal(t, 999, newItem(Entry{Status: 100000}).event.Status)
	})
	t.Run("Size", func(t *testing.T) {
		e := testEntry("size")
		small := newItem(e).size

		e.Path, e.Message = strings.Repeat("a", 1000), strings.Repeat("b", 1000)
		e.Data = map[string]any{"name": strings.Repeat("c", 1000)}
		assert.Greater(t, newItem(e).size, small+2900)

		e.Targets[0].Changes = changes.Changes{"Caption": {New: strings.Repeat("a", 10000)}}
		assert.Greater(t, newItem(e).size, small+12900)

		e.Targets = append(e.Targets, Target{UID: "a"}, Target{UID: "b"})
		assert.Greater(t, newItem(e).size, small+12900+2*targetOverhead)
	})
	t.Run("OmitsValues", func(t *testing.T) {
		e := testEntry("large")
		e.Targets = nil

		text := strings.Repeat("a", maxValueBytes)

		for i := range 1100 {
			e.Targets = append(e.Targets, Target{UID: fmt.Sprint(i), Changes: changes.Changes{"Caption": {Old: text, New: text}}})
		}

		it := newItem(e)

		require.Len(t, it.targets, 1100)
		assert.Less(t, it.size, 1<<20)
		assert.Equal(t, `{"Caption":{"changed":true,"omitted":true}}`, string(it.targets[1099].Changes))
	})
	t.Run("Forwarded", func(t *testing.T) {
		e := Entry{Actor: Actor{ForwardedFor: strings.Repeat("192.0.2.1, ", 100) + "198.51.100.7"}}

		assert.True(t, strings.HasSuffix(newItem(e).event.ForwardedFor, "192.0.2.1, 198.51.100.7"))
	})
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

func TestNewTargets(t *testing.T) {
	t.Run("Merged", func(t *testing.T) {
		list := []Target{
			{UID: "ps6sg6be2lvl0yh7", Changes: changes.Changes{"Title": {Old: "a", New: "b", OldSrc: "meta"}}},
			{UID: ""},
			{UID: "fs6sg6bw45bnlqdw"},
			{UID: " ps6sg6be2lvl0yh7", Changes: changes.Changes{"Title": {Old: "b", New: "c"}, "Lat": {Old: 0, New: 1}}},
			{UID: "ps6sg6be2lvl0yh7"},
		}

		result, fields := newTargets(list)

		require.Len(t, result, 2)
		assert.Equal(t, "ps6sg6be2lvl0yh7", result[0].TargetUID)
		assert.JSONEq(t, `{"Title":{"old":"a","new":"c"},"Lat":{"old":0,"new":1}}`, string(result[0].Changes))
		assert.Equal(t, "fs6sg6bw45bnlqdw", result[1].TargetUID)
		assert.Empty(t, result[1].Changes)
		assert.Equal(t, [][]string{{"Lat", "Title"}, nil}, fields)
		assert.Equal(t, "b", list[0].Changes["Title"].New, "the changes of the caller are not modified")
	})
	t.Run("Empty", func(t *testing.T) {
		targets, fields := newTargets(nil)

		assert.Empty(t, targets)
		assert.Empty(t, fields)
	})
}

func TestMergeChanges(t *testing.T) {
	secret := changes.Changes{"Password": {Secret: true}}

	assert.Equal(t, secret, mergeChanges(nil, secret))
	assert.Equal(t, secret, mergeChanges(secret, nil))
	assert.True(t, mergeChanges(secret, changes.Changes{"Password": {New: "x"}})["Password"].Secret)
}

func TestCleanText(t *testing.T) {
	assert.Equal(t, "東京", cleanText(" 東京タワー ", 2))
	assert.Equal(t, "a b[U+0000]", cleanText("a\nb\x00", 64))
}

func TestCleanForwarded(t *testing.T) {
	assert.Equal(t, "192.0.2.1, 198.51.100.7", cleanForwarded("192.0.2.1, 198.51.100.7", 255))

	s := cleanForwarded(strings.Repeat("x", 100000)+"\n, 203.0.113.9, 198.51.100.7", 255)

	assert.LessOrEqual(t, len(s), 255)
	assert.True(t, strings.HasSuffix(s, " , 203.0.113.9, 198.51.100.7"), s)
}

func TestItem_OmitValues(t *testing.T) {
	e := testEntry("omit")
	e.Targets[0].Changes = changes.Changes{"Title": {Old: "before-value", New: strings.Repeat("a", 100)}}

	it := newItem(e)
	size := it.size

	it.omitValues()
	assert.JSONEq(t, `{"Title":{"changed":true,"omitted":true}}`, string(it.targets[0].Changes))
	assert.Less(t, it.size, size)

	// Values that are shorter than the note that they are left out are kept.
	e.Targets[0].Changes = changes.Changes{"Favorite": {Old: false, New: true}}
	it = newItem(e)
	it.omitValues()
	assert.JSONEq(t, `{"Favorite":{"old":false,"new":true}}`, string(it.targets[0].Changes))
}

func TestCleanBytes(t *testing.T) {
	assert.Equal(t, "東", cleanBytes(" 東京", 5))
	assert.Equal(t, "", cleanBytes("東", 2))
}
