package config

import (
	"reflect"
	"strings"
	"unicode"
)

// FlagsWithInvalidNames returns the flag names and aliases that contain a comma or whitespace. The CLI package
// keeps only the part before the first comma or space instead of reading the rest as aliases.
func FlagsWithInvalidNames(flags CliFlags) (names []string) {
	invalid := func(r rune) bool { return r == ',' || unicode.IsSpace(r) }

	for _, f := range flags {
		v := f.Fields()

		if v.Kind() != reflect.Struct {
			continue
		}

		var declared []string

		if n := v.FieldByName("Name"); n.IsValid() && n.Kind() == reflect.String {
			declared = append(declared, n.String())
		}

		if a := v.FieldByName("Aliases"); a.IsValid() && a.Kind() == reflect.Slice {
			for i := 0; i < a.Len(); i++ {
				declared = append(declared, a.Index(i).String())
			}
		}

		for _, name := range declared {
			if strings.ContainsFunc(name, invalid) {
				names = append(names, name)
			}
		}
	}

	return names
}
