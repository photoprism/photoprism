package sortby

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParse(t *testing.T) {
	cases := []struct {
		in, key, suffix string
	}{
		{"", "", ""},
		{"newest", "newest", ""},
		{"newest-asc", "newest", "asc"},
		{" Newest-DESC ", "newest", "desc"},
		{"display_name-desc", "display_name", "desc"},
		{"display_name", "display_name", ""},
		{"name-foo", "name-foo", ""},
		{"oldest", "newest", "asc"},
		{"oldest-desc", "newest", "desc"},
		{"name_reverse", "name", "desc"},
		{"name_reverse-asc", "name", "asc"},
		{"-asc", "", "asc"},
		{"a-b-desc", "a-b", "desc"},
	}
	for _, c := range cases {
		key, suffix := Parse(c.in)
		assert.Equal(t, c.key, key, c.in)
		assert.Equal(t, c.suffix, suffix, c.in)
	}
}

func TestNaturalSuffix(t *testing.T) {
	t.Run("Descending", func(t *testing.T) {
		for _, key := range []string{Newest, Added, Imported, Edited, Updated, UpdatedAt, Relevance, Size, Duration, Count, Favorites, Moment, Archived} {
			assert.Equal(t, SuffixDesc, NaturalSuffix(key), key)
		}
	})
	t.Run("Ascending", func(t *testing.T) {
		for _, key := range []string{Name, Title, Path, Slug, Category, Place, Similar, "unknown"} {
			assert.Equal(t, SuffixAsc, NaturalSuffix(key), key)
		}
	})
	t.Run("Fixed", func(t *testing.T) {
		assert.Equal(t, "", NaturalSuffix(Random))
		assert.Equal(t, "", NaturalSuffix(Default))
	})
}

func TestResolve(t *testing.T) {
	cases := []struct {
		in       string
		reverse  bool
		key      string
		reversed bool
	}{
		{"newest", false, "newest", false},
		{"newest", true, "newest", true},
		{"newest-desc", false, "newest", false},
		{"newest-desc", true, "newest", false},
		{"newest-asc", false, "newest", true},
		{"newest-asc", true, "newest", true},
		{"name-asc", true, "name", false},
		{"name-desc", false, "name", true},
		{"added-asc", false, "added", true},
		{"oldest", false, "newest", true},
		{"oldest", true, "newest", false},
		{"oldest-desc", true, "newest", false},
		{"name_reverse", false, "name", true},
		{"name_reverse", true, "name", false},
		{"random", true, "random", true},
		{"random-desc", false, "random", false},
		{"", true, "", true},
	}
	for _, c := range cases {
		key, reversed := Resolve(c.in, c.reverse)
		assert.Equal(t, c.key, key, c.in)
		assert.Equal(t, c.reversed, reversed, "%s reverse=%t", c.in, c.reverse)
	}
}

func TestNormalize(t *testing.T) {
	assert.Equal(t, "", Normalize(""))
	assert.Equal(t, "newest-asc", Normalize("oldest"))
	assert.Equal(t, "added", Normalize("added"+strings.Repeat(" ", 30)))
	assert.Equal(t, "title-desc", Normalize("Title-DESC"))
	// Lowercasing grows "Ⱥ" from two to three bytes, so the canonical form would not fit.
	assert.Equal(t, strings.Repeat("Ⱥ", 16), Normalize(strings.Repeat("Ⱥ", 16)))
}

func TestCanonical(t *testing.T) {
	cases := []struct {
		in      string
		reverse bool
		out     string
	}{
		{"newest", false, "newest"},
		{"newest-desc", false, "newest"},
		{"newest", true, "newest-asc"},
		{"oldest", false, "newest-asc"},
		{"oldest", true, "newest"},
		{"name", false, "name"},
		{"name-asc", false, "name"},
		{"name_reverse", false, "name-desc"},
		{"added", false, "added"},
		{"added-asc", true, "added-asc"},
		{"Title-DESC", false, "title-desc"},
		{"random", true, "random"},
		{"", false, ""},
	}
	for _, c := range cases {
		assert.Equal(t, c.out, Canonical(c.in, c.reverse), "%s reverse=%t", c.in, c.reverse)
	}
}
