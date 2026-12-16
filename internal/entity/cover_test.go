package entity

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/rnd"
)

// coverTestHash returns a random SHA-1 hex hash that no fixture uses.
func coverTestHash() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// coverTestFile creates a file row with the hash for a new photo and removes both when the test ends.
func coverTestFile(t *testing.T, hash string) *File {
	t.Helper()

	photo := Photo{PhotoUID: rnd.GenerateUID(PhotoUID)}
	require.NoError(t, photo.Create())
	file := File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileUID: rnd.GenerateUID(FileUID), FileName: "cover/" + rnd.Base36(8) + ".jpg", FileRoot: RootSidecar, FileHash: hash}
	require.NoError(t, file.Create())
	t.Cleanup(func() { _, _ = photo.DeletePermanently() })

	return &file
}

func TestCoverThumb(t *testing.T) {
	hash := coverTestHash()
	coverTestFile(t, hash)

	t.Run("FileHash", func(t *testing.T) {
		thumb, err := coverThumb(hash, "")
		require.NoError(t, err)
		assert.Equal(t, hash, thumb)
	})
	t.Run("CropName", func(t *testing.T) {
		thumb, err := coverThumb(hash+"-0910162fd2fd", hash)
		require.NoError(t, err)
		assert.Equal(t, hash+"-0910162fd2fd", thumb)
	})
	t.Run("Normalized", func(t *testing.T) {
		thumb, err := coverThumb(" "+strings.ToUpper(hash)+"\x00", "")
		require.NoError(t, err)
		assert.Equal(t, hash, thumb)
	})
	t.Run("Unchanged", func(t *testing.T) {
		thumb, err := coverThumb("legacy-value", "legacy-value")
		require.NoError(t, err)
		assert.Equal(t, "legacy-value", thumb)
	})
	t.Run("UnchangedControl", func(t *testing.T) {
		thumb, err := coverThumb("legacy\x01value", "legacy\x01value")
		require.NoError(t, err)
		assert.Equal(t, "legacyvalue", thumb)
	})
	t.Run("Empty", func(t *testing.T) {
		thumb, err := coverThumb("", hash)
		require.NoError(t, err)
		assert.Equal(t, "", thumb)
	})
	t.Run("InvalidForm", func(t *testing.T) {
		for _, value := range []string{"thumb.jpg", hash[:39], hash + "-091016", hash + "x", "x" + hash} {
			_, err := coverThumb(value, "")
			assert.ErrorIs(t, err, ErrInvalidValue, value)
		}
	})
	t.Run("UnknownFile", func(t *testing.T) {
		for _, value := range []string{coverTestHash(), coverTestHash() + "-0910162fd2fd"} {
			_, err := coverThumb(value, "")
			assert.ErrorIs(t, err, ErrInvalidValue, value)
			assert.ErrorContains(t, err, "unknown thumb", value)
		}
	})
}

func TestCoverFileExists(t *testing.T) {
	t.Run("Found", func(t *testing.T) {
		assert.NoError(t, coverFileExists(FileFixtures.Get("exampleFileName.jpg").FileHash))
	})
	t.Run("Unknown", func(t *testing.T) {
		err := coverFileExists(coverTestHash())
		assert.ErrorIs(t, err, ErrInvalidValue)
		assert.ErrorContains(t, err, "unknown thumb")
	})
	t.Run("Empty", func(t *testing.T) {
		assert.ErrorIs(t, coverFileExists(""), ErrInvalidValue)
	})
}
