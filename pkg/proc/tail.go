package proc

import (
	"sync"
	"unicode/utf8"
)

// TailLimit is how many bytes of the log and error output of a command NewTail keeps by default.
const TailLimit = 64 << 10

// TailPrefix starts the text of a Tail that had to discard the beginning of its output.
const TailPrefix = "[...] "

// Tail is an io.Writer that keeps the last bytes written to it, up to its limit, for the log and error output
// of a command, which usually ends with the reason it failed. It is safe for concurrent use.
type Tail struct {
	mu    sync.Mutex
	buf   []byte
	limit int
	total int64
}

// NewTail returns a Tail that keeps up to limit bytes, or TailLimit if limit is not positive.
func NewTail(limit int) *Tail {
	if limit <= 0 {
		limit = TailLimit
	}

	return &Tail{limit: limit}
}

// Write keeps p, discarding the oldest bytes beyond the limit, and never fails.
func (t *Tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	n := len(p)
	t.total += int64(n)

	if n >= t.limit {
		t.buf = append(t.buf[:0], p[n-t.limit:]...)
		return n, nil
	}

	t.buf = append(t.buf, p...)

	// The buffer grows to twice the limit before it is trimmed, so that trimming is amortized.
	if len(t.buf) > 2*t.limit {
		drop := len(t.buf) - t.limit
		copy(t.buf, t.buf[drop:])
		t.buf = t.buf[:t.limit]
	}

	return n, nil
}

// String returns the kept output, starting with TailPrefix and a complete character if output was discarded.
func (t *Tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()

	kept := t.buf

	if len(kept) > t.limit {
		kept = kept[len(kept)-t.limit:]
	}

	if t.total <= int64(len(kept)) {
		return string(kept)
	}

	for i := 0; i < len(kept) && i < utf8.UTFMax; i++ {
		if utf8.RuneStart(kept[i]) {
			return TailPrefix + string(kept[i:])
		}
	}

	return TailPrefix + string(kept)
}

// Truncated reports whether output was discarded because it exceeded the limit.
func (t *Tail) Truncated() bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.total > int64(t.limit)
}

// Reset discards the output kept so far.
func (t *Tail) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.buf, t.total = t.buf[:0], 0
}
