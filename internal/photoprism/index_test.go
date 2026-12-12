package photoprism

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dustin/go-humanize/english"
	"github.com/leandro-lugaresi/hub"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/internal/testextras/testentity"
	"github.com/photoprism/photoprism/pkg/fs"
)

func TestIndex_Start(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}
	testentity.CleanupTestResetPhotoCounts(t)
	testentity.CleanupTestSaveAlbums(t, "november-2015")
	testentity.CleanupTestSaveSubjects(t, "jane-doe", "dangling")
	testentity.CleanupTestRemoveCountries(t, "fr", "za", "us", "jp")
	testentity.CleanupTestSaveFaces(t, "actress-1", "actor-1", "john-doe", "joe-biden", "jane-doe", "fa-gr")
	testentity.CleanupTestSaveMarkers(t, "1000003-6", "fa-gr-3", "1000003-4", "fa-gr-2", "actress-a-3", "ma-ba-1", "actress-a-1", "actor-a-4", "ms6sg6b14ahkyd24", "1000003-5", "fa-gr-1", "actress-a-2", "actor-a-1", "actor-a-2", "actor-a-3", "1000003-2")
	testentity.CleanupTestRemoveCells(t, "Jardin d'Eden", "Map Position 12", "Zentralasien Turkestan Steppengebiet", "Inkie's Scrambler", "Travelex", "JR山陽本線")
	testentity.CleanupTestRemovePlaces(t, "Saint-Paul, La Réunion, France", "Sundays River Valley, Eastern Cape, South Africa", "Lichterfelde, Berlin, Germany", "Santa Monica, California, USA", "Frankfurt am Main, Hessen, Germany", "高砂市, 兵庫県, Japan")
	testentity.CleanupTestRemoveFolders(t, entity.RootImport, "", "iphone", "raw")
	testentity.CleanupTestRemoveFolders(t, entity.RootOriginals, fmt.Sprintf("%04d", time.Now().Year()), fmt.Sprintf("%04d/%02d", time.Now().Year(), time.Now().Month()), "2020/01", "2019/05", "2015/11", "2011/10", "2013/11", "2013/06", "2015-02", "2012/05", "2019/04", "2013/12", "2019/06", "2019/07", "2018/09", "2015/02", "", "2011", "2012", "2013", "2015", "2018", "2019", "2020")
	testentity.CleanupTestRemoveNewAlbumRecords(t)
	testentity.CleanupTestRemoveNewKeywordRecords(t)
	testentity.CleanupTestRemoveNewLabelRecords(t)
	testentity.CleanupTestRemoveNewPhotoRecords(t)
	testentity.CleanupTestRemoveNewLensRecords(t)
	testentity.CleanupTestRemoveNewDuplicateRecords(t) // Needed on the 2nd pass.
	t.Cleanup(func() {
		cfg := config.TestConfig()
		initErr := cfg.InitializeTestData()
		require.NoError(t, initErr)
	})
	testconfig.CleanupTestRemoveOriginalsSidecar(t)

	cfg := config.TestConfig()
	initErr := cfg.InitializeTestData()
	assert.NoError(t, initErr)

	convert := NewConvert(cfg)
	ind := NewIndex(cfg, convert, NewFiles(), NewPhotos())
	imp := NewImport(cfg, ind, convert)
	opt := ImportOptionsMove(cfg.ImportPath(), "")

	imp.Start(opt)

	indexOpt := IndexOptionsAll(cfg)
	indexOpt.Rescan = false

	found, updated := ind.Start(indexOpt)
	assert.GreaterOrEqual(t, len(found), 0)
	assert.GreaterOrEqual(t, updated, 0)

	t.Logf("index run 1: found %s", english.Plural(updated, "file", "files"))
	t.Logf("index run 1: updated %s", english.Plural(updated, "file", "files"))

	time.Sleep(time.Second)

	found, updated = ind.Start(indexOpt)
	assert.GreaterOrEqual(t, len(found), 0)
	assert.GreaterOrEqual(t, updated, 0)

	t.Logf("index run 2: found %s", english.Plural(updated, "file", "files"))
	t.Logf("index run 2: updated %s", english.Plural(updated, "file", "files"))

	time.Sleep(time.Second)

	found, updated = ind.Start(indexOpt)
	assert.GreaterOrEqual(t, len(found), 0)
	assert.GreaterOrEqual(t, updated, 0)

	t.Logf("index run 3: found %s", english.Plural(updated, "file", "files"))
	t.Logf("index run 3: updated %s", english.Plural(updated, "file", "files"))
}

func TestIndex_File(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	cfg := config.TestConfig()
	initErr := cfg.InitializeTestData()
	assert.NoError(t, initErr)

	convert := NewConvert(cfg)
	ind := NewIndex(cfg, convert, NewFiles(), NewPhotos())

	err := ind.FileName("xxx", IndexOptionsAll(cfg))

	assert.Equal(t, IndexFailed, err.Status)
}

func TestIndex_forgetReplacedPreview(t *testing.T) {
	c := Config()
	ind := NewIndex(c, NewConvert(c), NewFiles(), NewPhotos())

	// newPreview writes a preview below dir and records its time in the file cache.
	newPreview := func(t *testing.T, dir string) *MediaFile {
		fileName := filepath.Join(dir, "zzforgetpreview", "clip.mp4.jpg")
		require.NoError(t, fs.WriteString(fileName, "preview"))
		t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(fileName)) })

		img, err := NewMediaFile(fileName)
		require.NoError(t, err)
		require.False(t, ind.files.Ignore(img.RootRelName(), img.Root(), img.ModTime(), false))
		require.True(t, ind.files.Ignore(img.RootRelName(), img.Root(), img.ModTime(), false))

		return img
	}

	t.Run("Sidecar", func(t *testing.T) {
		img := newPreview(t, c.SidecarPath())
		require.True(t, img.InSidecar())

		ind.forgetReplacedPreview(img)
		assert.False(t, ind.files.Ignore(img.RootRelName(), img.Root(), img.ModTime(), false))
	})
	t.Run("Originals", func(t *testing.T) {
		img := newPreview(t, c.OriginalsPath())
		require.False(t, img.InSidecar())

		// A preview next to the original is not rewritten by a forced conversion, so it stays cached.
		ind.forgetReplacedPreview(img)
		assert.True(t, ind.files.Ignore(img.RootRelName(), img.Root(), img.ModTime(), false))
	})
	t.Run("Nil", func(t *testing.T) {
		assert.NotPanics(t, func() { ind.forgetReplacedPreview(nil) })
	})
}

// TestIndex_StartMissingPath verifies that the notification for a missing folder names it relative to originals.
func TestIndex_StartMissingPath(t *testing.T) {
	cfg := config.TestConfig()
	ind := NewIndex(cfg, NewConvert(cfg), NewFiles(), NewPhotos())

	s := event.Subscribe("notify.error")
	defer event.Unsubscribe(s)

	opt := IndexOptionsAll(cfg)
	opt.Path = "e2e-missing/folder"
	found, updated := ind.Start(opt)
	assert.Empty(t, found)
	assert.Equal(t, 0, updated)

	assertMissingFolderNotice(t, s.Receiver, "index: directory", "e2e-missing/folder", cfg.OriginalsPath())
}

// assertMissingFolderNotice waits for the notification with the prefix and checks the folder name it shows.
func assertMissingFolderNotice(t *testing.T, receiver <-chan hub.Message, prefix, folder, storagePath string) {
	t.Helper()
	timeout := time.After(5 * time.Second)

	for {
		select {
		case msg := <-receiver:
			message, _ := msg.Fields["message"].(string)

			if !strings.HasPrefix(message, prefix) {
				continue
			}

			assert.Contains(t, message, folder)
			assert.NotContains(t, message, storagePath)
			return
		case <-timeout:
			t.Fatal("no notification")
		}
	}
}
