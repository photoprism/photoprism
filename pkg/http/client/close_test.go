package client

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// testBody records how many bytes were read from it and whether it was closed.
type testBody struct {
	r      io.Reader
	read   int64
	closed bool
}

func (b *testBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.read += int64(n)
	return n, err
}

func (b *testBody) Close() error {
	b.closed = true
	return nil
}

func TestDrainAndClose(t *testing.T) {
	t.Run("Drained", func(t *testing.T) {
		body := &testBody{r: strings.NewReader("remaining")}
		DrainAndClose(&http.Response{Body: body})
		assert.Equal(t, int64(9), body.read)
		assert.True(t, body.closed)
	})
	t.Run("Bounded", func(t *testing.T) {
		body := &testBody{r: strings.NewReader(strings.Repeat("x", MaxDrainBytes+100))}
		DrainAndClose(&http.Response{Body: body})
		assert.Equal(t, int64(MaxDrainBytes), body.read)
		assert.True(t, body.closed)
	})
	t.Run("Nil", func(t *testing.T) {
		DrainAndClose(nil)
		DrainAndClose(&http.Response{})
	})
}
