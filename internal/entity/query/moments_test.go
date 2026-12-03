package query

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dustin/go-humanize/english"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/txt"
)

// albumRowExists reports whether an album row with the given UID still exists.
func albumRowExists(uid string) bool {
	var n int64
	UnscopedDb().Model(&entity.Album{}).Where("album_uid = ?", uid).Count(&n)
	return n > 0
}

func TestMomentsTime(t *testing.T) {
	t.Run("PublicOnly", func(t *testing.T) {
		results, err := MomentsTime(1, true)

		if err != nil {
			t.Fatal(err)
		}
		if len(results) < 4 {
			t.Error("at least 4 results expected")
		}

		t.Logf("MomentsTime %+v", results)

		for _, moment := range results {
			t.Logf("Title: %s", moment.Title())
			t.Logf("Slug: %s", moment.Slug())
			t.Logf("Title Slug: %s", moment.TitleSlug())

			assert.Len(t, moment.Country, 0)
			assert.GreaterOrEqual(t, moment.Year, 1990)
			assert.LessOrEqual(t, moment.Year, 2800)
			assert.GreaterOrEqual(t, moment.Month, 1)
			assert.LessOrEqual(t, moment.Month, 12)
			assert.GreaterOrEqual(t, moment.PhotoCount, 1)
			assert.Regexp(t, "[a-zA-Z]+ [0-9]+", moment.Title())
			assert.Regexp(t, "[a-z]+\\-[0-9]+", moment.Slug())
			assert.Regexp(t, "[a-z]+\\-[0-9]+", moment.TitleSlug())
		}
	})
	t.Run("IncludePrivate", func(t *testing.T) {
		results, err := MomentsTime(1, false)

		if err != nil {
			t.Fatal(err)
		}
		if len(results) < 4 {
			t.Error("at least 4 results expected")
		}

		t.Logf("MomentsTime %+v", results)

		for _, moment := range results {
			t.Logf("Title: %s", moment.Title())
			t.Logf("Slug: %s", moment.Slug())
			t.Logf("Title Slug: %s", moment.TitleSlug())

			assert.Len(t, moment.Country, 0)
			assert.GreaterOrEqual(t, moment.Year, 1990)
			assert.LessOrEqual(t, moment.Year, 2800)
			assert.GreaterOrEqual(t, moment.Month, 1)
			assert.LessOrEqual(t, moment.Month, 12)
			assert.GreaterOrEqual(t, moment.PhotoCount, 1)
			assert.Regexp(t, "[a-zA-Z]+ [0-9]+", moment.Title())
			assert.Regexp(t, "[a-z]+\\-[0-9]+", moment.Slug())
			assert.Regexp(t, "[a-z]+\\-[0-9]+", moment.TitleSlug())
		}
	})
}

func TestMomentsCountries(t *testing.T) {
	t.Run("PublicOnly", func(t *testing.T) {
		results, err := MomentsCountries(1, true)

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("MomentsCountries %+v", results)

		if len(results) < 1 {
			t.Error("at least one result expected")
		}

		for _, moment := range results {
			t.Logf("Title: %s", moment.Title())
			t.Logf("Slug: %s", moment.Slug())
			t.Logf("Title Slug: %s", moment.TitleSlug())

			assert.Len(t, moment.Country, 2)
			assert.GreaterOrEqual(t, moment.Year, 1990)
			assert.LessOrEqual(t, moment.Year, 2800)
			assert.Equal(t, moment.Month, 0)
			assert.GreaterOrEqual(t, moment.PhotoCount, 1)
			assert.Regexp(t, "[ \\&a-zA-Z0-9]+", moment.Title())
			assert.Regexp(t, "[\\-a-z0-9]+", moment.Slug())
			assert.Regexp(t, "[\\-a-z0-9]+", moment.TitleSlug())
		}
	})
	t.Run("IncludePrivate", func(t *testing.T) {
		results, err := MomentsCountries(1, false)

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("MomentsCountries %+v", results)

		if len(results) < 1 {
			t.Error("at least one result expected")
		}

		for _, moment := range results {
			t.Logf("Title: %s", moment.Title())
			t.Logf("Slug: %s", moment.Slug())
			t.Logf("Title Slug: %s", moment.TitleSlug())

			assert.Len(t, moment.Country, 2)
			assert.GreaterOrEqual(t, moment.Year, 1990)
			assert.LessOrEqual(t, moment.Year, 2800)
			assert.Equal(t, moment.Month, 0)
			assert.GreaterOrEqual(t, moment.PhotoCount, 1)
			assert.Regexp(t, "[ \\&a-zA-Z0-9]+", moment.Title())
			assert.Regexp(t, "[\\-a-z0-9]+", moment.Slug())
			assert.Regexp(t, "[\\-a-z0-9]+", moment.TitleSlug())
		}
	})
}

func TestMomentsStates(t *testing.T) {
	t.Run("PublicOnly", func(t *testing.T) {
		results, err := MomentsStates(1, true)

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("MomentsStates %+v", results)

		if len(results) < 1 {
			t.Error("at least one result expected")
		}

		for _, moment := range results {
			t.Logf("Title: %s", moment.Title())
			t.Logf("Slug: %s", moment.Slug())
			t.Logf("Title Slug: %s", moment.TitleSlug())

			assert.Len(t, moment.Country, 2)
			assert.NotEmpty(t, moment.State)
			assert.Equal(t, moment.Year, 0)
			assert.Equal(t, moment.Month, 0)
			assert.GreaterOrEqual(t, moment.PhotoCount, 1)
			assert.Regexp(t, "[ \\&a-zA-Z0-9]+", moment.Title())
			assert.Regexp(t, "[\\-a-z0-9]+", moment.Slug())
			assert.Regexp(t, "[\\-a-z0-9]+", moment.TitleSlug())
		}
	})
	t.Run("IncludePrivate", func(t *testing.T) {
		results, err := MomentsStates(1, false)

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("MomentsStates %+v", results)

		if len(results) < 1 {
			t.Error("at least one result expected")
		}

		for _, moment := range results {
			t.Logf("Title: %s", moment.Title())
			t.Logf("Slug: %s", moment.Slug())
			t.Logf("Title Slug: %s", moment.TitleSlug())

			assert.Len(t, moment.Country, 2)
			assert.NotEmpty(t, moment.State)
			assert.Equal(t, moment.Year, 0)
			assert.Equal(t, moment.Month, 0)
			assert.GreaterOrEqual(t, moment.PhotoCount, 1)
			assert.Regexp(t, "[ \\&a-zA-Z0-9]+", moment.Title())
			assert.Regexp(t, "[\\-a-z0-9]+", moment.Slug())
			assert.Regexp(t, "[\\-a-z0-9]+", moment.TitleSlug())
		}
	})
}

func TestMomentsCategories(t *testing.T) {
	t.Run("PublicOnly", func(t *testing.T) {
		results, err := MomentsLabels(1, true)

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("MomentsLabels %+v", results)

		if len(results) < 1 {
			t.Error("at least one result expected")
		}

		for _, moment := range results {
			t.Logf("Title: %s", moment.Title())
			t.Logf("Slug: %s", moment.Slug())
			t.Logf("Title Slug: %s", moment.TitleSlug())

			assert.NotEmpty(t, moment.Label)
			assert.Empty(t, moment.Country)
			assert.Empty(t, moment.State)
			assert.Equal(t, moment.Year, 0)
			assert.Equal(t, moment.Month, 0)
			assert.GreaterOrEqual(t, moment.PhotoCount, 1)
			assert.Regexp(t, "[ \\&a-zA-Z0-9]+", moment.Title())
			assert.Regexp(t, "[\\-a-z0-9]+", moment.Slug())
			assert.Regexp(t, "[\\-a-z0-9]+", moment.TitleSlug())
		}
	})
	t.Run("IncludePrivate", func(t *testing.T) {
		results, err := MomentsLabels(1, false)

		if err != nil {
			t.Fatal(err)
		}

		t.Logf("MomentsLabels %+v", results)

		if len(results) < 1 {
			t.Error("at least one result expected")
		}

		for _, moment := range results {
			t.Logf("Title: %s", moment.Title())
			t.Logf("Slug: %s", moment.Slug())
			t.Logf("Title Slug: %s", moment.TitleSlug())

			assert.NotEmpty(t, moment.Label)
			assert.Empty(t, moment.Country)
			assert.Empty(t, moment.State)
			assert.Equal(t, moment.Year, 0)
			assert.Equal(t, moment.Month, 0)
			assert.GreaterOrEqual(t, moment.PhotoCount, 1)
			assert.Regexp(t, "[ \\&a-zA-Z0-9]+", moment.Title())
			assert.Regexp(t, "[\\-a-z0-9]+", moment.Slug())
			assert.Regexp(t, "[\\-a-z0-9]+", moment.TitleSlug())
		}
	})
}

func TestMoment_Title(t *testing.T) {
	t.Run("Country", func(t *testing.T) {
		moment := Moment{
			Label:      "",
			Country:    "de",
			State:      "",
			Year:       0,
			Month:      0,
			PhotoCount: 0,
		}

		assert.Equal(t, "Germany", moment.Title())
	})
	t.Run("CountryName", func(t *testing.T) {
		moment := Moment{
			Label:      "",
			Country:    "de",
			State:      "",
			Year:       1800,
			Month:      0,
			PhotoCount: 0,
		}

		assert.Equal(t, "Germany", moment.Title())
	})
	t.Run("CountryAndYear", func(t *testing.T) {
		moment := Moment{
			Label:      "",
			Country:    "de",
			State:      "",
			Year:       2010,
			Month:      0,
			PhotoCount: 0,
		}

		assert.Equal(t, "Germany 2010", moment.Title())
	})
	t.Run("CountryStateAndYear", func(t *testing.T) {
		moment := Moment{
			Label:      "",
			Country:    "de",
			State:      "Pfalz",
			Year:       2010,
			Month:      0,
			PhotoCount: 0,
		}

		assert.Equal(t, "Pfalz / 2010", moment.Title())
	})
	t.Run("StateCountryMonthAndYear", func(t *testing.T) {
		moment := Moment{
			Label:      "",
			Country:    "de",
			State:      "Pfalz",
			Year:       2010,
			Month:      12,
			PhotoCount: 0,
		}

		assert.Equal(t, "Pfalz / December 2010", moment.Title())
	})
	t.Run("Month", func(t *testing.T) {
		moment := Moment{
			Label:      "",
			Country:    "",
			State:      "",
			Year:       0,
			Month:      12,
			PhotoCount: 0,
		}

		assert.Equal(t, "December", moment.Title())
	})
}

func TestRemoveDuplicateMoments(t *testing.T) {
	t.Run("Ok", func(t *testing.T) {
		if removed, err := RemoveDuplicateMoments(); err != nil {
			t.Fatal(err)
		} else {
			t.Cleanup(func() {
				require.NoError(t, UnscopedDb().Save(entity.AlbumFixtures.Pointer("california-duplicate-1")).Error)
				require.NoError(t, UnscopedDb().Save(entity.AlbumFixtures.Pointer("california-duplicate-2")).Error)
			})
			t.Logf("moments: removed %s", english.Plural(removed, "duplicate", "duplicates"))

			assert.GreaterOrEqual(t, removed, 2)
		}
	})
	t.Run("KeepsLongAsciiSiblings", func(t *testing.T) {
		unique := txt.Slug(time.Now().UTC().Format(time.RFC3339Nano))
		base := "pictures/Ferie 2008 Mellomeuropa/Galleri-konvertert/bilder/" + unique + "/"
		pathA := base + "01 Praha, Dresden, Wroclaw"
		pathB := base + "02 Wroclaw, Auschwitz"

		albumA := entity.NewFolderAlbum("01 Praha, Dresden, Wroclaw", pathA, `path:"`+pathA+`" public:true`)
		if albumA == nil {
			t.Fatal("expected albumA")
		}
		if err := albumA.Create(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = albumA.DeletePermanently() })

		albumB := entity.NewFolderAlbum("02 Wroclaw, Auschwitz", pathB, `path:"`+pathB+`" public:true`)
		if albumB == nil {
			t.Fatal("expected albumB")
		}
		if err := albumB.Create(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = albumB.DeletePermanently() })

		assert.NotEqual(t, albumA.AlbumSlug, albumB.AlbumSlug)

		if _, err := RemoveDuplicateMoments(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Save(entity.AlbumFixtures.Pointer("california-duplicate-1")).Error)
			require.NoError(t, UnscopedDb().Save(entity.AlbumFixtures.Pointer("california-duplicate-2")).Error)
		})

		assert.NotNil(t, entity.FindFolderAlbum(pathA), "albumA should survive RemoveDuplicateMoments")
		assert.NotNil(t, entity.FindFolderAlbum(pathB), "albumB should survive RemoveDuplicateMoments")
	})
	t.Run("KeepsSlugCollidingSiblings", func(t *testing.T) {
		// Two legacy emoji sibling folders collapse to the same slug because slug.Make
		// drops the emoji ("base/🪞" and "base/🎃" both slug to "base"). album_slug is
		// VARBINARY, so the slugs match byte-exact and the pair looks like a duplicate.
		// The HEX(album_path) guard keeps the byte-distinct paths from being deleted.
		base := "emoji-moments-" + txt.Slug(time.Now().UTC().Format(time.RFC3339Nano))
		pathMirror := base + "/🪞"
		pathPumpkin := base + "/🎃"
		sharedSlug := txt.Clip(base, txt.ClipSlug)

		albumMirror := &entity.Album{AlbumType: entity.AlbumFolder, AlbumSlug: sharedSlug, AlbumPath: pathMirror, AlbumFilter: `path:"` + pathMirror + `" public:true`}
		albumMirror.SetTitle("🪞")
		if err := albumMirror.Create(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = albumMirror.DeletePermanently() })

		albumPumpkin := &entity.Album{AlbumType: entity.AlbumFolder, AlbumSlug: sharedSlug, AlbumPath: pathPumpkin, AlbumFilter: `path:"` + pathPumpkin + `" public:true`}
		albumPumpkin.SetTitle("🎃")
		if err := albumPumpkin.Create(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = albumPumpkin.DeletePermanently() })

		assert.Equal(t, albumMirror.AlbumSlug, albumPumpkin.AlbumSlug)

		if _, err := RemoveDuplicateMoments(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Save(entity.AlbumFixtures.Pointer("california-duplicate-1")).Error)
			require.NoError(t, UnscopedDb().Save(entity.AlbumFixtures.Pointer("california-duplicate-2")).Error)
		})

		assert.NotNil(t, entity.FindFolderAlbum(pathMirror), "mirror album should survive RemoveDuplicateMoments")
		assert.NotNil(t, entity.FindFolderAlbum(pathPumpkin), "pumpkin album should survive RemoveDuplicateMoments")
	})
	t.Run("KeepsSlugCollidingLegacyFoldersWithoutPath", func(t *testing.T) {
		// Regression for #5614: folder albums indexed before album_path was persisted have
		// an empty path and a plain-truncated, collision-prone slug. Distinct deep folders
		// that share that truncated slug must not be treated as duplicates of each other.
		unique := txt.Slug(time.Now().UTC().Format(time.RFC3339Nano))
		base := "pictures/" + strings.Repeat("ferie-2008-mellomeuropa/", 4) + "galleri-" + unique + "/"
		pathA := base + "01 Praha, Dresden, Wroclaw"
		pathB := base + "09 Praha"
		sharedSlug := txt.Clip(txt.Slug(pathA), txt.ClipSlug)
		assert.Equal(t, sharedSlug, txt.Clip(txt.Slug(pathB), txt.ClipSlug), "precondition: legacy slugs collide")

		albumA := &entity.Album{AlbumType: entity.AlbumFolder, AlbumSlug: sharedSlug, AlbumPath: "", AlbumFilter: `path:"` + pathA + `" public:true`}
		albumA.SetTitle("01 Praha, Dresden, Wroclaw")
		if err := albumA.Create(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = albumA.DeletePermanently() })

		albumB := &entity.Album{AlbumType: entity.AlbumFolder, AlbumSlug: sharedSlug, AlbumPath: "", AlbumFilter: `path:"` + pathB + `" public:true`}
		albumB.SetTitle("09 Praha")
		if err := albumB.Create(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = albumB.DeletePermanently() })

		assert.Equal(t, albumA.AlbumSlug, albumB.AlbumSlug)
		assert.NotEqual(t, albumA.AlbumFilter, albumB.AlbumFilter)

		if _, err := RemoveDuplicateMoments(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Save(entity.AlbumFixtures.Pointer("california-duplicate-1")).Error)
			require.NoError(t, UnscopedDb().Save(entity.AlbumFixtures.Pointer("california-duplicate-2")).Error)
		})

		assert.True(t, albumRowExists(albumA.AlbumUID), "albumA should survive RemoveDuplicateMoments")
		assert.True(t, albumRowExists(albumB.AlbumUID), "albumB should survive RemoveDuplicateMoments")
	})
	t.Run("RemovesDuplicateFolderWithSameFilter", func(t *testing.T) {
		// A genuine duplicate folder album (identical serialized path) must still be removed.
		unique := txt.Slug(time.Now().UTC().Format(time.RFC3339Nano))
		path := "pictures/duplicate-folder-" + unique
		filter := `path:"` + path + `" public:true`

		first := &entity.Album{AlbumType: entity.AlbumFolder, AlbumSlug: txt.SlugUnique(path), AlbumPath: path, AlbumFilter: filter}
		first.SetTitle("Duplicate Folder")
		if err := first.Create(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = first.DeletePermanently() })

		second := &entity.Album{AlbumType: entity.AlbumFolder, AlbumSlug: txt.SlugUnique(path), AlbumPath: path, AlbumFilter: filter}
		second.SetTitle("Duplicate Folder")
		if err := second.Create(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = second.DeletePermanently() })

		if _, err := RemoveDuplicateMoments(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Save(entity.AlbumFixtures.Pointer("california-duplicate-1")).Error)
			require.NoError(t, UnscopedDb().Save(entity.AlbumFixtures.Pointer("california-duplicate-2")).Error)
		})

		remaining := 0
		if albumRowExists(first.AlbumUID) {
			remaining++
		}
		if albumRowExists(second.AlbumUID) {
			remaining++
		}
		assert.Equal(t, 1, remaining, "exactly one of the same-filter folder albums should remain")
	})
	t.Run("SharesAndPhotoLinks", func(t *testing.T) {
		slug := "duplicate-links-" + txt.Slug(time.Now().UTC().Format(time.RFC3339Nano))
		filter := "label:" + slug

		kept := &entity.Album{AlbumType: entity.AlbumMoment, AlbumSlug: slug, AlbumFilter: filter}
		kept.SetTitle("Duplicate Links")
		if err := kept.Create(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = kept.DeletePermanently() })

		duplicate := &entity.Album{AlbumType: entity.AlbumMoment, AlbumSlug: slug, AlbumFilter: filter}
		duplicate.SetTitle("Duplicate Links")
		if err := duplicate.Create(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = duplicate.DeletePermanently() })

		photoUID := entity.PhotoFixtures.Get("Photo01").PhotoUID
		linkUIDs := make(map[string]string, 2)

		for _, a := range []*entity.Album{kept, duplicate} {
			if err := UnscopedDb().Create(&entity.PhotoAlbum{PhotoUID: photoUID, AlbumUID: a.AlbumUID}).Error; err != nil {
				t.Fatal(err)
			}

			link := entity.NewLink(a.AlbumUID, false, false)
			if err := UnscopedDb().Create(&link).Error; err != nil {
				t.Fatal(err)
			}

			pw := entity.NewPassword(link.LinkUID, "LinkPassword123!", false)
			require.NoError(t, pw.Save())
			t.Cleanup(func() { UnscopedDb().Delete(&entity.Password{}, "uid = ?", link.LinkUID) })
			linkUIDs[a.AlbumUID] = link.LinkUID

			if err := entity.NewUserShare(entity.Admin.UserUID, a.AlbumUID, entity.PermView, nil).Create(); err != nil {
				t.Fatal(err)
			}
		}

		if _, err := RemoveDuplicateMoments(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			require.NoError(t, UnscopedDb().Save(entity.AlbumFixtures.Pointer("california-duplicate-1")).Error)
			require.NoError(t, UnscopedDb().Save(entity.AlbumFixtures.Pointer("california-duplicate-2")).Error)
		})

		links := func(albumUID string) (n int64) {
			UnscopedDb().Model(&entity.PhotoAlbum{}).Where("album_uid = ?", albumUID).Count(&n)
			return n
		}

		shares := func(albumUID string) (n int64) {
			var links, users int64
			UnscopedDb().Model(&entity.Link{}).Where("share_uid = ?", albumUID).Count(&links)
			UnscopedDb().Model(&entity.UserShare{}).Where("share_uid = ?", albumUID).Count(&users)
			return links + users
		}

		assert.False(t, albumRowExists(duplicate.AlbumUID), "the newer duplicate is removed")
		assert.Equal(t, int64(0), links(duplicate.AlbumUID), "with its photo links")
		assert.Equal(t, int64(0), shares(duplicate.AlbumUID), "and shares")
		assert.True(t, albumRowExists(kept.AlbumUID), "the older album is kept")
		assert.Equal(t, int64(1), links(kept.AlbumUID), "with its photo links")
		assert.Equal(t, int64(2), shares(kept.AlbumUID), "and shares")
		assert.Nil(t, entity.FindPassword(linkUIDs[duplicate.AlbumUID]), "the removed link's password is removed")
		assert.NotNil(t, entity.FindPassword(linkUIDs[kept.AlbumUID]), "the kept link's password is kept")
		assert.NotNil(t, entity.FindPassword(entity.UserFixtures.Pointer("alice").UserUID), "user passwords are kept")
	})
	t.Run("RollsBack", func(t *testing.T) {
		slug := "duplicate-rollback-" + txt.Slug(time.Now().UTC().Format(time.RFC3339Nano))
		filter := "label:" + slug

		kept := &entity.Album{AlbumType: entity.AlbumMoment, AlbumSlug: slug, AlbumFilter: filter}
		kept.SetTitle("Duplicate Rollback")
		require.NoError(t, kept.Create())
		t.Cleanup(func() { _ = kept.DeletePermanently() })

		duplicate := &entity.Album{AlbumType: entity.AlbumMoment, AlbumSlug: slug, AlbumFilter: filter}
		duplicate.SetTitle("Duplicate Rollback")
		require.NoError(t, duplicate.Create())
		t.Cleanup(func() { _ = duplicate.DeletePermanently() })

		photoUID := entity.PhotoFixtures.Get("Photo01").PhotoUID
		require.NoError(t, UnscopedDb().Create(&entity.PhotoAlbum{PhotoUID: photoUID, AlbumUID: duplicate.AlbumUID}).Error)
		t.Cleanup(func() { UnscopedDb().Where("album_uid = ?", duplicate.AlbumUID).Delete(&entity.PhotoAlbum{}) })
		link := entity.NewLink(duplicate.AlbumUID, false, false)
		require.NoError(t, UnscopedDb().Create(&link).Error)
		t.Cleanup(func() { UnscopedDb().Where("share_uid = ?", duplicate.AlbumUID).Delete(&entity.Link{}) })
		pw := entity.NewPassword(link.LinkUID, "LinkPassword123!", false)
		require.NoError(t, pw.Save())
		t.Cleanup(func() { UnscopedDb().Delete(&entity.Password{}, "uid = ?", link.LinkUID) })
		require.NoError(t, entity.NewUserShare(entity.Admin.UserUID, duplicate.AlbumUID, entity.PermView, nil).Create())
		t.Cleanup(func() { UnscopedDb().Where("share_uid = ?", duplicate.AlbumUID).Delete(&entity.UserShare{}) })

		// The last statement fails, so the statements before it must be rolled back.
		require.NoError(t, entity.Db().Callback().Raw().Before("gorm:raw").Register("test:moments-rollback", func(tx *gorm.DB) {
			if strings.HasPrefix(tx.Statement.SQL.String(), "DELETE FROM photos_albums") {
				_ = tx.AddError(errors.New("test photo link failure"))
			}
		}))
		t.Cleanup(func() { _ = entity.Db().Callback().Raw().Remove("test:moments-rollback") })

		_, err := RemoveDuplicateMoments()
		require.ErrorContains(t, err, "test photo link failure")
		_ = entity.Db().Callback().Raw().Remove("test:moments-rollback")

		// The album, link and user share deletes ran before the failure.
		assert.True(t, albumRowExists(duplicate.AlbumUID), "the duplicate is kept")
		var n int64
		require.NoError(t, UnscopedDb().Model(&entity.Link{}).Where("share_uid = ?", duplicate.AlbumUID).Count(&n).Error)
		assert.Equal(t, int64(1), n, "with its link")
		require.NoError(t, UnscopedDb().Model(&entity.UserShare{}).Where("share_uid = ?", duplicate.AlbumUID).Count(&n).Error)
		assert.Equal(t, int64(1), n, "and its user share")
		assert.NotNil(t, entity.FindPassword(link.LinkUID), "and its link's password")
	})
}

// TestMomentsLabels_Threshold pins that the threshold applies to the photos counted by the query, not to
// the stored label count. Only SQLite resolved the old HAVING alias to the stored count, so the test cannot
// fail on MariaDB.
func TestMomentsLabels_Threshold(t *testing.T) {
	const threshold = 500
	const slug = "botanical-garden"

	photo := entity.Photo{}
	if err := UnscopedDb().Where("photo_quality >= 3 AND photo_private = FALSE AND deleted_at IS NULL").
		Order("id").First(&photo).Error; err != nil {
		t.Fatal(err)
	}

	existing := entity.Label{}
	existed := UnscopedDb().Where("label_slug = ?", slug).First(&existing).Error == nil

	label := entity.FirstOrCreateLabel(entity.NewLabel("Botanical Garden", 0))
	if label == nil {
		t.Fatal("label must not be nil")
	}

	t.Cleanup(func() {
		_ = UnscopedDb().Where("photo_id = ? AND label_id = ?", photo.ID, label.ID).Delete(&entity.PhotoLabel{}).Error

		if existed {
			_ = UnscopedDb().Model(&entity.Label{}).Where("id = ?", label.ID).UpdateColumn("photo_count", existing.PhotoCount).Error
		} else {
			_ = UnscopedDb().Unscoped().Where("id = ?", label.ID).Delete(&entity.Label{}).Error
		}

		entity.FlushLabelCache()
	})

	if err := UnscopedDb().Model(&entity.Label{}).Where("id = ?", label.ID).
		UpdateColumn("photo_count", threshold*2).Error; err != nil {
		t.Fatal(err)
	}

	link := entity.NewPhotoLabel(photo.ID, label.ID, 10, entity.SrcManual)
	if err := UnscopedDb().Create(link).Error; err != nil {
		t.Fatal(err)
	}

	results, err := MomentsLabels(threshold, false)

	if err != nil {
		t.Fatal(err)
	}

	for _, m := range results {
		assert.GreaterOrEqual(t, m.PhotoCount, threshold, m.Label)
		assert.NotEqual(t, MomentLabelsFilter(slug), m.Label)
	}
}
