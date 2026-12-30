package audit

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/log/level"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// setFields sets every field of the struct to a value that no other field has, and returns the values by name. Fields
// that already have a value are not changed, and their names are returned as well.
func setFields(t *testing.T, v reflect.Value) (values map[string]string, others []string) {
	t.Helper()

	values = make(map[string]string)

	for i := range v.NumField() {
		name, f := v.Type().Field(i).Name, v.Field(i)

		switch {
		case v.Type().Field(i).Anonymous:
			embedded, names := setFields(t, f)
			maps.Copy(values, embedded)
			others = append(others, names...)
		case !f.IsZero():
			others = append(others, name)
		case f.Kind() == reflect.String:
			f.SetString("a " + name)
			values[name] = f.String()
		case f.Kind() == reflect.Int:
			f.SetInt(int64(200 + i))
			values[name] = fmt.Sprint(f.Int())
		default:
			t.Fatalf("no value for %s", name)
		}
	}

	return values, others
}

// TestRecord_Fields checks that every field of an entry is stored in its column, including those added later.
func TestRecord_Fields(t *testing.T) {
	resetLog(t)
	Configure(testOptions(t))

	// Where an old value comes from is the only thing that is not stored.
	change := changes.Change{Old: "a Old", New: "a New", OldSrc: "a OldSrc", NewSrc: "a NewSrc", Names: map[string]string{"a ID": "a Name"}}
	require.Equal(t, 6, reflect.TypeOf(change).NumField(), "a new field has to be stored")

	target := activity.Target{UID: "a UID", Changes: changes.Changes{"Title": change, "Password": {Secret: true}}}
	require.Equal(t, 2, reflect.TypeOf(target).NumField(), "a new field has to be stored")

	e := activity.Entry{
		Severity: level.Warning,
		Data:     map[string]any{"name": "a Data"},
		Targets:  []activity.Target{target, {UID: "a UID 2"}},
		Time:     time.Date(2026, 12, 29, 10, 11, 12, 987654321, time.UTC),
	}

	want, others := setFields(t, reflect.ValueOf(&e).Elem())
	require.ElementsMatch(t, []string{"Severity", "Data", "Targets", "Time"}, others, "another field has to be compared below")
	activity.Record(e)

	rows := findEvents(t)
	require.Len(t, rows, 1)

	row := reflect.ValueOf(rows[0])

	for name, value := range want {
		f := row.FieldByName(name)

		if assert.True(t, f.IsValid(), "%s has no column", name) {
			assert.Equal(t, value, fmt.Sprint(f.Interface()), name)
		}
	}

	assert.Equal(t, level.Warning, rows[0].Severity)
	assert.Equal(t, `{"name":"a Data"}`, string(rows[0].Data))
	assert.True(t, time.Date(2026, 12, 29, 10, 11, 12, 0, time.UTC).Equal(rows[0].EventTime), rows[0].EventTime)

	// Every column belongs to a field, or is set when the entry is signed.
	for i := range row.NumField() {
		switch name := row.Type().Field(i).Name; name {
		case "ID", "EventTime", "Severity", "Data", "PrevHash", "RowHash", "KeyID":
		default:
			assert.Contains(t, want, name)
		}
	}

	targets := findTargets(t, rows[0].ID)
	require.Len(t, targets, 2)
	assert.Equal(t, "a UID", targets[0].TargetUID)
	assert.Equal(t, `{"Password":{"changed":true},"Title":{"names":{"a ID":"a Name"},"new":"a New","old":"a Old","src":"a NewSrc"}}`, string(targets[0].Changes))
	assert.Equal(t, "a UID 2", targets[1].TargetUID)
	assert.Nil(t, targets[1].Changes)
}

// signedEntries returns entries that use every part of the stored form.
func signedEntries() []activity.Entry {
	now := time.Date(2026, 12, 29, 10, 11, 12, 987654321, time.FixedZone("test", 3600))
	many := make(changes.Changes)
	long := longEntry(strings.Repeat("a\u202e\x00 東京, ", 2000) + "end")
	long.Time = now

	for i := range 600 {
		many[fmt.Sprintf("Field%d", i)] = changes.Change{Old: strings.Repeat("a", 16000), New: strings.Repeat("b", 16000)}
	}

	return []activity.Entry{
		{
			Actor: activity.Actor{
				UserUID: "uqxetse3cy5eo9z2", UserName: "alice", UserRole: "admin", ClientUID: "cs5gfen1bgxz7s9i", ClientName: "Müller's \"App\" <1>",
				AuthProvider: "local", AuthMethod: "2fa", SessionRef: "sessxkkcabcd", Source: activity.SourceWeb, Endpoint: "PUT /api/v1/photos/:uid",
				ClientIP: "2001:db8::1", RemoteAddr: "192.0.2.1", ForwardedFor: "198.51.100.7, 203.0.113.9", UserAgent: "Mozilla/5.0 (東京) 🏔️",
			},
			OwnerUID: "uqxc08w3d0ej2283", Channel: activity.ChannelUpdate, Action: activity.ActionBatch, Outcome: status.Succeeded, Status: 200, Severity: level.Notice,
			Path: "2026/12/Zürich\u202e\x00 & 東京.jpg", Message: "first\nsecond <b>&</b>", Time: now,
			Data: map[string]any{"count": 2, "name": "a\u2028b", "none": nil, "list": []string{"b", "a"}, "size": uint64(1 << 60), "ratio": 0.1, "links": []map[string]any{{"slug": "a\nb", "id": uint64(1<<60 + 1)}}},
			Targets: []activity.Target{
				{UID: "ps6sg6be2lvl0yh8", Changes: changes.Changes{
					"Title":    {Old: "", New: "replaced", NewSrc: "meta"},
					"Caption":  {Old: "one\r\ntwo\ttabs", New: nil, OldSrc: "meta"},
					"TakenAt":  {Old: time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC), New: (*time.Time)(nil)},
					"Lat":      {Old: 48.137154, New: 0.0},
					"Favorite": {Old: false, New: true},
					"Labels":   {Old: []string{}, New: map[string]any{"b": 1, "a": []any{nil, "x"}}},
					"Password": {Old: "secret", New: "secret", Secret: true},
					"Passcode": {Secret: true},
					"Subjects": {Old: []string{"a\u202e\x00b"}, New: map[string]any{"n\u200b": uint64(1<<60 + 1), "t": "x"}},
					"EditedAt": {Old: now, New: &now},
				}},
				{UID: "ps6sg6be2lvl0yh7"},
				{UID: " ps6sg6be2lvl0yh8 ", Changes: changes.Changes{
					"Title":    {Old: "ignored", New: "Tōkyō › \"夜\" & <day>", NewSrc: "manual"},
					"Year":     {Old: 2020, New: 2021},
					"Passcode": {Old: "secret", New: "secret"},
				}},
				{UID: "ps6sg6be2lvl0yh8"},
				{UID: "ps6sg6be2lvl0yh9\x00", Changes: changes.Changes{}},
				{UID: ""},
			},
		},
		{Time: now},
		{Time: now, Data: map[string]any{}, Targets: []activity.Target{}},
		long,
		{
			Actor: activity.Actor{Source: activity.SourceCLI}, Channel: activity.ChannelConfig, Action: activity.ActionOptions, Outcome: status.Failed, Status: -1, Severity: level.Error, Time: now,
			Path: strings.Repeat("folder/", 300), Message: strings.Repeat("東京 ", 1000),
			Data: map[string]any{"keys": strings.Split(strings.Repeat("AuthMode ", 1000), " "), "text": strings.Repeat("x", 5000), "n": 1},
			Targets: []activity.Target{
				{UID: "long", Changes: changes.Changes{"Notes": {Old: strings.Repeat("ü", 20000), New: map[string]string{"a": strings.Repeat("b", 20000)}}}},
				{UID: "omitted", Changes: many},
			},
		},
	}
}

// keepingSigner keeps what it has signed by its signature.
type keepingSigner struct {
	Signer
	signed map[string][]byte
}

// Sign returns the signature of data.
func (s keepingSigner) Sign(data []byte) []byte {
	result := s.Signer.Sign(data)
	s.signed[hex.EncodeToString(result)] = slices.Clone(data)

	return result
}

// TestRecord_Signed compares the signed bytes and hashes with those in a file. If only the encoding of values changes, the
// file may be updated, but not for another canonical form, with which stored entries would no longer match their signature.
func TestRecord_Signed(t *testing.T) {
	resetLog(t)

	signer := keepingSigner{Signer: testSigner("test"), signed: make(map[string][]byte)}
	opt := testOptions(t)
	opt.Signer = func(bool) (Signer, error) { return signer, nil }
	Configure(opt)

	for _, e := range signedEntries() {
		activity.Record(e)
	}

	rows := findEvents(t)
	require.Len(t, rows, 5)

	// The large entries are compared by their digest.
	type signed struct{ Bytes, Digest, Hash string }

	result := make([]signed, len(rows))

	for i, row := range rows {
		b := signer.signed[row.RowHash]

		require.NotEmpty(t, b)

		if result[i] = (signed{Digest: rnd.Sha256(b), Hash: row.RowHash}); len(b) < 4096 {
			result[i].Bytes = fmt.Sprintf("%+q", b)
		}
	}

	var want []signed

	data, err := os.ReadFile(filepath.Join("testdata", "signed.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &want))
	assert.Equal(t, want, result)

	assert.Contains(t, string(findTargets(t, rows[4].ID)[1].Changes), `{"Field0":{"changed":true,"omitted":true},`)

	assert.Equal(t, Result{Checked: 5}, verifyChain(t))
}
