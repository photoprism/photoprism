package geo

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNormalizeCoordinateBounds(t *testing.T) {
	t.Run("NoChange", func(t *testing.T) {
		lat, lng, changed := NormalizeCoordinateBounds(48.56344833333333, 8.996878333333333)
		assert.False(t, changed)
		assert.Equal(t, 48.56344833333333, lat)
		assert.Equal(t, 8.996878333333333, lng)
	})
	t.Run("ClampNorthEast", func(t *testing.T) {
		lat, lng, changed := NormalizeCoordinateBounds(90.000003, 180.000002)
		assert.True(t, changed)
		assert.Equal(t, 90.0, lat)
		assert.Equal(t, 180.0, lng)
	})
	t.Run("ClampSouthWest", func(t *testing.T) {
		lat, lng, changed := NormalizeCoordinateBounds(-90.000003, -180.000002)
		assert.True(t, changed)
		assert.Equal(t, -90.0, lat)
		assert.Equal(t, -180.0, lng)
	})
	t.Run("KeepLargeOverflow", func(t *testing.T) {
		lat, lng, changed := NormalizeCoordinateBounds(90.5, -181)
		assert.False(t, changed)
		assert.Equal(t, 90.5, lat)
		assert.Equal(t, -181.0, lng)
	})
}

func TestClampCoordinateBounds(t *testing.T) {
	t.Run("NoChange", func(t *testing.T) {
		lat, lng, changed := ClampCoordinateBounds(48.56344833333333, 8.996878333333333)
		assert.False(t, changed)
		assert.Equal(t, 48.56344833333333, lat)
		assert.Equal(t, 8.996878333333333, lng)
	})
	t.Run("ClampNorthEast", func(t *testing.T) {
		lat, lng, changed := ClampCoordinateBounds(22542883, 540)
		assert.True(t, changed)
		assert.Equal(t, 90.0, lat)
		assert.Equal(t, 180.0, lng)
	})
	t.Run("ClampSouthWest", func(t *testing.T) {
		lat, lng, changed := ClampCoordinateBounds(-22542883, -540)
		assert.True(t, changed)
		assert.Equal(t, -90.0, lat)
		assert.Equal(t, -180.0, lng)
	})
}

func TestCoordinatesInRange(t *testing.T) {
	t.Run("InRange", func(t *testing.T) {
		assert.True(t, CoordinatesInRange(52.5108869, 13.398947))
		assert.True(t, CoordinatesInRange(0, 0))
	})
	t.Run("Limits", func(t *testing.T) {
		assert.True(t, CoordinatesInRange(LatitudeMax, LongitudeMax))
		assert.True(t, CoordinatesInRange(LatitudeMin, LongitudeMin))
	})
	t.Run("MinorOvershoot", func(t *testing.T) {
		assert.True(t, CoordinatesInRange(90.000003, -180.000002))
	})
	t.Run("LatitudeOutOfRange", func(t *testing.T) {
		assert.False(t, CoordinatesInRange(90.5, 0))
		assert.False(t, CoordinatesInRange(-500, 0))
	})
	t.Run("LongitudeOutOfRange", func(t *testing.T) {
		assert.False(t, CoordinatesInRange(0, 181))
		assert.False(t, CoordinatesInRange(0, -180.5))
	})
	t.Run("NotFinite", func(t *testing.T) {
		assert.False(t, CoordinatesInRange(math.NaN(), 0))
		assert.False(t, CoordinatesInRange(0, math.NaN()))
		assert.False(t, CoordinatesInRange(math.Inf(1), 0))
		assert.False(t, CoordinatesInRange(0, math.Inf(-1)))
	})
}
