package config

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"

	"github.com/photoprism/photoprism/pkg/clean"
)

// StoredOptions returns the values in "options.yml", so that they can be compared before and after an update. The result
// is empty if the file does not exist or cannot be read.
func (c *Config) StoredOptions() Values {
	_, values, err := c.loadOptionsYAML()

	if err != nil {
		log.Warnf("config: %s (read stored options)", clean.Error(err))
	}

	return values
}

// ChangedKeys returns the sorted names of the values that differ, where those of nested values are separated by dots.
func ChangedKeys(before, after Values) (keys []string) {
	names := maps.Clone(before)

	if names == nil {
		names = Values{}
	}

	maps.Copy(names, after)

	for _, name := range slices.Sorted(maps.Keys(names)) {
		old, found := before[name]
		value, exists := after[name]

		if from, to := nestedValues(old), nestedValues(value); from != nil || to != nil {
			for _, key := range ChangedKeys(from, to) {
				keys = append(keys, name+"."+key)
			}
		} else if found != exists || !reflect.DeepEqual(old, value) {
			keys = append(keys, name)
		}
	}

	return keys
}

// nestedValues returns the value as map, or nil if it is none.
func nestedValues(value any) Values {
	if m, ok := value.(map[string]any); ok {
		return m
	}

	return nil
}

// ToValues returns the fields of a struct by their name in the API, to compare them with ChangedKeys.
func ToValues(v any) (values Values) {
	if b, err := json.Marshal(v); err != nil {
		log.Warnf("config: %s (read values)", clean.Error(err))
	} else if err = json.Unmarshal(b, &values); err != nil {
		log.Warnf("config: %s (compare values)", clean.Error(err))
	}

	return values
}
