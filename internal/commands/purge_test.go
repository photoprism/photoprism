package commands

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/entity/migrate"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/internal/photoprism"
	"github.com/photoprism/photoprism/internal/thumb"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// commandTestLibrary is a picture whose original exists and one whose RAW original is missing, with a JPEG
// preview in the sidecar folder, a YAML backup, the ExifTool export of the RAW file, thumbnails, and a cache
// file of no indexed file.
type commandTestLibrary struct {
	kept, missing              *entity.Photo
	raw                        *entity.File
	original, keptThumb        string
	preview, yaml, json, thumb string
	stray                      string
}

// newCommandTestLibrary adds a test library in folder to the index and the storage folders of c.
func newCommandTestLibrary(t *testing.T, c *config.Config, folder string) commandTestLibrary {
	t.Helper()
	keptHash, rawHash, jpegHash, strayHash := commandTestHash(), commandTestHash(), commandTestHash(), commandTestHash()
	kept := &entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoPath: folder + "/kept", PhotoName: "a", PhotoQuality: 3}
	require.NoError(t, kept.Create())
	require.NoError(t, (&entity.File{PhotoID: kept.ID, PhotoUID: kept.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileName: folder + "/kept/a.jpg", FileRoot: entity.RootOriginals, FileHash: keptHash, FileType: "jpg", FilePrimary: true}).Create())
	missing := &entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoPath: folder, PhotoName: "b", PhotoQuality: 3}
	require.NoError(t, missing.Create())
	raw := &entity.File{PhotoID: missing.ID, PhotoUID: missing.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileName: folder + "/b.cr2", FileRoot: entity.RootOriginals, FileHash: rawHash, FileType: "raw"}
	require.NoError(t, raw.Create())
	require.NoError(t, (&entity.File{PhotoID: missing.ID, PhotoUID: missing.PhotoUID, FileUID: rnd.GenerateUID(entity.FileUID), FileName: folder + "/b.cr2.jpg", FileRoot: entity.RootSidecar, FileHash: jpegHash, FileType: "jpg", FilePrimary: true}).Create())
	jsonName, err := photoprism.ExifToolCacheName(rawHash)
	require.NoError(t, err)
	thumbName := func(hash string) string {
		fileName, thumbErr := thumb.CacheName(hash, c.ThumbCachePath(), 720, 720, thumb.ResampleFit)
		require.NoError(t, thumbErr)
		return fileName
	}
	l := commandTestLibrary{
		kept:      kept,
		missing:   missing,
		raw:       raw,
		original:  filepath.Join(c.OriginalsPath(), folder, "kept", "a.jpg"),
		keptThumb: thumbName(keptHash),
		preview:   filepath.Join(c.SidecarPath(), folder, "b.cr2.jpg"),
		yaml:      filepath.Join(c.SidecarPath(), folder, "b.yml"),
		json:      jsonName,
		thumb:     thumbName(jpegHash),
		stray:     thumbName(strayHash),
	}
	for _, fileName := range []string{l.original, l.keptThumb, l.preview, l.yaml, l.json, l.thumb, l.stray} {
		require.NoError(t, os.MkdirAll(filepath.Dir(fileName), fs.ModeDir))
		require.NoError(t, os.WriteFile(fileName, []byte("test"), fs.ModeFile))
	}
	return l
}

// remaining reports which files of the missing original exist, in the order preview, YAML, JSON, thumbnail.
func (l commandTestLibrary) remaining() []bool {
	return []bool{fs.FileExists(l.preview), fs.FileExists(l.yaml), fs.FileExists(l.json), fs.FileExists(l.thumb)}
}

// assertRemoved checks that the picture of the missing original and its file rows are gone, while the other
// picture and its files on disk stay.
func (l commandTestLibrary) assertRemoved(t *testing.T) {
	t.Helper()
	var count int64
	require.NoError(t, entity.UnscopedDb().Model(&entity.Photo{}).Where("photo_uid = ?", l.missing.PhotoUID).Count(&count).Error)
	assert.Zero(t, count)
	require.NoError(t, entity.UnscopedDb().Model(&entity.File{}).Where("photo_uid = ?", l.missing.PhotoUID).Count(&count).Error)
	assert.Zero(t, count)
	var kept entity.Photo
	require.NoError(t, entity.UnscopedDb().Where("photo_uid = ?", l.kept.PhotoUID).First(&kept).Error)
	assert.False(t, kept.DeletedAt.Valid)
	assert.FileExists(t, l.original)
	assert.FileExists(t, l.keptThumb)
}

// commandTestHash returns a random SHA1 checksum.
func commandTestHash() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// clearCommandTestIndex removes the indexed pictures, files and duplicates of the fixtures, so that a
// command run reports only the test library. It runs only in a child process of commandTestProcess.
func clearCommandTestIndex(t *testing.T) {
	t.Helper()
	require.Equal(t, t.Name(), os.Getenv("PHOTOPRISM_TEST_COMMAND_PROCESS"), "must run in a child process")
	db := entity.UnscopedDb()
	require.NoError(t, db.Where("1 = 1").Delete(&entity.Duplicate{}).Error)
	require.NoError(t, db.Where("1 = 1").Delete(&entity.File{}).Error)
	require.NoError(t, db.Where("1 = 1").Delete(&entity.Photo{}).Error)
}

// commandTestIndex returns the picture and file rows, deleted rows included.
func commandTestIndex(t *testing.T) (photos []entity.Photo, files []entity.File) {
	t.Helper()
	require.NoError(t, entity.UnscopedDb().Order("id").Find(&photos).Error)
	require.NoError(t, entity.UnscopedDb().Order("id").Find(&files).Error)
	return photos, files
}

// commandTestTables returns the rows of every table in the index as JSON, except the schema version that each
// command start records.
func commandTestTables(t *testing.T) map[string][]string {
	t.Helper()
	tables := make(map[string][]string, len(entity.Entities))
	for name := range entity.Entities {
		if name == (migrate.Version{}).TableName() {
			continue
		}
		var rows []map[string]any
		require.NoError(t, entity.UnscopedDb().Table(name).Find(&rows).Error, name)
		encoded := make([]string, len(rows))
		for i, row := range rows {
			b, err := json.Marshal(row)
			require.NoError(t, err, name)
			encoded[i] = string(b)
		}
		sort.Strings(encoded)
		tables[name] = encoded
	}
	return tables
}

// commandTestStorage returns the files in the originals, sidecar and cache folders of c.
func commandTestStorage(t *testing.T, c *config.Config) (names []string) {
	t.Helper()
	for _, dir := range []string{c.OriginalsPath(), c.SidecarPath(), c.CachePath()} {
		require.NoError(t, filepath.WalkDir(dir, func(fileName string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				names = append(names, fileName)
			}
			return err
		}))
	}
	sort.Strings(names)
	return names
}

// commandTestSnapshot is the recorded state of the index and the storage folders of c.
type commandTestSnapshot struct {
	c       *config.Config
	photos  []entity.Photo
	files   []entity.File
	storage []string
	tables  map[string][]string
}

// newCommandTestSnapshot records the current state of the index and the storage folders of c.
func newCommandTestSnapshot(t *testing.T, c *config.Config) *commandTestSnapshot {
	t.Helper()
	photos, files := commandTestIndex(t)
	return &commandTestSnapshot{c: c, photos: photos, files: files, storage: commandTestStorage(t, c), tables: commandTestTables(t)}
}

// assertUnchanged checks that the picture and file rows and the stored files are as recorded.
func (s *commandTestSnapshot) assertUnchanged(t *testing.T) {
	t.Helper()
	photos, files := commandTestIndex(t)
	assert.Equal(t, s.photos, photos)
	assert.Equal(t, s.files, files)
	assert.Equal(t, s.storage, commandTestStorage(t, s.c))
}

// assertUntouched checks that every table and the stored files are as recorded.
func (s *commandTestSnapshot) assertUntouched(t *testing.T) {
	t.Helper()
	for name, rows := range commandTestTables(t) {
		assert.Equal(t, s.tables[name], rows, name)
	}
	assert.Equal(t, s.storage, commandTestStorage(t, s.c))
}

// commandTestLog is a log output that the command and the workers may write to at the same time.
type commandTestLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write appends p to the log.
func (l *commandTestLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

// Take returns the log and clears it.
func (l *commandTestLog) Take() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.buf.String()
	l.buf.Reset()
	return s
}

// captureCommandTestLog writes the logs of the commands and the workers to the returned log until the test ends.
func captureCommandTestLog(t *testing.T) *commandTestLog {
	t.Helper()
	l := &commandTestLog{}
	for _, logger := range []event.Logger{log, event.Log} {
		prev, ok := logger.(*logrus.Logger)
		require.True(t, ok)
		out := prev.Out
		logger.SetOutput(l)
		t.Cleanup(func() { logger.SetOutput(out) })
	}
	return l
}

// TestPurgeCommand checks dry and real runs of the purge command on a library with a missing original.
func TestPurgeCommand(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode, as it runs the command in a child process.")
	}
	if commandTestProcess(t) {
		return
	}
	c := resetConfigAndDB(t)
	clearCommandTestIndex(t)
	t.Cleanup(func() {
		entity.UnknownPlace.PhotoCount = -1
	})
	l := newCommandTestLibrary(t, c, "purge-"+rnd.Base36(8))
	logs := captureCommandTestLog(t)
	before := newCommandTestSnapshot(t, c)
	t.Run("InvalidSubfolder", func(t *testing.T) {
		_, err := RunWithTestContext(PurgeCommand, []string{"purge", "--dry-run", ".."})
		assertExitCode(t, err, 2)
		assert.Contains(t, err.Error(), "invalid subfolder path")
		assert.NotContains(t, logs.Take(), "removing missing files in")
		before.assertUnchanged(t)
	})
	t.Run("DryRun", func(t *testing.T) {
		for _, args := range [][]string{{"purge", "--dry-run"}, {"purge", "--dry-run", "--hard"}} {
			_, err := RunWithTestContext(PurgeCommand, args)
			require.NoError(t, err, args)
			out := logs.Take()
			assert.Contains(t, out, "file "+l.raw.FileName+" would be flagged as missing", args)
			assert.Contains(t, out, "purge: "+l.missing.String()+" would be removed", args)
			assert.NotContains(t, out, l.kept.String()+" would be removed", args)
			assert.Contains(t, out, "dry run, skipped updating the index", args)
			assert.Contains(t, out, "purge completed", args)
			assert.NotContains(t, out, "purged ", args)
			before.assertUntouched(t)
		}
	})
	t.Run("Subfolder", func(t *testing.T) {
		// Only the files in the given folder are checked.
		_, err := RunWithTestContext(PurgeCommand, []string{"purge", "--dry-run", l.missing.PhotoPath})
		require.NoError(t, err)
		out := logs.Take()
		assert.Contains(t, out, "removing missing files in originals/"+l.missing.PhotoPath)
		assert.Contains(t, out, "file "+l.raw.FileName+" would be flagged as missing")
		before.assertUntouched(t)
		_, err = RunWithTestContext(PurgeCommand, []string{"purge", l.kept.PhotoPath})
		require.NoError(t, err)
		out = logs.Take()
		assert.Contains(t, out, "removing missing files in originals/"+l.kept.PhotoPath)
		assert.NotContains(t, out, "flagged")
		assert.Contains(t, out, "purge completed")
		before.assertUnchanged(t)
	})
	t.Run("Purge", func(t *testing.T) {
		_, err := RunWithTestContext(PurgeCommand, []string{"purge"})
		require.NoError(t, err)
		out := logs.Take()
		assert.Contains(t, out, "flagged file "+l.raw.FileName+" as missing")
		assert.Contains(t, out, "purged 1 file and 1 photo")
		var raw entity.File
		require.NoError(t, entity.UnscopedDb().Where("file_uid = ?", l.raw.FileUID).First(&raw).Error)
		assert.True(t, raw.FileMissing)
		var missing, kept entity.Photo
		require.NoError(t, entity.UnscopedDb().Where("photo_uid = ?", l.missing.PhotoUID).First(&missing).Error)
		assert.True(t, missing.DeletedAt.Valid)
		assert.Equal(t, -1, missing.PhotoQuality)
		require.NoError(t, entity.UnscopedDb().Where("photo_uid = ?", l.kept.PhotoUID).First(&kept).Error)
		assert.False(t, kept.DeletedAt.Valid)
		assert.Equal(t, 3, kept.PhotoQuality)
		// Without --hard, no file is removed.
		assert.Equal(t, before.storage, commandTestStorage(t, c))
	})
	t.Run("Again", func(t *testing.T) {
		// Pictures a purge removed (quality -1) are left to the cleanup, also with --hard.
		before = newCommandTestSnapshot(t, c)
		_, err := RunWithTestContext(PurgeCommand, []string{"purge", "--hard"})
		require.NoError(t, err)
		out := logs.Take()
		assert.Contains(t, out, "purge completed")
		assert.NotContains(t, out, "permanently removed")
		before.assertUnchanged(t)
	})
}

// TestPurgeCommandHard checks that a purge with --hard removes the picture of a missing original and its files.
func TestPurgeCommandHard(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode, as it runs the command in a child process.")
	}
	if commandTestProcess(t) {
		return
	}
	c := resetConfigAndDB(t)
	clearCommandTestIndex(t)
	l := newCommandTestLibrary(t, c, "purge-"+rnd.Base36(8))
	logs := captureCommandTestLog(t)
	_, err := RunWithTestContext(PurgeCommand, []string{"purge", "--hard"})
	require.NoError(t, err)
	out := logs.Take()
	assert.Contains(t, out, "permanently removed")
	assert.Contains(t, out, "purged 1 file and 1 photo")
	l.assertRemoved(t)
	// The preview, the YAML backup and the ExifTool export go; thumbnails stay for the cache cleanup.
	assert.Equal(t, []bool{false, false, false, true}, l.remaining())
	assert.FileExists(t, l.stray)
}
