package activity

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/clean"
)

func TestEncodeJSON(t *testing.T) {
	b, err := EncodeJSON(map[string]any{"b": "<&>", "a": 1})

	require.NoError(t, err)
	assert.Equal(t, `{"a":1,"b":"<&>"}`, string(b))

	_, err = EncodeJSON(math.NaN())
	assert.Error(t, err)
}

func TestEncodeValue(t *testing.T) {
	assert.Equal(t, "null", string(encodeValue(nil, clean.Display)))
	assert.Equal(t, "null", string(encodeValue(math.NaN(), clean.Display)))
	assert.Equal(t, "null", string(encodeValue(panicValue{}, clean.Display)))
	assert.Equal(t, "12345678901234567890", string(encodeValue(uint64(12345678901234567890), clean.Display)))
	assert.Equal(t, `{"id":12345678901234567890,"name":"a b"}`,
		string(encodeValue(map[string]any{"name": "a\nb", "id": uint64(12345678901234567890)}, clean.Display)))
	assert.Equal(t, `["a b",1,[true]]`, string(encodeValue([]any{"a\nb", 1, []bool{true}}, clean.Display)))
}

func TestCleanValue(t *testing.T) {
	assert.Equal(t, []any{"A", 1, map[string]any{"b": "C"}},
		cleanValue([]any{"a", 1, map[string]any{"b": "c"}}, strings.ToUpper))
}

func TestEncodeData(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", encodeData(nil, 4096))
	})
	t.Run("Complete", func(t *testing.T) {
		assert.Equal(t, `{"files":2,"name":"a b"}`, encodeData(map[string]any{"name": "a\tb", "files": 2}, 4096))
	})
	t.Run("ShortensText", func(t *testing.T) {
		s := encodeData(map[string]any{"name": strings.Repeat("a", 5000) + ".jpg", "files": 2}, 4096)

		var data map[string]any

		require.NoError(t, json.Unmarshal([]byte(s), &data))
		assert.EqualValues(t, 2, data["files"])
		assert.Contains(t, data["name"], "a…a")
		assert.NotContains(t, data, "omitted")
	})
	t.Run("OmitsValues", func(t *testing.T) {
		data := map[string]any{"count": 1000}

		for i := range 40 {
			data[fmt.Sprintf("file%02d", i)] = strings.Repeat("b", 200+i)
		}

		s := encodeData(data, 4096)

		assert.LessOrEqual(t, len(s), 4096)
		require.NoError(t, json.Unmarshal([]byte(s), &data))
		assert.EqualValues(t, 1000, data["count"])
		assert.Greater(t, data["omitted"], 10.0)
	})
}

func TestEncodeChanges(t *testing.T) {
	t.Run("None", func(t *testing.T) {
		assert.Empty(t, encodeChanges(nil))
	})
	t.Run("Types", func(t *testing.T) {
		assert.Equal(t, `{"Albums":{"new":["as6sg6bipotaajfa"],"old":[]},"Favorite":{"new":true,"old":false},`+
			`"Lat":{"new":53.5461,"old":0,"src":"manual"},"Title":{"new":"<Harbor>\nat Dusk","old":null}}`,
			encodeChanges(changes.Changes{
				"Title":    {Old: nil, New: "<Harbor>\r\nat Dusk\x00"},
				"Lat":      {Old: 0.0, New: 53.5461, OldSrc: "meta", NewSrc: "manual"},
				"Favorite": {Old: false, New: true},
				"Albums":   {Old: []string{}, New: []string{"as6sg6bipotaajfa"}},
			}))
	})
	t.Run("Names", func(t *testing.T) {
		assert.Equal(t, `{"Camera":{"names":{"2":"EOS[U+0000] \"6D\"","3":"D800"},"new":3,"old":2,"src":"manual"}}`,
			encodeChanges(changes.Changes{"Camera": {Old: 2, New: 3, NewSrc: "manual", Names: map[string]string{"3": "D800", "2": "EOS\x00 \"6D\""}}}))
	})
	t.Run("Secret", func(t *testing.T) {
		assert.Equal(t, `{"Password":{"changed":true}}`,
			encodeChanges(changes.Changes{"Password": {Old: "old-secret", New: "new-secret", NewSrc: "x", Secret: true}}))
	})
	t.Run("LongText", func(t *testing.T) {
		text := strings.Repeat("ü", 10000)
		digest := sha256.Sum256([]byte(text))

		var fields map[string]map[string]any

		require.NoError(t, json.Unmarshal([]byte(encodeChanges(changes.Changes{"Caption": {Old: "", New: text}})), &fields))
		assert.Equal(t, "", fields["Caption"]["old"])
		assert.LessOrEqual(t, len(fields["Caption"]["new"].(string)), maxValueBytes)
		assert.Contains(t, fields["Caption"]["new"], "ü…ü")
		assert.EqualValues(t, 20000, fields["Caption"]["newSize"])
		assert.Equal(t, hex.EncodeToString(digest[:]), fields["Caption"]["newHash"])
		assert.NotContains(t, fields["Caption"], "oldSize")
	})
	t.Run("LargestCaption", func(t *testing.T) {
		text := strings.Repeat("\"\n🏔", 1365)

		var fields map[string]map[string]any

		require.NoError(t, json.Unmarshal([]byte(encodeChanges(changes.Changes{"Caption": {Old: "", New: text}})), &fields))
		assert.Equal(t, text, fields["Caption"]["new"])
	})
	t.Run("LongList", func(t *testing.T) {
		list := make([]string, 2000)

		for i := range list {
			list[i] = "as6sg6bipotaajfa"
		}

		var fields map[string]map[string]any

		require.NoError(t, json.Unmarshal([]byte(encodeChanges(changes.Changes{"Albums": {New: list}})), &fields))
		assert.IsType(t, "", fields["Albums"]["new"])
		assert.EqualValues(t, 2000*19+1, fields["Albums"]["newSize"])
	})
	t.Run("TooManyFields", func(t *testing.T) {
		c := make(changes.Changes)

		for i := range 600 {
			c[fmt.Sprint(i)] = changes.Change{Old: strings.Repeat("a", maxValueBytes), New: strings.Repeat("b", maxValueBytes)}
		}

		b := encodeChanges(c)

		assert.LessOrEqual(t, len(b), maxChangesBytes)
		assert.Contains(t, b, `"599":{"changed":true,"omitted":true}`)
	})
}

func TestOmittedChanges(t *testing.T) {
	assert.Empty(t, OmittedChanges(nil))
	assert.Equal(t, `{"Lat":{"changed":true,"omitted":true},"Title":{"changed":true,"omitted":true}}`, OmittedChanges([]string{"Title", "Lat"}))
	assert.Equal(t, `{"":{"changed":true,"omitted":true}}`, OmittedChanges([]string{strings.Repeat("a", maxChangesBytes)}))
}

func TestEncodeChange(t *testing.T) {
	field := make(map[string]json.RawMessage)
	encodeChange(field, "old", 1)
	assert.Equal(t, map[string]json.RawMessage{"old": json.RawMessage("1")}, field)
}

func TestEncodeNames(t *testing.T) {
	assert.Nil(t, encodeNames(nil))

	names := make(map[string]string)

	for i := range 200 {
		names[fmt.Sprintf("as6sg6bipota%04d", i)] = strings.Repeat("\"", 160)
	}

	var result map[string]string

	b := encodeNames(names)
	require.NoError(t, json.Unmarshal(b, &result))
	assert.LessOrEqual(t, len(b), maxValueBytes)
	assert.Greater(t, len(b), maxValueBytes-400)
	assert.Equal(t, names["as6sg6bipota0000"], result["as6sg6bipota0000"], "names that fit are complete")
	assert.NotContains(t, result, "as6sg6bipota0199")
}

func TestCleanLines(t *testing.T) {
	assert.Equal(t, "a\nb c", cleanLines("a\r\nb\fc\x00\xff"))
}

// panicValue is a value that cannot be encoded.
type panicValue struct{}

// MarshalJSON panics.
func (panicValue) MarshalJSON() ([]byte, error) { panic("test") }
