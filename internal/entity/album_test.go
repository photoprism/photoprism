package entity

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/event"

	"github.com/photoprism/photoprism/internal/entity/sortby"
	"github.com/photoprism/photoprism/internal/form"
	"github.com/photoprism/photoprism/pkg/clean"
	"github.com/photoprism/photoprism/pkg/rnd"
	"github.com/photoprism/photoprism/pkg/txt"
)

// TestUpdateAlbum exercises the related album behavior.
func TestUpdateAlbum(t *testing.T) {
	t.Run("InvalidUID", func(t *testing.T) {
		err := UpdateAlbum("xxx", Values{"album_title": "New Title", "album_slug": "new-slug"})

		assert.Error(t, err)
	})
}

// TestAddPhotoToAlbums exercises the related album behavior.
func TestAddPhotoToAlbums(t *testing.T) {
	t.Run("SuccessOneAlbum", func(t *testing.T) {
		err := AddPhotoToAlbums("ps6sg6bexxvl0yh0", []string{"as6sg6bitoga0004"})

		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			FlushAlbumCache()
			require.NoError(t, UnscopedDb().Where("album_uid = ? AND photo_uid = ?", "as6sg6bitoga0004", "ps6sg6bexxvl0yh0").Delete(&PhotoAlbum{}).Error)
		})

		a := Album{AlbumUID: "as6sg6bitoga0004"}

		if found := a.Find(); found == nil {
			t.Fatal("should find album")
		}

		var entries PhotoAlbums

		if err = Db().Where("album_uid = ? AND photo_uid = ?", "as6sg6bitoga0004", "ps6sg6bexxvl0yh0").Find(&entries).Error; err != nil {
			t.Fatal(err)
		}

		if len(entries) < 1 {
			t.Error("at least one album entry expected")
		}

		var album Album
		if err = Db().Where("album_uid = ?", "as6sg6bitoga0004").Find(
			&album,
		).Error; err != nil {
			t.Fatal(err)
		}

		photo_updatedAt := strings.Split(entries[0].UpdatedAt.String(), ".")[0]
		album_updatedAt := strings.Split(album.UpdatedAt.String(), ".")[0]

		assert.Truef(
			t, photo_updatedAt <= album_updatedAt,
			"Expected the UpdatedAt field of an album to be updated when"+
				" new photos are added",
		)
	},
	)

	t.Run("EmptyPhoto", func(t *testing.T) {
		err := AddPhotoToAlbums("", []string{"as6sg6bitoga0004"})

		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("InvalidPhotoUid", func(t *testing.T) {
		assert.Error(t, AddPhotoToAlbums("xxx", []string{"as6sg6bitoga0004"}))
	})
	t.Run("SuccessTwoAlbums", func(t *testing.T) {
		err := AddPhotoToAlbums("ps6sg6bexxvl0yh0", []string{"as6sg6bitoga0004", ""})

		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			FlushAlbumCache()
			require.NoError(t, UnscopedDb().Where("album_uid = ? AND photo_uid = ?", "as6sg6bitoga0004", "ps6sg6bexxvl0yh0").Delete(&PhotoAlbum{}).Error)
		})

		a := Album{AlbumUID: "as6sg6bitoga0004"}

		if found := a.Find(); found == nil {
			t.Fatal("should find album")
		}

		var entries PhotoAlbums

		if err = Db().Where("album_uid = ? AND photo_uid = ?", "as6sg6bitoga0004", "ps6sg6bexxvl0yh0").Find(&entries).Error; err != nil {
			t.Fatal(err)
		}

		if len(entries) < 1 {
			t.Error("at least one album entry expected")
		}

		var album Album
		if err = Db().Where("album_uid = ?", "as6sg6bitoga0004").Find(
			&album,
		).Error; err != nil {
			t.Fatal(err)
		}

		photo_updatedAt := strings.Split(entries[0].UpdatedAt.String(), ".")[0]
		album_updatedAt := strings.Split(album.UpdatedAt.String(), ".")[0]

		assert.Truef(
			t, photo_updatedAt <= album_updatedAt,
			"Expected the UpdatedAt field of an album to be updated when"+
				" new photos are added",
		)
	})
}

// TestAddPhotoToUserAlbums exercises the related album behavior.
func TestAddPhotoToUserAlbums(t *testing.T) {
	t.Run("AddToExistingAlbum", func(t *testing.T) {
		err := AddPhotoToUserAlbums("ps6sg6bexxvl0yh0", []string{"as6sg6bitoga0004"}, sortby.Oldest, "uqxetse3cy5eo9z2")

		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			FlushAlbumCache()
			require.NoError(t, UnscopedDb().Where("album_uid = ? AND photo_uid = ?", "as6sg6bitoga0004", "ps6sg6bexxvl0yh0").Delete(&PhotoAlbum{}).Error)
		})

		a := Album{AlbumUID: "as6sg6bitoga0004"}

		if found := a.Find(); found == nil {
			t.Fatal("should find album")
		}

		var entries PhotoAlbums

		if err = Db().Where("album_uid = ? AND photo_uid = ?", "as6sg6bitoga0004", "ps6sg6bexxvl0yh0").Find(&entries).Error; err != nil {
			t.Fatal(err)
		}

		if len(entries) < 1 {
			t.Error("at least one album entry expected")
		}

		var album Album
		if err = Db().Where("album_uid = ?", "as6sg6bitoga0004").Find(
			&album,
		).Error; err != nil {
			t.Fatal(err)
		}

		photo_updatedAt := strings.Split(entries[0].UpdatedAt.String(), ".")[0]
		album_updatedAt := strings.Split(album.UpdatedAt.String(), ".")[0]

		assert.Truef(
			t, photo_updatedAt <= album_updatedAt,
			"Expected the UpdatedAt field of an album to be updated when"+
				" new photos are added",
		)
	})
	t.Run("CreateNewAlbum", func(t *testing.T) {
		assert.Nil(t, FindAlbumByAttr([]string{"yyy"}, []string{}, AlbumManual))

		assert.NoError(t, AddPhotoToUserAlbums("ps6sg6bexxvl0yh0", []string{"yyy"}, sortby.Oldest, "uqxetse3cy5eo9z2"))

		t.Cleanup(func() {
			FlushAlbumCache()
			require.NoError(t, UnscopedDb().Model(PhotoFixtures.Pointer("Photo19")).UpdateColumn("updated_at", PhotoFixtures.Get("Photo19").UpdatedAt).Error)
			album := FindAlbumByAttr([]string{"yyy"}, []string{}, AlbumManual)
			require.NotNil(t, album)
			require.NoError(t, UnscopedDb().Where("album_uid = ? AND photo_uid = ?", album.AlbumUID, "ps6sg6bexxvl0yh0").Delete(&PhotoAlbum{}).Error)
			require.NoError(t, album.DeletePermanently())
		})

		assert.NotNil(t, FindAlbumByAttr([]string{"yyy"}, []string{}, AlbumManual))
	})
}

func TestAlbumSearch(t *testing.T) {
	t.Run("DefaultsManual", func(t *testing.T) {
		result := AlbumSearch("as6sg6bxpogaaba8", "Holiday 2030", "")
		assert.Equal(t, AlbumManual, result.AlbumType)
		assert.Equal(t, "as6sg6bxpogaaba8", result.AlbumUID)
		assert.NotEmpty(t, result.AlbumSlug)
	})
	t.Run("CustomType", func(t *testing.T) {
		result := AlbumSearch("as6sg6bipogaaba1", "April 1990", AlbumFolder)
		assert.Equal(t, AlbumFolder, result.AlbumType)
		assert.Equal(t, "april-1990", result.AlbumSlug)
	})
	t.Run("IntegrationWithFind", func(t *testing.T) {
		search := AlbumSearch("as6sg6bxpogaaba8", "Holiday 2030", AlbumManual)
		found := FindAlbum(search)
		if found == nil {
			t.Fatal("expected find to return album")
		}
		assert.Equal(t, "as6sg6bxpogaaba8", found.AlbumUID)
	})
}

// TestAddPhotoToUserAlbumsConcurrentCreate exercises the related album behavior.
func TestAddPhotoToUserAlbumsConcurrentCreate(t *testing.T) {
	_ = UnscopedDb().Where("album_title = ?", "ConcurrencyTestAlbum").Delete(&Album{})
	t.Cleanup(func() {
		require.NoError(t, UnscopedDb().Where("album_uid = (select album_uid from albums where album_title = ?)", "ConcurrencyTestAlbum").Delete(&PhotoAlbum{}).Error)
		require.NoError(t, UnscopedDb().Where("album_title = ?", "ConcurrencyTestAlbum").Delete(&Album{}).Error)
	})

	photos := []string{
		PhotoFixtures.Get("Photo01").PhotoUID,
		PhotoFixtures.Get("Photo02").PhotoUID,
		PhotoFixtures.Get("Photo03").PhotoUID,
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make(chan error, len(photos))

	for _, uid := range photos {
		wg.Add(1)
		go func(photoUID string) {
			defer wg.Done()
			<-start
			results <- AddPhotoToUserAlbums(photoUID, []string{"ConcurrencyTestAlbum"}, sortby.Oldest, OwnerUnknown)
		}(uid)
	}

	close(start)
	wg.Wait()
	close(results)

	for err := range results {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	var albums []Album
	if err := Db().Where("album_title = ?", "ConcurrencyTestAlbum").Find(&albums).Error; err != nil {
		t.Fatal(err)
	}
	if len(albums) != 1 {
		t.Fatalf("expected a single album, got %d", len(albums))
	}

	var relationCount int64
	if err := Db().Table(PhotoAlbum{}.TableName()).Where("album_uid = ?", albums[0].AlbumUID).Count(&relationCount).Error; err != nil {
		t.Fatal(err)
	}
	assert.EqualValues(t, len(photos), relationCount)
}

// TestNewAlbum exercises the related album behavior.
func TestNewAlbum(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := NewAlbum("Christmas 2018", AlbumManual)
		assert.Equal(t, "Christmas 2018", album.AlbumTitle)
		assert.Equal(t, "christmas-2018", album.AlbumSlug)
	})
	t.Run("NameEmpty", func(t *testing.T) {
		album := NewAlbum("", AlbumManual)

		defaultName := time.Now().Format("January 2006")
		defaultSlug := txt.Slug(defaultName)

		assert.Equal(t, defaultName, album.AlbumTitle)
		assert.Equal(t, defaultSlug, album.AlbumSlug)
	})
	t.Run("TypeEmpty", func(t *testing.T) {
		album := NewAlbum("Christmas 2018", "")
		assert.Equal(t, "Christmas 2018", album.AlbumTitle)
		assert.Equal(t, "christmas-2018", album.AlbumSlug)
	})
}

// TestNewUserAlbum exercises the related album behavior.
func TestNewUserAlbum(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := NewUserAlbum("Christmas 2024", AlbumManual, "", "uqxqg7i1kperxvu7")
		assert.Equal(t, "Christmas 2024", album.AlbumTitle)
		assert.Equal(t, "christmas-2024", album.AlbumSlug)
		assert.Equal(t, "newest-desc", album.AlbumOrder)
	})
	t.Run("CanonicalOrder", func(t *testing.T) {
		assert.Equal(t, "title-desc", NewUserAlbum("Order", AlbumManual, "Title-DESC", "").AlbumOrder)
		assert.Equal(t, "newest-desc", NewUserAlbum("Order", AlbumManual, "oldest", "").AlbumOrder)
	})
}

// TestNewFolderAlbum exercises the related album behavior.
func TestNewFolderAlbum(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := NewFolderAlbum("Dogs", "dogs", "label:dog")
		assert.Equal(t, "Dogs", album.AlbumTitle)
		assert.Equal(t, "dogs", album.AlbumSlug)
		assert.Equal(t, AlbumFolder, album.AlbumType)
		assert.Equal(t, "added", album.AlbumOrder)
		assert.Equal(t, "label:dog", album.AlbumFilter)
	})
	t.Run("TitleEmpty", func(t *testing.T) {
		album := NewFolderAlbum("", "dogs", "label:dog")
		assert.Nil(t, album)
	})
}

// TestNewMomentsAlbum exercises the related album behavior.
func TestNewMomentsAlbum(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := NewMomentsAlbum("Dogs", "dogs", "label:dog")
		assert.Equal(t, "Dogs", album.AlbumTitle)
		assert.Equal(t, "dogs", album.AlbumSlug)
		assert.Equal(t, AlbumMoment, album.AlbumType)
		assert.Equal(t, "newest-desc", album.AlbumOrder)
		assert.Equal(t, "label:dog", album.AlbumFilter)
	})
	t.Run("TitleEmpty", func(t *testing.T) {
		album := NewMomentsAlbum("", "dogs", "label:dog")
		assert.Nil(t, album)
	})
}

// TestNewStateAlbum exercises the related album behavior.
func TestNewStateAlbum(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := NewStateAlbum("Dogs", "dogs", "label:dog")
		assert.Equal(t, "Dogs", album.AlbumTitle)
		assert.Equal(t, "dogs", album.AlbumSlug)
		assert.Equal(t, AlbumState, album.AlbumType)
		assert.Equal(t, "newest", album.AlbumOrder)
		assert.Equal(t, "label:dog", album.AlbumFilter)
	})
	t.Run("TitleEmpty", func(t *testing.T) {
		album := NewStateAlbum("", "dogs", "label:dog")
		assert.Nil(t, album)
	})
}

// TestNewMonthAlbum exercises the related album behavior.
func TestNewMonthAlbum(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := NewMonthAlbum("Dogs", "dogs", 2020, 7)
		assert.Equal(t, "Dogs", album.AlbumTitle)
		assert.Equal(t, "dogs", album.AlbumSlug)
		assert.Equal(t, AlbumMonth, album.AlbumType)
		assert.Equal(t, "newest-desc", album.AlbumOrder)
		assert.Equal(t, "public:true year:2020 month:7", album.AlbumFilter)
		assert.Equal(t, 7, album.AlbumMonth)
		assert.Equal(t, 2020, album.AlbumYear)
	})
	t.Run("TitleEmpty", func(t *testing.T) {
		album := NewMonthAlbum("", "dogs", 2020, 8)
		assert.Nil(t, album)
	})
}

// TestFindMonthAlbum exercises the related album behavior.
func TestFindMonthAlbum(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		result := FindMonthAlbum(2021, 9)

		if result == nil {
			t.Fatal("album must not be nil")
		}

		assert.Equal(t, "September 2021", result.AlbumTitle)
	})
	t.Run("InvalidMonth", func(t *testing.T) {
		result := FindMonthAlbum(2021, 19)

		assert.Nil(t, result)
	})
	t.Run("NoResult", func(t *testing.T) {
		result := FindMonthAlbum(2021, 1)

		assert.Nil(t, result)
	})
}

// TestFindAlbumBySlug exercises the related album behavior.
func TestFindAlbumBySlug(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		result := FindAlbumBySlug("holiday-2030", AlbumManual)

		if result == nil {
			t.Fatal("album must not be nil")
		}

		assert.Equal(t, "Holiday 2030", result.AlbumTitle)
		assert.Equal(t, "holiday-2030", result.AlbumSlug)
	})
	t.Run("FindState", func(t *testing.T) {
		result := FindAlbumBySlug("california-usa", AlbumState)

		if result == nil {
			t.Fatal("album must not be nil")
		}

		assert.Equal(t, "California / United States", result.AlbumTitle)
		assert.Equal(t, "california-usa", result.AlbumSlug)
	})
	t.Run("NoResult", func(t *testing.T) {
		result := FindAlbumBySlug("holiday-2030", AlbumMonth)

		if result != nil {
			t.Fatal("album should be nil")
		}
	})
	t.Run("EmptySlug", func(t *testing.T) {
		result := FindAlbumBySlug("", AlbumMonth)

		if result != nil {
			t.Fatal("album should be nil")
		}
	})
}

// TestFindAlbumByAttr exercises the related album behavior.
func TestFindAlbumByAttr(t *testing.T) {
	t.Run("FindByFilter", func(t *testing.T) {
		result := FindAlbumByAttr([]string{}, []string{"path:\"1990/04\" public:true"}, AlbumFolder)

		if result == nil {
			t.Fatal("album must not be nil")
		}

		assert.Equal(t, "April 1990", result.AlbumTitle)
	})
	t.Run("FindBySlug", func(t *testing.T) {
		result := FindAlbumByAttr([]string{"holiday-2030"}, []string{}, AlbumManual)

		if result == nil {
			t.Fatal("album must not be nil")
		}

		assert.Equal(t, "Holiday 2030", result.AlbumTitle)
	})
	t.Run("NoQuery", func(t *testing.T) {
		result := FindAlbumByAttr([]string{}, []string{}, AlbumManual)

		assert.Nil(t, result)
	})
	t.Run("NoResult", func(t *testing.T) {
		result := FindAlbumByAttr([]string{"xxx"}, []string{"xxx"}, AlbumManual)

		assert.Nil(t, result)
	})
}

// TestFindFolderAlbum exercises the related album behavior.
func TestFindFolderAlbum(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := FindFolderAlbum("1990/04")

		if album == nil {
			t.Fatal("expected to find an album")
		}

		assert.Equal(t, "April 1990", album.AlbumTitle)
		assert.Equal(t, "april-1990", album.AlbumSlug)
		assert.False(t, album.IsDefault())
		assert.False(t, album.IsState())
	})
	t.Run("NormalizesBackslashes", func(t *testing.T) {
		album := FindFolderAlbum(`1990\04`)

		if album == nil {
			t.Fatal("expected to find an album")
		}

		assert.Equal(t, "April 1990", album.AlbumTitle)
		assert.Equal(t, "april-1990", album.AlbumSlug)
	})
	t.Run("EmptySlug", func(t *testing.T) {
		album := FindFolderAlbum("")

		if album != nil {
			t.Fatal("album should be nil")
		}
	})
	t.Run("InvalidSlug", func(t *testing.T) {
		album := FindFolderAlbum("3000/04")

		if album != nil {
			t.Fatal("album should be nil")
		}
	})
	t.Run("PathBeatsSlugCollision", func(t *testing.T) {
		parentPath := "emoji-collision-parent-" + txt.Slug(time.Now().UTC().Format(time.RFC3339Nano))
		childPath := parentPath + "/🍷"
		parentFilter := `path:"` + parentPath + `" public:true`

		parent := NewFolderAlbum("Parent", parentPath, parentFilter)
		if parent == nil {
			t.Fatal("expected parent album")
		}

		if err := parent.Create(); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_ = parent.DeletePermanently()
		})

		album := FindFolderAlbum(childPath)
		assert.Nil(t, album)
	})
	t.Run("LegacyFallbackForEmptyPath", func(t *testing.T) {
		parentPath := "emoji-collision-legacy-" + txt.Slug(time.Now().UTC().Format(time.RFC3339Nano))
		childPath := parentPath + "/🍷"

		legacy := &Album{
			AlbumType:   AlbumFolder,
			AlbumSlug:   legacyFolderAlbumSlug(parentPath),
			AlbumPath:   "",
			AlbumFilter: `path:"` + parentPath + `" public:true`,
			CreatedAt:   Now(),
			UpdatedAt:   Now(),
		}
		legacy.SetTitle("Legacy Folder")

		if err := legacy.Create(); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_ = legacy.DeletePermanently()
		})

		album := FindFolderAlbum(childPath)
		if album == nil {
			t.Fatal("expected legacy album")
		}

		assert.Equal(t, legacy.ID, album.ID)
	})
	t.Run("LegacyFallbackForLongAsciiPath", func(t *testing.T) {
		unique := txt.Slug(time.Now().UTC().Format(time.RFC3339Nano))
		folderPath := "pictures/Ferie 2008 Mellomeuropa/Galleri-konvertert/bilder/" + unique + "/01 Praha, Dresden, Wroclaw"

		legacy := &Album{
			AlbumType:   AlbumFolder,
			AlbumSlug:   legacyFolderAlbumSlug(folderPath),
			AlbumPath:   "",
			AlbumFilter: `path:"` + folderPath + `" public:true`,
			CreatedAt:   Now(),
			UpdatedAt:   Now(),
		}
		legacy.SetTitle("Legacy Folder")

		if err := legacy.Create(); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_ = legacy.DeletePermanently()
		})

		album := FindFolderAlbum(folderPath)
		if album == nil {
			t.Fatal("expected legacy album")
		}

		assert.Equal(t, legacy.ID, album.ID)
		assert.NotEqual(t, txt.SlugUnique(folderPath), legacy.AlbumSlug)
	})
	t.Run("LongAsciiSiblingsDoNotCollide", func(t *testing.T) {
		unique := txt.Slug(time.Now().UTC().Format(time.RFC3339Nano))
		base := "pictures/Ferie 2008 Mellomeuropa/Galleri-konvertert/bilder/" + unique + "/"
		pathA := base + "01 Praha, Dresden, Wroclaw"
		pathB := base + "02 Wroclaw, Auschwitz"
		filterA := `path:"` + pathA + `" public:true`
		filterB := `path:"` + pathB + `" public:true`

		albumA := NewFolderAlbum("01 Praha, Dresden, Wroclaw", pathA, filterA)
		if albumA == nil {
			t.Fatal("expected albumA")
		}

		if err := albumA.Create(); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_ = albumA.DeletePermanently()
		})

		albumB := NewFolderAlbum("02 Wroclaw, Auschwitz", pathB, filterB)
		if albumB == nil {
			t.Fatal("expected albumB")
		}

		if err := albumB.Create(); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_ = albumB.DeletePermanently()
		})

		assert.NotEqual(t, albumA.AlbumSlug, albumB.AlbumSlug)

		foundA := FindFolderAlbum(pathA)
		foundB := FindFolderAlbum(pathB)

		if foundA == nil || foundB == nil {
			t.Fatalf("expected both folder albums to resolve, got A=%v B=%v", foundA, foundB)
		}

		assert.Equal(t, albumA.ID, foundA.ID)
		assert.Equal(t, albumB.ID, foundB.ID)
	})
}

// TestFindFolderAlbumByPath exercises the byte-exact folder album path lookup.
func TestFindFolderAlbumByPath(t *testing.T) {
	unique := func() string { return txt.Slug(time.Now().UTC().Format(time.RFC3339Nano)) }
	t.Run("EmptyPath", func(t *testing.T) {
		assert.Nil(t, findFolderAlbumByPath(""))
	})
	t.Run("NotFound", func(t *testing.T) {
		assert.Nil(t, findFolderAlbumByPath("missing-"+unique()+"/🪞"))
	})
	t.Run("Success", func(t *testing.T) {
		albumPath := "byte-exact-" + unique() + "/🪞"
		album := NewFolderAlbum("🪞", albumPath, `path:"`+albumPath+`" public:true`)

		if album == nil {
			t.Fatal("expected album")
		}

		if err := album.Create(); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { _ = album.DeletePermanently() })

		found := findFolderAlbumByPath(albumPath)

		if found == nil {
			t.Fatal("expected folder album to resolve")
		}

		assert.Equal(t, album.ID, found.ID)
		assert.Equal(t, albumPath, found.AlbumPath)
	})
	t.Run("EmojiSiblingsDoNotCollide", func(t *testing.T) {
		// On MariaDB (utf8mb4_unicode_ci) two emoji sibling paths collate equal,
		// so the byte-exact re-check must keep them apart; SQLite passes trivially.
		base := "emoji-sibling-" + unique() + "/"
		pathMirror := base + "🪞"
		pathPumpkin := base + "🎃"

		mirror := NewFolderAlbum("🪞", pathMirror, `path:"`+pathMirror+`" public:true`)
		pumpkin := NewFolderAlbum("🎃", pathPumpkin, `path:"`+pathPumpkin+`" public:true`)

		if mirror == nil || pumpkin == nil {
			t.Fatal("expected both albums")
		}

		if err := mirror.Create(); err != nil {
			t.Fatal(err)
		}

		if err := pumpkin.Create(); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_ = mirror.DeletePermanently()
			_ = pumpkin.DeletePermanently()
		})

		foundMirror := findFolderAlbumByPath(pathMirror)
		foundPumpkin := findFolderAlbumByPath(pathPumpkin)

		if foundMirror == nil || foundPumpkin == nil {
			t.Fatalf("expected both folder albums to resolve, got mirror=%v pumpkin=%v", foundMirror, foundPumpkin)
		}

		assert.Equal(t, mirror.ID, foundMirror.ID)
		assert.Equal(t, pumpkin.ID, foundPumpkin.ID)
		assert.Equal(t, pathMirror, foundMirror.AlbumPath)
		assert.Equal(t, pathPumpkin, foundPumpkin.AlbumPath)
	})
}

// TestClearDuplicateFolderAlbumPaths exercises byte-exact folder album path dedup.
func TestClearDuplicateFolderAlbumPaths(t *testing.T) {
	unique := func() string { return txt.Slug(time.Now().UTC().Format(time.RFC3339Nano)) }
	t.Run("EmptyPath", func(t *testing.T) {
		assert.NoError(t, clearDuplicateFolderAlbumPaths("", 0))
	})
	t.Run("ClearsByteExactDuplicate", func(t *testing.T) {
		albumPath := "dup-" + unique() + "/🪞"
		filter := `path:"` + albumPath + `" public:true`

		keep := NewFolderAlbum("🪞 keep", albumPath, filter)

		if keep == nil {
			t.Fatal("expected album")
		}

		if err := keep.Create(); err != nil {
			t.Fatal(err)
		}

		dupe := &Album{AlbumType: AlbumFolder, AlbumSlug: keep.AlbumSlug + "x", AlbumPath: albumPath, AlbumFilter: filter, CreatedAt: Now(), UpdatedAt: Now()}
		dupe.SetTitle("🪞 dupe")

		if err := dupe.Create(); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_ = keep.DeletePermanently()
			_ = dupe.DeletePermanently()
		})

		if err := clearDuplicateFolderAlbumPaths(albumPath, keep.ID); err != nil {
			t.Fatal(err)
		}

		if kept := FindAlbum(Album{AlbumUID: keep.AlbumUID}); kept != nil {
			assert.Equal(t, albumPath, kept.AlbumPath)
		}

		cleared := FindAlbum(Album{AlbumUID: dupe.AlbumUID})

		if cleared == nil {
			t.Fatal("expected duplicate album to still exist")
		}

		assert.Empty(t, cleared.AlbumPath)
	})
	t.Run("PreservesEmojiSibling", func(t *testing.T) {
		base := "dup-sibling-" + unique() + "/"
		pathMirror := base + "🪞"
		pathPumpkin := base + "🎃"

		mirror := NewFolderAlbum("🪞", pathMirror, `path:"`+pathMirror+`" public:true`)
		pumpkin := NewFolderAlbum("🎃", pathPumpkin, `path:"`+pathPumpkin+`" public:true`)

		if mirror == nil || pumpkin == nil {
			t.Fatal("expected both albums")
		}

		if err := mirror.Create(); err != nil {
			t.Fatal(err)
		}

		if err := pumpkin.Create(); err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			_ = mirror.DeletePermanently()
			_ = pumpkin.DeletePermanently()
		})

		// Clearing duplicates of the pumpkin path must not wipe the mirror sibling.
		if err := clearDuplicateFolderAlbumPaths(pathPumpkin, pumpkin.ID); err != nil {
			t.Fatal(err)
		}

		preserved := findFolderAlbumByPath(pathMirror)

		if preserved == nil {
			t.Fatal("expected mirror folder album to be preserved")
		}

		assert.Equal(t, pathMirror, preserved.AlbumPath)
	})
}

// TestFindAlbum exercises the related album behavior.
func TestFindAlbum(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := AlbumFixtures.Get("christmas2030")
		result := FindAlbum(album)

		if result == nil {
			t.Fatal("album must not be nil")
		}

		assert.Equal(t, "Christmas 2030", result.AlbumTitle)
		assert.True(t, result.IsDefault())
	})
	t.Run("AlbumFolder", func(t *testing.T) {
		album := Album{AlbumSlug: "april-1990", AlbumType: AlbumFolder}
		result := FindAlbum(album)

		if result == nil {
			t.Fatal("album must not be nil")
		}

		assert.Equal(t, "April 1990", result.AlbumTitle)
	})
	t.Run("AlbumFilter", func(t *testing.T) {
		album := Album{AlbumSlug: "april-1990", AlbumType: AlbumFolder, AlbumFilter: "1990/04"}
		result := FindAlbum(album)

		if result == nil {
			t.Fatal("album must not be nil")
		}

		assert.Equal(t, "April 1990", result.AlbumTitle)
	})
	t.Run("AlbumManual", func(t *testing.T) {
		album := Album{AlbumSlug: "berlin-2019", AlbumType: AlbumManual}
		result := FindAlbum(album)

		if result == nil {
			t.Fatal("album pointer must not be nil")
		}

		assert.Equal(t, "Berlin 2019", result.AlbumTitle)
	})
	t.Run("CreatedBy", func(t *testing.T) {
		album := Album{AlbumSlug: "berlin-2019", AlbumType: AlbumManual, CreatedBy: "xxx"}
		result := FindAlbum(album)

		assert.Nil(t, result)
	})
	t.Run("NotFound", func(t *testing.T) {
		album := Album{AlbumSlug: "xxx-xxx", AlbumType: AlbumFolder}
		result := FindAlbum(album)

		assert.Nil(t, result)
	})
	t.Run("RejectsEmptySlugSearch", func(t *testing.T) {
		base := Album{AlbumUID: "as6sg6bxpogaaba8"}
		reference := base.Find()
		if reference == nil {
			t.Fatal("expected fixture album as6sg6bxpogaaba8 to exist")
		}

		originalSlug := reference.AlbumSlug

		if err := Db().Model(&Album{}).
			Where("album_uid = ?", reference.AlbumUID).
			UpdateColumn("album_slug", "").Error; err != nil {
			t.Fatalf("failed to blank album slug: %v", err)
		}

		FlushAlbumCache()

		t.Cleanup(func() {
			_ = UnscopedDb().Model(&Album{}).
				Where("album_uid = ?", reference.AlbumUID).
				UpdateColumn("album_slug", originalSlug).Error
			FlushAlbumCache()
		})

		if result := FindAlbum(Album{AlbumType: AlbumManual, AlbumSlug: ""}); result != nil {
			t.Fatalf("expected empty slug lookup to return nil, got %s", result.AlbumUID)
		}
	})
}

// TestAlbum_Find exercises the related album behavior.
func TestAlbum_Find(t *testing.T) {
	t.Run("ExistingAlbum", func(t *testing.T) {
		a := Album{AlbumUID: "as6sg6bitoga0004"}

		if found := a.Find(); found == nil {
			t.Fatal("should find album")
		}
	})
	t.Run("InvalidId", func(t *testing.T) {
		a := Album{AlbumUID: "xx"}

		if found := a.Find(); found != nil {
			t.Fatal("should not find album")
		}
	})
	t.Run("AlbumNotExisting", func(t *testing.T) {
		a := Album{AlbumUID: "as6sg6bitogaaxxx"}

		if found := a.Find(); found != nil {
			t.Fatal("should not find album")
		}
	})
}

// TestAlbum_String exercises the related album behavior.
func TestAlbum_String(t *testing.T) {
	t.Run("ReturnSlug", func(t *testing.T) {
		album := Album{
			AlbumUID:   "abc123",
			AlbumSlug:  "test-slug",
			AlbumType:  AlbumManual,
			AlbumTitle: "Test Title",
		}
		assert.Equal(t, "test-slug", album.String())
	})
	t.Run("ReturnTitle", func(t *testing.T) {
		album := Album{
			AlbumUID:   "abc123",
			AlbumSlug:  "",
			AlbumType:  AlbumManual,
			AlbumTitle: "Test Title",
		}
		assert.Contains(t, album.String(), "Test Title")
	})
	t.Run("ReturnUid", func(t *testing.T) {
		album := Album{
			AlbumUID:   "abc123",
			AlbumSlug:  "",
			AlbumType:  AlbumManual,
			AlbumTitle: "",
		}
		assert.Equal(t, "abc123", album.String())
	})
	t.Run("ReturnUnknown", func(t *testing.T) {
		album := Album{
			AlbumUID:   "",
			AlbumSlug:  "",
			AlbumType:  AlbumManual,
			AlbumTitle: "",
		}
		assert.Equal(t, "*Album", album.String())
	})
}

// TestAlbum_IsMoment exercises the related album behavior.
func TestAlbum_IsMoment(t *testing.T) {
	t.Run("False", func(t *testing.T) {
		album := Album{
			AlbumUID:   "abc123",
			AlbumSlug:  "test-slug",
			AlbumType:  AlbumManual,
			AlbumTitle: "Test Title",
		}
		assert.False(t, album.IsMoment())
	})
	t.Run("True", func(t *testing.T) {
		album := Album{
			AlbumUID:   "abc123",
			AlbumSlug:  "test-slug",
			AlbumType:  AlbumMoment,
			AlbumTitle: "Test Title",
		}
		assert.True(t, album.IsMoment())
	})
}

// TestAlbum_SetTitle exercises the related album behavior.
func TestAlbum_SetTitle(t *testing.T) {
	t.Run("ValidName", func(t *testing.T) {
		album := NewAlbum("initial name", AlbumManual)
		assert.Equal(t, "initial name", album.AlbumTitle)
		assert.Equal(t, "initial-name", album.AlbumSlug)
		album.SetTitle("New Album \"Name\"")
		assert.Equal(t, "New Album “Name“", album.AlbumTitle)
		assert.Equal(t, "new-album-name", album.AlbumSlug)
	})
	t.Run("EmptyName", func(t *testing.T) {
		album := NewAlbum("initial name", AlbumManual)
		assert.Equal(t, "initial name", album.AlbumTitle)
		assert.Equal(t, "initial-name", album.AlbumSlug)

		album.SetTitle("")
		expected := album.CreatedAt.Format("January 2006")
		assert.Equal(t, expected, album.AlbumTitle)
		assert.Equal(t, txt.Slug(expected), album.AlbumSlug)
	})
	t.Run("LongName", func(t *testing.T) {
		longName := `A value in decimal degrees to a precision of 4 decimal places is precise to 11.132 meters at the 
equator. A value in decimal degrees to 5 decimal places is precise to 1.1132 meter at the equator. Elevation also 
introduces a small error. At 6,378 m elevation, the radius and surface distance is increased by 0.001 or 0.1%. 
Because the earth is not flat, the precision of the longitude part of the coordinates increases 
the further from the equator you get. The precision of the latitude part does not increase so much, 
more strictly however, a meridian arc length per 1 second depends on the latitude at the point in question. 
The discrepancy of 1 second meridian arc length between equator and pole is about 0.3 metres because the earth 
is an oblate spheroid.`
		expected := txt.Shorten(clean.StripControl(longName), txt.ClipDefault, txt.Ellipsis)
		slugExpected := txt.Clip(longName, txt.ClipSlug)
		album := NewAlbum(longName, AlbumManual)
		assert.Equal(t, expected, album.AlbumTitle)
		assert.Contains(t, album.AlbumSlug, txt.Slug(slugExpected))
	})
}

// TestAlbum_SetLocation exercises the related album behavior.
func TestAlbum_SetLocation(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := Album{}
		result := album.SetLocation("world", "Hessen", "de")

		if result == nil {
			t.Fatal("album pointer must not be nil")
		}

		assert.Equal(t, "world", result.AlbumLocation)
		assert.Equal(t, "Hessen", result.AlbumState)
		assert.Equal(t, "de", result.AlbumCountry)
	})
	t.Run("Unknown", func(t *testing.T) {
		album := Album{}
		result := album.SetLocation("", "", "zz")

		if result == nil {
			t.Fatal("album pointer must not be nil")
		}

		assert.Equal(t, "", result.AlbumLocation)
		assert.Equal(t, "", result.AlbumState)
		assert.Equal(t, "", result.AlbumCountry)
	})
}

// TestAlbum_UpdateTitleAndLocation exercises the related album behavior.
func TestAlbum_UpdateTitleAndLocation(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := Album{ID: 12345, AlbumUID: "as6sg6bxpogaakj6"}
		err := album.UpdateTitleAndLocation("My Picture Title", "world", "Hessen", "de", "test-slug")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "world", album.AlbumLocation)
		assert.Equal(t, "Hessen", album.AlbumState)
		assert.Equal(t, "de", album.AlbumCountry)
		assert.Equal(t, "My Picture Title", album.AlbumTitle)
		assert.Equal(t, "test-slug", album.AlbumSlug)
	})
	t.Run("SuccessMonthAlbum", func(t *testing.T) {
		album := NewMonthAlbum("Foo ", "foo", 2002, 11)

		assert.Equal(t, "Foo", album.AlbumTitle)
		assert.Equal(t, "foo", album.AlbumSlug)
		assert.Equal(t, "", album.AlbumDescription)
		assert.Equal(t, 2002, album.AlbumYear)
		assert.Equal(t, 11, album.AlbumMonth)

		if err := album.Create(); err != nil {
			t.Fatal(err)
		}

		if err := album.UpdateTitleAndLocation("November / 2002", "", "", "", "november-2002"); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "November / 2002", album.AlbumTitle)
		assert.Equal(t, "november-2002", album.AlbumSlug)
		assert.Equal(t, "", album.AlbumDescription)
		assert.Equal(t, 2002, album.AlbumYear)
		assert.Equal(t, 11, album.AlbumMonth)

		if err := album.DeletePermanently(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("TitleMissing", func(t *testing.T) {
		album := Album{ID: 12345, AlbumUID: "as6sg6bxpogaakj6"}
		err := album.UpdateTitleAndLocation("", "world", "Hessen", "de", "test-slug")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "", album.AlbumLocation)
		assert.Equal(t, "", album.AlbumState)
		assert.Equal(t, "", album.AlbumCountry)
		assert.Equal(t, "", album.AlbumTitle)
		assert.Equal(t, "", album.AlbumSlug)
	})
	t.Run("NoChange", func(t *testing.T) {
		album := Album{ID: 12345, AlbumUID: "as6sg6bxpogaakj6", AlbumSlug: "test-slug", AlbumState: "Hessen", AlbumCountry: "de"}
		err := album.UpdateTitleAndLocation("test title", "world", "Hessen", "de", "test-slug")

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "", album.AlbumLocation)
		assert.Equal(t, "Hessen", album.AlbumState)
		assert.Equal(t, "de", album.AlbumCountry)
		assert.Equal(t, "", album.AlbumTitle)
		assert.Equal(t, "test-slug", album.AlbumSlug)
	})
	t.Run("NoUID", func(t *testing.T) {
		album := Album{ID: 12345}
		err := album.UpdateTitleAndLocation("", "world", "Hessen", "de", "test-slug")

		assert.Error(t, err)
	})
}

// TestAlbum_UpdateTitleAndState exercises the related album behavior.
func TestAlbum_UpdateTitleAndState(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := NewAlbum("Any State", AlbumState)

		assert.Equal(t, "Any State", album.AlbumTitle)
		assert.Equal(t, "any-state", album.AlbumSlug)

		if err := album.Create(); err != nil {
			t.Fatal(err)
		}

		if err := album.UpdateTitleAndState("Alberta", "canada-alberta", "Alberta", "ca"); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "Alberta", album.AlbumTitle)
		assert.Equal(t, "", album.AlbumDescription)
		assert.Equal(t, "Canada", album.AlbumLocation)
		assert.Equal(t, "Alberta", album.AlbumState)
		assert.Equal(t, "ca", album.AlbumCountry)

		if err := album.DeletePermanently(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("TitleMissing", func(t *testing.T) {
		album := NewAlbum("Any State", AlbumState)

		assert.Equal(t, "Any State", album.AlbumTitle)
		assert.Equal(t, "any-state", album.AlbumSlug)

		if err := album.Create(); err != nil {
			t.Fatal(err)
		}

		if err := album.UpdateTitleAndState("", "canada-alberta", "Alberta", "ca"); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "Any State", album.AlbumTitle)
		assert.Equal(t, "", album.AlbumDescription)
		assert.Equal(t, "", album.AlbumLocation)
		assert.Equal(t, "", album.AlbumState)
		assert.Equal(t, "zz", album.AlbumCountry)

		if err := album.DeletePermanently(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("NoChange", func(t *testing.T) {
		album := Album{ID: 12345, AlbumUID: "as6sg6bxpogaakj6", AlbumLocation: "Canada", AlbumTitle: "Alberta", AlbumSlug: "canada-alberta", AlbumState: "Alberta", AlbumCountry: "ca"}

		if err := album.Create(); err != nil {
			t.Fatal(err)
		}

		if err := album.UpdateTitleAndState("Alberta", "canada-alberta", "Alberta", "ca"); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "Alberta", album.AlbumTitle)
		assert.Equal(t, "", album.AlbumDescription)
		assert.Equal(t, "Canada", album.AlbumLocation)
		assert.Equal(t, "Alberta", album.AlbumState)
		assert.Equal(t, "ca", album.AlbumCountry)

		if err := album.DeletePermanently(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("NoUID", func(t *testing.T) {
		album := Album{}

		err := album.UpdateTitleAndState("", "canada-alberta", "Alberta", "ca")

		assert.Error(t, err)
	})
}

// TestAlbum_SaveForm exercises the related album behavior.
func TestAlbum_SaveForm(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := NewAlbum("Old Name", AlbumManual)

		assert.Equal(t, "Old Name", album.AlbumTitle)
		assert.Equal(t, "old-name", album.AlbumSlug)

		album2 := Album{ID: 123, AlbumTitle: "New name", AlbumDescription: "new description", AlbumCategory: "family"}

		frm, err := form.NewAlbum(album2)

		if err != nil {
			t.Fatal(err)
		}

		err = album.SaveForm(frm)

		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() {
			require.NoError(t, album.DeletePermanently())
		})

		assert.IsType(t, &form.Album{}, frm)
		assert.Equal(t, "New name", album.AlbumTitle)
		assert.Equal(t, "new description", album.AlbumDescription)
		assert.Equal(t, "Family", album.AlbumCategory)

	})
	t.Run("Cover", func(t *testing.T) {
		album := NewAlbum("Cover Test", AlbumManual)
		require.NoError(t, album.Save())
		t.Cleanup(func() { _ = album.DeletePermanently() })

		hash := FileFixtures.Get("exampleFileName.jpg").FileHash
		frm, err := form.NewAlbum(*album)
		require.NoError(t, err)

		frm.Thumb, frm.ThumbSrc = hash, SrcManual
		require.NoError(t, album.SaveForm(frm))
		assert.Equal(t, hash, album.Thumb)
		assert.Equal(t, SrcManual, album.ThumbSrc)

		// A value that is neither a file hash nor a crop name leaves the album unchanged.
		frm.Thumb, frm.AlbumTitle = "thumb.jpg", "Cover Test Renamed"
		assert.ErrorIs(t, album.SaveForm(frm), ErrInvalidValue)
		assert.Equal(t, hash, album.Thumb)
		assert.Equal(t, "Cover Test", album.AlbumTitle)

		// A stored value that is not checked again keeps saving with the other fields.
		require.NoError(t, UnscopedDb().Model(album).UpdateColumn("thumb", "legacy").Error)
		album.Thumb = "legacy"
		frm, err = form.NewAlbum(*album)
		require.NoError(t, err)
		frm.AlbumTitle = "Cover Test Renamed"
		require.NoError(t, album.SaveForm(frm))
		assert.Equal(t, "legacy", album.Thumb)
		assert.Equal(t, "Cover Test Renamed", album.AlbumTitle)
	})
	t.Run("TypeKept", func(t *testing.T) {
		album := NewAlbum("Type Kept Test", AlbumMoment)
		require.NoError(t, album.Save())
		t.Cleanup(func() { _ = album.DeletePermanently() })

		frm, err := form.NewAlbum(*album)
		require.NoError(t, err)
		frm.AlbumTitle = "Type Kept Test Renamed"

		require.NoError(t, album.SaveForm(frm))

		found := FindAlbum(Album{AlbumUID: album.AlbumUID})
		require.NotNil(t, found)
		assert.Equal(t, AlbumMoment, found.AlbumType)
		assert.Equal(t, "Type Kept Test Renamed", found.AlbumTitle)
	})
}

func TestIsAlbumType(t *testing.T) {
	for _, albumType := range []string{AlbumManual, AlbumFolder, AlbumMoment, AlbumMonth, AlbumState} {
		assert.True(t, IsAlbumType(albumType), albumType)
	}

	for _, albumType := range []string{"", "x", "Album", " album", "album\x00", "calendar"} {
		assert.False(t, IsAlbumType(albumType), albumType)
	}
}

// TestAlbum_Update exercises the related album behavior.
func TestAlbum_Update(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := NewAlbum("Test Title", AlbumManual)
		if err := album.Save(); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "test-title", album.AlbumSlug)

		if err := album.Update("AlbumSlug", "new-slug"); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "new-slug", album.AlbumSlug)

		if err := album.DeletePermanently(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("NoUID", func(t *testing.T) {
		album := Album{}

		err := album.Update("AlbumSlug", "new-slug")

		assert.Error(t, err)
	})
}

// TestAlbum_Updates exercises the related album behavior.
func TestAlbum_Updates(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := NewAlbum("Test Title", AlbumManual)
		if err := album.Save(); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "test-title", album.AlbumSlug)

		if err := album.Updates(Values{"album_title": "New Title", "album_slug": "new-slug"}); err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "new-slug", album.AlbumSlug)

		if err := album.DeletePermanently(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("NoUID", func(t *testing.T) {
		album := Album{}

		err := album.Updates(Values{"album_title": "New Title", "album_slug": "new-slug"})

		assert.Error(t, err)
	})
}

// TestAlbum_UpdateFolder exercises the related album behavior.
func TestAlbum_UpdateFolder(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		a := Album{ID: 99999, AlbumUID: "as6sg6bitogaaxxx"}

		assert.Empty(t, a.AlbumPath)
		assert.Empty(t, a.AlbumFilter)

		if err := a.UpdateFolder("2222/07", "month:07", "July 2222"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, a.DeletePermanently())
		})

		assert.Equal(t, "2222/07", a.AlbumPath)
		assert.Equal(t, "month:07", a.AlbumFilter)
	})
	t.Run("NormalizesBackslashes", func(t *testing.T) {
		a := Album{ID: 99999, AlbumUID: "as6sg6bitogaaxxx"}

		assert.Empty(t, a.AlbumPath)
		assert.Empty(t, a.AlbumFilter)

		if err := a.UpdateFolder(`2222\07`, "month:07", "July 2222"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, a.DeletePermanently())
		})

		assert.Equal(t, "2222/07", a.AlbumPath)
		assert.Equal(t, "2222-07", a.AlbumSlug)
		assert.Equal(t, "month:07", a.AlbumFilter)
	})
	t.Run("NoChange", func(t *testing.T) {
		a := Album{ID: 99999, AlbumUID: "as6sg6bitogaaxxx", AlbumTitle: "July 2222", AlbumSlug: "2222-07", AlbumFilter: "month:07", AlbumPath: "2222/07"}

		if err := a.UpdateFolder("2222/07", "month:07", "July 2222"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, a.DeletePermanently())
		})

		assert.Equal(t, "2222/07", a.AlbumPath)
		assert.Equal(t, "month:07", a.AlbumFilter)
		assert.Equal(t, "2222-07", a.AlbumSlug)
		assert.Equal(t, "July 2222", a.AlbumTitle)
	})
	t.Run("RepairParentTitleCollisionVariants", func(t *testing.T) {
		cases := []struct {
			name       string
			childName  string
			childTitle string
		}{
			{name: "Wine", childName: "🍷", childTitle: "🍷"},
			{name: "Puzzle", childName: "🧩", childTitle: "🧩"},
			{name: "BeachUmbrella", childName: "⛱️", childTitle: "⛱️"},
			{name: "Blossom", childName: "🌸", childTitle: "🌸"},
			{name: "WorkKiss", childName: "Work 😘", childTitle: "Work 😘"},
			{name: "ElfWoman", childName: "🧝‍♀️", childTitle: "🧝‍♀️"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				path := "ins/" + tc.childName
				filter := `path:"` + path + `" public:true`

				a := Album{
					ID:          99999,
					AlbumUID:    "as6sg6bitogaaxxx",
					AlbumTitle:  "Ins",
					AlbumSlug:   txt.Slug(path),
					AlbumFilter: filter,
					AlbumPath:   path,
				}

				if err := a.UpdateFolder(path, filter, tc.childTitle); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					require.NoError(t, a.DeletePermanently())
				})

				assert.Equal(t, tc.childTitle, a.AlbumTitle)
				assert.Equal(t, path, a.AlbumPath)
				assert.Equal(t, txt.Slug(path), a.AlbumSlug)
			})
		}
	})
	t.Run("KeepCustomTitle", func(t *testing.T) {
		a := Album{
			ID:          99999,
			AlbumUID:    "as6sg6bitogaaxxy",
			AlbumTitle:  "My Wine Folder",
			AlbumSlug:   txt.Slug("ins/🍷"),
			AlbumFilter: `path:"ins/🍷" public:true`,
			AlbumPath:   "ins/🍷",
		}

		if err := a.UpdateFolder("ins/🍷", `path:"ins/🍷" public:true`, "🍷"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, a.DeletePermanently())
		})

		assert.Equal(t, "My Wine Folder", a.AlbumTitle)
	})
	t.Run("EmptyPath", func(t *testing.T) {
		a := Album{ID: 99999, AlbumUID: "as6sg6bitogaaxxy"}
		assert.Empty(t, a.AlbumPath)
		assert.Empty(t, a.AlbumFilter)
		err := a.UpdateFolder("", "month:07", "July 2222")
		assert.Error(t, err)
	})
	t.Run("EmptyFilter", func(t *testing.T) {
		a := Album{ID: 99999, AlbumUID: "as6sg6bitogaaxxy"}
		assert.Empty(t, a.AlbumPath)
		assert.Empty(t, a.AlbumFilter)
		err := a.UpdateFolder("2222/07", "", "July 2222")
		assert.Error(t, err)
	})
	t.Run("NoUID", func(t *testing.T) {
		a := Album{ID: 99999}
		assert.Empty(t, a.AlbumPath)
		assert.Empty(t, a.AlbumFilter)
		err := a.UpdateFolder("2222/07", "", "July 2222")
		assert.Error(t, err)
	})
}

// TestAlbum_Save exercises the related album behavior.
func TestAlbum_Save(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := AlbumFixtures.Get("christmas2030")

		initialDate := album.UpdatedAt

		err := album.Save()

		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			FlushAlbumCache()
			require.NoError(t, UnscopedDb().Model(AlbumFixtures.Pointer("christmas2030")).UpdateColumn("updated_at", AlbumFixtures.Get("christmas2030").UpdatedAt).Error)
		})
		afterDate := album.UpdatedAt

		assert.True(t, afterDate.After(initialDate))
	})
	t.Run("PublishesUidOnlyUpdatedEvent", func(t *testing.T) {
		album := AlbumFixtures.Get("christmas2030")

		sub := event.Subscribe("albums.updated", "user.*.albums.updated")
		t.Cleanup(func() { event.Unsubscribe(sub) })

		if err := album.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			FlushAlbumCache()
			require.NoError(t, UnscopedDb().Model(AlbumFixtures.Pointer("christmas2030")).UpdateColumn("updated_at", AlbumFixtures.Get("christmas2030").UpdatedAt).Error)
		})

		select {
		case msg := <-sub.Receiver:
			uids, ok := msg.Fields["entities"].([]string)
			assert.True(t, ok, "entities payload should be []string, got %T", msg.Fields["entities"])
			assert.Equal(t, []string{album.AlbumUID}, uids)
		case <-time.After(2 * time.Second):
			t.Fatal("expected one albums.updated event")
		}
	})
}

// TestAlbum_Create exercises the related album behavior.
func TestAlbum_Create(t *testing.T) {
	t.Run("Album", func(t *testing.T) {
		album := Album{
			AlbumType: AlbumManual,
		}

		err := album.Create()

		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, album.DeletePermanently())
		})
	})
	t.Run("Moment", func(t *testing.T) {
		album := Album{
			AlbumType: AlbumMoment,
		}

		err := album.Create()

		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, album.DeletePermanently())
		})
	})
	t.Run("Month", func(t *testing.T) {
		album := Album{
			AlbumType: AlbumMonth,
		}

		err := album.Create()

		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, album.DeletePermanently())
		})
	})
	t.Run("Folder", func(t *testing.T) {
		album := Album{
			AlbumType: AlbumFolder,
		}

		err := album.Create()

		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, album.DeletePermanently())
		})
	})
}

// TestAlbum_DeletePermanently exercises the related album behavior.
func TestAlbum_DeletePermanently(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := NewAlbum("Christmas 2018", AlbumManual)

		if err := album.Save(); err != nil {
			t.Fatal(err)
		}

		if found := album.Find(); found == nil {
			t.Fatal("should find album")
		}

		if err := album.DeletePermanently(); err != nil {
			t.Fatal(err)
		}

		if found := album.Find(); found != nil {
			t.Fatal("should not find album")
		}
	})
	t.Run("PhotoLinks", func(t *testing.T) {
		album := NewAlbum("Delete Permanently Links", AlbumManual)
		require.NoError(t, album.Save())
		t.Cleanup(func() { _ = UnscopedDb().Delete(album).Error })

		other := NewAlbum("Delete Permanently Other", AlbumManual)
		require.NoError(t, other.Save())
		t.Cleanup(func() { _ = other.DeletePermanently() })

		photoUID := PhotoFixtures.Get("Photo01").PhotoUID
		require.NoError(t, UnscopedDb().Create(&PhotoAlbum{PhotoUID: photoUID, AlbumUID: album.AlbumUID}).Error)
		require.NoError(t, UnscopedDb().Create(&PhotoAlbum{PhotoUID: photoUID, AlbumUID: other.AlbumUID}).Error)

		require.NoError(t, album.DeletePermanently())

		var links int64
		require.NoError(t, UnscopedDb().Model(&PhotoAlbum{}).Where("album_uid = ?", album.AlbumUID).Count(&links).Error)
		assert.Equal(t, int64(0), links)

		// The links of other albums remain.
		require.NoError(t, UnscopedDb().Model(&PhotoAlbum{}).Where("album_uid = ?", other.AlbumUID).Count(&links).Error)
		assert.Equal(t, int64(1), links)
	})
	t.Run("NoUID", func(t *testing.T) {
		album := Album{}

		err := album.DeletePermanently()

		assert.Error(t, err)
	})
}

// TestAlbum_DeleteRestore exercises the related album behavior.
func TestAlbum_DeleteRestore(t *testing.T) {
	t.Run("DeleteAndRestore", func(t *testing.T) {
		album := NewAlbum("Test Title", AlbumManual)

		if err := album.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, album.DeletePermanently())
		})

		assert.Empty(t, album.DeletedAt)
		assert.False(t, album.Deleted())

		if err := album.Delete(); err != nil {
			t.Fatal(err)
		}

		assert.NotEmpty(t, album.DeletedAt)
		assert.True(t, album.Deleted())

		if err := album.Restore(); err != nil {
			t.Fatal(err)
		}

		assert.Empty(t, album.DeletedAt)
	})
	t.Run("DeleteAlreadyDeleted", func(t *testing.T) {
		album := NewAlbum("Test Title", AlbumManual)

		if err := album.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, album.DeletePermanently())
		})

		assert.Empty(t, album.DeletedAt)

		if err := album.Delete(); err != nil {
			t.Fatal(err)
		}

		assert.NotEmpty(t, album.DeletedAt)

		if err := album.Delete(); err != nil {
			t.Fatal(err)
		}

		assert.NotEmpty(t, album.DeletedAt)
	})
	t.Run("DeleteNoUID", func(t *testing.T) {
		album := Album{}

		err := album.Delete()

		assert.Error(t, err)
	})
	t.Run("RestoreNoUID", func(t *testing.T) {
		album := Album{}

		err := album.Restore()

		assert.Error(t, err)
	})
	t.Run("RestoreNotDeleted", func(t *testing.T) {
		album := NewAlbum("Test Title", AlbumManual)

		if err := album.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, album.DeletePermanently())
		})

		assert.Empty(t, album.DeletedAt)
		assert.False(t, album.Deleted())

		if err := album.Restore(); err != nil {
			t.Fatal(err)
		}

		assert.Empty(t, album.DeletedAt)
	})

}

// TestAlbum_Title exercises the related album behavior.
func TestAlbum_Title(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := Album{
			AlbumUID:   "abc123",
			AlbumSlug:  "test-slug",
			AlbumType:  AlbumManual,
			AlbumTitle: "Test Title",
		}
		assert.Equal(t, "Test Title", album.Title())
	})
}

// TestAlbum_ZipName exercises the related album behavior.
func TestAlbum_ZipName(t *testing.T) {
	t.Run("ChristmasNum2030Zip", func(t *testing.T) {
		album := AlbumFixtures.Get("christmas2030")
		result := album.ZipName()

		assert.Equal(t, "christmas-2030.zip", result)
	})
	t.Run("PhotoPrismAlbumNum1234Zip", func(t *testing.T) {
		album := Album{AlbumSlug: "a", AlbumUID: "1234"}
		result := album.ZipName()

		assert.Equal(t, "photoprism-album-1234.zip", result)
	})
}

// TestAlbum_AddPhotos exercises the related album behavior.
func TestAlbum_AddPhotos(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := Album{
			ID:         1000000,
			AlbumUID:   "as6sg6bxpogaaba7",
			AlbumSlug:  "test-slug",
			AlbumType:  AlbumManual,
			AlbumTitle: "Test Title",
		}

		photo1 := PhotoFixtures.Get("19800101_000002_D640C559")
		photo2 := PhotoFixtures.Get("Photo01")
		photo3 := Photo{}
		photos := Photos{&photo1, &photo2, &photo3}

		added := album.AddPhotos(photos)
		t.Cleanup(func() {
			FlushAlbumCache()
			require.NoError(t, UnscopedDb().Where("album_uid = ? AND photo_uid in (?)", "as6sg6bxpogaaba7", []string{"ps6sg6be2lvl0yh7", "ps6sg6be2lvl0yh8"}).Delete(&PhotoAlbum{}).Error)
			require.NoError(t, UnscopedDb().Model(AlbumFixtures.Pointer("christmas2030")).UpdateColumn("updated_at", AlbumFixtures.Get("christmas2030").UpdatedAt).Error)
			require.NoError(t, UnscopedDb().Model(PhotoFixtures.Pointer("19800101_000002_D640C559")).UpdateColumn("updated_at", PhotoFixtures.Get("19800101_000002_D640C559").UpdatedAt).Error)
			require.NoError(t, UnscopedDb().Model(PhotoFixtures.Pointer("Photo01")).UpdateColumn("updated_at", PhotoFixtures.Get("Photo01").UpdatedAt).Error)
		})

		var entries PhotoAlbums

		if err := Db().Where(
			"album_uid = ? AND photo_uid in (?)", "as6sg6bxpogaaba7",
			[]string{
				"ps6sg6be2lvl0yh7", "ps6sg6be2lvl0yh8",
			},
		).Find(&entries).Error; err != nil {
			t.Fatal(err)
		}

		if len(entries) < 2 {
			t.Fatal("at least one album entry expected")
		}

		var a Album
		if err := Db().Where("album_uid = ?", "as6sg6bxpogaaba7").Find(
			&a,
		).Error; err != nil {
			t.Fatal(err)
		}

		firstUpdatedAt := strings.Split(entries[0].UpdatedAt.String(), ".")[0]
		secondUpdatedAt := strings.Split(entries[1].UpdatedAt.String(), ".")[0]
		albumUpdatedAt := strings.Split(a.UpdatedAt.String(), ".")[0]

		assert.Truef(
			t, firstUpdatedAt <= albumUpdatedAt,
			"Expected the UpdatedAt field of an album to be updated when"+
				" new photos are added",
		)
		assert.Truef(
			t, secondUpdatedAt <= albumUpdatedAt,
			"Expected the UpdatedAt field of an album to be updated when"+
				" new photos are added",
		)
		assert.Equal(t, 2, len(added))
	})
	t.Run("NoUID", func(t *testing.T) {
		album := Album{}

		photo1 := PhotoFixtures.Get("19800101_000002_D640C559")
		photo2 := PhotoFixtures.Get("Photo01")
		photo3 := Photo{}
		photos := Photos{&photo1, &photo2, &photo3}

		added := album.AddPhotos(photos)

		assert.Equal(t, 0, len(added))
	})
}

// TestAlbum_RemovePhotos exercises the related album behavior.
func TestAlbum_RemovePhotos(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		album := Album{
			ID:         1000000,
			AlbumUID:   "as6sg6bxpogaaba7",
			AlbumSlug:  "test-slug",
			AlbumType:  AlbumManual,
			AlbumTitle: "Test Title",
		}
		removed := album.RemovePhotos([]string{"ps6sg6be2lvl0yh7", "ps6sg6be2lvl0yh8", "xxx"})
		t.Cleanup(func() {
			FlushAlbumCache()
			require.NoError(t, UnscopedDb().Delete(&PhotoAlbum{}, "album_uid = ? AND photo_uid in (?)", "as6sg6bxpogaaba7",
				[]string{
					"ps6sg6be2lvl0yh7", "ps6sg6be2lvl0yh8",
				}).Error)
			require.NoError(t, UnscopedDb().Model(AlbumFixtures.Pointer("christmas2030")).UpdateColumn("updated_at", AlbumFixtures.Get("christmas2030").UpdatedAt).Error)
			require.NoError(t, UnscopedDb().Model(PhotoFixtures.Pointer("19800101_000002_D640C559")).UpdateColumn("updated_at", PhotoFixtures.Get("19800101_000002_D640C559").UpdatedAt).Error)
			require.NoError(t, UnscopedDb().Model(PhotoFixtures.Pointer("Photo01")).UpdateColumn("updated_at", PhotoFixtures.Get("Photo01").UpdatedAt).Error)
		})

		var entries PhotoAlbums

		if err := Db().Where(
			"album_uid = ? AND photo_uid in (?)", "as6sg6bxpogaaba7",
			[]string{
				"ps6sg6be2lvl0yh7", "ps6sg6be2lvl0yh8",
			},
		).Find(&entries).Error; err != nil {
			t.Fatal(err)
		}

		if len(entries) < 2 {
			t.Error("at least one album entry expected")
		}

		var a Album
		if err := Db().Where("album_uid = ?", "as6sg6bxpogaaba7").Find(
			&a,
		).Error; err != nil {
			t.Fatal(err)
		}

		first_photo_updatedAt := strings.Split(entries[0].UpdatedAt.String(), ".")[0]
		second_photo_updatedAt := strings.Split(entries[1].UpdatedAt.String(), ".")[0]
		album_updatedAt := strings.Split(a.UpdatedAt.String(), ".")[0]

		assert.Truef(
			t, first_photo_updatedAt <= album_updatedAt,
			"Expected the UpdatedAt field of an album to be updated when"+
				" photos are removed",
		)
		assert.Truef(
			t, second_photo_updatedAt <= album_updatedAt,
			"Expected the UpdatedAt field of an album to be updated when"+
				" photos are removed",
		)

		assert.Equal(t, 2, len(removed))
	})
	t.Run("NoUID", func(t *testing.T) {
		album := Album{}

		added := album.RemovePhotos([]string{"ps6sg6be2lvl0yh7", "ps6sg6be2lvl0yh8"})

		assert.Equal(t, 0, len(added))
	})
}

// TestAlbum_Links exercises the related album behavior.
func TestAlbum_Links(t *testing.T) {
	t.Run("OneResult", func(t *testing.T) {
		album := AlbumFixtures.Get("christmas2030")
		links := album.Links()
		assert.Equal(t, "4jxf3jfn2k", links[0].LinkToken)
	})
}

func TestFindAlbum_TitleLiteral(t *testing.T) {
	suffix := rnd.Base36(6)
	album := NewAlbum("Like TripX"+suffix, AlbumManual)
	require.NoError(t, album.Create())
	t.Cleanup(func() {
		_ = UnscopedDb().Delete(album).Error
		FlushAlbumCache()
	})

	t.Run("Wildcard", func(t *testing.T) {
		assert.Nil(t, FindAlbum(Album{AlbumType: AlbumManual, AlbumSlug: UnknownSlug, AlbumTitle: "Like Trip_" + suffix}))
		assert.Nil(t, FindAlbum(Album{AlbumType: AlbumManual, AlbumSlug: UnknownSlug, AlbumTitle: "Like Trip%"}))
	})
	t.Run("Exact", func(t *testing.T) {
		if found := FindAlbum(Album{AlbumType: AlbumManual, AlbumSlug: UnknownSlug, AlbumTitle: "like tripx" + suffix}); assert.NotNil(t, found) {
			assert.Equal(t, album.AlbumUID, found.AlbumUID)
		}
	})
}

func TestAlbum_normalizeOrder(t *testing.T) {
	for in, out := range map[string]string{
		"":                      "",
		"oldest":                "newest-desc",
		"newest":                "newest",
		"newest-asc":            "newest",
		"name_reverse":          "name-desc",
		"title-desc":            "title-desc",
		"Added":                 "added",
		strings.Repeat("Ⱥ", 16): strings.Repeat("Ⱥ", 16),
	} {
		m := Album{AlbumOrder: in}
		m.normalizeOrder()
		assert.Equal(t, out, m.AlbumOrder, in)
	}
}

func TestAlbum_SaveFormOrder(t *testing.T) {
	album := NewAlbum("Order Suffix Test", AlbumManual)
	require.NoError(t, album.Save())
	t.Cleanup(func() { _ = album.DeletePermanently() })

	frm, err := form.NewAlbum(Album{AlbumTitle: album.AlbumTitle, AlbumOrder: "oldest"})
	require.NoError(t, err)
	require.NoError(t, album.SaveForm(frm))

	found := FindAlbum(Album{AlbumUID: album.AlbumUID})
	require.NotNil(t, found)
	assert.Equal(t, "newest-desc", found.AlbumOrder)

	t.Run("UnchangedLegacyOrder", func(t *testing.T) {
		require.NoError(t, UnscopedDb().Model(found).UpdateColumn("album_order", "name_reverse").Error)
		found.AlbumOrder = "name_reverse"

		frm, err := form.NewAlbum(Album{AlbumTitle: "Order Suffix Test Renamed", AlbumOrder: "name_reverse"})
		require.NoError(t, err)
		require.NoError(t, found.SaveForm(frm))

		assert.Equal(t, "name_reverse", FindAlbum(Album{AlbumUID: album.AlbumUID}).AlbumOrder)
	})
	t.Run("PickedNaturalSuffix", func(t *testing.T) {
		frm, err := form.NewAlbum(Album{AlbumTitle: "Order Suffix Test Renamed", AlbumOrder: "title-asc"})
		require.NoError(t, err)
		require.NoError(t, found.SaveForm(frm))

		assert.Equal(t, "title", FindAlbum(Album{AlbumUID: album.AlbumUID}).AlbumOrder)
	})
}
