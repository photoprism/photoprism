package photoprism

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// writeTestDng writes a copy of the sample DNG with unique bytes appended and returns its hash.
func writeTestDng(t *testing.T, cfg *config.Config, fileName string) string {
	t.Helper()

	require.NoError(t, fs.Copy(filepath.Join(cfg.SamplesPath(), "canon_eos_6d.dng"), fileName, false))
	f, err := os.OpenFile(fileName, os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec // test file in a temporary directory
	require.NoError(t, err)
	_, err = f.WriteString(rnd.Base36(16))
	require.NoError(t, err)
	require.NoError(t, f.Close())

	hash := fs.Hash(fileName)
	t.Cleanup(func() { cleanupImportedHash(t, hash) })

	return hash
}

// TestImport_StartBatchFiles checks that every file the import places in originals gets a row in the same run, that
// files whose names differ only in case stay in the import folder, and that sidecars move with their files.
func TestImport_StartBatchFiles(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	testconfig.CleanupTestRemoveOriginalsSidecar(t)
	testentity.CleanupTestResetPhotoCounts(t)
	testentity.CleanupTestSaveFaces(t, "actress-1", "actor-1", "john-doe", "fa-gr", "joe-biden", "jane-doe")
	testentity.CleanupTestSaveMarkers(t, "ms6sg6b14ahkyd24", "actress-a-2", "actress-a-3", "actor-a-1", "actor-a-2", "actor-a-3", "actor-a-4", "1000003-4", "1000003-5", "1000003-2", "1000003-6", "ma-ba-1", "fa-gr-1", "fa-gr-2", "fa-gr-3", "actress-a-1")
	testentity.CleanupTestSavePlaces(t, "holidaypark", "mexico", "emptyNameLongCity", "emptyNameShortCity", "veryLongLocName", "mediumLongLocName", "Germany", "Mandeni", "California", "zinkwazi", "zz")
	testentity.CleanupTestSaveSubjects(t, "dangling", "jane-doe", "actress-1", "actor-1")

	cfg := config.TestConfig()

	if !cfg.RawEnabled() || !cfg.ExifToolEnabled() {
		t.Skip("RAW support and ExifTool must be enabled")
	}

	// rowsFor returns the number of file rows in originals with the hash of each file.
	rowsFor := func(t *testing.T, hashes ...string) (n int) {
		t.Helper()
		var count int64
		require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("file_hash IN (?) AND file_root = ?", hashes, entity.RootOriginals).Count(&count).Error)
		return int(count)
	}

	// Previews are extracted from the embedded JPEG, which is much faster than developing the RAW files.
	opt := *cfg.Options()
	cfg.Options().DisableDarktable = true
	cfg.Options().DisableRawTherapee = true
	cfg.Options().DisableSips = true
	t.Cleanup(func() { *cfg.Options() = opt })

	convert := NewConvert(cfg)
	imp := NewImport(cfg, NewIndex(cfg, convert, NewFiles(), NewPhotos()), convert)

	t.Run("CaseDuplicates", func(t *testing.T) {
		src := t.TempDir()
		hook := captureLog(t)
		first := writeTestDng(t, cfg, filepath.Join(src, "IMG_0001.DNG"))
		second := writeTestDng(t, cfg, filepath.Join(src, "IMG_0001.dng"))
		require.NoError(t, os.WriteFile(filepath.Join(src, "IMG_0001.xmp"), []byte(testXmp), fs.ModeFile))

		imp.Start(ImportOptionsMove(src, ""))

		assert.Equal(t, 1, rowsFor(t, first))
		assert.Zero(t, rowsFor(t, second))
		assert.FileExists(t, filepath.Join(src, "IMG_0001.dng"))
		assert.NoFileExists(t, filepath.Join(src, "IMG_0001.DNG"))
		assert.NoFileExists(t, filepath.Join(src, "IMG_0001.xmp"))
		assert.Equal(t, 1, countMessages(hook, "import: skipped IMG_0001.dng because another file has the same name in a different case"))
	})
	t.Run("UnpairedSidecar", func(t *testing.T) {
		src := t.TempDir()
		hook := captureLog(t)
		hash := writeTestDng(t, cfg, filepath.Join(src, "case-sidecar.dng"))
		require.NoError(t, os.WriteFile(filepath.Join(src, "Case-Sidecar.xmp"), []byte(testXmp), fs.ModeFile))

		imp.Start(ImportOptionsMove(src, ""))

		assert.Equal(t, 1, rowsFor(t, hash))
		assert.FileExists(t, filepath.Join(src, "Case-Sidecar.xmp"))
		assert.Equal(t, 1, countMessages(hook, "import: skipped Case-Sidecar.xmp, as it does not belong to an imported file"))
	})
	t.Run("CopiedSidecar", func(t *testing.T) {
		src := t.TempDir()
		hook := captureLog(t)
		hash := writeTestDng(t, cfg, filepath.Join(src, "copied.dng"))
		require.NoError(t, os.WriteFile(filepath.Join(src, "copied.xmp"), []byte(testXmp), fs.ModeFile))
		require.NoError(t, os.WriteFile(filepath.Join(src, "._copied.xmp"), []byte(testXmp), fs.ModeFile))

		imp.Start(ImportOptionsCopy(src, ""))

		assert.Equal(t, 1, rowsFor(t, hash))
		assert.Zero(t, countMessages(hook, "as it does not belong to an imported file"))
	})
	t.Run("MainNotConvertible", func(t *testing.T) {
		src := t.TempDir()
		original := writeTestDng(t, cfg, filepath.Join(src, "IMG_5678.dng"))
		// A DNG header without image data, which passes the upload check but cannot be developed.
		header := []byte("II*\x00\x08\x00\x00\x00\x01\x00\x12\xc6\x01\x00\x04\x00\x00\x00\x01\x04\x00\x00\x00\x00\x00\x00")
		require.NoError(t, os.WriteFile(filepath.Join(src, "IMG_E5678.dng"), header, fs.ModeFile))

		hook := captureLog(t)
		imp.Start(ImportOptionsMove(src, ""))

		assert.Equal(t, 1, rowsFor(t, original), "the other placed file is indexed in place of the main file")
		file, err := entity.FirstFileByHash(original)
		require.NoError(t, err)
		assert.Equal(t, "IMG_5678.dng", file.OriginalName)
		assert.Equal(t, 1, countAdded(hook, "main dng file"), "indexed once")
	})
	t.Run("MainAboveLimit", func(t *testing.T) {
		src := t.TempDir()
		hook := captureLog(t)
		rawName := filepath.Join(src, "IMG_9101.dng")
		hash := writeTestDng(t, cfg, rawName)
		f, err := os.OpenFile(rawName, os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec // test file in a temporary directory
		require.NoError(t, err)
		_, err = f.Write(make([]byte, 2<<20))
		require.NoError(t, err)
		require.NoError(t, f.Close())
		t.Cleanup(func() { cleanupImportedHash(t, fs.Hash(rawName)) })
		writeTestJpeg(t, filepath.Join(src, "IMG_9101.jpg"), 9101)
		limit := cfg.Options().OriginalsLimit
		cfg.Options().OriginalsLimit = 1
		t.Cleanup(func() { cfg.Options().OriginalsLimit = limit })

		imp.Start(ImportOptionsMove(src, ""))

		assert.Equal(t, 1, countMessages(hook, "exceeds file size limit"), "the group of a main file that failed is tried once")
		assert.Zero(t, rowsFor(t, hash, fs.Hash(rawName)))
	})
	t.Run("EditedPair", func(t *testing.T) {
		src := t.TempDir()
		hook := captureLog(t)
		original := writeTestDng(t, cfg, filepath.Join(src, "IMG_1234.dng"))
		edited := writeTestDng(t, cfg, filepath.Join(src, "IMG_E1234.dng"))
		require.NoError(t, os.WriteFile(filepath.Join(src, "IMG_E1234.xmp"), []byte(testXmp), fs.ModeFile))

		imp.Start(ImportOptionsMove(src, ""))

		assert.Equal(t, 1, rowsFor(t, original), "the other RAW file of the pair has a row")
		assert.Equal(t, 1, rowsFor(t, edited))
		originalFile, err := entity.FirstFileByHash(original)
		require.NoError(t, err)
		editedFile, err := entity.FirstFileByHash(edited)
		require.NoError(t, err)
		assert.Equal(t, editedFile.PhotoUID, originalFile.PhotoUID, "indexed with the same picture")
		assert.Equal(t, 1, countAdded(hook, "main dng file"), "indexed once")
		assert.NoFileExists(t, filepath.Join(src, "IMG_E1234.xmp"), "the sidecar moves with its file")

		xmpName := xmpFor(FileName(editedFile.FileRoot, editedFile.FileName))
		require.NotEmpty(t, xmpName, "the edited file is developed with its sidecar")
		data, err := os.ReadFile(xmpName) //nolint:gosec // test file
		require.NoError(t, err)
		assert.Equal(t, testXmp, string(data))
	})
}

// countAdded returns how many logged messages report that the import added or updated a file of the given kind.
func countAdded(hook *test.Hook, kind string) (n int) {
	for _, entry := range hook.AllEntries() {
		if strings.HasPrefix(entry.Message, "import: added "+kind) || strings.HasPrefix(entry.Message, "import: updated "+kind) {
			n++
		}
	}

	return n
}
