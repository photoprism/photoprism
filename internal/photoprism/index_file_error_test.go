package photoprism

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/pkg/txt"
)

func TestFileError(t *testing.T) {
	t.Run("Nil", func(t *testing.T) {
		assert.Equal(t, "", fileError(nil))
	})
	t.Run("Message", func(t *testing.T) {
		assert.Equal(t, "metadata: invalid xml on line 1 in example.xmp (xmp)", fileError(errors.New("metadata: invalid xml on line 1 in example.xmp (xmp)")))
	})
	t.Run("Path", func(t *testing.T) {
		_, statErr := os.Stat("/srv/photoprism/storage/cache/thumbnails/a/b/c/missing.jpg")
		msg := fileError(fmt.Errorf("thumbnail failed: %w", statErr))
		assert.NotContains(t, msg, "/srv/photoprism")
		assert.Contains(t, msg, "thumbnail failed")
	})
	t.Run("FirstLine", func(t *testing.T) {
		msg := fileError(errors.New("metadata: unexpected input in example.xmp (xmp panic)\nstack: goroutine 1 [running]:\nmain.go:12"))
		assert.Equal(t, "metadata: unexpected input in example.xmp (xmp panic)", msg)
	})
	t.Run("LibvipsStack", func(t *testing.T) {
		msg := fileError(errors.New("VipsForeignLoad: file has been truncated\nStack:\ngoroutine 1 [running]:"))
		assert.Equal(t, "VipsForeignLoad: file has been truncated", msg)
	})
	t.Run("CaseFoldedName", func(t *testing.T) {
		for _, name := range []string{strings.Repeat("\u023a", 40), strings.Repeat("\u0130", 40)} {
			msg := fileError(errors.New("media: failed to create thumbnail for " + name + ".jpg\nStack:\ngoroutine 54 [running]:"))
			assert.Equal(t, "media: failed to create thumbnail for "+name+".jpg", msg)
			msg = fileError(errors.New("metadata: boom in " + name + ".xmp (xmp panic)\nstack: goroutine 1 [running]:"))
			assert.Equal(t, "metadata: boom in "+name+".xmp (xmp panic)", msg)
		}
	})
	t.Run("InvalidBytes", func(t *testing.T) {
		msg := fileError(errors.New(strings.Repeat("\xff", 20) + "\nstack: " + strings.Repeat("x", 40)))
		assert.NotContains(t, msg, "stack")
		assert.NotContains(t, msg, "xxxx")
	})
	t.Run("NewlineInPath", func(t *testing.T) {
		_, statErr := os.Stat("/srv/photoprism/originals/2024/a\nb.jpg")
		msg := fileError(fmt.Errorf("media: failed to create thumbnail (%w)", statErr))
		assert.NotContains(t, msg, "/srv/photoprism")
	})
	t.Run("Clipped", func(t *testing.T) {
		assert.LessOrEqual(t, len(fileError(errors.New(strings.Repeat("x", txt.ClipError*2)))), txt.ClipError)
	})
	t.Run("ClippedMultibyte", func(t *testing.T) {
		msg := fileError(errors.New(strings.Repeat("\u00e4", txt.ClipError)))
		assert.LessOrEqual(t, len(msg), txt.ClipError)
		assert.True(t, utf8.ValidString(msg))
	})
	t.Run("ClippedMarker", func(t *testing.T) {
		msg := fileError(errors.New(strings.Repeat("a", txt.ClipError-5) + "\x07\x07"))
		assert.LessOrEqual(t, len(msg), txt.ClipError)
		assert.NotContains(t, msg, "[U+00")
	})
}

func TestFileErrorLine(t *testing.T) {
	inner := errors.New("inner")
	e := fileErrorLine{msg: "message", err: inner}
	assert.Equal(t, "message", e.Error())
	assert.Same(t, inner, e.Unwrap())
}
