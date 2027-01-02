package photoprism

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
	"github.com/photoprism/photoprism/pkg/rnd"
)

// newNamedPhoto creates a picture with an original and, if primary is set, a primary file in the root folder.
func newNamedPhoto(t *testing.T, primary string) (photo *entity.Photo, files []entity.File) {
	t.Helper()

	name := "names/" + rnd.Base36(10)
	photo = &entity.Photo{PhotoUID: rnd.GenerateUID(entity.PhotoUID), PhotoPath: "names", PhotoName: name, PhotoQuality: 3}
	require.NoError(t, photo.Create())
	t.Cleanup(func() { _, _ = photo.DeletePermanently() })

	files = []entity.File{{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileName: name + ".cr2", FileRoot: entity.RootOriginals, FileHash: rnd.Base36(20)}}

	if primary != "" {
		files = append(files, entity.File{PhotoID: photo.ID, PhotoUID: photo.PhotoUID, FileName: name + ".cr2.jpg", FileRoot: primary, FileHash: rnd.Base36(20), FilePrimary: true})
	}

	for i := range files {
		require.NoError(t, files[i].Create())
	}

	return photo, files
}

func TestAddFileNames(t *testing.T) {
	photo, files := newNamedPhoto(t, entity.RootOriginals)
	raw, rawFiles := newNamedPhoto(t, entity.RootSidecar)
	single, singleFiles := newNamedPhoto(t, "")

	// entry returns an entry about the targets with names.
	entry := func(channel activity.Channel, uids ...string) activity.Entry {
		e := activity.Entry{Channel: channel}

		for _, uid := range uids {
			e.Targets = append(e.Targets, activity.Target{UID: uid})
		}

		return AddFileNames(e)
	}

	// data returns the data of an entry as it is stored.
	data := func(e activity.Entry) string { return activity.NewEvent(e).Data }

	assert.Empty(t, entry(activity.ChannelUpdate, photo.PhotoUID).Path, "recording is off")
	activitytest.Start(t)

	t.Run("Picture", func(t *testing.T) {
		e := entry(activity.ChannelUpdate, photo.PhotoUID, photo.PhotoUID)
		assert.Equal(t, []string{files[1].FileName, ""}, []string{e.Path, data(e)})
		e = entry(activity.ChannelUpdate, raw.PhotoUID)
		assert.Equal(t, []string{rawFiles[0].FileName, ""}, []string{e.Path, data(e)}, "the original instead of the preview")
		assert.Equal(t, singleFiles[0].FileName, entry(activity.ChannelUpdate, single.PhotoUID).Path, "without a primary file")
	})
	t.Run("Several", func(t *testing.T) {
		e := entry(activity.ChannelDelete, photo.PhotoUID, "as6sg6bipotaajfa", raw.PhotoUID, single.PhotoUID)
		assert.Empty(t, e.Path)
		assert.JSONEq(t, fmt.Sprintf(`{"files":["/%s","/%s","/%s"]}`, files[1].FileName, rawFiles[0].FileName, singleFiles[0].FileName), data(e))
	})
	t.Run("Album", func(t *testing.T) {
		e := entry(activity.ChannelAlbum, "as6sg6bipotaajfa", photo.PhotoUID)
		assert.Empty(t, e.Path, "the entry is about the album")
		assert.JSONEq(t, fmt.Sprintf(`{"files":["/%s"]}`, files[1].FileName), data(e))
	})
	t.Run("Files", func(t *testing.T) {
		// The changed file is named rather than the one that stands for the picture, also if it is a preview.
		assert.Equal(t, files[0].FileName, entry(activity.ChannelUpdate, files[0].FileUID, photo.PhotoUID).Path)
		assert.JSONEq(t, fmt.Sprintf(`{"files":["/%s","/%s"]}`, files[0].FileName, rawFiles[0].FileName),
			data(entry(activity.ChannelUpdate, files[0].FileUID, photo.PhotoUID, raw.PhotoUID)))
	})
	t.Run("Preview", func(t *testing.T) {
		e := entry(activity.ChannelUpdate, rawFiles[1].FileUID, raw.PhotoUID)
		assert.Equal(t, []string{rawFiles[1].FileName, `{"root":"sidecar"}`}, []string{e.Path, data(e)})
	})
	t.Run("None", func(t *testing.T) {
		e := entry(activity.ChannelUpdate, rnd.GenerateUID(entity.PhotoUID), "camera/1")
		assert.Equal(t, []string{"", ""}, []string{e.Path, data(e)})

		// An entry about two pictures does not look like one about a single file.
		e = entry(activity.ChannelUpdate, rnd.GenerateUID(entity.PhotoUID), single.PhotoUID)
		assert.Equal(t, []string{"", fmt.Sprintf(`{"files":["/%s"]}`, singleFiles[0].FileName)}, []string{e.Path, data(e)})
	})
	t.Run("Unreadable", func(t *testing.T) {
		const name = "test:fail-files"
		require.NoError(t, entity.Db().Callback().Query().Before("gorm:query").Register(name, func(db *gorm.DB) {
			if db.Statement.Table == "files" {
				_ = db.AddError(errors.New("failed"))
			}
		}))
		require.NoError(t, entity.Db().Callback().Row().Before("gorm:row").Register(name, func(db *gorm.DB) {
			if db.Statement.Table == "files" {
				_ = db.AddError(errors.New("failed"))
			}
		}))
		t.Cleanup(func() {
			_, _ = entity.Db().Callback().Query().Get(name), entity.Db().Callback().Query().Remove(name)
			_ = entity.Db().Callback().Row().Remove(name)
		})
		e := entry(activity.ChannelUpdate, photo.PhotoUID, raw.PhotoUID)
		assert.Equal(t, []string{"", `{"filesOmitted":2}`}, []string{e.Path, data(e)})
		assert.Len(t, e.Targets, 2)
		assert.Equal(t, `{"filesOmitted":1}`, data(entry(activity.ChannelUpdate, files[0].FileUID, photo.PhotoUID)), "a file and its picture")
	})
	t.Run("OriginalsUnreadable", func(t *testing.T) {
		const name = "test:fail-originals"
		statements := 0
		require.NoError(t, entity.Db().Callback().Row().Before("gorm:row").Register(name, func(db *gorm.DB) {
			if statements++; statements%2 == 0 {
				_ = db.AddError(errors.New("failed"))
			}
		}))
		t.Cleanup(func() { _ = entity.Db().Callback().Row().Remove(name) })

		// The previews are named instead.
		e := entry(activity.ChannelUpdate, photo.PhotoUID, raw.PhotoUID)
		assert.JSONEq(t, fmt.Sprintf(`{"files":["/%s","sidecar/%s"]}`, files[1].FileName, rawFiles[1].FileName), data(e))
		assert.Equal(t, rawFiles[1].FileUID, photoFileUID(raw.PhotoUID))
		assert.Equal(t, 4, statements)
	})
}

func TestPhotoFileUID(t *testing.T) {
	_, files := newNamedPhoto(t, entity.RootSidecar)
	assert.Equal(t, files[0].FileUID, photoFileUID(files[0].PhotoUID), "the original")
	assert.Empty(t, photoFileUID(rnd.GenerateUID(entity.PhotoUID)))
}

// TestAddFileNames_Many checks that the number of statements does not grow with the pictures, and names that do not fit
// are counted.
func TestAddFileNames_Many(t *testing.T) {
	activitytest.Start(t)

	for _, tc := range []struct {
		root       string
		statements int
	}{
		{entity.RootOriginals, 1},
		{entity.RootSidecar, 2}, // Another one finds the originals.
	} {
		uids := make([]string, 200)

		for i := range uids {
			photo, _ := newNamedPhoto(t, tc.root)
			uids[i] = photo.PhotoUID
		}

		for _, count := range []int{1, 2, 200} {
			e := activity.Entry{Channel: activity.ChannelDelete}

			for _, uid := range uids[:count] {
				e.Targets = append(e.Targets, activity.Target{UID: uid})
			}

			statements := countedIndexStatements(t, Config(), func() { e = AddFileNames(e) })
			assert.Len(t, statements, tc.statements, strings.Join(statements, "\n"))

			if count == 1 {
				assert.NotEmpty(t, e.Path)
				continue
			}

			omitted, _ := e.Data["filesOmitted"].(int)
			assert.Equal(t, count == 200, omitted > 0)
			assert.Len(t, e.Data["files"], count-omitted)
			assert.NotContains(t, fmt.Sprint(e.Data["files"]), "sidecar/")
		}
	}
}
