package sortby

import (
	"strings"
)

// Direction suffixes of a sort order string such as "newest-asc".
const (
	SuffixAsc  = "asc"
	SuffixDesc = "desc"
)

// NewestDesc is the canonical form of the oldest-first order.
const NewestDesc = "newest-desc"

// MaxLength is the size in bytes of the columns that store a sort order.
const MaxLength = 32

// descKeys lists the keys whose value sorts descending by default: largest, longest, most relevant, most pictures or
// favorites first. The suffix names the direction of the key's value, e.g. age for newest, added and edited,
// so their default "asc" lists the most recent first.
var descKeys = map[string]bool{
	Relevance: true,
	Duration:  true,
	Size:      true,
	Count:     true,
	Favorites: true,
}

// fixedKeys lists the keys without a direction.
var fixedKeys = map[string]bool{
	Default: true,
	Random:  true,
}

// aliasKeys maps legacy keys to the key and the explicit suffix they stand for.
var aliasKeys = map[string][2]string{
	Oldest:      {Newest, SuffixDesc},
	NameReverse: {Name, SuffixDesc},
}

// Parse splits a sort order string at its last dash into the key and an explicit "asc" or "desc" suffix.
// A legacy alias returns its key and the suffix it stands for, unless the string has a suffix of its own.
func Parse(s string) (key, suffix string) {
	key, suffix, _ = parse(s)
	return key, suffix
}

// parse implements Parse and also reports whether s is a legacy alias without a suffix.
func parse(s string) (key, suffix string, alias bool) {
	key = strings.ToLower(strings.TrimSpace(s))

	if i := strings.LastIndex(key, "-"); i >= 0 {
		if dir := key[i+1:]; dir == SuffixAsc || dir == SuffixDesc {
			key, suffix = key[:i], dir
		}
	}

	if a, ok := aliasKeys[key]; ok {
		alias = suffix == ""
		key = a[0]

		if alias {
			suffix = a[1]
		}
	}

	return key, suffix, alias
}

// NaturalSuffix returns the direction a key sorts in without a suffix, or "" for a key without a direction.
func NaturalSuffix(key string) string {
	if fixedKeys[key] {
		return ""
	} else if descKeys[key] {
		return SuffixDesc
	}

	return SuffixAsc
}

// Resolve returns the key of a sort order string and whether it sorts against the key's default direction.
// The legacy reverse flag applies only to a string without an explicit suffix and a key with a direction.
func Resolve(s string, reverse bool) (key string, reversed bool) {
	k, suffix, alias := parse(s)

	switch {
	case fixedKeys[k]:
		// Only the empty default order, which sorts by creation, keeps the legacy reverse flag.
		return k, k == Default && reverse
	case alias:
		return k, (suffix != NaturalSuffix(k)) != reverse
	case suffix == "":
		return k, reverse
	default:
		return k, suffix != NaturalSuffix(k)
	}
}

// Normalize returns the canonical form of a stored sort order, or s itself if that is empty or would not fit MaxLength.
func Normalize(s string) string {
	if s == "" {
		return s
	} else if order := Canonical(s, false); len(order) <= MaxLength {
		return order
	}

	return s
}

// Canonical returns the stored form of a sort order: the bare key for its natural direction and the
// key with the opposite suffix for the reverse, e.g. "newest" for "newest-asc" and "newest-desc" for "oldest".
func Canonical(s string, reverse bool) string {
	key, reversed := Resolve(s, reverse)
	natural := NaturalSuffix(key)

	switch {
	case natural == "", !reversed:
		return key
	case natural == SuffixAsc:
		return key + "-" + SuffixDesc
	default:
		return key + "-" + SuffixAsc
	}
}
