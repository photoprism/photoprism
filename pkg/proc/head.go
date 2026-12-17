package proc

import (
	"errors"
	"sync"
)

// ErrOutputTooLarge is returned by a Head that was written more than its limit.
var ErrOutputTooLarge = errors.New("command output exceeds the size limit")

// Head is an io.Writer that keeps the output of a command that carries its result, up to a limit. A write beyond
// the limit keeps what fits and fails with ErrOutputTooLarge, which makes os/exec close the pipe the command
// writes to. Its buffer grows to at most the limit. It is safe for concurrent use.
type Head struct {
	mu       sync.Mutex
	buf      []byte
	limit    int64
	exceeded bool
}

// NewHead returns a Head that keeps up to limit bytes. A limit that is not positive refuses all output.
func NewHead(limit int64) *Head {
	return &Head{limit: max(limit, 0)}
}

// Write keeps p if it fits within the limit, and otherwise keeps what fits and fails.
func (h *Head) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	room := h.limit - int64(len(h.buf))
	n := min(int64(len(p)), room)

	if need := int64(len(h.buf)) + n; need > int64(cap(h.buf)) {
		grown := make([]byte, len(h.buf), min(max(2*int64(cap(h.buf)), need, 512), h.limit))
		copy(grown, h.buf)
		h.buf = grown
	}

	h.buf = append(h.buf, p[:n]...)

	if int64(len(p)) > room {
		h.exceeded = true
		return int(n), ErrOutputTooLarge
	}

	return len(p), nil
}

// Bytes returns the kept output, which shares memory with the Head until it is written to again.
func (h *Head) Bytes() []byte {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.buf[:len(h.buf):len(h.buf)]
}

// String returns the kept output as a string.
func (h *Head) String() string {
	h.mu.Lock()
	defer h.mu.Unlock()

	return string(h.buf)
}

// Len returns the number of bytes kept.
func (h *Head) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()

	return len(h.buf)
}

// Exceeded reports whether more output was written than the limit allows.
func (h *Head) Exceeded() bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	return h.exceeded
}
