package query

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/auth/acl"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/pkg/dsn"
	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestRegisteredUsers(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		users := RegisteredUsers()

		for _, user := range users {
			t.Logf("user: %v, %s, %s, %s", user.ID, user.UserUID, user.Username(), user.DisplayName)
			assert.NotEmpty(t, user.UserUID)
		}

		assert.GreaterOrEqual(t, len(users), 3)
	})
}

func TestCountUsersErr(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		count, err := CountUsersErr(true, true, nil, []string{"guest"})
		require.NoError(t, err)
		assert.Equal(t, CountUsers(true, true, nil, []string{"guest"}), count)
		assert.Greater(t, count, 0)
	})
	t.Run("Error", func(t *testing.T) {
		originalDb := entity.Db()
		require.NotNil(t, originalDb)

		// A users table without a role column makes the role filter fail.
		tempConn := &entity.DbConn{Driver: dsn.DriverSQLite3, Dsn: filepath.Join(t.TempDir(), "count-users.db")}
		require.NoError(t, tempConn.Db().Exec("CREATE TABLE auth_users (id INTEGER, user_name VARCHAR(255), can_login BOOLEAN, webdav BOOLEAN, deleted_at DATETIME)").Error)
		entity.SetDbProvider(tempConn)
		t.Cleanup(func() {
			entity.SetDbProvider(staticDbProvider{db: originalDb})
			tempConn.Close()
		})

		count, err := CountUsersErr(true, true, nil, []string{"guest"})
		assert.Error(t, err)
		assert.Zero(t, count)
		assert.Zero(t, CountUsers(true, true, nil, []string{"guest"}))
	})
}

func TestCountUsers(t *testing.T) {
	t.Run("All", func(t *testing.T) {
		assert.LessOrEqual(t, CountUsers(false, false, nil, nil), 14)
	})
	t.Run("Registered", func(t *testing.T) {
		assert.LessOrEqual(t, CountUsers(true, false, nil, nil), 12)
	})
	t.Run("Active", func(t *testing.T) {
		count := CountUsers(false, true, nil, nil)
		assert.LessOrEqual(t, count, 12)
		assert.Greater(t, count, 0)
	})
	t.Run("RegisteredActive", func(t *testing.T) {
		assert.LessOrEqual(t, CountUsers(true, true, nil, nil), 12)
	})
	t.Run("Admins", func(t *testing.T) {
		assert.LessOrEqual(t, CountUsers(true, true, []string{"admin"}, nil), 7)
	})
	t.Run("NoAdmins", func(t *testing.T) {
		assert.LessOrEqual(t, CountUsers(true, true, []string{}, []string{"admin"}), 5)
	})
	t.Run("NoAdminsUpperCase", func(t *testing.T) {
		assert.LessOrEqual(t, CountUsers(true, true, []string{}, []string{"ADMIN"}), 11)
	})
	t.Run("Guests", func(t *testing.T) {
		assert.LessOrEqual(t, CountUsers(true, true, []string{"guest"}, nil), 3)
	})
}

func TestUsers(t *testing.T) {
	t.Run("Default", func(t *testing.T) {
		if results, err := Users(0, 0, "", "", false); err != nil {
			t.Fatal(err)
		} else {
			assert.LessOrEqual(t, 2, len(results))
		}
	})
	t.Run("Limit", func(t *testing.T) {
		if results, err := Users(1, 0, "", "", false); err != nil {
			t.Fatal(err)
		} else {
			assert.LessOrEqual(t, 1, len(results))
		}
	})
	t.Run("Offset", func(t *testing.T) {
		if results, err := Users(2, 1, "", "", false); err != nil {
			t.Fatal(err)
		} else {
			assert.LessOrEqual(t, 2, len(results))
		}
	})
	t.Run("SearchAlice", func(t *testing.T) {
		if results, err := Users(100, 0, "", "alice", false); err != nil {
			t.Fatal(err)
		} else {
			assert.LessOrEqual(t, 1, len(results))
			if len(results) > 0 {
				assert.Equal(t, 5, results[0].ID)
				assert.Equal(t, "uqxetse3cy5eo9z2", results[0].UserUID)
				assert.Equal(t, "alice", results[0].UserName)
			}
		}
	})
	t.Run("SearchAliceUpper", func(t *testing.T) {
		if results, err := Users(100, 0, "", "ALICE", false); err != nil {
			t.Fatal(err)
		} else {
			assert.LessOrEqual(t, 1, len(results))
			if len(results) > 0 {
				assert.Equal(t, 5, results[0].ID)
				assert.Equal(t, "uqxetse3cy5eo9z2", results[0].UserUID)
				assert.Equal(t, "alice", results[0].UserName)
			}
		}
	})
	t.Run("SearchAliceByID", func(t *testing.T) {
		if results, err := Users(100, 0, "", "5", false); err != nil {
			t.Fatal(err)
		} else {
			assert.LessOrEqual(t, 1, len(results))
			if len(results) > 0 {
				assert.Equal(t, 5, results[0].ID)
				assert.Equal(t, "uqxetse3cy5eo9z2", results[0].UserUID)
				assert.Equal(t, "alice", results[0].UserName)
			}
		}
	})
	t.Run("SearchAliceByUID", func(t *testing.T) {
		if results, err := Users(100, 0, "", "uqxetse3cy5eo9z2", false); err != nil {
			t.Fatal(err)
		} else {
			assert.LessOrEqual(t, 1, len(results))
			if len(results) > 0 {
				assert.Equal(t, 5, results[0].ID)
				assert.Equal(t, "uqxetse3cy5eo9z2", results[0].UserUID)
				assert.Equal(t, "alice", results[0].UserName)
			}
		}
	})
	t.Run("SortByID", func(t *testing.T) {
		if results, err := Users(100, 0, "id", "all", false); err != nil {
			t.Fatal(err)
		} else {
			assert.LessOrEqual(t, 2, len(results))
		}
	})
	t.Run("SearchAliceSortByID", func(t *testing.T) {
		if results, err := Users(100, 0, "id", "alice", false); err != nil {
			t.Fatal(err)
		} else {
			assert.LessOrEqual(t, 1, len(results))
		}
	})
	t.Run("IncludeDeleted", func(t *testing.T) {
		if results, err := Users(0, 0, "", "deleted", true); err != nil {
			t.Fatal(err)
		} else {
			assert.LessOrEqual(t, 1, len(results))
			if len(results) > 0 {
				assert.Equal(t, 10000008, results[0].ID)
				assert.Equal(t, "deleted", results[0].UserName)
			}
		}
	})
	t.Run("ExcludeDeleted", func(t *testing.T) {
		if results, err := Users(0, 0, "", "deleted", false); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, 0, len(results))
		}
	})
}

// likeTestUsers creates two users named base+"_a" and base+"Xa" and removes them when the test ends.
func likeTestUsers(t *testing.T, base string) {
	t.Helper()

	for _, name := range []string{base + "_a", base + "Xa"} {
		u := entity.NewUser()
		u.UserName = name
		u.UserRole = acl.RoleUser.String()
		require.NoError(t, u.Create())
		t.Cleanup(func() { _ = entity.UnscopedDb().Delete(u).Error })
	}
}

func TestUsers_Literal(t *testing.T) {
	base := "zzl" + rnd.Base36(5)
	likeTestUsers(t, base)

	result, err := Users(100, 0, "", base+"_a", false)
	require.NoError(t, err)

	if assert.Len(t, result, 1) {
		assert.Equal(t, base+"_a", result[0].UserName)
	}
}

func TestUsers_SearchInput(t *testing.T) {
	// names returns the user names of the accounts the search finds.
	names := func(t *testing.T, search string) (result []string) {
		t.Helper()
		users, err := Users(1000, 0, "", search, false)
		require.NoError(t, err)

		for _, u := range users {
			result = append(result, u.UserName)
		}

		return result
	}

	t.Run("Name", func(t *testing.T) {
		found := names(t, " alice ")
		assert.Contains(t, found, "alice")
		assert.NotContains(t, found, "bob")
	})
	t.Run("Email", func(t *testing.T) {
		found := names(t, "alice@example.com")
		assert.Contains(t, found, "alice")
		assert.NotContains(t, found, "bob")
	})
	t.Run("RemovedBytes", func(t *testing.T) {
		found := names(t, "ali\x00ce\xff")
		assert.Contains(t, found, "alice")
		assert.NotContains(t, found, "bob")
	})
	t.Run("NothingUsableLeft", func(t *testing.T) {
		assert.NotEmpty(t, names(t, ""))
		assert.Empty(t, names(t, "\x00\xff"))
		assert.Empty(t, names(t, " \x00 "))
	})
	t.Run("LeadingWhitespaceBeyondBound", func(t *testing.T) {
		found := names(t, strings.Repeat(" ", 5000)+"alice")
		assert.Contains(t, found, "alice")
		assert.NotContains(t, found, "bob")
	})
}
