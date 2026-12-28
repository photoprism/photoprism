package changes

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
)

// Field tells how Compare treats a field.
type Field struct {
	Src    string // Name of the field with its source, if any, which has a change of its own if none of its values has one.
	Secret bool   // Compare reports only that the field was changed.
	Ignore string // Reason why the field is not compared, or empty.
}

// FieldMap maps the fields of a form to their treatment.
type FieldMap map[string]Field

// Compare returns the fields that differ between two snapshots of a form, which must be structs of the same type or
// pointers to them. Fields are named as in the API, and one that is missing in the map is an error.
func Compare(before, after any, fields FieldMap) (Changes, error) {
	a, b := reflect.Indirect(reflect.ValueOf(before)), reflect.Indirect(reflect.ValueOf(after))

	if !a.IsValid() || !b.IsValid() || a.Kind() != reflect.Struct || a.Type() != b.Type() {
		return nil, errors.New("changes: snapshots must be structs of the same type")
	}

	index := make(map[string][]int, a.NumField())

	for _, f := range reflect.VisibleFields(a.Type()) {
		if f.IsExported() && !f.Anonymous {
			index[fieldName(f)] = f.Index
		}
	}

	var result Changes
	var err error

	sources := make(map[string]bool)

	for name, i := range index {
		field, ok := fields[name]

		if !ok {
			err = errors.Join(err, fmt.Errorf("changes: field %s of %s is not in the map", name, a.Type()))
			continue
		} else if field.Ignore != "" {
			continue
		}

		if _, found := sources[field.Src]; !found && field.Src != "" {
			sources[field.Src] = false
		}

		before, after := value(a, i), value(b, i)

		if equal(before, after) {
			continue
		} else if result == nil {
			result = make(Changes)
		}

		if field.Secret {
			result[name] = Change{Secret: true}
			continue
		}

		change := Change{Old: before, New: after}

		if src, found := index[field.Src]; found {
			change.OldSrc, change.NewSrc = fmt.Sprint(value(a, src)), fmt.Sprint(value(b, src))
		} else if field.Src != "" {
			err = errors.Join(err, fmt.Errorf("changes: source %s of field %s does not exist", field.Src, name))
		}

		sources[field.Src], result[name] = true, change
	}

	// The source decides whether a value can be replaced automatically.
	for name, recorded := range sources {
		i, found := index[name]

		if recorded || !found {
			continue
		} else if before, after := value(a, i), value(b, i); !equal(before, after) {
			if result == nil {
				result = make(Changes)
			}

			result[name] = Change{Old: before, New: after}
		}
	}

	return result, err
}

// fieldName returns the name of the field in the API, or its name in Go if it has no other.
func fieldName(f reflect.StructField) string {
	if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name != "" && name != "-" {
		return name
	}

	return f.Name
}

// value returns the value of a field with its type, or nil if it is a nil pointer or in a nil embedded struct.
func value(v reflect.Value, index []int) any {
	f, err := v.FieldByIndexErr(index)

	if err != nil {
		return nil
	}

	for f.Kind() == reflect.Pointer {
		if f.IsNil() {
			return nil
		}

		f = f.Elem()
	}

	return f.Interface()
}

// equal reports whether two values are the same, where an empty list equals a missing one.
func equal(a, b any) bool {
	if x, ok := a.(time.Time); ok {
		y, isTime := b.(time.Time)
		return isTime && x.Equal(y)
	}

	if x, y := reflect.ValueOf(a), reflect.ValueOf(b); isList(x) && isList(y) && x.Len() == 0 && y.Len() == 0 {
		return true
	}

	return reflect.DeepEqual(a, b)
}

// isList reports whether the value is a slice or map.
func isList(v reflect.Value) bool {
	return v.Kind() == reflect.Slice || v.Kind() == reflect.Map
}

// Unknown returns the names in the map that are not fields of the form.
func (m FieldMap) Unknown(form any) (names []string) {
	known := make(map[string]bool)

	for _, f := range reflect.VisibleFields(reflect.Indirect(reflect.ValueOf(form)).Type()) {
		known[fieldName(f)] = true
	}

	for name := range m {
		if !known[name] {
			names = append(names, name)
		}
	}

	return names
}
