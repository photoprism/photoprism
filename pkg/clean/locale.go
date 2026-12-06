package clean

import "strings"

// Locale returns the normalized locale string in POSIX format with underscore, or the default locale otherwise.
// See https://en.wikipedia.org/wiki/Locale_(computer_software) for details.
func Locale(locale, defaultLocale string) string {
	if lang, region, ok := parseLocale(locale); !ok {
		return defaultLocale
	} else if region == "" {
		return lang
	} else {
		return lang + "_" + region
	}
}

// PosixLocale returns the normalized locale string in POSIX format with underscore, or the default locale otherwise.
// See https://en.wikipedia.org/wiki/Locale_(computer_software) for details.
func PosixLocale(locale, defaultLocale string) string {
	return Locale(locale, defaultLocale)
}

// WebLocale returns a normalized locale string in BCP 47 format with a dash, or the default locale otherwise.
// See https://en.wikipedia.org/wiki/Locale_(computer_software) for details.
func WebLocale(locale, defaultLocale string) string {
	if lang, region, ok := parseLocale(locale); !ok {
		return defaultLocale
	} else if region == "" {
		return lang
	} else {
		return lang + "-" + region
	}
}

// specialLanguages contains the ISO 639-2 codes that do not name a language.
var specialLanguages = map[string]bool{
	"mis": true, // Uncoded languages
	"mul": true, // Multiple languages
	"und": true, // Undetermined
	"zxx": true, // No linguistic content
}

// parseLocale returns the lowercase language and uppercase region of a locale in the form ll[l][_CC] or ll[l][-CC],
// ignoring everything after a ".", and ok false if it does not match or names no language.
func parseLocale(locale string) (lang, region string, ok bool) {
	locale, _, _ = strings.Cut(locale, ".")
	lang, region = locale, ""

	if i := strings.IndexAny(locale, "_-"); i >= 0 {
		lang, region = locale[:i], locale[i+1:]

		if len(region) != 2 || !isAsciiLetters(region) {
			return "", "", false
		}
	}

	if l := len(lang); l < 2 || l > 3 || !isAsciiLetters(lang) {
		return "", "", false
	} else if lang = strings.ToLower(lang); specialLanguages[lang] {
		return "", "", false
	}

	return lang, strings.ToUpper(region), true
}

// isAsciiLetters returns true if s contains no characters other than ASCII letters.
func isAsciiLetters(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i] | 0x20; c < 'a' || c > 'z' {
			return false
		}
	}

	return true
}

// rtlLocales contains the ISO 639 primary language subtags rendered right-to-left.
var rtlLocales = map[string]bool{
	"ar":  true, // Arabic
	"ckb": true, // Central Kurdish (Sorani)
	"fa":  true, // Persian
	"he":  true, // Hebrew
	"ku":  true, // Kurdish (Sorani), alias of ckb
}

// localeAliases maps language subtags that are kept for existing settings to the code of the language they select.
var localeAliases = map[string]string{
	"ku": "ckb", // Kurdish (Sorani) is Central Kurdish.
}

// LocaleAlias replaces the language subtag of a normalized locale with the code it is an alias of,
// e.g. "ku" with "ckb" and "ku_IQ" with "ckb_IQ", and returns other locales unchanged.
func LocaleAlias(locale string) string {
	lang, region := locale, ""

	if i := strings.IndexAny(locale, "_-"); i >= 0 {
		lang, region = locale[:i], locale[i:]
	}

	if alias, ok := localeAliases[lang]; ok {
		return alias + region
	}

	return locale
}

// TextDir returns the user interface text direction ("rtl" or "ltr") for the specified locale,
// falling back to defaultLocale when locale is empty or invalid, and to "ltr" otherwise.
func TextDir(locale, defaultLocale string) string {
	for _, l := range []string{locale, defaultLocale} {
		// WebLocale normalizes the language subtag to lowercase, so no extra ToLower is needed.
		if l = WebLocale(l, ""); l == "" {
			continue
		} else if lang, _, _ := strings.Cut(l, "-"); rtlLocales[lang] {
			return "rtl"
		} else {
			return "ltr"
		}
	}

	return "ltr"
}
