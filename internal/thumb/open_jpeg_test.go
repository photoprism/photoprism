package thumb

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/fs"
)

func TestOpenJpeg(t *testing.T) {
	t.Run("TestdataExampleJpg", func(t *testing.T) {
		img, err := OpenJpeg("testdata/example.jpg", 0)

		if err != nil {
			t.Fatal(err)
		}

		if img == nil {
			t.Error("img must not be nil")
		}
	})
	t.Run("TestdataBrokenJpg", func(t *testing.T) {
		img, err := OpenJpeg("testdata/broken.jpg", 0)

		assert.Error(t, err)
		assert.Nil(t, img)
	})
	t.Run("TestdataFixedJpg", func(t *testing.T) {
		img, err := OpenJpeg("testdata/fixed.jpg", 0)

		if err != nil {
			t.Fatal(err)
		}

		if img == nil {
			t.Error("img must not be nil")
		}
	})
	t.Run("FilenameEmpty", func(t *testing.T) {
		img, err := OpenJpeg("", 0)

		assert.Error(t, err)
		assert.Equal(t, "filename missing", err.Error())
		assert.Nil(t, img)
	})
}

// TestOpenJpeg_WaitsForMemory verifies that a large decode waits while other decodes hold the budget.
func TestOpenJpeg_WaitsForMemory(t *testing.T) {
	previous, maxBytes := fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes
	t.Cleanup(func() { fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes = previous, maxBytes })
	// The 1.1 MiB estimate of the fixture exceeds the 1 MiB floor.
	fs.MinDecodeAdmitBytes, fs.MaxDecodeBytes = 1<<20, 8<<20
	release, err := fs.AcquireDecode(8 << 20)
	require.NoError(t, err)
	t.Cleanup(release)
	done := make(chan error, 1)
	go func() {
		_, openErr := OpenJpeg("testdata/progressive.jpg", 0)
		done <- openErr
	}()
	select {
	case <-done:
		t.Fatal("expected the decode to wait")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	select {
	case openErr := <-done:
		assert.NoError(t, openErr)
	case <-time.After(5 * time.Second):
		t.Fatal("expected the decode to be admitted")
	}
	t.Run("Timeout", func(t *testing.T) {
		wait := fs.DecodeWaitTimeout
		fs.DecodeWaitTimeout = 20 * time.Millisecond
		t.Cleanup(func() { fs.DecodeWaitTimeout = wait })
		held, holdErr := fs.AcquireDecode(8 << 20)
		require.NoError(t, holdErr)
		t.Cleanup(held)
		_, openErr := OpenJpeg("testdata/progressive.jpg", 0)
		assert.ErrorIs(t, openErr, fs.ErrDecodeBusy)
		assert.ErrorContains(t, openErr, "in progressive.jpg")
	})
}
