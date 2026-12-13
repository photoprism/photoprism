package i18n

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/leonelquinteros/gotext"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/fs"
)

func TestSetLocale(t *testing.T) {
	assert.Equal(t, English, locale)
	SetLocale("D")
	assert.Equal(t, English, locale)
	SetLocale("De")
	assert.Equal(t, German, locale)
	SetLocale("de_AT")
	assert.Equal(t, German, locale)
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

// testCatalog is a minimal catalog file without translations.
const testCatalog = "msgid \"\"\nmsgstr \"\"\n\"Content-Type: text/plain; charset=UTF-8\\n\"\n"

// useLocaleDir points the catalog loader at a temporary directory with the specified catalogs.
func useLocaleDir(t *testing.T, names ...string) {
	dir := t.TempDir()

	for _, name := range names {
		require.NoError(t, os.Mkdir(filepath.Join(dir, name), fs.ModeDir))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name, "default.po"), []byte(testCatalog), fs.ModeFile))
	}

	prev := localeDir
	localeDir = dir

	t.Cleanup(func() {
		localeDir = prev
		SetLocale("")
	})
}

func TestSetLocale_ThreeLetters(t *testing.T) {
	useLocaleDir(t, "ckb", "en", "fi", "pt", "pt_BR", "de")

	t.Run("Success", func(t *testing.T) {
		SetLocale("CKB")
		assert.Equal(t, Locale("ckb"), locale)
		assert.Equal(t, "ckb", gotext.GetLanguage())
		SetLocale("ckb-iq")
		assert.Equal(t, Locale("ckb"), locale)
		assert.Equal(t, "ckb", gotext.GetLanguage())
		SetLocale("ckb_IQ.UTF-8")
		assert.Equal(t, Locale("ckb"), locale)
	})
	t.Run("TwoLetters", func(t *testing.T) {
		SetLocale("pt_BR")
		assert.Equal(t, BrazilianPortuguese, locale)
		SetLocale("pt_PT")
		assert.Equal(t, Portuguese, locale)
		SetLocale("de_AT")
		assert.Equal(t, German, locale)
		SetLocale("fi")
		assert.Equal(t, Locale("fi"), locale)
	})
	t.Run("NoCatalog", func(t *testing.T) {
		for _, s := range []string{"fil", "fil_PH", "kmr", "xx", "zz_ZZ", "ck"} {
			SetLocale("de")
			SetLocale(s)
			assert.Equal(t, Default, locale, s)
			assert.Equal(t, "en", gotext.GetLanguage(), s)
		}
	})
	t.Run("Invalid", func(t *testing.T) {
		for _, s := range []string{"ckbx", "ck1", "ckb_IRQ", "../x", "e n", "en_", "zh-Hant", "eñ", "und", "mul", "e1", "1a", "ptxBR", "a1_BC", "de_1Q"} {
			SetLocale("de")
			SetLocale(s)
			assert.Equal(t, Default, locale, s)
		}
	})
}

func TestSetLocale_Messages(t *testing.T) {
	t.Cleanup(func() { SetLocale("") })

	t.Run("Catalogs", func(t *testing.T) {
		SetLocale("fi")
		assert.Equal(t, "Jokin meni pieleen, yritä uudelleen", Msg(ErrUnexpected))
		SetLocale("fil")
		assert.Equal(t, "Something went wrong, try again", Msg(ErrUnexpected))
		SetLocale("fil_PH")
		assert.Equal(t, "Something went wrong, try again", Msg(ErrUnexpected))
	})
	t.Run("Alias", func(t *testing.T) {
		for _, s := range []string{"ku", "KU", "ku_IQ", "ku-iq", "ckb", "ckb_IQ"} {
			SetLocale(s)
			assert.Equal(t, Locale("ckb"), locale, s)
			assert.Equal(t, "گۆڕانکاریەکان پاشەکەوت نەکراوە", Msg(ErrSaveFailed), s)
		}
		SetLocale("de")
		assert.Equal(t, German, locale)
	})
	t.Run("ThreeLetters", func(t *testing.T) {
		useLocaleDir(t, "ckb")
		po := "msgid \"\"\nmsgstr \"\"\n\"Content-Type: text/plain; charset=UTF-8\\n\"\n\nmsgid \"Something went wrong, try again\"\nmsgstr \"ckb translation\"\n"
		require.NoError(t, os.WriteFile(filepath.Join(localeDir, "ckb", "default.po"), []byte(po), fs.ModeFile))
		SetLocale("ckb_IQ")
		assert.Equal(t, "ckb translation", Msg(ErrUnexpected))
	})
}

func TestCatalogLocale(t *testing.T) {
	useLocaleDir(t, "ckb", "pt", "pt_BR")
	require.NoError(t, os.WriteFile(filepath.Join(localeDir, "de"), []byte("not a directory"), fs.ModeFile))
	require.NoError(t, os.Mkdir(filepath.Join(localeDir, "fr"), fs.ModeDir))
	require.NoError(t, os.WriteFile(filepath.Join(localeDir, "fr", "default.po~"), []byte(testCatalog), fs.ModeFile))

	t.Run("Success", func(t *testing.T) {
		assert.Equal(t, Locale("pt_BR"), catalogLocale("pt_BR"))
		assert.Equal(t, Locale("pt"), catalogLocale("pt_PT"))
		assert.Equal(t, Locale("ckb"), catalogLocale("ckb_IQ"))
		assert.Equal(t, Locale("ckb"), catalogLocale("ckb"))
	})
	t.Run("Default", func(t *testing.T) {
		assert.Equal(t, Default, catalogLocale(""))
		assert.Equal(t, Default, catalogLocale("fil"))
		assert.Equal(t, Default, catalogLocale("de"))
		assert.Equal(t, Default, catalogLocale("de_AT"))
	})
	t.Run("NoCatalog", func(t *testing.T) {
		assert.Equal(t, Default, catalogLocale("fr"))
		assert.Equal(t, Default, catalogLocale("fr_CA"))
	})
}

func TestHasCatalog(t *testing.T) {
	// newDir returns a new directory that holds the specified files.
	newDir := func(t *testing.T, files ...string) string {
		dir := t.TempDir()

		for _, name := range files {
			require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), fs.ModeDir))
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(testCatalog), fs.ModeFile))
		}

		return dir
	}

	t.Run("Po", func(t *testing.T) {
		assert.True(t, hasCatalog(newDir(t, "default.po")))
	})
	t.Run("Mo", func(t *testing.T) {
		assert.True(t, hasCatalog(newDir(t, "default.mo")))
	})
	t.Run("LcMessages", func(t *testing.T) {
		assert.True(t, hasCatalog(newDir(t, filepath.Join("LC_MESSAGES", "default.po"))))
	})
	t.Run("Empty", func(t *testing.T) {
		assert.False(t, hasCatalog(newDir(t)))
	})
	t.Run("BackupOnly", func(t *testing.T) {
		assert.False(t, hasCatalog(newDir(t, "default.po~", "default.po.bak")))
	})
	t.Run("OtherDomain", func(t *testing.T) {
		assert.False(t, hasCatalog(newDir(t, "extras.po")))
	})
	t.Run("DirectoryNamedPo", func(t *testing.T) {
		dir := newDir(t)
		require.NoError(t, os.Mkdir(filepath.Join(dir, "default.po"), fs.ModeDir))
		assert.False(t, hasCatalog(dir))
	})
	t.Run("Missing", func(t *testing.T) {
		assert.False(t, hasCatalog(filepath.Join(t.TempDir(), "missing")))
	})
}

// TestSetLocale_Catalogs checks that every catalog is selected by its own name.
// Directories without a default.po, e.g. one left with only an editor backup, are not catalogs.
func TestSetLocale_Catalogs(t *testing.T) {
	t.Cleanup(func() { SetLocale("") })

	dirs, err := os.ReadDir(localeDir)
	require.NoError(t, err)

	catalogs := 0

	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}

		if info, statErr := os.Stat(filepath.Join(localeDir, d.Name(), "default.po")); statErr != nil || !info.Mode().IsRegular() {
			continue
		}

		catalogs++

		SetLocale(d.Name())
		assert.Equal(t, Locale(d.Name()), locale, d.Name())
		assert.Equal(t, d.Name(), gotext.GetLanguage(), d.Name())
	}

	require.Greater(t, catalogs, 40)
}
