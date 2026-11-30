package form

import (
	"reflect"
	"slices"
)

// DetailTag is the struct tag that marks fields only sessions with the named detail level may use or see.
const DetailTag = "detail"

// Detail levels used as values of DetailTag.
const (
	DetailFull   = "full"   // Sessions that see full detail of the resource.
	DetailPeople = "people" // Sessions that see people marked private or hidden.
)

// ClearDetail zeroes the fields of the struct that v points to whose detail level is not among the given
// levels. Fields without a detail tag are kept.
func ClearDetail(v any, levels ...string) {
	rv := reflect.ValueOf(v)

	if rv.Kind() != reflect.Pointer || rv.IsNil() || rv.Elem().Kind() != reflect.Struct {
		return
	}

	rv = rv.Elem()
	rt := rv.Type()

	for i := 0; i < rt.NumField(); i++ {
		field := rv.Field(i)

		if !field.CanSet() {
			continue
		}

		if level := rt.Field(i).Tag.Get(DetailTag); level != "" && !slices.Contains(levels, level) {
			field.SetZero()
		}
	}
}

// DetailFields returns the detail tag of every field of the struct type, keyed by field name, with an
// empty value for fields without one.
func DetailFields(t reflect.Type) map[string]string {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	if t.Kind() != reflect.Struct {
		return map[string]string{}
	}

	result := make(map[string]string, t.NumField())

	for i := 0; i < t.NumField(); i++ {
		result[t.Field(i).Name] = t.Field(i).Tag.Get(DetailTag)
	}

	return result
}
