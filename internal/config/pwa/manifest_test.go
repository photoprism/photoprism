package pwa

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/photoprism/photoprism/pkg/fs"
)

func TestNewManifest(t *testing.T) {
	c := Config{
		Icon:          "test",
		Color:         "#aaaaaa",
		Name:          "TestPrism+",
		Description:   "App's Description",
		DefaultLocale: "pt_BR",
		Mode:          "fullscreen",
		BaseUri:       "/",
		FrontendUri:   "/library",
		StaticUri:     "/static",
		StaticPath:    fs.Abs("./testdata"),
	}

	t.Run("Standard", func(t *testing.T) {
		result := NewManifest(c)
		assert.NotEmpty(t, result)
		assert.Equal(t, c.Name, result.Name)
		assert.Equal(t, c.Name, result.ShortName)
		assert.Equal(t, c.Description, result.Description)
		assert.Equal(t, "pt-BR", result.Lang)
		assert.Equal(t, "ltr", result.Dir)
		assert.Equal(t, c.BaseUri, result.Scope)
		assert.Equal(t, StartUrl(c.BaseUri, c.FrontendUri), result.StartUrl)
		assert.Equal(t, "library/browse", result.Shortcuts[0].Url)
		assert.Len(t, result.Icons, len(IconSizes)+len(MaskableIconSizes))
		assert.Len(t, result.Screenshots, 2)
		assert.Equal(t, "wide", result.Screenshots[0].FormFactor)
		assert.Equal(t, "narrow", result.Screenshots[1].FormFactor)
		assert.Len(t, result.Categories, len(Categories))
		assert.Len(t, result.Permissions, len(Permissions))
	})
	t.Run("LangAlias", func(t *testing.T) {
		for locale, lang := range map[string]string{"ku": "ckb", "ku_IQ": "ckb-IQ", "ckb": "ckb", "ar": "ar"} {
			d := c
			d.DefaultLocale = locale
			result := NewManifest(d)
			assert.Equal(t, lang, result.Lang, locale)
			assert.Equal(t, "rtl", result.Dir, locale)
		}
	})
	t.Run("DefaultLang", func(t *testing.T) {
		d := c
		d.DefaultLocale = ""
		result := NewManifest(d)
		assert.Equal(t, "en", result.Lang)
		assert.Equal(t, "ltr", result.Dir)
	})
	t.Run("StartUrlForPathScope", func(t *testing.T) {
		c.BaseUri = "/instance/pro-1/"
		c.FrontendUri = "/instance/pro-1/library"
		result := NewManifest(c)
		assert.NotEmpty(t, result)
		assert.Equal(t, "./library", result.StartUrl)
		assert.Equal(t, "library/browse", result.Shortcuts[0].Url)
	})
}
