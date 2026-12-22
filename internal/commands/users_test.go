package commands

import (
	"testing"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUsersCommand(t *testing.T) {
	t.Run("AddModifyAndRemoveJohn", func(t *testing.T) {
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&entity.Password{}, "uid in (select user_uid from auth_users where user_name = ?)", "john.admin").Error)
			require.NoError(t, entity.UnscopedDb().Delete(&entity.User{}, "user_name = ?", "john.admin").Error)
		})

		// Add John
		// Run command with test context.
		output, err := RunWithTestContext(UsersAddCommand, []string{"add", "--name=John", "--email=john@test.de", "--password=test1234", "--role=admin", "john.admin"})

		// Check command output for plausibility.
		// t.Logf(output)
		assert.NoError(t, err)
		assert.Empty(t, output)

		// Run command with test context.
		output2, err := RunWithTestContext(UsersShowCommand, []string{"show", "john.admin"})

		// t.Logf(output2)
		assert.NoError(t, err)
		assert.Contains(t, output2, "John")
		assert.Contains(t, output2, "admin")
		assert.Contains(t, output2, "john@test.de")

		// Modify John
		// Run command with test context.
		output3, err := RunWithTestContext(UsersModCommand, []string{"mod", "--name=Johnny", "--email=johnnny@test.de", "--password=test12345", "john.admin"})

		// Check command output for plausibility.
		// t.Logf(output3)
		assert.NoError(t, err)
		assert.Empty(t, output3)

		// Run command with test context.
		output4, err := RunWithTestContext(UsersShowCommand, []string{"show", "john.admin"})

		// t.Logf(output4)
		assert.NoError(t, err)
		assert.Contains(t, output4, "Johnny")
		assert.Contains(t, output4, "admin")
		assert.Contains(t, output4, "johnnny@test.de")
		assert.Contains(t, output4, "│ DeletedAt    │ <nil>")

		// Remove John
		// Run command with test context.
		output5, err := RunWithTestContext(UsersRemoveCommand, []string{"rm", "--yes", "john.admin"})

		// Check command output for plausibility.
		// t.Logf(output5)
		assert.NoError(t, err)
		assert.Empty(t, output5)

		// Run command with test context.
		output6, err := RunWithTestContext(UsersShowCommand, []string{"show", "john.admin"})

		// t.Logf(output6)
		assert.NoError(t, err)
		assert.Contains(t, output6, "Johnny")
		assert.Contains(t, output6, "admin")
		assert.Contains(t, output6, "johnnny@test.de")
		assert.Contains(t, output6, "│ DeletedAt    │ time.Date")
		assert.NotContains(t, output6, "│ DeletedAt    │ <nil>")
	})
}

func TestUserMCPFlag(t *testing.T) {
	t.Run("Help", func(t *testing.T) {
		flag := UserMCPFlag()
		assert.Equal(t, "mcp", flag.Name)
		assert.Contains(t, flag.String(), "--mcp=false disallows it")
	})
	t.Run("NoDefault", func(t *testing.T) {
		// An absent flag keeps the stored value with users mod, so the help shows no default.
		assert.NotContains(t, UserMCPFlag().String(), "(default")
	})
}
