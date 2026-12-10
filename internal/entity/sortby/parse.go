package sortby

import (
	"strings"
)

// Direction suffixes of a sort order string such as "newest-asc".
const (
	SuffixAsc  = "asc"
	SuffixDesc = "desc"
)

// Canonical default orders of the album types.
const (
	NewestAsc  = "newest-asc"
	NewestDesc = "newest-desc"
	AddedDesc  = "added-desc"
)

// MaxLength is the size in bytes of the columns that store a sort order.
const MaxLength = 32

// descKeys lists the keys whose natural order is descending, e.g. newest or largest first.
var descKeys = map[string]bool{
	Relevance: true,
	Duration:  true,
	Size:      true,
	Count:     true,
	Newest:    true,
	Moment:    true,
	Added:     true,
	Imported:  true,
	Archived:  true,
	Edited:    true,
	Updated:   true,
	UpdatedAt: true,
	Favorites: true,
}

// fixedKeys lists the keys without a direction.
var fixedKeys = map[string]bool{
	Default: true,
	Random:  true,
}

// aliasKeys maps legacy keys to the key and the explicit suffix they stand for.
var aliasKeys = map[string][2]string{
	Oldest:      {Newest, SuffixAsc},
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

// Resolve returns the key of a sort order string and whether it sorts against its natural direction.
// The legacy reverse flag applies only to a string without an explicit suffix.
func Resolve(s string, reverse bool) (key string, reversed bool) {
	k, suffix, alias := parse(s)

	switch {
	case fixedKeys[k]:
		return k, reverse
	case alias:
		return k, (suffix != NaturalSuffix(k)) != reverse
	case suffix == "":
		return k, reverse
	default:
		return k, suffix != NaturalSuffix(k)
	}
}

// Canonical returns a sort order string with an explicit suffix, e.g. "newest-asc" for "oldest".
func Canonical(s string, reverse bool) string {
	key, reversed := Resolve(s, reverse)
	natural := NaturalSuffix(key)

	switch {
	case natural == "":
		return key
	case !reversed:
		return key + "-" + natural
	case natural == SuffixAsc:
		return key + "-" + SuffixDesc
	default:
		return key + "-" + SuffixAsc
	}
}
