package proc

import (
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewTail(t *testing.T) {
	t.Run("Limit", func(t *testing.T) {
		assert.Equal(t, 16, NewTail(16).limit)
	})
	t.Run("Default", func(t *testing.T) {
		assert.Equal(t, TailLimit, NewTail(0).limit)
		assert.Equal(t, TailLimit, NewTail(-1).limit)
	})
}

func TestTail_Write(t *testing.T) {
	t.Run("WithinLimit", func(t *testing.T) {
		tail := NewTail(16)
		n, err := tail.Write([]byte("error: "))
		require.NoError(t, err)
		assert.Equal(t, 7, n)
		_, _ = tail.Write([]byte("failed"))
		assert.Equal(t, "error: failed", tail.String())
		assert.False(t, tail.Truncated())
	})
	t.Run("KeepsTail", func(t *testing.T) {
		tail := NewTail(16)
		for i := 0; i < 1000; i++ {
			n, err := tail.Write([]byte("progress line\n"))
			require.NoError(t, err)
			assert.Equal(t, 14, n)
			assert.LessOrEqual(t, len(tail.buf), 32)
		}
		_, _ = tail.Write([]byte("reason\n"))
		assert.Equal(t, TailPrefix+"ess line\nreason\n", tail.String())
		assert.True(t, tail.Truncated())
	})
	t.Run("LargeWrite", func(t *testing.T) {
		tail := NewTail(8)
		n, err := tail.Write([]byte(strings.Repeat("x", 100) + "the end"))
		require.NoError(t, err)
		assert.Equal(t, 107, n)
		assert.Equal(t, TailPrefix+"xthe end", tail.String())
		assert.Len(t, tail.buf, 8)
	})
	t.Run("ExactlyLimit", func(t *testing.T) {
		tail := NewTail(8)
		_, _ = tail.Write([]byte("12345678"))
		assert.Equal(t, "12345678", tail.String())
		assert.False(t, tail.Truncated())
	})
}

func TestTail_String(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", NewTail(8).String())
	})
	t.Run("TrimsOnRead", func(t *testing.T) {
		// 11 bytes are kept until the buffer exceeds twice the limit, and String returns the last 8.
		tail := NewTail(8)
		_, _ = tail.Write([]byte("abcdef"))
		_, _ = tail.Write([]byte("ghijk"))
		assert.Len(t, tail.buf, 11)
		assert.Equal(t, TailPrefix+"defghijk", tail.String())
	})
	t.Run("CompleteCharacter", func(t *testing.T) {
		// The kept bytes start inside the three bytes of "€", which are skipped.
		tail := NewTail(5)
		_, _ = tail.Write([]byte("a€bcd"))
		assert.Equal(t, TailPrefix+"bcd", tail.String())
	})
}

func TestTail_Truncated(t *testing.T) {
	t.Run("False", func(t *testing.T) {
		tail := NewTail(4)
		_, _ = tail.Write([]byte("abcd"))
		assert.False(t, tail.Truncated())
	})
	t.Run("True", func(t *testing.T) {
		tail := NewTail(4)
		_, _ = tail.Write([]byte("abcde"))
		assert.True(t, tail.Truncated())
	})
}

func TestTail_Reset(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		tail := NewTail(4)
		_, _ = tail.Write([]byte("abcdefgh"))
		tail.Reset()
		assert.Equal(t, "", tail.String())
		assert.False(t, tail.Truncated())
		_, _ = tail.Write([]byte("ok"))
		assert.Equal(t, "ok", tail.String())
	})
}

func TestTail_Concurrent(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		tail := NewTail(64)
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Go(func() {
				for j := 0; j < 1000; j++ {
					_, _ = tail.Write([]byte("0123456789"))
				}
			})
		}
		wg.Wait()
		assert.True(t, tail.Truncated())
		assert.Len(t, tail.String(), len(TailPrefix)+64)
	})
}

func TestTail_Command(t *testing.T) {
	t.Run("FloodThenReason", func(t *testing.T) {
		// A command that writes 1 MB of noise to stderr before the reason it failed.
		cmd := exec.Command("sh", "-c", "head -c 1000000 /dev/zero | tr '\\0' 'a' >&2; echo 'convert: no decode delegate' >&2; exit 3")
		tail := NewTail(1024)
		cmd.Stderr = tail
		err := Run(cmd, 30*time.Second)
		require.Error(t, err)
		s := tail.String()
		assert.True(t, strings.HasPrefix(s, TailPrefix))
		assert.True(t, strings.HasSuffix(s, "convert: no decode delegate\n"))
		assert.Len(t, s, len(TailPrefix)+1024)
	})
}
