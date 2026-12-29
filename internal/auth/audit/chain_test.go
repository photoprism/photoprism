package audit

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity"
)

func TestCanonicalBytes(t *testing.T) {
	event := newItem(longEntry("x")).event
	targets := []entity.AuditEventTarget{{TargetUID: "b", Changes: []byte("{}")}, {TargetUID: "a"}}
	want := canonicalBytes(event, targets)

	t.Run("Columns", func(t *testing.T) {
		// Every column except the hash changes the result, including those added later.
		rt := reflect.TypeFor[entity.AuditEvent]()

		for i := range rt.NumField() {
			changed := event

			switch f := reflect.ValueOf(&changed).Elem().Field(i); f.Kind() {
			case reflect.String:
				f.SetString(f.String() + "1")
			case reflect.Uint, reflect.Uint8:
				f.SetUint(f.Uint() + 1)
			case reflect.Int:
				f.SetInt(f.Int() + 1)
			case reflect.Slice:
				f.SetBytes(append(slices.Clone(f.Bytes()), '1'))
			case reflect.Struct:
				f.Set(reflect.ValueOf(changed.EventTime.Add(time.Second)))
			default:
				t.Fatalf("unexpected type of %s", rt.Field(i).Name)
			}

			if name := rt.Field(i).Name; name == "RowHash" {
				assert.Equal(t, want, canonicalBytes(changed, targets), name)
			} else {
				assert.NotEqual(t, want, canonicalBytes(changed, targets), name)
			}
		}
	})
	t.Run("Targets", func(t *testing.T) {
		assert.Equal(t, want, canonicalBytes(event, []entity.AuditEventTarget{targets[1], targets[0]}), "the order does not matter")
		assert.NotEqual(t, want, canonicalBytes(event, targets[:1]))
		assert.NotEqual(t, want, canonicalBytes(event, []entity.AuditEventTarget{{TargetUID: "b"}, {TargetUID: "a", Changes: []byte("{}")}}))
	})
	t.Run("MovedByte", func(t *testing.T) {
		a, b := event, event
		a.UserName, a.UserRole = "alicea", "dmin"
		b.UserName, b.UserRole = "alice", "admin"
		assert.NotEqual(t, canonicalBytes(a, nil), canonicalBytes(b, nil))
		assert.NotEqual(t, canonicalBytes(event, []entity.AuditEventTarget{{TargetUID: "a1", Changes: []byte("2")}}),
			canonicalBytes(event, []entity.AuditEventTarget{{TargetUID: "a", Changes: []byte("12")}}))
	})
	t.Run("TimeZone", func(t *testing.T) {
		e := event
		e.EventTime = e.EventTime.In(time.FixedZone("test", 7200))
		assert.Equal(t, want, canonicalBytes(e, targets))
	})
}

func TestAppendValue(t *testing.T) {
	assert.Equal(t, []byte{9, 0, 0, 0, 0, 0, 0, 0, 2, 'a', 'b'}, appendValue([]byte{9}, "ab"))
	assert.Equal(t, []byte{0, 0, 0, 0, 0, 0, 0, 0}, appendValue(nil, []byte{}))
}

func TestSignItems(t *testing.T) {
	signer := testSigner("test")
	items := []*item{newItem(testEntry("a")), newItem(testEntry("b"))}
	events := signItems(signer, items, 7, "previous")

	require.Len(t, events, 2)
	assert.EqualValues(t, 8, events[0].ID)
	assert.EqualValues(t, 9, events[1].ID)
	assert.Equal(t, "previous", events[0].PrevHash)
	assert.Equal(t, events[0].RowHash, events[1].PrevHash)
	assert.Len(t, events[0].RowHash, 64)
	assert.Zero(t, items[0].event.ID, "the items are not modified")
	assert.True(t, validHash(signer, events[1], items[1].targets))
	assert.False(t, validHash(signer, events[1], nil))
	assert.False(t, validHash(testSigner("other"), events[1], items[1].targets))
	assert.Equal(t, events[1].RowHash, rowHash(signer, events[1], items[1].targets))
}
