package fs

import (
	"os"
	"strings"
)

// CaseDuplicates returns the names of the files in a folder whose names equal the name of a file that sorts before
// them in byte order, ignoring case, e.g. IMG_1.dng next to IMG_1.DNG.
func CaseDuplicates(dir string) (dups map[string]bool, err error) {
	entries, err := os.ReadDir(dir)

	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool, len(entries))

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		if key := strings.ToLower(entry.Name()); seen[key] {
			if dups == nil {
				dups = make(map[string]bool)
			}

			dups[entry.Name()] = true
		} else {
			seen[key] = true
		}
	}

	return dups, nil
}
