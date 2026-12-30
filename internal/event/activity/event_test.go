package activity

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/log/level"
)

func TestNewEvent(t *testing.T) {
	t.Run("Time", func(t *testing.T) {
		zone := time.FixedZone("test", 3600)
		result := NewEvent(Entry{Time: time.Date(2026, 12, 28, 10, 0, 0, 999, zone)})

		assert.Equal(t, time.Date(2026, 12, 28, 9, 0, 0, 999, time.UTC), result.Time)
		assert.WithinDuration(t, time.Now(), NewEvent(Entry{}).Time, time.Minute)
	})
	t.Run("Severity", func(t *testing.T) {
		assert.Equal(t, level.Info, NewEvent(Entry{}).Severity)
		assert.Equal(t, level.Warning, NewEvent(Entry{Severity: level.Warning}).Severity)
	})
	t.Run("Status", func(t *testing.T) {
		assert.Equal(t, 0, NewEvent(Entry{Status: -1}).Status)
		assert.Equal(t, 999, NewEvent(Entry{Status: 100000}).Status)
	})
	t.Run("Independent", func(t *testing.T) {
		names := []string{"a", "b"}
		e := testEntry("copy")
		e.Data = map[string]any{"names": names}
		e.Targets[0].Changes["Albums"] = changes.Change{New: names}

		result := NewEvent(e)
		want := result
		want.Targets = slices.Clone(result.Targets)

		names[0], e.Data["names"], e.Targets[0].UID = "changed", nil, "changed"
		e.Targets[0].Changes["Title"] = changes.Change{New: "changed"}
		delete(e.Targets[0].Changes, "Albums")

		assert.Equal(t, want, result)
		assert.Equal(t, `{"names":["a","b"]}`, result.Data)
		assert.Equal(t, `{"Albums":{"new":["a","b"],"old":null},"Title":{"new":"after-value","old":"before-value"}}`, result.Targets[0].Changes)
	})
	t.Run("Size", func(t *testing.T) {
		e := testEntry("size")
		small := NewEvent(e).Size

		e.Path, e.Message = strings.Repeat("a", 1000), strings.Repeat("b", 1000)
		e.Data = map[string]any{"name": strings.Repeat("c", 1000)}
		assert.Greater(t, NewEvent(e).Size, small+2900)

		e.Targets[0].Changes = changes.Changes{"Caption": {New: strings.Repeat("a", 10000)}}
		assert.Greater(t, NewEvent(e).Size, small+12900)

		e.Targets = append(e.Targets, Target{UID: "a"}, Target{UID: "b"})
		assert.Greater(t, NewEvent(e).Size, small+12900+2*targetOverhead)
	})
	t.Run("OmitsValues", func(t *testing.T) {
		e := testEntry("large")
		e.Targets = nil

		text := strings.Repeat("a", maxValueBytes)

		for i := range 1100 {
			e.Targets = append(e.Targets, Target{UID: fmt.Sprint(i), Changes: changes.Changes{"Caption": {Old: text, New: text}}})
		}

		result := NewEvent(e)

		require.Len(t, result.Targets, 1100)
		assert.Less(t, result.Size, 1<<20)
		assert.Equal(t, `{"Caption":{"changed":true,"omitted":true}}`, result.Targets[1099].Changes)

		// Half of them fit.
		e.Targets = e.Targets[:550]
		assert.Contains(t, NewEvent(e).Targets[549].Changes, text)
	})
	t.Run("Forwarded", func(t *testing.T) {
		e := Entry{Actor: Actor{ForwardedFor: strings.Repeat("192.0.2.1, ", 100) + "198.51.100.7"}}

		assert.True(t, strings.HasSuffix(NewEvent(e).ForwardedFor, "192.0.2.1, 198.51.100.7"))
	})
}

func TestEvent_OmitValues(t *testing.T) {
	long := `{"Title":{"new":"` + strings.Repeat("a", 100) + `","old":""}}`
	e := Event{Size: 1000, Targets: []EventTarget{
		{UID: "a", Changes: long, Fields: []string{"Title"}},
		{UID: "b", Changes: `{"Lat":{"new":1,"old":0}}`, Fields: []string{"Lat"}},
		{UID: "c"},
	}}

	e.omitValues()
	assert.Equal(t, `{"Title":{"changed":true,"omitted":true}}`, e.Targets[0].Changes)
	assert.Equal(t, `{"Lat":{"new":1,"old":0}}`, e.Targets[1].Changes)
	assert.Empty(t, e.Targets[2].Changes)
	assert.Equal(t, 1000-len(long)+len(e.Targets[0].Changes), e.Size)
}

func TestCleanActor(t *testing.T) {
	// Every field is sanitized and none is mixed up, including those added later.
	var a Actor

	v := reflect.ValueOf(&a).Elem()

	for i := range v.NumField() {
		v.Field(i).SetString(" " + v.Type().Field(i).Name + "\n")
	}

	v = reflect.ValueOf(cleanActor(a))

	for i := range v.NumField() {
		assert.Equal(t, v.Type().Field(i).Name, v.Field(i).String())
	}
}

func TestNewEventTargets(t *testing.T) {
	t.Run("Merged", func(t *testing.T) {
		list := []Target{
			{UID: "ps6sg6be2lvl0yh7", Changes: changes.Changes{"Title": {Old: "a", New: "b", OldSrc: "meta"}}},
			{UID: ""},
			{UID: "fs6sg6bw45bnlqdw"},
			{UID: " ps6sg6be2lvl0yh7", Changes: changes.Changes{"Title": {Old: "b", New: "c"}, "Lat": {Old: 0, New: 1}}},
			{UID: "ps6sg6be2lvl0yh7"},
		}

		result := newEventTargets(list)

		require.Len(t, result, 2)
		assert.Equal(t, "ps6sg6be2lvl0yh7", result[0].UID)
		assert.JSONEq(t, `{"Title":{"old":"a","new":"c"},"Lat":{"old":0,"new":1}}`, result[0].Changes)
		assert.Equal(t, "fs6sg6bw45bnlqdw", result[1].UID)
		assert.Empty(t, result[1].Changes)
		assert.Equal(t, []string{"Lat", "Title"}, result[0].Fields)
		assert.Empty(t, result[1].Fields)
		assert.Equal(t, "b", list[0].Changes["Title"].New, "the changes of the caller are not modified")
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Nil(t, newEventTargets(nil))
	})
}

func TestMergeChanges(t *testing.T) {
	secret := changes.Changes{"Password": {Secret: true}}

	assert.Equal(t, secret, mergeChanges(nil, secret))
	assert.Equal(t, secret, mergeChanges(secret, nil))
	assert.True(t, mergeChanges(secret, changes.Changes{"Password": {New: "x"}})["Password"].Secret)
}

func TestMergeNames(t *testing.T) {
	a, b := map[string]string{"1": "a"}, map[string]string{"2": "b"}

	assert.Equal(t, b, mergeNames(nil, b))
	assert.Equal(t, map[string]string{"1": "a", "2": "b"}, mergeNames(a, b))
	assert.Len(t, a, 1, "the names of the caller are not modified")

	merged := mergeChanges(changes.Changes{"Camera": {Old: 1, New: 2, Names: a}}, changes.Changes{"Camera": {Old: 2, New: 3, Names: b}})
	assert.Equal(t, changes.Change{Old: 1, New: 3, Names: map[string]string{"1": "a", "2": "b"}}, merged["Camera"])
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

func TestCleanBytes(t *testing.T) {
	assert.Equal(t, "東", cleanBytes(" 東京", 5))
	assert.Equal(t, "", cleanBytes("東", 2))
}
