package proc

import (
	"errors"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewHead(t *testing.T) {
	t.Run("Limit", func(t *testing.T) {
		assert.Equal(t, int64(16), NewHead(16).limit)
	})
	t.Run("Negative", func(t *testing.T) {
		assert.Equal(t, int64(0), NewHead(-1).limit)
	})
}

func TestHead_Write(t *testing.T) {
	t.Run("WithinLimit", func(t *testing.T) {
		head := NewHead(8)
		n, err := head.Write([]byte("abcd"))
		require.NoError(t, err)
		assert.Equal(t, 4, n)
		n, err = head.Write([]byte("efgh"))
		require.NoError(t, err)
		assert.Equal(t, 4, n)
		assert.Equal(t, "abcdefgh", head.String())
		assert.False(t, head.Exceeded())
	})
	t.Run("AboveLimit", func(t *testing.T) {
		head := NewHead(8)
		_, _ = head.Write([]byte("abcdef"))
		n, err := head.Write([]byte("ghijk"))
		assert.ErrorIs(t, err, ErrOutputTooLarge)
		assert.Equal(t, 2, n)
		assert.Equal(t, "abcdefgh", head.String())
		assert.True(t, head.Exceeded())
		n, err = head.Write([]byte("l"))
		assert.ErrorIs(t, err, ErrOutputTooLarge)
		assert.Equal(t, 0, n)
		assert.Equal(t, 8, head.Len())
	})
	t.Run("ZeroLimit", func(t *testing.T) {
		head := NewHead(0)
		_, err := head.Write([]byte("a"))
		assert.ErrorIs(t, err, ErrOutputTooLarge)
		assert.Empty(t, head.Bytes())
	})
	t.Run("GrowsToLimit", func(t *testing.T) {
		// Growth stops at the limit, also when the writes do not add up to a power of two.
		head := NewHead(100000)
		for i := 0; i < 200; i++ {
			_, _ = head.Write(make([]byte, 1000))
			assert.LessOrEqual(t, cap(head.buf), 100000)
		}
		assert.Equal(t, 100000, head.Len())
		assert.Equal(t, 100000, cap(head.buf))
	})
	t.Run("Concurrent", func(t *testing.T) {
		head := NewHead(64 << 10)
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Go(func() {
				for j := 0; j < 1000; j++ {
					_, _ = head.Write([]byte("0123456789"))
				}
			})
		}
		wg.Wait()
		assert.True(t, head.Exceeded())
		assert.Equal(t, 64<<10, head.Len())
	})
	t.Run("Empty", func(t *testing.T) {
		head := NewHead(0)
		n, err := head.Write(nil)
		require.NoError(t, err)
		assert.Equal(t, 0, n)
		assert.False(t, head.Exceeded())
	})
}

func TestHead_Bytes(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		head := NewHead(8)
		_, _ = head.Write([]byte("data"))
		assert.Equal(t, []byte("data"), head.Bytes())
	})
}

func TestHead_Len(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		head := NewHead(8)
		_, _ = head.Write([]byte("data"))
		assert.Equal(t, 4, head.Len())
	})
}

func TestHead_String(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		head := NewHead(8)
		_, _ = head.Write([]byte("data"))
		assert.Equal(t, "data", head.String())
	})
}

func TestHead_Exceeded(t *testing.T) {
	t.Run("False", func(t *testing.T) {
		head := NewHead(4)
		_, _ = head.Write([]byte("data"))
		assert.False(t, head.Exceeded())
	})
	t.Run("True", func(t *testing.T) {
		head := NewHead(4)
		_, _ = head.Write([]byte("data!"))
		assert.True(t, head.Exceeded())
	})
}

func TestHead_Command(t *testing.T) {
	t.Run("StopsFlood", func(t *testing.T) {
		// A command that keeps writing past the limit gets a closed pipe and stops once the limit is reached.
		cmd := exec.Command("sh", "-c", "yes data")
		head := NewHead(1 << 20)
		cmd.Stdout = head
		start := time.Now()
		err := Run(cmd, 30*time.Second)
		require.Error(t, err)
		assert.True(t, head.Exceeded())
		assert.Equal(t, 1<<20, head.Len())
		assert.True(t, strings.HasPrefix(head.String(), "data\n"))
		assert.Less(t, time.Since(start), 10*time.Second)
		assert.False(t, errors.Is(err, ErrTimeout))
	})
}
