package mutex

import "sync"

// ArchivesInUse counts the download archives being built or fetched by file name, so the expiry sweep
// keeps their names while they are in use.
var ArchivesInUse = &Uses{counts: map[string]int{}}

// Uses counts concurrent uses by name.
type Uses struct {
	mu     sync.Mutex
	counts map[string]int
}

// Start records a use of name and returns a function that ends it.
func (u *Uses) Start(name string) (done func()) {
	u.mu.Lock()
	u.counts[name]++
	u.mu.Unlock()

	var once sync.Once

	return func() {
		once.Do(func() {
			u.mu.Lock()
			defer u.mu.Unlock()

			if u.counts[name] <= 1 {
				delete(u.counts, name)
			} else {
				u.counts[name]--
			}
		})
	}
}

// Active reports whether name is in use.
func (u *Uses) Active(name string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()

	return u.counts[name] > 0
}

// Count returns the number of names in use.
func (u *Uses) Count() int {
	u.mu.Lock()
	defer u.mu.Unlock()

	return len(u.counts)
}
