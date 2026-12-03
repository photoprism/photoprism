package i18n

import (
	"os"
	"testing"

	"github.com/leonelquinteros/gotext"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetLocale(t *testing.T) {
	assert.Equal(t, English, locale)
	SetLocale("D")
	assert.Equal(t, English, locale)
	SetLocale("De")
	assert.Equal(t, German, locale)
	SetLocale("de_AT")
	assert.Equal(t, Locale("de_AT"), locale)
	SetLocale("pt")
	assert.Equal(t, Portuguese, locale)
	SetLocale("pt_br")
	assert.Equal(t, BrazilianPortuguese, locale)
	SetLocale("zh")
	assert.Equal(t, ChineseSimplified, locale)
	SetLocale("zh_TW")
	assert.Equal(t, ChineseTraditional, locale)
	SetLocale("ru")
	assert.Equal(t, Russian, locale)
	SetLocale("fr")
	assert.Equal(t, French, locale)
	SetLocale("nl")
	assert.Equal(t, Dutch, locale)
	SetLocale("es")
	assert.Equal(t, Spanish, locale)
	SetLocale("PL")
	assert.Equal(t, Polish, locale)
	SetLocale("")
	assert.Equal(t, English, locale)
	assert.Equal(t, Default, locale)
}

func TestSetLocale_ThreeLetters(t *testing.T) {
	t.Cleanup(func() { SetLocale("") })

	t.Run("Success", func(t *testing.T) {
		SetLocale("CKB")
		assert.Equal(t, Locale("ckb"), locale)
		SetLocale("ckb-iq")
		assert.Equal(t, Locale("ckb_IQ"), locale)
		SetLocale("kmr.UTF-8")
		assert.Equal(t, Locale("kmr"), locale)
	})
	t.Run("Invalid", func(t *testing.T) {
		for _, s := range []string{"ckbx", "ck1", "ckb_IRQ", "../x", "e n", "en_", "zh-Hant", "eñ", "und", "mul", "e1", "1a", "ptxBR", "a1_BC", "de_1Q"} {
			SetLocale("de")
			SetLocale(s)
			assert.Equal(t, Default, locale, s)
		}
	})
}

// TestSetLocale_Catalogs checks that every catalog directory is selected by its own name.
func TestSetLocale_Catalogs(t *testing.T) {
	t.Cleanup(func() { SetLocale("") })

	dirs, err := os.ReadDir(localeDir)
	require.NoError(t, err)
	require.Greater(t, len(dirs), 40)

	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}

		SetLocale(d.Name())
		assert.Equal(t, Locale(d.Name()), locale, d.Name())
		assert.Equal(t, d.Name(), gotext.GetLanguage(), d.Name())
	}
}
