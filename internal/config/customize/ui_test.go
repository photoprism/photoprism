package customize

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"gopkg.in/yaml.v2"
)

func TestUISettings_MarshalJSON(t *testing.T) {
	t.Run("Alias", func(t *testing.T) {
		for in, want := range map[string]string{"ku": "ckb", "ku_IQ": "ckb_IQ", "ku-IQ": "ckb-IQ"} {
			data, err := json.Marshal(UISettings{Language: in})
			require.NoError(t, err)
			assert.Equal(t, want, gjson.GetBytes(data, "language").String(), in)
		}
	})
	t.Run("Unchanged", func(t *testing.T) {
		for _, in := range []string{"", "en", "de", "ckb", "ckb_IQ", "pt_BR", "kmr"} {
			data, err := json.Marshal(UISettings{Language: in})
			require.NoError(t, err)
			assert.Equal(t, in, gjson.GetBytes(data, "language").String(), in)
		}
	})
	t.Run("Fields", func(t *testing.T) {
		s := UISettings{Scrollbar: true, ReduceMotion: true, Theme: "onyx", Language: "ku", TimeZone: "Asia/Baghdad", StartPage: "browse"}
		data, err := json.Marshal(s)
		require.NoError(t, err)
		assert.JSONEq(t, `{"scrollbar":true,"zoom":false,"openOnHover":false,"reduceMotion":true,"theme":"onyx","language":"ckb","timeZone":"Asia/Baghdad","startPage":"browse"}`, string(data))
		assert.Equal(t, "ku", s.Language)
	})
	t.Run("Settings", func(t *testing.T) {
		s := NewDefaultSettings()
		s.UI.Language = "ku"
		data, err := json.Marshal(s)
		require.NoError(t, err)
		assert.Equal(t, "ckb", gjson.GetBytes(data, "ui.language").String())
		assert.Equal(t, "ku", s.UI.Language)
	})
	t.Run("YAML", func(t *testing.T) {
		data, err := yaml.Marshal(UISettings{Language: "ku"})
		require.NoError(t, err)
		assert.Contains(t, string(data), "Language: ku\n")
	})
}
