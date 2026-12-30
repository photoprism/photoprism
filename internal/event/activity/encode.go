package activity

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"slices"

	"github.com/photoprism/photoprism/internal/form/changes"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/rnd"
)

const (
	// maxValueBytes is the size above which the value of a changed field is shortened.
	maxValueBytes = 16 * 1024
	// maxDataValueBytes is the size to which a text is shortened if the data of an entry does not fit.
	maxDataValueBytes = 256
	// maxChangesBytes is the size of the column that holds the changes of a target.
	maxChangesBytes = 16777215
)

// EncodeJSON returns the JSON encoding of v with sorted keys and without HTML escaping.
func EncodeJSON(v any) ([]byte, error) {
	var b bytes.Buffer

	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)

	if err := enc.Encode(v); err != nil {
		return nil, err
	}

	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// encodeValue returns the JSON encoding of v with every text sanitized by f, or null if it cannot be encoded.
func encodeValue(v any, f func(string) string) (result json.RawMessage) {
	// A type that fails to encode itself must not prevent the entry.
	defer func() {
		if recover() != nil {
			result = json.RawMessage("null")
		}
	}()

	switch val := v.(type) {
	case nil:
		return json.RawMessage("null")
	case string:
		v = f(val)
	default:
		if b, err := EncodeJSON(v); err != nil {
			return json.RawMessage("null")
		} else if bytes.IndexByte(b, '"') < 0 {
			return b
		} else {
			var decoded any

			// Numbers are kept as they are written, since a large one would lose digits as a float.
			dec := json.NewDecoder(bytes.NewReader(b))
			dec.UseNumber()

			if err = dec.Decode(&decoded); err != nil {
				return json.RawMessage("null")
			}

			v = cleanValue(decoded, f)
		}
	}

	b, err := EncodeJSON(v)

	if err != nil {
		return json.RawMessage("null")
	}

	return b
}

// cleanValue returns a decoded JSON value with every text sanitized by f.
func cleanValue(v any, f func(string) string) any {
	switch val := v.(type) {
	case string:
		return f(val)
	case []any:
		for i := range val {
			val[i] = cleanValue(val[i], f)
		}
	case map[string]any:
		for k := range val {
			val[k] = cleanValue(val[k], f)
		}
	}

	return v
}

// encodeData returns the JSON object with the details of an entry, limited to maxBytes. If it is too long, texts
// are shortened, then the longest values are left out and counted as "omitted".
func encodeData(data map[string]any, maxBytes int) string {
	if len(data) == 0 {
		return ""
	}

	values := make(map[string]json.RawMessage, len(data))

	for k, v := range data {
		values[clean.Display(k)] = encodeValue(v, clean.Display)
	}

	b, err := EncodeJSON(values)

	if err != nil {
		return ""
	} else if len(b) <= maxBytes {
		return string(b)
	}

	for k, v := range data {
		values[clean.Display(k)] = encodeValue(v, func(s string) string {
			return clean.ClipMiddle(clean.Display(s), maxDataValueBytes)
		})
	}

	names := slices.SortedFunc(maps.Keys(values), func(a, b string) int {
		return cmp.Or(cmp.Compare(len(values[b]), len(values[a])), cmp.Compare(a, b))
	})

	for i := 0; ; i++ {
		if b, err = EncodeJSON(values); err != nil {
			return ""
		} else if len(b) <= maxBytes || i >= len(names) {
			break
		}

		delete(values, names[i])
		values["omitted"] = encodeValue(i+1, clean.Display)
	}

	return string(b)
}

// encodeChanges returns the JSON object with the changed fields of a target, or an empty string if there are none.
func encodeChanges(c changes.Changes) string {
	if len(c) == 0 {
		return ""
	}

	fields := make(map[string]map[string]json.RawMessage, len(c))

	for name, change := range c {
		field := make(map[string]json.RawMessage, 3)

		if change.Secret {
			field["changed"] = json.RawMessage("true")
		} else {
			encodeChange(field, "old", change.Old)
			encodeChange(field, "new", change.New)

			if change.NewSrc != "" {
				field["src"] = encodeValue(change.NewSrc, clean.Display)
			}

			if names := encodeNames(change.Names); names != nil {
				field["names"] = names
			}
		}

		fields[clean.Display(name)] = field
	}

	b, err := EncodeJSON(fields)

	if err == nil && len(b) <= maxChangesBytes {
		return string(b)
	}

	return OmittedChanges(c.Fields())
}

// OmittedChanges returns the JSON object for changed fields whose values are left out because of their size.
func OmittedChanges(names []string) string {
	if len(names) == 0 {
		return ""
	}

	fields := make(map[string]map[string]bool, len(names))

	for _, name := range names {
		fields[clean.Display(name)] = map[string]bool{"changed": true, "omitted": true}
	}

	if b, err := EncodeJSON(fields); err == nil && len(b) <= maxChangesBytes {
		return string(b)
	}

	return `{"":{"changed":true,"omitted":true}}`
}

// encodeChange adds the previous or new value of a field to its JSON object. A long value is cut in the middle, and
// its full size and SHA-256 digest are added.
func encodeChange(field map[string]json.RawMessage, name string, v any) {
	value := encodeValue(v, cleanLines)

	if len(value) <= maxValueBytes {
		field[name] = value
		return
	}

	// A long text is measured and hashed as such, any other value in its JSON form.
	text := string(value)

	if s, ok := v.(string); ok {
		text = cleanLines(s)
	}

	if len(text) > maxValueBytes {
		field[name+"Size"] = encodeValue(len(text), clean.Display)
		field[name+"Hash"] = encodeValue(rnd.Sha256([]byte(text)), clean.Display)

		text = clean.ClipMiddle(text, maxValueBytes)
	}

	field[name] = encodeValue(text, cleanLines)
}

// encodeNames returns the JSON object with the names of items by their ID, or nil if there are none. Those that exceed
// maxValueBytes are left out, so that only the ID is known.
func encodeNames(names map[string]string) json.RawMessage {
	size := len("{}")
	result := make(map[string]json.RawMessage, len(names))

	for _, id := range slices.Sorted(maps.Keys(names)) {
		key, name := clean.Display(id), encodeValue(names[id], clean.Display)

		if size += len(key) + len(name) + len(`"":,`); size > maxValueBytes {
			break
		}

		result[key] = name
	}

	if len(result) == 0 {
		return nil
	}

	b, err := EncodeJSON(result)

	if err != nil {
		return nil
	}

	return b
}

// cleanLines sanitizes a text that may have several lines, such as a caption.
func cleanLines(s string) string {
	return clean.Text(clean.Unicode(s))
}
