package photoprism

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestIndex_UserMediaFileMerged checks that the indexer logs which photos are merged into which other one.
func TestIndex_UserMediaFileMerged(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	c := config.TestConfig()

	const dirName = "stacks"
	dir := filepath.Join(c.OriginalsPath(), dirName)
	require.NoError(t, fs.MkdirAll(dir))
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	ind := NewIndex(c, NewConvert(c), NewFiles(), NewPhotos())
	opt := NewIndexOptions("/", true, true, true, false, false, c)
	opt.DetectFaces, opt.DetectNsfw, opt.DetectNSFWLabels, opt.GenerateLabels = false, false, false, false

	// run indexes the file and returns the result with the messages on merged photos.
	run := func(t *testing.T, name string) (result IndexResult, merges []string) {
		t.Helper()
		// Other packages use the shared logger, which this package replaces in tests.
		hooks := []*test.Hook{captureLogger(t, event.Log), captureLog(t)}
		m, err := NewMediaFile(filepath.Join(dir, name+".jpg"))
		require.NoError(t, err)
		result = ind.UserMediaFile(m, opt, filepath.Join(dirName, name+".jpg"), "", entity.Admin.GetUID())
		require.NoError(t, result.Err)

		for _, hook := range hooks {
			for _, entry := range hook.AllEntries() {
				if strings.Contains(entry.Message, "merged") && strings.Contains(entry.Message, name) {
					assert.Equal(t, logrus.InfoLevel, entry.Level)
					merges = append(merges, entry.Message)
				}
			}
		}

		return result, merges
	}

	for _, tt := range []struct {
		name    string
		quality int
		status  IndexStatus
	}{
		{"IntoIndexed", -1, IndexUpdated},
		{"IntoOther", 7, IndexStacked},
	} {
		t.Run(tt.name, func(t *testing.T) {
			name := strings.ToLower(tt.name)
			writeStatementsJpeg(t, filepath.Join(dir, name+".jpg"), name)

			result, merges := run(t, name)
			require.Equal(t, IndexAdded, result.Status)
			require.Empty(t, merges, "nothing was merged")
			t.Cleanup(func() { deleteIndexedPhoto(result.PhotoUID) })

			other := &entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoPath: dirName, PhotoName: name, PhotoQuality: tt.quality}
			require.NoError(t, other.Create())
			require.NoError(t, entity.UnscopedDb().Model(other).UpdateColumn("photo_quality", tt.quality).Error)
			t.Cleanup(func() { deleteIndexedPhoto(other.PhotoUID) })

			repeated, merges := run(t, name)
			assert.Equal(t, tt.status, repeated.Status)
			from, into := other.PhotoUID, result.PhotoUID

			if tt.status == IndexStacked {
				from, into = into, from
			}

			photoName := dirName + "/" + name
			assert.Equal(t, []string{"index: merged " + photoName + " (" + from + ") into " + photoName + " (" + into + ")"}, merges)
		})
	}
}
