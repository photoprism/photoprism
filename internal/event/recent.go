package event

import (
	"container/list"
	"sync"
	"time"
)

// RepeatInterval is the time in which a repeated event, such as the sign-in of a sync app, is reported once.
const RepeatInterval = 24 * time.Hour

// recentEntry is a key and the time at which it was seen first.
type recentEntry struct {
	key  string
	seen time.Time
}

// Recent remembers a limited number of keys for a limited time, and is safe for concurrent use.
type Recent struct {
	mu     sync.Mutex
	maxAge time.Duration
	limit  int
	keys   map[string]*list.Element
	order  *list.List // Oldest first, since a key keeps its time when it is seen again.
}

// NewRecent returns a Recent that remembers up to limit keys for maxAge. If there are more, the oldest are forgotten.
func NewRecent(maxAge time.Duration, limit int) *Recent {
	return &Recent{maxAge: maxAge, limit: max(limit, 1), keys: make(map[string]*list.Element), order: list.New()}
}

// First remembers the key and reports whether it was not seen within the maximum age.
func (r *Recent) First(key string) bool {
	return r.firstAt(key, time.Now())
}

// firstAt is First at the specified time.
func (r *Recent) firstAt(key string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	for e := r.order.Front(); e != nil && now.Sub(e.Value.(recentEntry).seen) >= r.maxAge; e = r.order.Front() {
		r.remove(e)
	}

	if _, found := r.keys[key]; found {
		return false
	}

	if r.order.Len() >= r.limit {
		r.remove(r.order.Front())
	}

	r.keys[key] = r.order.PushBack(recentEntry{key: key, seen: now})

	return true
}

// Seen reports whether the key was seen within the maximum age, and does not remember it.
func (r *Recent) Seen(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	e, found := r.keys[key]

	return found && time.Since(e.Value.(recentEntry).seen) < r.maxAge
}

// Forget makes the next First of the key return true.
func (r *Recent) Forget(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if e, found := r.keys[key]; found {
		r.remove(e)
	}
}

// Reset forgets all keys.
func (r *Recent) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()

	clear(r.keys)
	r.order.Init()
}

// remove forgets the key of the element.
func (r *Recent) remove(e *list.Element) {
	delete(r.keys, e.Value.(recentEntry).key)
	r.order.Remove(e)
}
