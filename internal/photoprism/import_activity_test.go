package photoprism

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/pkg/fs"
	"github.com/photoprism/photoprism/pkg/log/status"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// TestImport_RunRecorded checks which pictures an import records.
func TestImport_RunRecorded(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode.")
	}

	cfg := config.NewMinimalTestConfig(t.TempDir())
	convert := NewConvert(cfg)
	imp := NewImport(cfg, NewIndex(cfg, convert, NewFiles(), NewPhotos()), convert)
	storageCheck := config.DisableStorageCheck.Load()
	t.Cleanup(func() { config.DisableStorageCheck.Store(storageCheck) })
	config.DisableStorageCheck.Store(true)

	prev := Config()
	SetConfig(cfg)
	t.Cleanup(func() { SetConfig(prev) })

	img := image.NewRGBA(image.Rect(0, 0, 24, 16))
	_, err := rand.Read(img.Pix)
	require.NoError(t, err)

	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, img, nil))

	// stage returns a folder with the picture.
	stage := func(t *testing.T) string {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "activity.jpg"), buf.Bytes(), fs.ModeFile))

		return dir
	}

	const owner = "uqxetse3cy5eo9z2"

	first := entity.NewUserAlbum("Import Activity A", entity.AlbumManual, "", owner)
	second := entity.NewUserAlbum("Import Activity B", entity.AlbumManual, "", owner)

	for _, album := range []*entity.Album{first, second} {
		require.NoError(t, album.Create())
		t.Cleanup(func() {
			entity.UnscopedDb().Unscoped().Delete(&entity.PhotoAlbum{}, "album_uid = ?", album.AlbumUID)
			entity.UnscopedDb().Unscoped().Delete(album)
		})
	}

	// run imports the picture and adds it to the albums.
	run := func(t *testing.T, albums ...string) {
		opt := ImportOptionsUpload(stage(t), "")
		opt.UID, opt.Albums = owner, albums
		_, runErr := imp.RunRecorded(opt, activity.Entry{Actor: activity.Actor{UserUID: owner, Source: activity.SourceWeb}, Action: activity.ActionUpload, Status: 200})
		require.NoError(t, runErr)
	}

	log := activitytest.Start(t)
	photoUID := ""

	t.Run("NewPicture", func(t *testing.T) {
		run(t, first.AlbumUID)
		e := log.One(activity.ChannelUpload, activity.ActionUpload)
		assert.Equal(t, []any{owner, owner, "succeeded", 200}, []any{e.UserUID, e.OwnerUID, e.Outcome, e.Status})
		assert.Equal(t, []any{1.0, 1.0, float64(buf.Len()), true}, []any{e.Values["count"], e.Values["pictures"], e.Values["size"], e.Values["move"]})
		require.Len(t, e.Targets, 1)

		for uid, fields := range e.Targets {
			photoUID = uid
			albums, _ := fields["Albums"].(map[string]any)
			assert.Equal(t, []any{first.AlbumUID}, albums["new"])
			assert.Equal(t, []any{}, albums["old"])
			assert.Equal(t, map[string]any{first.AlbumUID: first.AlbumTitle}, albums["names"])
		}

		primary, err := entity.PrimaryFile(photoUID)
		require.NoError(t, err)
		assert.Equal(t, primary.FileName, e.Path)
		assert.Equal(t, []any{map[string]any{"name": "/" + primary.FileName, "original": "activity.jpg"}}, e.Values["files"])
	})

	t.Cleanup(func() {
		if photo := entity.FindPhoto(entity.Photo{PhotoUID: photoUID}); photo != nil {
			_, _ = photo.DeletePermanently()
		}
	})

	t.Run("AlreadyInLibrary", func(t *testing.T) {
		run(t)
		assert.Empty(t, log.Events(), "nothing was changed")
		run(t, first.AlbumUID)
		assert.Empty(t, log.Events(), "the picture is already in the album")
	})
	t.Run("AlreadyInLibraryAddedToAlbum", func(t *testing.T) {
		run(t, first.AlbumUID, second.AlbumUID)
		e := log.One(activity.ChannelUpload, activity.ActionUpload)
		assert.Equal(t, []any{0.0, 1.0}, []any{e.Values["count"], e.Values["pictures"]})
		assert.Equal(t, []any{map[string]any{"name": "/" + e.Path}}, e.Values["files"], "the file in the library")
		albums, _ := e.Targets[photoUID]["Albums"].(map[string]any)
		assert.Equal(t, []any{first.AlbumUID}, albums["old"])
		assert.ElementsMatch(t, []any{first.AlbumUID, second.AlbumUID}, albums["new"])
	})
	t.Run("NewAndExisting", func(t *testing.T) {
		third := entity.NewUserAlbum("Import Activity C", entity.AlbumManual, "", owner)
		require.NoError(t, third.Create())
		t.Cleanup(func() {
			entity.UnscopedDb().Unscoped().Delete(&entity.PhotoAlbum{}, "album_uid = ?", third.AlbumUID)
			entity.UnscopedDb().Unscoped().Delete(third)
		})

		// Several workers add files at the same time.
		dir := stage(t)

		for i := range 4 {
			require.NoError(t, os.WriteFile(filepath.Join(dir, fmt.Sprintf("new-%d.jpg", i)), append(bytes.Clone(buf.Bytes()), rnd.Base36(20)...), fs.ModeFile))
		}

		opt := ImportOptionsUpload(dir, "")
		opt.UID, opt.Albums = owner, []string{third.AlbumUID}
		_, runErr := imp.RunRecorded(opt, activity.Entry{Actor: activity.Actor{UserUID: owner}, Action: activity.ActionUpload})
		require.NoError(t, runErr)

		e := log.One(activity.ChannelUpload, activity.ActionUpload)
		assert.Equal(t, []any{4.0, 5.0, ""}, []any{e.Values["count"], e.Values["pictures"], e.Path})

		originals := make(map[any]int)
		files, _ := e.Values["files"].([]any)

		for _, file := range files {
			originals[file.(map[string]any)["original"]]++
		}

		assert.Equal(t, map[any]int{"new-0.jpg": 1, "new-1.jpg": 1, "new-2.jpg": 1, "new-3.jpg": 1, nil: 1}, originals, "the existing picture has its name in the library")

		for uid := range e.Targets {
			if photo := entity.FindPhoto(entity.Photo{PhotoUID: uid}); photo != nil && uid != photoUID {
				_, _ = photo.DeletePermanently()
			}
		}
	})
	t.Run("SourceNotRemoved", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("requires filesystem permission enforcement")
		}

		// A file counts once it is in the library, even if the source cannot be removed.
		dir := t.TempDir()
		data := append(bytes.Clone(buf.Bytes()), rnd.Base36(20)...)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "kept.jpg"), data, fs.ModeFile))
		require.NoError(t, os.Chmod(dir, 0o500))       //nolint:gosec // Test makes a folder read-only.
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // Test restores write access.
		_, _ = imp.RunRecorded(ImportOptionsUpload(dir, ""), activity.Entry{Action: activity.ActionUpload})
		e := log.One(activity.ChannelUpload, activity.ActionUpload)
		assert.Equal(t, []any{1.0, float64(len(data)), 1.0}, []any{e.Values["count"], e.Values["size"], e.Values["pictures"]})

		for uid := range e.Targets {
			if photo := entity.FindPhoto(entity.Photo{PhotoUID: uid}); photo != nil {
				_, _ = photo.DeletePermanently()
			}
		}
	})
	t.Run("Stopped", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("requires filesystem permission enforcement")
		}

		// One of the files cannot be placed, since its folder is read-only.
		dir := t.TempDir()
		blocked := filepath.Join(cfg.OriginalsPath(), "blocked")
		require.NoError(t, fs.MkdirAll(blocked))
		require.NoError(t, os.Chmod(blocked, 0o500))       //nolint:gosec // Test makes a folder read-only.
		t.Cleanup(func() { _ = os.Chmod(blocked, 0o700) }) //nolint:gosec // Test restores write access.
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.jpg"), append(bytes.Clone(buf.Bytes()), rnd.Base36(20)...), fs.ModeFile))
		items := []error{status.ErrCanceled, ErrImportIncomplete}

		for i, expected := range []string{"canceled", "failed"} {
			e := importEntry(activity.Entry{Status: 200}, items[i])
			assert.Equal(t, []any{expected, 0}, []any{e.Outcome, e.Status})
			assert.NotZero(t, e.Severity)
		}

		_, runErr := imp.RunRecorded(ImportOptionsUpload(dir, "blocked"), activity.Entry{Action: activity.ActionUpload, Status: 200})
		assert.ErrorIs(t, runErr, ErrImportIncomplete)
		assert.Empty(t, log.Events(), "nothing was added")
	})
	t.Run("Failed", func(t *testing.T) {
		_, runErr := imp.RunRecorded(ImportOptionsUpload(filepath.Join(t.TempDir(), "missing"), ""), activity.Entry{Action: activity.ActionUpload})
		assert.Error(t, runErr)
		assert.Empty(t, log.Events(), "nothing was added")
	})
}

// TestImportedItems checks that all methods accept nil, which is used while recording is off.
func TestImportedItems(t *testing.T) {
	var off *ImportedItems
	off.addFile("missing.jpg", "missing.jpg", "missing.jpg")
	off.addPhoto("ps6sg6be2lvl0yh7", nil, true)

	items := &ImportedItems{photos: make(map[string]*importedPhoto)}
	fileName := filepath.Join(t.TempDir(), "a.jpg")
	require.NoError(t, os.WriteFile(fileName, []byte("12345"), fs.ModeFile))
	items.addFile(fileName, "2026/a.jpg", "upload/a.jpg")
	items.addFile(filepath.Join(t.TempDir(), "missing.jpg"), "2026/b.jpg", "IMG_1.jpg")
	items.addPhoto("", nil, true)
	items.addPhoto("psb", nil, false)
	items.addPhoto("psc", nil, true)
	items.addPhoto("psa", nil, false)
	items.addPhoto("psa", nil, true)
	assert.Equal(t, []any{2, int64(5), "2026/a.jpg"}, []any{items.files, items.bytes, items.first})
	data := make(map[string]any)
	items.names.AddTo(data)
	assert.Equal(t, `{"files":[{"name":"/2026/a.jpg"},{"name":"/2026/b.jpg","original":"IMG_1.jpg"}]}`, activity.NewEvent(activity.Entry{Data: data}).Data)
	assert.Equal(t, []activity.Target{{UID: "psa"}, {UID: "psc"}}, items.targets(nil), "sorted, and without unchanged pictures")
}
