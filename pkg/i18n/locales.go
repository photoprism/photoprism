package i18n

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/leonelquinteros/gotext"

	"github.com/photoprism/photoprism/pkg/clean"
)

// Locale represents a language/region tag (e.g., "en", "pt_BR").
type Locale string

const (
	// German locale.
	German Locale = "de"
	// English locale.
	English Locale = "en"
	// Spanish locale.
	Spanish Locale = "es"
	// French locale.
	French Locale = "fr"
	// Dutch locale.
	Dutch Locale = "nl"
	// Polish locale.
	Polish Locale = "pl"
	// Portuguese locale.
	Portuguese Locale = "pt"
	// BrazilianPortuguese locale.
	BrazilianPortuguese Locale = "pt_BR"
	// Russian locale.
	Russian Locale = "ru"
	// ChineseSimplified locale.
	ChineseSimplified Locale = "zh"
	// ChineseTraditional locale.
	ChineseTraditional Locale = "zh_TW"
	// Default locale used when none is supplied.
	Default = English
)

var localeDir = "../../assets/locales"
var locale = Default

// SetDir sets the path to the locales directory.
func SetDir(dir string) {
	localeDir = dir
}

// SetLocale sets the current locale to the first of ll_CC and ll that has a catalog directory, or else the default.
// A language alias such as "ku" selects the catalog of the language it stands for.
func SetLocale(loc string) {
	locale = catalogLocale(clean.LocaleAlias(clean.Locale(loc, "")))

	gotext.Configure(localeDir, string(locale), "default")
}

// catalogLocale returns the first of the normalized locale and its language subtag that has a catalog directory,
// or Default otherwise. A matching directory that holds the catalog keeps gotext from retrying the first two letters.
func catalogLocale(loc string) Locale {
	if loc == "" {
		return Default
	}

	candidates := []string{loc}

	if lang, _, found := strings.Cut(loc, "_"); found {
		candidates = append(candidates, lang)
	}

	for _, c := range candidates {
		if info, err := os.Stat(filepath.Join(localeDir, c)); err == nil && info.IsDir() {
			return Locale(c)
		}
	}

	return Default
}

// Locale returns the string value of the locale.
func (l Locale) Locale() string {
	return string(l)
}
