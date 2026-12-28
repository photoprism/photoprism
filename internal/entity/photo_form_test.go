package entity

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/form"
)

func TestPhoto_Form(t *testing.T) {
	t.Run("EveryFormField", func(t *testing.T) {
		m := &Photo{Details: &Details{Keywords: "a"}}
		values := reflect.ValueOf(m).Elem()

		// Gives every field of a basic type a distinct value.
		for i := range values.NumField() {
			switch field := values.Field(i); field.Kind() {
			case reflect.String:
				field.SetString(fmt.Sprintf("value-%d", i))
			case reflect.Bool:
				field.SetBool(true)
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int64:
				field.SetInt(int64(i + 1))
			case reflect.Uint:
				field.SetUint(uint64(i + 1))
			case reflect.Float32, reflect.Float64:
				field.SetFloat(float64(i) + 0.5)
			default:
				if field.Type() == reflect.TypeFor[time.Time]() {
					field.Set(reflect.ValueOf(time.Date(2026, 1, i+1, 0, 0, 0, 0, time.UTC)))
				}
			}
		}

		expected, err := form.NewPhoto(m)
		require.NoError(t, err)

		result := m.Form()
		assert.Equal(t, expected, result)

		// A field that is empty in both would not be compared.
		fields := reflect.ValueOf(result)

		for i := range fields.NumField() {
			if name := fields.Type().Field(i).Name; name == "Details" {
				assert.True(t, fields.Field(i).IsZero(), name)
			} else {
				assert.False(t, fields.Field(i).IsZero(), name)
			}
		}
	})
	t.Run("Fixtures", func(t *testing.T) {
		for name := range PhotoFixtures {
			photo := PhotoFixtures.Get(name)
			expected, err := form.NewPhoto(photo)
			require.NoError(t, err)
			assert.Equal(t, expected, photo.Form(), name)
		}
	})
	t.Run("Nil", func(t *testing.T) {
		var m *Photo
		assert.Equal(t, form.Photo{}, m.Form())
	})
}

func BenchmarkPhoto_Form(b *testing.B) {
	photo := PhotoFixtures.Get("Photo04")

	b.Run("Form", func(b *testing.B) {
		for b.Loop() {
			_ = photo.Form()
		}
	})
	b.Run("NewPhoto", func(b *testing.B) {
		for b.Loop() {
			_, _ = form.NewPhoto(photo)
		}
	})
}
