package config

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/fs"
)

func TestConfig_StoredOptions(t *testing.T) {
	c := NewMinimalTestConfig(t.TempDir())
	assert.Empty(t, c.StoredOptions())

	before := c.StoredOptions()
	_, err := c.SaveOptionsPatch(Values{"SiteTitle": "Changed", "ReadOnly": true})
	require.NoError(t, err)
	assert.Equal(t, []string{"ReadOnly", "SiteTitle"}, ChangedKeys(before, c.StoredOptions()))

	require.NoError(t, os.WriteFile(c.OptionsYaml(), []byte("a: ["), fs.ModeConfigFile))
	assert.NotPanics(t, func() { c.StoredOptions() })
}

func TestChangedKeys(t *testing.T) {
	before := Values{"A": 1, "B": "same", "Gone": true, "UI": map[string]any{"Theme": "default", "Zoom": false}}
	after := Values{"A": 2, "B": "same", "New": "", "UI": map[string]any{"Theme": "dark", "Zoom": false}}
	assert.Equal(t, []string{"A", "Gone", "New", "UI.Theme"}, ChangedKeys(before, after))
	assert.Empty(t, ChangedKeys(before, before))
	assert.Empty(t, ChangedKeys(nil, nil))
	assert.Equal(t, []string{"A"}, ChangedKeys(nil, Values{"A": nil}))
}

func TestToValues(t *testing.T) {
	type nested struct{ Theme string }

	type item struct {
		UI     nested `json:"ui"`
		Secret string `json:"-"`
	}

	assert.Equal(t, Values{"ui": map[string]any{"Theme": "dark"}}, ToValues(item{UI: nested{Theme: "dark"}, Secret: "x"}))
	assert.Nil(t, ToValues(make(chan int)))
}
