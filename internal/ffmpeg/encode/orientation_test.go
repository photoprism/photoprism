package encode

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Display matrices as written by FFmpeg for "-display_rotation" combined with "-display_hflip".
const one = 1 << 16

func TestCrop_IsZero(t *testing.T) {
	t.Run("Zero", func(t *testing.T) {
		assert.True(t, Crop{}.IsZero())
	})
	t.Run("Left", func(t *testing.T) {
		assert.False(t, Crop{Left: 2}.IsZero())
	})
	t.Run("Bottom", func(t *testing.T) {
		assert.False(t, Crop{Bottom: 2}.IsZero())
	})
}

func TestTransposeDir(t *testing.T) {
	t.Run("Orientations", func(t *testing.T) {
		expected := map[int]int{
			OrientationUnknown:    -1,
			OrientationNormal:     -1,
			OrientationFlipH:      5,
			OrientationRotate180:  4,
			OrientationFlipV:      6,
			OrientationTranspose:  0,
			OrientationRotate90:   1,
			OrientationTransverse: 3,
			OrientationRotate270:  2,
		}

		for orientation, dir := range expected {
			assert.Equal(t, dir, TransposeDir(orientation), "orientation %d", orientation)
		}
	})
	t.Run("Invalid", func(t *testing.T) {
		assert.Equal(t, -1, TransposeDir(9))
		assert.Equal(t, -1, TransposeDir(-1))
	})
}

func TestQsvTransposeDir(t *testing.T) {
	t.Run("Diagonals", func(t *testing.T) {
		assert.Equal(t, 3, QsvTransposeDir(OrientationTranspose))
		assert.Equal(t, 0, QsvTransposeDir(OrientationTransverse))
	})
	t.Run("Others", func(t *testing.T) {
		for _, orientation := range []int{OrientationUnknown, OrientationNormal, OrientationFlipH, OrientationRotate180, OrientationFlipV, OrientationRotate90, OrientationRotate270} {
			assert.Equal(t, TransposeDir(orientation), QsvTransposeDir(orientation), "orientation %d", orientation)
		}
	})
}

func TestDisplayMatrixOrientation(t *testing.T) {
	t.Run("Identity", func(t *testing.T) {
		assert.Equal(t, OrientationNormal, DisplayMatrixOrientation([9]int32{one, 0, 0, 0, one, 0, 0, 0, 1 << 30}))
	})
	t.Run("Rotation-90", func(t *testing.T) {
		// Portrait phone video, reported by ffprobe as "rotation: -90".
		assert.Equal(t, OrientationRotate90, DisplayMatrixOrientation([9]int32{0, one, 0, -one, 0, 0, 0, 0, 1 << 30}))
	})
	t.Run("Rotation90", func(t *testing.T) {
		assert.Equal(t, OrientationRotate270, DisplayMatrixOrientation([9]int32{0, -one, 0, one, 0, 0, 0, 0, 1 << 30}))
	})
	t.Run("Rotation180", func(t *testing.T) {
		assert.Equal(t, OrientationRotate180, DisplayMatrixOrientation([9]int32{-one, 0, 0, 0, -one, 0, 0, 0, 1 << 30}))
	})
	t.Run("HFlip", func(t *testing.T) {
		assert.Equal(t, OrientationFlipH, DisplayMatrixOrientation([9]int32{-one, 0, 0, 0, one, 0, 0, 0, 1 << 30}))
	})
	t.Run("VFlip", func(t *testing.T) {
		assert.Equal(t, OrientationFlipV, DisplayMatrixOrientation([9]int32{one, 0, 0, 0, -one, 0, 0, 0, 1 << 30}))
	})
	t.Run("Transpose", func(t *testing.T) {
		assert.Equal(t, OrientationTranspose, DisplayMatrixOrientation([9]int32{0, one, 0, one, 0, 0, 0, 0, 1 << 30}))
	})
	t.Run("Transverse", func(t *testing.T) {
		assert.Equal(t, OrientationTransverse, DisplayMatrixOrientation([9]int32{0, -one, 0, -one, 0, 0, 0, 0, 1 << 30}))
	})
	t.Run("Translation", func(t *testing.T) {
		// iPhone matrices may carry a translation, which does not affect the orientation.
		assert.Equal(t, OrientationRotate90, DisplayMatrixOrientation([9]int32{0, one, 0, -one, 0, 0, 94371840, 0, 1 << 30}))
	})
	t.Run("Rotation45", func(t *testing.T) {
		assert.Equal(t, OrientationUnknown, DisplayMatrixOrientation([9]int32{46341, 46341, 0, -46341, 46341, 0, 0, 0, 1 << 30}))
	})
	t.Run("Zero", func(t *testing.T) {
		assert.Equal(t, OrientationUnknown, DisplayMatrixOrientation([9]int32{}))
	})
}
