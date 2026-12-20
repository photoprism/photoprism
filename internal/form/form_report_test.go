package form

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestReport(t *testing.T) {
	form := &SearchPhotos{}
	rows, cols := Report(form)
	assert.Contains(t, rows[5][0], "name")
	assert.Contains(t, rows[5][1], "string")
	assert.Contains(t, rows[5][2], "name:\"IMG_9831-112*\"")

	assert.Contains(t, cols, "Examples")
}

func TestReport_DateNotes(t *testing.T) {
	notes := func(f any) map[string]string {
		result := make(map[string]string)
		rows, _ := Report(f)

		for _, row := range rows {
			result[row[0]] = row[3]
		}

		return result
	}

	photos := notes(&SearchPhotos{})
	geo := notes(&SearchPhotosGeo{})

	t.Run("UTC", func(t *testing.T) {
		for _, name := range []string{"taken", "before", "after"} {
			assert.Contains(t, photos[name], "(UTC)", name)
			assert.Equal(t, photos[name], geo[name], name)
		}
	})
	t.Run("LocalTime", func(t *testing.T) {
		for _, name := range []string{"year", "month", "day"} {
			assert.Contains(t, photos[name], "(local time)", name)
			assert.Equal(t, photos[name], geo[name], name)
		}
	})
}
