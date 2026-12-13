package thumb

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestReport(t *testing.T) {
	t.Run("Videos", func(t *testing.T) {
		rows, cols := Report(VideoSizes, true)
		assert.GreaterOrEqual(t, 2, len(cols))
		assert.Equal(t, len(VideoSizes), len(rows))
	})
	t.Run("Thumbs", func(t *testing.T) {
		rows, cols := Report(Sizes.All(), false)
		assert.GreaterOrEqual(t, 6, len(cols))
		assert.Equal(t, len(Sizes), len(rows))

		ratios := make(map[string]string, len(rows))
		for _, row := range rows {
			ratios[row[0]] = row[3]
		}
		assert.Equal(t, "3:1", ratios["cover"])
		assert.Equal(t, "1:1", ratios["tile_500"])
		assert.Equal(t, "Preserved", ratios["fit_1920"])
	})
}

func TestAspectRatio(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, "3:1", aspectRatio(1920, 640))
		assert.Equal(t, "1:1", aspectRatio(500, 500))
		assert.Equal(t, "16:9", aspectRatio(1600, 900))
		assert.Equal(t, "1000:333", aspectRatio(1000, 333))
	})
	t.Run("Invalid", func(t *testing.T) {
		assert.Equal(t, "", aspectRatio(0, 0))
	})
}
