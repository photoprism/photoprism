package search

import (
	"fmt"
	"strings"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/txt"

	"github.com/jinzhu/inflection"
)

// PathLike returns a case-insensitive likeCond condition for a VARBINARY path column such as album_path
// or photo_path, which MySQL and PostgreSQL compare byte by byte, so that a query in any letter case finds
// a path. SQLite LIKE is already ASCII case-insensitive. The dialect is one of the dsn.Dialect constants.
func PathLike(dialect, col string) string {
	switch dialect {
	case dsn.DialectMySQL:
		return likeExpr(dialect, "CONVERT("+col+" USING utf8mb4) COLLATE utf8mb4_general_ci", false)
	case dsn.DialectPostgreSQL:
		return likeExpr(dialect, col+` COLLATE "default"`, false)
	default:
		return likeExpr(dialect, col, true)
	}
}

// likeCond returns "col LIKE ? ESCAPE '!'" for a column or expression that is part of the query code,
// so values escaped with clean.SqlLike match literally. Set binary for VARBINARY columns.
func likeCond(col string, binary bool) string {
	return likeExpr(entity.DbDialect(), col, binary)
}

// likeExpr returns the likeCond condition for an SQL dialect. Set binary for VARBINARY columns, which
// PostgreSQL compares case-sensitively with LIKE, while it compares text with ILIKE.
func likeExpr(dialect, col string, binary bool) string {
	switch {
	case dialect == dsn.DialectPostgreSQL && !binary:
		return col + " ILIKE ? ESCAPE '" + clean.SqlLikeEscape + "'"
	default:
		return col + " LIKE ? ESCAPE '" + clean.SqlLikeEscape + "'"
	}
}

// inCond returns a condition and its values that match a text column against any of the values
// in a search string separated by "|".
func inCond(col, s string) (string, []any) {
	return inExpr(entity.DbDialect(), col, s)
}

// inExpr returns the inCond condition for an SQL dialect: "col IN (?)" with the values unchanged, and on
// PostgreSQL, whose text comparison is case-sensitive, an exact ILIKE match per value that ignores case.
// Each ILIKE is a predicate evaluated per row, so at most MaxSearchValues values are compared there.
func inExpr(dialect, col, s string) (string, []any) {
	if dialect != dsn.DialectPostgreSQL {
		return col + " IN (?)", []any{SplitOr(s)}
	}

	values := SplitOr(ClipSearchTerms(s))

	if len(values) == 0 {
		return col + " IN (?)", []any{values}
	} else if len(values) > MaxSearchValues {
		values = values[:MaxSearchValues]
	}

	conds := make([]string, len(values))
	args := make([]any, len(values))

	for i, v := range values {
		conds[i] = likeExpr(dialect, col, false)
		args[i] = clean.SqlLike(v)
	}

	return "(" + strings.Join(conds, " OR ") + ")", args
}

// searchLikeEscaper escapes "_" and the escape character, and maps the search wildcard "*" to "%".
var searchLikeEscaper = strings.NewReplacer(clean.SqlLikeEscape, clean.SqlLikeEscape+clean.SqlLikeEscape, "_", clean.SqlLikeEscape+"_", "*", "%")

// likePattern returns a search value as a LIKE pattern for a likeCond condition in filters that support
// wildcards: "*" and "%", which the search syntax treats alike, match any characters, and everything
// else matches literally.
func likePattern(s string) string {
	s = searchLikeEscaper.Replace(s)

	// Collapse runs of wildcards, which match the same values as one.
	for strings.Contains(s, "%%") {
		s = strings.ReplaceAll(s, "%%", "%")
	}

	return s
}

// sqlValue trims separators and wildcards from the ends of a search term.
func sqlValue(s string) string {
	return strings.Trim(clean.SqlClean(s), " |&*%")
}

// SqlParam returns a search term as a LIKE bind value for a likeCond condition: the term is trimmed,
// matches literally, and pre and post, e.g. "%", are added unchanged.
func SqlParam(s, pre, post string) string {
	return pre + clean.SqlLike(sqlValue(s)) + post
}

// ClipSearchTerms bounds a search value so one request cannot size the statement.
func ClipSearchTerms(s string) string {
	return clean.SearchTerms(s)
}

// LikeAny builds OR-chained LIKE predicates for a text column. The input string
// may contain AND / OR separators; keywords trigger stemming and plural
// normalization while exact mode disables wildcard suffixes.
// The returned wheres and values are aligned 1:1; callers feed each pair into
// gorm.Expr(wheres[i], values[i]...).
func LikeAny(col, s string, keywords, exact, binary bool) (wheres []string, values [][]any) {
	if s == "" {
		return wheres, values
	}

	s = ClipSearchTerms(s)

	s = txt.StripOr(clean.SearchQuery(s))

	var wildcardThreshold int

	if exact {
		wildcardThreshold = -1
	} else if keywords {
		wildcardThreshold = 4
	} else {
		wildcardThreshold = 2
	}

	for _, k := range txt.UnTrimmedSplitWithEscape(s, txt.AndRune, txt.EscapeRune) {
		var orWheres []string
		var orValues []any
		var words []string

		if keywords {
			words = txt.UniqueKeywords(k)
		} else {
			words = txt.UniqueWords(strings.Fields(k))
		}

		if len(words) == 0 {
			continue
		}

		for _, w := range words {
			if wildcardThreshold > 0 && len(w) >= wildcardThreshold {
				orWheres = append(orWheres, likeCond(col, binary))
				orValues = append(orValues, SqlParam(w, "", "%"))
			} else {
				orWheres = append(orWheres, likeCond(col, binary))
				orValues = append(orValues, SqlParam(w, "", ""))
			}

			if !keywords || !txt.ContainsASCIILetters(w) {
				continue
			}

			singular := inflection.Singular(w)

			if singular != w {
				orWheres = append(orWheres, likeCond(col, binary))
				orValues = append(orValues, SqlParam(singular, "", ""))
			}
		}

		if len(orWheres) > 0 {
			wheres = append(wheres, strings.Join(orWheres, " OR "))
			values = append(values, orValues)
		}
	}

	return wheres, values
}

// LikeAnyKeyword is a keyword-optimized wrapper around LikeAny.
func LikeAnyKeyword(col, s string, binary bool) (wheres []string, values [][]any) {
	return LikeAny(col, s, true, false, binary)
}

// LikeAnyWord matches whole words and keeps wildcard thresholds tuned for
// free-form text search instead of keyword lists.
func LikeAnyWord(col, s string, binary bool) (wheres []string, values [][]any) {
	return LikeAny(col, s, false, false, binary)
}

// LikeAll produces AND-chained LIKE predicates for every significant token in
// the search string. When exact is false, longer words receive a suffix
// wildcard to support prefix matches.
// The returned wheres and values are aligned 1:1; callers feed each pair into
// gorm.Expr(wheres[i], values[i]...).
func LikeAll(col, s string, keywords, exact, binary bool) (wheres []string, values [][]any) {
	if s == "" {
		return wheres, values
	}

	s = ClipSearchTerms(s)

	var words []string
	var wildcardThreshold int

	if keywords {
		words = txt.UniqueKeywords(s)
		wildcardThreshold = 4
	} else {
		words = txt.UniqueWords(strings.Fields(s))
		wildcardThreshold = 2
	}

	if len(words) == 0 {
		return wheres, values
	} else if exact {
		wildcardThreshold = -1
	}

	for _, w := range words {
		if wildcardThreshold > 0 && len(w) >= wildcardThreshold {
			wheres = append(wheres, likeCond(col, binary))
			values = append(values, []any{SqlParam(w, "", "%")})
		} else {
			wheres = append(wheres, likeCond(col, binary))
			values = append(values, []any{SqlParam(w, "", "")})
		}
	}

	return wheres, values
}

// LikeAllKeywords is LikeAll specialized for keyword search.
func LikeAllKeywords(col, s string, binary bool) (wheres []string, values [][]any) {
	return LikeAll(col, s, true, false, binary)
}

// LikeAllWords is LikeAll specialized for general word search.
func LikeAllWords(col, s string, binary bool) (wheres []string, values [][]any) {
	return LikeAll(col, s, false, false, binary)
}

// LikeAllNames splits a name query into AND-separated groups and generates
// prefix or substring matches against each provided column, keeping multi-word
// tokens intact so "John Doe" still matches full-name columns.
func LikeAllNames(cols Cols, s string, binary bool) (wheres []string, values [][]any) {
	if len(cols) == 0 || len(s) < 1 {
		return wheres, values
	}

	s = ClipSearchTerms(s)

	for _, k := range txt.UnTrimmedSplitWithEscape(s, txt.AndRune, txt.EscapeRune) {
		var orWheres []string
		var orValues []any

		seen := make(map[string]struct{})

		for _, w := range txt.UnTrimmedSplitWithEscape(k, txt.OrRune, txt.EscapeRune) {
			w = strings.TrimSpace(w)

			if w == txt.EmptyString {
				continue
			} else if _, dup := seen[w]; dup {
				continue
			}

			seen[w] = struct{}{}

			for _, c := range cols {
				if strings.Contains(w, txt.Space) {
					orWheres = append(orWheres, likeCond(c, binary))
					orValues = append(orValues, SqlParam(w, "", "%"))
				} else {
					orWheres = append(orWheres, likeCond(c, binary))
					orValues = append(orValues, SqlParam(w, "%", "%"))
				}
			}
		}

		if len(orWheres) > 0 {
			wheres = append(wheres, strings.Join(orWheres, " OR "))
			values = append(values, orValues)
		}
	}

	return wheres, values
}

// AnySlug converts human-friendly search terms into slugs and matches them
// against the provided slug column, including the singularized variant for
// plural words (e.g. "Cats" -> "cat").
func AnySlug(col, search, sep string) (where string, values []any) {
	if search == "" {
		return "", values
	}

	search = ClipSearchTerms(search)

	if sep == "" {
		sep = " "
	}

	var wheres []string
	var words []string

	for w := range strings.SplitSeq(search, sep) {
		w = strings.TrimSpace(w)

		words = append(words, txt.Slug(w))

		if !txt.ContainsASCIILetters(w) {
			continue
		}

		singular := inflection.Singular(w)

		if singular != w {
			words = append(words, txt.Slug(singular))
		}
	}

	if len(words) == 0 {
		return "", values
	}

	for _, w := range words {
		wheres = append(wheres, fmt.Sprintf("%s = ?", col))
		values = append(values, sqlValue(w))
	}

	return strings.Join(wheres, " OR "), values
}

// AnyInt filters user-specified integers through an allowed range and returns
// an OR-chained equality predicate for the values that remain. Named low/high
// to avoid shadowing the predeclared min/max identifiers added in Go 1.21.
func AnyInt(col, numbers, sep string, low, high int) (where string, values []any) {
	numbers = ClipSearchTerms(numbers)

	if numbers == "" {
		return "", values
	}

	if sep == "" {
		sep = txt.Or
	}

	var matches []int
	var wheres []string

	seen := make(map[int]struct{})

	for n := range strings.SplitSeq(numbers, sep) {
		i := txt.Int(n)

		if i == 0 || i < low || i > high {
			continue
		} else if _, dup := seen[i]; dup {
			continue
		}

		seen[i] = struct{}{}
		matches = append(matches, i)
	}

	if len(matches) == 0 {
		return "", values
	}

	for _, n := range matches {
		wheres = append(wheres, fmt.Sprintf("%s = ?", col))
		values = append(values, n)
	}

	return strings.Join(wheres, " OR "), values
}

// OrLike prepares a parameterized OR/LIKE clause for a single column. Star (* )
// wildcards are mapped to SQL percent wildcards before returning the query and
// bind values.
func OrLike(col, s string, binary bool) (where string, values []any) {
	if txt.Empty(col) || txt.Empty(s) {
		return "", []any{}
	}

	s = ClipSearchTerms(s)

	terms := txt.UnTrimmedSplitWithEscape(s, txt.OrRune, txt.EscapeRune)
	values = make([]any, len(terms))

	if l := len(terms); l == 0 {
		return "", []any{}
	} else if l == 1 {
		values[0] = likePattern(terms[0])
	} else {
		for i := range terms {
			values[i] = likePattern(strings.TrimSpace(terms[i]))
		}
	}

	like := likeCond(col, binary)
	where = like + strings.Repeat(" OR "+like, len(terms)-1)

	return where, values
}

// OrLikeCols behaves like OrLike but fans out the same search terms across
// multiple columns, preserving the order of values so callers can feed them to
// database/sql.
func OrLikeCols(cols []string, s string, binary bool) (where string, values []any) {
	if len(cols) == 0 || txt.Empty(s) {
		return "", []any{}
	}

	s = ClipSearchTerms(s)

	terms := txt.UnTrimmedSplitWithEscape(s, txt.OrRune, txt.EscapeRune)

	if len(terms) == 0 {
		return "", []any{}
	}

	for j := range terms {
		terms[j] = likePattern(terms[j])
	}

	values = make([]any, len(terms)*len(cols))

	for j := range terms {
		for i := range cols {
			values[j+i] = strings.TrimSpace(terms[j])
		}
	}

	wheres := make([]string, len(cols))

	for i, col := range cols {
		for j := range terms {
			k := len(terms) * i
			values[j+k] = terms[j]
		}
		like := likeCond(col, binary)
		wheres[i] = like + strings.Repeat(" OR "+like, len(terms)-1)
	}

	return strings.Join(wheres, " OR "), values
}

// SplitOr splits a search string on OR separators (|) while respecting escape
// sequences so literals like "\|" survive unchanged.
func SplitOr(s string) (values []string) {
	return txt.TrimmedSplitWithEscape(s, txt.OrRune, txt.EscapeRune)
}

// MaxSearchGroups bounds the number of AND-separated groups a search value may produce.
// Each group adds a separate condition to the statement, and the query builder copies its
// condition list on every addition, so this count sets the cost.
const MaxSearchGroups = 32

// MaxSearchValues bounds the number of "|"-separated values a filter compares one by one, since each
// adds a predicate that is evaluated per row.
const MaxSearchValues = 32

// SplitAnd splits a search string on AND separators (&) while honoring escape
// sequences.
func SplitAnd(s string) (values []string) {
	values = txt.TrimmedSplitWithEscape(ClipSearchTerms(s), txt.AndRune, txt.EscapeRune)

	if len(values) > MaxSearchGroups {
		values = values[:MaxSearchGroups]
	}

	return values
}

// uidCondition returns the condition that selects files by the IDs of a uid filter, and false if the IDs are not
// all file hashes, all photo UIDs or all file UIDs.
func uidCondition(ids []string) (cond string, ok bool) {
	idType, prefix := rnd.ContainsType(ids)

	switch {
	case idType.SHA():
		return "files.file_hash IN (?)", true
	case idType == rnd.TypeUID && prefix == entity.PhotoUID:
		return "photos.photo_uid IN (?)", true
	case idType == rnd.TypeUID && prefix == entity.FileUID:
		return "files.file_uid IN (?)", true
	default:
		return "", false
	}
}
