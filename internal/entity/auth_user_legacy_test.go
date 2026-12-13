package entity

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/entity/legacy"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestFindLegacyUser(t *testing.T) {
	notFound := FindLegacyUser(Admin)
	assert.Nil(t, notFound)

	// t.Logf("Legacy Admin: %#v", notFound)

	if err := Db().AutoMigrate(&legacy.User{}); err != nil {
		log.Debugf("TestFindLegacyUser: %s (waiting 1s)", err.Error())

		time.Sleep(time.Second)

		if err = Db().AutoMigrate(&legacy.User{}); err != nil {
			log.Errorf("TestFindLegacyUser: failed migrating legacy.User")
			t.Error(err)
		}
	}

	legacyAdmin := legacy.Admin
	Db().Save(&legacyAdmin)

	found := FindLegacyUser(Admin)
	assert.NotNil(t, found)

	// t.Logf("Legacy Admin: %#v", found)

	if err := Db().Migrator().DropTable(&legacy.User{}); err != nil {
		log.Errorf("TestFindLegacyUser: failed dropping legacy.User")
		t.Error(err)
	}
}

func TestFindLegacyUsers(t *testing.T) {
	notFound := FindLegacyUsers("all")
	assert.Len(t, notFound, 0)

	// t.Logf("Legacy Users: %#v", notFound)

	if err := Db().AutoMigrate(&legacy.User{}); err != nil {
		log.Debugf("TestFindLegacyUser: %s (waiting 1s)", err.Error())

		time.Sleep(time.Second)

		if err = Db().AutoMigrate(&legacy.User{}); err != nil {
			log.Errorf("TestFindLegacyUser: failed migrating legacy.User")
			t.Error(err)
		}
	}

	legacyAdmin := legacy.Admin
	Db().Save(&legacyAdmin)

	found := FindLegacyUsers("all")

	assert.NotNil(t, found)
	assert.Len(t, found, 1)

	// t.Logf("Legacy Users: %#v", found)

	if err := Db().Migrator().DropTable(&legacy.User{}); err != nil {
		log.Errorf("TestFindLegacyUser: failed dropping legacy.User")
		t.Error(err)
	}
}

func TestFindLegacyUsers_Literal(t *testing.T) {
	require.NoError(t, Db().AutoMigrate(&legacy.User{}))
	t.Cleanup(func() { _ = Db().Migrator().DropTable(&legacy.User{}) })

	base := "zzl" + rnd.Base36(5)

	for _, name := range []string{base + "_a", base + "Xa"} {
		require.NoError(t, Db().Create(&legacy.User{UserUID: rnd.GenerateUID(UserUID), UserName: name}).Error)
	}

	found := FindLegacyUsers(base + "_a")

	if assert.Len(t, found, 1) {
		assert.Equal(t, base+"_a", found[0].UserName)
	}
}

func TestFindLegacyUser_NoTable(t *testing.T) {
	require.NoError(t, Db().Migrator().DropTable(&legacy.User{}))

	statements := countedStatements(t, func() {
		assert.Nil(t, FindLegacyUser(Admin))
		assert.Empty(t, FindLegacyUsers("all"))
	})

	// Without the legacy table, the lookups only check whether it exists.
	require.NotEmpty(t, statements)

	for _, s := range statements {
		assert.NotRegexp(t, "(?i)FROM [`\"]?users[`\"]?", s)
	}
}

func TestFindLegacyUsers_SearchInput(t *testing.T) {
	require.NoError(t, Db().AutoMigrate(&legacy.User{}))
	t.Cleanup(func() { _ = Db().Migrator().DropTable(&legacy.User{}) })

	base := "zzs" + rnd.Base36(5)
	decoy := "decoy" + rnd.Base36(5)

	// The second account is a decoy, so an unfiltered list cannot pass for a match.
	for _, name := range []string{base + "_a", decoy} {
		require.NoError(t, Db().Create(&legacy.User{UserUID: rnd.GenerateUID(UserUID), UserName: name, PrimaryEmail: name + "@example.com"}).Error)
	}

	// names returns the user names the search finds.
	names := func(search string) (result []string) {
		for _, u := range FindLegacyUsers(search) {
			result = append(result, u.UserName)
		}

		return result
	}

	t.Run("Empty", func(t *testing.T) {
		found := names("")
		assert.Contains(t, found, base+"_a")
		assert.Contains(t, found, decoy)
	})
	t.Run("Email", func(t *testing.T) {
		assert.Equal(t, []string{base + "_a"}, names(" "+base+"_a@example.com "))
	})
	t.Run("RemovedBytesKeepTheRest", func(t *testing.T) {
		assert.Equal(t, []string{base + "_a"}, names("zzs\x00"+base[3:]+"\xff"))
	})
	t.Run("NothingUsableLeft", func(t *testing.T) {
		for _, search := range []string{"\x00", "\xff\xfe", " \x00 "} {
			assert.Empty(t, names(search), "search %q", search)
		}
	})
}
