package clean

import (
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGPSBoundsWithPadding(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		latNorth, lngEast, latSouth, lngWest, err := GPSBoundsWithPadding("41.87760543823242,-87.62521362304688,41.89404296875,-87.6215591430664", 1000)
		assert.InEpsilon(t, 41.903036, latNorth, 0.00001)
		assert.InEpsilon(t, -87.609479, lngEast, 0.00001)
		assert.InEpsilon(t, 41.868612, latSouth, 0.00001)
		assert.InEpsilon(t, -87.637294, lngWest, 0.00001)
		assert.NoError(t, err)
	})
	t.Run("NotFinitePadding", func(t *testing.T) {
		bounds := "41.87760543823242,-87.62521362304688,41.89404296875,-87.6215591430664"
		latN, lngE, latS, lngW, err := GPSBoundsWithPadding(bounds, 0)
		require.NoError(t, err)
		for _, padding := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			latNorth, lngEast, latSouth, lngWest, paddingErr := GPSBoundsWithPadding(bounds, padding)
			assert.NoError(t, paddingErr, padding)
			assert.Equal(t, []float64{latN, lngE, latS, lngW}, []float64{latNorth, lngEast, latSouth, lngWest}, padding)
		}
	})
}

func TestGPSBounds(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		latNorth, lngEast, latSouth, lngWest, err := GPSBounds("41.87760543823242,-87.62521362304688,41.89404296875,-87.6215591430664")
		assert.InEpsilon(t, 41.8942, latNorth, 0.00001)
		assert.InEpsilon(t, -87.6214, lngEast, 0.00001)
		assert.InEpsilon(t, 41.8775, latSouth, 0.00001)
		assert.InEpsilon(t, -87.6254, lngWest, 0.00001)
		assert.NoError(t, err)
	})
	t.Run("China", func(t *testing.T) {
		// Actual position: Lat 39.8922, Lng 116.315
		latNorth, lngEast, latSouth, lngWest, err := GPSBounds("39.8922004699707,116.31500244140625,39.8922004699707,116.31500244140625")
		assert.InEpsilon(t, 39.8924, latNorth, 0.00001)
		assert.InEpsilon(t, 116.3152, lngEast, 0.00001)
		assert.InEpsilon(t, 39.8921, latSouth, 0.00001)
		assert.InEpsilon(t, 116.3149, lngWest, 0.00001)
		assert.NoError(t, err)
	})
	t.Run("FlippedLat", func(t *testing.T) {
		latNorth, lngEast, latSouth, lngWest, err := GPSBounds("41.89404296875,-87.62521362304688,41.87760543823242,-87.6215591430664")
		assert.InEpsilon(t, 41.8942, latNorth, 0.00001)
		assert.InEpsilon(t, -87.6214, lngEast, 0.00001)
		assert.InEpsilon(t, 41.8775, latSouth, 0.00001)
		assert.InEpsilon(t, -87.6254, lngWest, 0.00001)
		assert.NoError(t, err)
	})
	t.Run("FlippedLng", func(t *testing.T) {
		latNorth, lngEast, latSouth, lngWest, err := GPSBounds("41.87760543823242,-87.6215591430664,41.89404296875,-87.62521362304688")
		assert.InEpsilon(t, 41.8942, latNorth, 0.00001)
		assert.InEpsilon(t, -87.6214, lngEast, 0.00001)
		assert.InEpsilon(t, 41.8775, latSouth, 0.00001)
		assert.InEpsilon(t, -87.6254, lngWest, 0.00001)
		assert.NoError(t, err)
	})
	t.Run("Empty", func(t *testing.T) {
		latNorth, lngEast, latSouth, lngWest, err := GPSBounds("")
		assert.Equal(t, 0.0, latNorth)
		assert.Equal(t, 0.0, lngEast)
		assert.Equal(t, 0.0, latSouth)
		assert.Equal(t, 0.0, lngWest)
		assert.Error(t, err)
	})
	t.Run("One", func(t *testing.T) {
		latNorth, lngEast, latSouth, lngWest, err := GPSBounds("41.87760543823242")
		assert.Equal(t, 0.0, latNorth)
		assert.Equal(t, 0.0, lngEast)
		assert.Equal(t, 0.0, latSouth)
		assert.Equal(t, 0.0, lngWest)
		assert.Error(t, err)
	})
	t.Run("Three", func(t *testing.T) {
		latNorth, lngEast, latSouth, lngWest, err := GPSBounds("41.87760543823242,-87.62521362304688,41.89404296875")
		assert.Equal(t, 0.0, latNorth)
		assert.Equal(t, 0.0, lngEast)
		assert.Equal(t, 0.0, latSouth)
		assert.Equal(t, 0.0, lngWest)
		assert.Error(t, err)
	})
	t.Run("Five", func(t *testing.T) {
		latNorth, lngEast, latSouth, lngWest, err := GPSBounds("41.87760543823242,-87.62521362304688,41.89404296875,-87.6215591430664,41.89404296875")
		assert.Equal(t, 0.0, latNorth)
		assert.Equal(t, 0.0, lngEast)
		assert.Equal(t, 0.0, latSouth)
		assert.Equal(t, 0.0, lngWest)
		assert.Error(t, err)
	})
	t.Run("Invalid", func(t *testing.T) {
		latNorth, lngEast, latSouth, lngWest, err := GPSBounds("95.87760543823242,-197.62521362304688,98.89404296875,-197.6215591430664")
		assert.InEpsilon(t, 90.000045, latNorth, 0.00001)
		assert.InEpsilon(t, -179.974236, lngEast, 0.00001)
		assert.InEpsilon(t, 89.999955, latSouth, 0.00001)
		assert.InEpsilon(t, -180.025764, lngWest, 0.00001)
		assert.NoError(t, err)
	})
	t.Run("Invalid2", func(t *testing.T) {
		latNorth, lngEast, latSouth, lngWest, err := GPSBounds("-95.87760543823242,197.62521362304688,-98.89404296875,197.6215591430664")
		assert.InEpsilon(t, -89.999955, latNorth, 0.00001)
		assert.InEpsilon(t, 180.025764, lngEast, 0.00001)
		assert.InEpsilon(t, -90.000045, latSouth, 0.00001)
		assert.InEpsilon(t, 179.974236, lngWest, 0.00001)
		assert.NoError(t, err)
	})
}

func TestGPSBounds_FiniteValues(t *testing.T) {
	huge := strings.Repeat("9", 400)
	for _, bounds := range []string{"NaN,NaN,NaN,NaN", "Inf,-Inf,Inf,-Inf", "1e400,1e400,-1e400,-1e400", huge + "," + huge + ",-" + huge + ",-" + huge} {
		latNorth, lngEast, latSouth, lngWest, err := GPSBounds(bounds)
		assert.NoError(t, err, bounds)
		for _, f := range []float64{latNorth, lngEast, latSouth, lngWest} {
			assert.True(t, isFinite(f), bounds)
			assert.LessOrEqual(t, math.Abs(f), 181.0, bounds)
		}
	}
}

func TestGPSLatRange(t *testing.T) {
	t.Run("Valid", func(t *testing.T) {
		latNorth, latSouth, err := GPSLatRange(41.87760543823242, 2)
		assert.Equal(t, float32(41.891094), float32(latNorth))
		assert.Equal(t, float32(41.864117), float32(latSouth))
		assert.NoError(t, err)
	})
	t.Run("Zero", func(t *testing.T) {
		latNorth, latSouth, err := GPSLatRange(0, 2)
		assert.Equal(t, 0.0, latNorth)
		assert.Equal(t, 0.0, latSouth)
		assert.Error(t, err)
	})
	t.Run("Limits", func(t *testing.T) {
		latNorth, latSouth, err := GPSLatRange(90, 2)
		assert.NoError(t, err)
		assert.Equal(t, 90.0, latNorth)
		assert.Less(t, latSouth, 90.0)
		latNorth, latSouth, err = GPSLatRange(-90, 2)
		assert.NoError(t, err)
		assert.Greater(t, latNorth, -90.0)
		assert.Equal(t, -90.0, latSouth)
	})
	t.Run("NotFiniteLatitude", func(t *testing.T) {
		for _, lat := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			latNorth, latSouth, err := GPSLatRange(lat, 2)
			assert.Error(t, err, lat)
			assert.Equal(t, 0.0, latNorth)
			assert.Equal(t, 0.0, latSouth)
		}
	})
	t.Run("NotFiniteDistance", func(t *testing.T) {
		for _, km := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			latNorth, latSouth, err := GPSLatRange(41.87760543823242, km)
			assert.NoError(t, err, km)
			assert.Equal(t, 41.87760543823242, latNorth, km)
			assert.Equal(t, 41.87760543823242, latSouth, km)
		}
	})
}

func TestGPSLngRange(t *testing.T) {
	t.Run("Lat0", func(t *testing.T) {
		lngEast, lngWest, err := GPSLngRange(0.0, -87.62521362304688, 2)
		assert.Equal(t, float32(-87.6387), float32(lngWest))
		assert.Equal(t, float32(-87.611725), float32(lngEast))
		assert.NoError(t, err)
	})
	t.Run("Lat45", func(t *testing.T) {
		lngEast, lngWest, err := GPSLngRange(45.0, -87.62521362304688, 2)
		assert.Equal(t, float32(-87.644295), float32(lngWest))
		assert.Equal(t, float32(-87.60613), float32(lngEast))
		assert.NoError(t, err)
	})
	t.Run("Lat67", func(t *testing.T) {
		lngEast, lngWest, err := GPSLngRange(67.0, -87.62521362304688, 2)
		assert.Equal(t, float32(-87.65974), float32(lngWest))
		assert.Equal(t, float32(-87.59069), float32(lngEast))
		assert.NoError(t, err)
	})
	t.Run("Zero", func(t *testing.T) {
		lngEast, lngWest, err := GPSLngRange(0, 0, 2)
		assert.Equal(t, 0.0, lngEast)
		assert.Equal(t, 0.0, lngWest)
		assert.Error(t, err)
	})
	t.Run("Limits", func(t *testing.T) {
		lngEast, lngWest, err := GPSLngRange(45.0, 180, 2)
		assert.NoError(t, err)
		assert.Equal(t, 180.0, lngEast)
		assert.Less(t, lngWest, 180.0)
		lngEast, lngWest, err = GPSLngRange(45.0, -180, 2)
		assert.NoError(t, err)
		assert.Greater(t, lngEast, -180.0)
		assert.Equal(t, -180.0, lngWest)
	})
	t.Run("NotFiniteLongitude", func(t *testing.T) {
		for _, lng := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			lngEast, lngWest, err := GPSLngRange(45.0, lng, 2)
			assert.Error(t, err, lng)
			assert.Equal(t, 0.0, lngEast)
			assert.Equal(t, 0.0, lngWest)
		}
	})
	t.Run("NotFiniteLatitude", func(t *testing.T) {
		east, west, err := GPSLngRange(0, -87.62521362304688, 2)
		require.NoError(t, err)
		for _, lat := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			lngEast, lngWest, latErr := GPSLngRange(lat, -87.62521362304688, 2)
			assert.NoError(t, latErr, lat)
			assert.Equal(t, east, lngEast, lat)
			assert.Equal(t, west, lngWest, lat)
		}
	})
	t.Run("LatitudeOutOfRange", func(t *testing.T) {
		east, west, err := GPSLngRange(0, -87.62521362304688, 50)
		require.NoError(t, err)
		for _, lat := range []float64{90.5, -90.5, 1000} {
			lngEast, lngWest, latErr := GPSLngRange(lat, -87.62521362304688, 50)
			assert.NoError(t, latErr, lat)
			assert.Equal(t, east, lngEast, lat)
			assert.Equal(t, west, lngWest, lat)
		}
		lngEast, lngWest, err := GPSLngRange(90, -87.62521362304688, 50)
		require.NoError(t, err)
		assert.Less(t, lngWest, west, "a valid latitude near the pole widens the range")
		assert.Greater(t, lngEast, east)
	})
	t.Run("NotFiniteDistance", func(t *testing.T) {
		for _, km := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			lngEast, lngWest, err := GPSLngRange(45.0, -87.62521362304688, km)
			assert.NoError(t, err, km)
			assert.Equal(t, -87.62521362304688, lngEast, km)
			assert.Equal(t, -87.62521362304688, lngWest, km)
		}
	})
}

func TestIsFinite(t *testing.T) {
	t.Run("Finite", func(t *testing.T) {
		for _, f := range []float64{0, -0.5, 52.5, -15000000, math.MaxFloat64, -math.MaxFloat64, math.SmallestNonzeroFloat64} {
			assert.True(t, isFinite(f), f)
		}
	})
	t.Run("NotFinite", func(t *testing.T) {
		for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			assert.False(t, isFinite(f), f)
		}
	})
}
