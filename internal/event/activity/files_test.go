package activity

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFileList(t *testing.T) {
	t.Run("Empty", func(t *testing.T) {
		data := map[string]any{}
		(&FileList{}).AddTo(data)
		assert.Empty(t, data)
	})
	t.Run("Complete", func(t *testing.T) {
		var l FileList

		l.Add("/2026/a\x00.jpg")
		l.Add(NamedFile{Name: "/2026/b.jpg", Original: "IMG \"1\".jpg"})
		l.Add(NamedFile{Name: "/2026/c.jpg"})
		data := map[string]any{"count": 3}
		l.AddTo(data)
		assert.Zero(t, l.Omitted())
		assert.Equal(t, `{"count":3,"files":["/2026/a[U+0000].jpg",{"name":"/2026/b.jpg","original":"IMG \"1\".jpg"},{"name":"/2026/c.jpg"}]}`, encodeData(data, 4096))
	})
	t.Run("LongName", func(t *testing.T) {
		// A long name is shortened in the middle, and leaves room for others.
		var l FileList

		long := "/2026/" + strings.Repeat("\u00ad", 1000) + "/end.jpg"
		l.Add(NamedFile{Name: "/2026/first.jpg", Original: long})
		l.Add(long)

		for i := range 30 {
			l.Add(fmt.Sprintf("/2026/12/IMG_%d.jpg", i))
		}

		data := make(map[string]any)
		l.AddTo(data)
		s := encodeData(data, 4096)
		assert.Zero(t, l.Omitted())
		assert.Contains(t, s, "/end.jpg")
		assert.Contains(t, s, "/2026/first.jpg")
		assert.Contains(t, s, "IMG_29.jpg")
	})
	t.Run("Omitted", func(t *testing.T) {
		var l FileList

		for i := range 500 {
			l.Add(fmt.Sprintf("/2026/%s-%d.jpg", strings.Repeat("\"", 20), i))
		}

		l.Omit(100)

		var data struct {
			Files        []string `json:"files"`
			FilesOmitted int      `json:"filesOmitted"`
			Omitted      int      `json:"omitted"`
		}

		values := map[string]any{"name": strings.Repeat("a", 160), "count": 600}
		l.AddTo(values)
		require.NoError(t, json.Unmarshal([]byte(encodeData(values, 4096)), &data))
		assert.Greater(t, len(data.Files), 40)
		assert.Equal(t, 600, len(data.Files)+data.FilesOmitted, "every file is named or counted")
		assert.Zero(t, data.Omitted)
	})
}
