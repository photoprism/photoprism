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
		{"oldest", "newest", "desc"},
		{"oldest-asc", "newest", "asc"},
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
		for _, key := range []string{Relevance, Size, Duration, Count, Favorites} {
			assert.Equal(t, SuffixDesc, NaturalSuffix(key), key)
		}
	})
	t.Run("Ascending", func(t *testing.T) {
		for _, key := range []string{Newest, Added, Imported, Edited, Updated, UpdatedAt, Archived, Moment, Name, Title, Path, Slug, Category, Place, Similar, "unknown"} {
			assert.Equal(t, SuffixAsc, NaturalSuffix(key), key)
		}
	})
	t.Run("Fixed", func(t *testing.T) {
		for _, key := range []string{Random, Default} {
			assert.Equal(t, "", NaturalSuffix(key), key)
		}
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
		{"newest-asc", false, "newest", false},
		{"newest-asc", true, "newest", false},
		{"newest-desc", false, "newest", true},
		{"newest-desc", true, "newest", true},
		{"name-asc", true, "name", false},
		{"name-desc", false, "name", true},
		{"added-desc", false, "added", true},
		{"edited-desc", false, "edited", true},
		{"size-asc", false, "size", true},
		{"size-desc", true, "size", false},
		{"duration-asc", false, "duration", true},
		{"oldest", false, "newest", true},
		{"oldest", true, "newest", false},
		{"oldest-asc", true, "newest", false},
		{"name_reverse", false, "name", true},
		{"name_reverse", true, "name", false},
		{"relevance", true, "relevance", true},
		{"relevance-desc", true, "relevance", false},
		{"relevance-asc", false, "relevance", true},
		{"random", true, "random", false},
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
	assert.Equal(t, "newest-desc", Normalize("oldest"))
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
		{"newest-asc", false, "newest"},
		{"newest", true, "newest-desc"},
		{"oldest", false, "newest-desc"},
		{"oldest", true, "newest"},
		{"name", false, "name"},
		{"name-asc", false, "name"},
		{"name_reverse", false, "name-desc"},
		{"added", false, "added"},
		{"added", true, "added-desc"},
		{"edited-desc", false, "edited-desc"},
		{"size", true, "size-asc"},
		{"size-desc", false, "size"},
		{"Title-DESC", false, "title-desc"},
		{"relevance", true, "relevance-asc"},
		{"relevance-desc", false, "relevance"},
		{"random", true, "random"},
		{"", false, ""},
	}
	for _, c := range cases {
		assert.Equal(t, c.out, Canonical(c.in, c.reverse), "%s reverse=%t", c.in, c.reverse)
	}
}
