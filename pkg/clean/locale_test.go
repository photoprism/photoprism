package clean

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocale(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", Locale("", ""))
		assert.Equal(t, "de", Locale("", "de"))
		assert.Equal(t, "und", Locale("", "und"))
	})
	t.Run("Language", func(t *testing.T) {
		assert.Equal(t, "de", Locale("de", ""))
		assert.Equal(t, "", Locale("und", ""))
		assert.Equal(t, "de", Locale("und", "de"))
		assert.Equal(t, "", Locale("germ", ""))
		assert.Equal(t, "de", Locale("germ", "de"))
		assert.Equal(t, "cs", Locale("cs", "und"))
	})
	t.Run("Territory", func(t *testing.T) {
		assert.Equal(t, "cs_CZ", Locale("cs_CZ", ""))
		assert.Equal(t, "cs_CZ", Locale("cs-CZ", ""))
		assert.Equal(t, "cs_CZ", Locale("cs_cz", ""))
		assert.Equal(t, "cs_CZ", Locale("cs-cz", ""))
		assert.Equal(t, "cs_CZ", Locale("Cs_cz", ""))
		assert.Equal(t, "cs_CZ", Locale("Cs-cz", ""))
		assert.Equal(t, "cs_CZ", Locale("cs_CZ", "und"))
		assert.Equal(t, "cs_CZ", Locale("cs-CZ", "und"))
		assert.Equal(t, "und", Locale("cs-CZX", "und"))
	})
}

func TestPosixLocale(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", PosixLocale("", ""))
		assert.Equal(t, "de", PosixLocale("", "de"))
		assert.Equal(t, "und", PosixLocale("", "und"))
	})
	t.Run("Language", func(t *testing.T) {
		assert.Equal(t, "de", PosixLocale("de", ""))
		assert.Equal(t, "", PosixLocale("und", ""))
		assert.Equal(t, "de", PosixLocale("und", "de"))
		assert.Equal(t, "", PosixLocale("germ", ""))
		assert.Equal(t, "de", PosixLocale("germ", "de"))
		assert.Equal(t, "cs", PosixLocale("cs", "und"))
	})
	t.Run("Local", func(t *testing.T) {
		assert.Equal(t, "local", PosixLocale("", "local"))
		assert.Equal(t, "Local", PosixLocale("", "Local"))
		assert.Equal(t, "", PosixLocale("local", ""))
		assert.Equal(t, "", PosixLocale("Local", ""))
		assert.Equal(t, "local", PosixLocale("local", "local"))
	})
	t.Run("Territory", func(t *testing.T) {
		assert.Equal(t, "cs_CZ", PosixLocale("cs_CZ", ""))
		assert.Equal(t, "cs_CZ", PosixLocale("cs-CZ", ""))
		assert.Equal(t, "cs_CZ", PosixLocale("cs_cz", ""))
		assert.Equal(t, "cs_CZ", PosixLocale("cs-cz", ""))
		assert.Equal(t, "cs_CZ", PosixLocale("Cs_cz", ""))
		assert.Equal(t, "cs_CZ", PosixLocale("Cs-cz", ""))
		assert.Equal(t, "cs_CZ", PosixLocale("cs_CZ", "und"))
		assert.Equal(t, "cs_CZ", PosixLocale("cs-CZ", "und"))
		assert.Equal(t, "und", PosixLocale("cs-CZX", "und"))
	})
}

func TestWebLocale(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", WebLocale("", ""))
		assert.Equal(t, "de", WebLocale("", "de"))
		assert.Equal(t, "und", WebLocale("", "und"))
	})
	t.Run("Language", func(t *testing.T) {
		assert.Equal(t, "de", WebLocale("de", ""))
		assert.Equal(t, "", WebLocale("und", ""))
		assert.Equal(t, "de", WebLocale("und", "de"))
		assert.Equal(t, "", WebLocale("germ", ""))
		assert.Equal(t, "de", WebLocale("germ", "de"))
		assert.Equal(t, "cs", WebLocale("cs", "und"))
	})
	t.Run("Local", func(t *testing.T) {
		assert.Equal(t, "local", WebLocale("", "local"))
		assert.Equal(t, "Local", WebLocale("", "Local"))
		assert.Equal(t, "", WebLocale("local", ""))
		assert.Equal(t, "", WebLocale("Local", ""))
		assert.Equal(t, "local", WebLocale("local", "local"))
	})
	t.Run("Territory", func(t *testing.T) {
		assert.Equal(t, "cs-CZ", WebLocale("cs-CZ", ""))
		assert.Equal(t, "cs-CZ", WebLocale("cs_CZ", ""))
		assert.Equal(t, "cs-CZ", WebLocale("cs-cz", ""))
		assert.Equal(t, "cs-CZ", WebLocale("cs_cz", ""))
		assert.Equal(t, "cs-CZ", WebLocale("Cs-cz", ""))
		assert.Equal(t, "cs-CZ", WebLocale("Cs_cz", ""))
		assert.Equal(t, "cs-CZ", WebLocale("cs-CZ", "und"))
		assert.Equal(t, "cs-CZ", WebLocale("cs_CZ", "und"))
		assert.Equal(t, "und", WebLocale("cs_CZX", "und"))
	})
}

func TestTextDir(t *testing.T) {
	t.Run("LeftToRight", func(t *testing.T) {
		assert.Equal(t, "ltr", TextDir("en", "en"))
		assert.Equal(t, "ltr", TextDir("de", "en"))
		assert.Equal(t, "ltr", TextDir("pt_BR", "en"))
		assert.Equal(t, "ltr", TextDir("zh_TW", "en"))
		assert.Equal(t, "ltr", TextDir("kmr", "ckb"))
		assert.Equal(t, "ltr", TextDir("fil", "ar"))
	})
	t.Run("RightToLeft", func(t *testing.T) {
		assert.Equal(t, "rtl", TextDir("ar", "en"))
		assert.Equal(t, "rtl", TextDir("he", "en"))
		assert.Equal(t, "rtl", TextDir("fa-IR", "en"))
		assert.Equal(t, "rtl", TextDir("KU", "en"))
		assert.Equal(t, "rtl", TextDir("ku_IQ", "en"))
		assert.Equal(t, "rtl", TextDir("ckb", "en"))
		assert.Equal(t, "rtl", TextDir("ckb_IQ", "en"))
		assert.Equal(t, "rtl", TextDir("CKB-iq", "en"))
		assert.Equal(t, "rtl", TextDir("", "ckb"))
	})
	t.Run("Fallback", func(t *testing.T) {
		assert.Equal(t, "ltr", TextDir("", "en"))
		assert.Equal(t, "rtl", TextDir("", "ar"))
		assert.Equal(t, "ltr", TextDir("und", "de"))
		assert.Equal(t, "rtl", TextDir("und", "ar"))
		assert.Equal(t, "ltr", TextDir("", ""))
	})
}

func TestLocale_ThreeLetters(t *testing.T) {
	t.Run("Language", func(t *testing.T) {
		assert.Equal(t, "ckb", Locale("ckb", "en"))
		assert.Equal(t, "ckb", Locale("CKB", "en"))
		assert.Equal(t, "kmr", Locale("kmr.UTF-8", "en"))
		assert.Equal(t, "fil", Locale("Fil", "en"))
		assert.Equal(t, "haw", WebLocale("haw", "en"))
	})
	t.Run("Special", func(t *testing.T) {
		for _, s := range []string{"und", "UND", "und_US", "und-US.UTF-8", "mul", "mis", "zxx"} {
			assert.Equal(t, "en", Locale(s, "en"), s)
			assert.Equal(t, "en", WebLocale(s, "en"), s)
		}
	})
	t.Run("Region", func(t *testing.T) {
		assert.Equal(t, "ckb_IQ", Locale("ckb_iq", "en"))
		assert.Equal(t, "ckb_IQ", Locale("ckb-IQ", "en"))
		assert.Equal(t, "ckb_IQ", Locale("CKB_IQ.UTF-8", "en"))
		assert.Equal(t, "ckb-IQ", WebLocale("ckb_iq", "en"))
		assert.Equal(t, "ckb-IQ", WebLocale("ckb-IQ", "en"))
	})
	t.Run("Invalid", func(t *testing.T) {
		for _, s := range []string{"c", "ckbx", "ck1", "1ck", "ckb_IRQ", "ckb_I", "ckb_1Q", "../x", "e n", "en_", "_en", "en__US", "en_US_x", "en-US-x", "zh-Hant", "es-419", ".UTF-8", "é", "eñ", "ελ", "en\x00", "en\n", "\u212a", "\u017fs", "/x", ".."} {
			assert.Equal(t, "und", Locale(s, "und"), s)
			assert.Equal(t, "und", WebLocale(s, "und"), s)
		}
	})
}

// TestLocale_Existing checks that every offered locale normalizes to itself.
func TestLocale_Existing(t *testing.T) {
	var locales []string

	dirs, err := os.ReadDir("../../assets/locales")
	require.NoError(t, err)

	for _, d := range dirs {
		if d.IsDir() {
			locales = append(locales, d.Name())
		}
	}

	js, err := os.ReadFile("../../frontend/src/locales.js")
	require.NoError(t, err)

	for _, m := range regexp.MustCompile(`value: "([^"]+)"`).FindAllStringSubmatch(string(js), -1) {
		locales = append(locales, m[1])
	}

	require.Greater(t, len(locales), 80)

	for _, l := range locales {
		assert.Equal(t, l, Locale(l, "und"), l)
		assert.Equal(t, l, PosixLocale(l, "und"), l)
		assert.Equal(t, strings.Replace(l, "_", "-", 1), WebLocale(l, "und"), l)
	}
}

func TestParseLocale(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		lang, region, ok := parseLocale("Pt-br.UTF-8")
		assert.True(t, ok)
		assert.Equal(t, "pt", lang)
		assert.Equal(t, "BR", region)
		lang, region, ok = parseLocale("CKB")
		assert.True(t, ok)
		assert.Equal(t, "ckb", lang)
		assert.Equal(t, "", region)
	})
	t.Run("Invalid", func(t *testing.T) {
		lang, region, ok := parseLocale("ckb_IRQ")
		assert.False(t, ok)
		assert.Equal(t, "", lang)
		assert.Equal(t, "", region)
		_, _, ok = parseLocale("")
		assert.False(t, ok)
		_, _, ok = parseLocale("abcd")
		assert.False(t, ok)
		_, _, ok = parseLocale("Und_US")
		assert.False(t, ok)
	})
}

func TestIsAsciiLetters(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		assert.True(t, isAsciiLetters("azAZ"))
		assert.True(t, isAsciiLetters(""))
	})
	t.Run("Invalid", func(t *testing.T) {
		for _, s := range []string{"@", "[", "`", "{", "a1", "a_", "ä", "\u212a"} {
			assert.False(t, isAsciiLetters(s), s)
		}
	})
}

func TestLocaleAlias(t *testing.T) {
	t.Run("Alias", func(t *testing.T) {
		assert.Equal(t, "ckb", LocaleAlias("ku"))
		assert.Equal(t, "ckb_IQ", LocaleAlias("ku_IQ"))
		assert.Equal(t, "ckb-IQ", LocaleAlias("ku-IQ"))
		assert.Equal(t, "ckb", LocaleAlias(Locale("KU.UTF-8", "")))
	})
	t.Run("Unchanged", func(t *testing.T) {
		for _, s := range []string{"", "ckb", "ckb_IQ", "en", "de_AT", "pt-BR", "kmr", "kur", "kum", "local"} {
			assert.Equal(t, s, LocaleAlias(s), s)
		}
	})
}
