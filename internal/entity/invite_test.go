package entity

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInviteTableName(t *testing.T) {
	assert.Equal(t, "invites", Invite{}.TableName())
}

func TestNewInvite(t *testing.T) {
	inv, raw, err := NewInvite("as6sg6bxpogaaba9", "guest@example.com",
		time.Now().Add(48*time.Hour), "alice")
	require.NoError(t, err)
	require.NotNil(t, inv)
	assert.NotEmpty(t, inv.UID)
	assert.NotEmpty(t, inv.TokenHash)
	assert.NotEqual(t, raw, inv.TokenHash)
	assert.GreaterOrEqual(t, len(raw), 32)
	assert.Regexp(t, "^[a-z0-9]+$", raw)
	assert.False(t, inv.Expired())
	assert.False(t, inv.Used())
}

func TestNewInviteValidation(t *testing.T) {
	future := time.Now().Add(time.Hour)
	_, _, err := NewInvite("", "a@b.c", future, "x")
	assert.Error(t, err)
	_, _, err = NewInvite("as6sg6bxpogaaba9", "", future, "x")
	assert.Error(t, err)
	_, _, err = NewInvite("as6sg6bxpogaaba9", "not-an-email", future, "x")
	assert.Error(t, err)
}

func TestInviteExpired(t *testing.T) {
	inv, _, err := NewInvite("as6sg6bxpogaaba9", "a@b.c",
		time.Now().Add(-time.Hour), "x")
	require.NoError(t, err)
	assert.True(t, inv.Expired())
}

func TestInviteConsumeSingleUse(t *testing.T) {
	require.NoError(t, Db().AutoMigrate(&Invite{}))

	inv, raw, err := NewInvite("as6sg6bxpogaaba9", "once@example.com",
		time.Now().Add(time.Hour), "x")
	require.NoError(t, err)
	require.NoError(t, inv.Create())
	t.Cleanup(func() { assert.NoError(t, inv.Delete()) })

	found := FindInviteByToken(raw)
	require.NotNil(t, found)
	assert.Equal(t, inv.UID, found.UID)
	assert.Nil(t, FindInviteByToken("0123456789abcdef0123456789abcdef"))

	require.NoError(t, inv.Consume())
	assert.True(t, inv.Used())
	assert.Error(t, inv.Consume())
}
