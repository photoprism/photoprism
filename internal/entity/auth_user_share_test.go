package entity

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/pkg/rnd"
)

func TestUserShares_Contains(t *testing.T) {
	t.Run("False", func(t *testing.T) {
		m := UserShares{UserShare{UserUID: "uqxetse3cy5eo9z2", ShareUID: "as6sg6bxpogaaba9"}}
		assert.False(t, m.Contains("as6sg6bxpogaaxxx"))
	})
	t.Run("True", func(t *testing.T) {
		m := UserShares{UserShare{UserUID: "uqxetse3cy5eo9z2", ShareUID: "as6sg6bxpogaaba9"}}
		assert.True(t, m.Contains("as6sg6bxpogaaba9"))
	})
	t.Run("Empty", func(t *testing.T) {
		m := UserShares{}
		assert.False(t, m.Contains("as6sg6bxpogaaxxx"))
	})
}

func TestNewUserShare(t *testing.T) {
	expires := Now().Add(time.Hour * 48)
	m := NewUserShare(Admin.GetUID(), AlbumFixtures.Get("berlin-2019").AlbumUID, PermReact, &expires)

	assert.True(t, m.HasID())
	assert.True(t, rnd.IsRefID(m.RefID))
	assert.True(t, rnd.IsUID(m.UserUID, UserUID))
	assert.True(t, rnd.IsUID(m.ShareUID, AlbumUID))
	assert.Equal(t, PermReact, m.Perm)
	assert.Equal(t, expires, *m.ExpiresAt)
	assert.Equal(t, "", m.Comment)
	assert.Equal(t, "", m.LinkUID)
}

func TestPerm(t *testing.T) {
	assert.Equal(t, uint(0), PermDefault)
	assert.Equal(t, uint(1), PermNone)
	assert.Equal(t, uint(2), PermView)
	assert.Equal(t, uint(4), PermReact)
	assert.Equal(t, uint(8), PermComment)
	assert.Equal(t, uint(16), PermUpload)
	assert.Equal(t, uint(32), PermEdit)
	assert.Equal(t, uint(64), PermShare)
	assert.Equal(t, uint(128), PermAll)
}

func TestFindUserShare(t *testing.T) {
	t.Run("AliceAlbum", func(t *testing.T) {
		m := FindUserShare(UserShare{UserUID: "uqxetse3cy5eo9z2", ShareUID: "as6sg6bxpogaaba9"})

		expected := UserShareFixtures.Get("AliceAlbum")

		assert.NotNil(t, m)
		assert.True(t, m.HasID())
		assert.True(t, rnd.IsRefID(m.RefID))
		assert.True(t, rnd.IsUID(m.UserUID, UserUID))
		assert.True(t, rnd.IsUID(m.ShareUID, AlbumUID))
		assert.Equal(t, expected.Perm, m.Perm)
		assert.Equal(t, expected.ExpiresAt, m.ExpiresAt)
		assert.Equal(t, expected.Comment, m.Comment)
		assert.Equal(t, expected.LinkUID, m.LinkUID)
		assert.Equal(t, expected.UserUID, m.UserUID)
		assert.Equal(t, expected.ShareUID, m.ShareUID)
	})
	t.Run("Empty", func(t *testing.T) {
		m := FindUserShare(UserShare{})
		assert.Nil(t, m)
	})
}

func TestFindUserShares(t *testing.T) {
	t.Run("Order", func(t *testing.T) {
		userUid := rnd.GenerateUID(UserUID)
		for _, shareUid := range []string{"as6sg6bxpogaab99", "as6sg6bxpogaab11", "as6sg6bxpogaab55"} {
			require.NoError(t, UnscopedDb().Create(&UserShare{UserUID: userUid, ShareUID: shareUid, RefID: rnd.RefID(SharePrefix)}).Error)
		}
		t.Cleanup(func() { _ = UnscopedDb().Delete(&UserShare{}, "user_uid = ?", userUid).Error })

		found := FindUserShares(userUid)
		require.Len(t, found, 3)
		assert.Equal(t, []string{"as6sg6bxpogaab11", "as6sg6bxpogaab55", "as6sg6bxpogaab99"}, []string{found[0].ShareUID, found[1].ShareUID, found[2].ShareUID})
	})
	t.Run("Alice", func(t *testing.T) {
		found := FindUserShares(UserFixtures.Pointer("alice").GetUID())
		assert.NotNil(t, found)
		assert.Len(t, found, 1)

		m := found[0]
		expected := UserShareFixtures.Get("AliceAlbum")

		assert.NotNil(t, m)
		assert.True(t, m.HasID())
		assert.True(t, rnd.IsRefID(m.RefID))
		assert.True(t, rnd.IsUID(m.UserUID, UserUID))
		assert.True(t, rnd.IsUID(m.ShareUID, AlbumUID))
		assert.Equal(t, expected.Perm, m.Perm)
		assert.Equal(t, expected.ExpiresAt, m.ExpiresAt)
		assert.Equal(t, expected.Comment, m.Comment)
		assert.Equal(t, expected.LinkUID, m.LinkUID)
		assert.Equal(t, expected.UserUID, m.UserUID)
		assert.Equal(t, expected.ShareUID, m.ShareUID)
	})
	t.Run("InvalidUid", func(t *testing.T) {
		found := FindUserShares("123")
		assert.IsType(t, UserShares{}, found)
		assert.Empty(t, found)
	})
}

func TestUserShare_Create(t *testing.T) {
	m := UserShare{UserUID: "uqxc08w3d0ej2283", ShareUID: "as6sg6bxpogaaba7"}
	err := m.Create()

	if err != nil {
		t.Fatal(err)
	}
}

func TestUserShare_UpdateLink(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		m := UserShare{
			ShareUID: "as6sg6bxpogaaba9",
		}

		assert.Equal(t, "", m.LinkUID)
		assert.Equal(t, "", m.Comment)

		l := Link{
			LinkUID:  "ss62xpryd1ob8xxx",
			ShareUID: "as6sg6bxpogaaba9",
			Comment:  "Wedding",
		}
		err := m.UpdateLink(l)

		if err != nil {
			t.Fatal(err)
		}

		assert.Equal(t, "ss62xpryd1ob8xxx", m.LinkUID)
		assert.Equal(t, "Wedding", m.Comment)
	})
	t.Run("UidMismatch", func(t *testing.T) {
		m := UserShare{
			ShareUID: "as6sg6bxpogaaba9",
		}

		assert.Equal(t, "", m.LinkUID)
		assert.Equal(t, "", m.Comment)

		l := Link{
			LinkUID:  "ss62xpryd1ob8xxx",
			ShareUID: "as6sg6bxpogaaba8",
			Comment:  "Wedding",
		}
		err := m.UpdateLink(l)

		assert.Error(t, err)
		assert.Equal(t, "", m.LinkUID)
		assert.Equal(t, "", m.Comment)
	})
}

func TestUserShare_Expired(t *testing.T) {
	t.Run("NoExpiry", func(t *testing.T) {
		assert.False(t, (&UserShare{}).Expired())
	})
	t.Run("Nil", func(t *testing.T) {
		var m *UserShare
		assert.False(t, m.Expired())
	})
	t.Run("Future", func(t *testing.T) {
		expires := Now().Add(time.Hour)
		assert.False(t, (&UserShare{ExpiresAt: &expires}).Expired())
	})
	t.Run("Past", func(t *testing.T) {
		expires := Now().Add(-time.Hour)
		assert.True(t, (&UserShare{ExpiresAt: &expires}).Expired())
	})
}

func TestUserShare_IssuedBy(t *testing.T) {
	link := Link{LinkUID: "ss62xpryd1ob7gtf", ShareUID: "as6sg6bxpogaaba8"}

	t.Run("SameLink", func(t *testing.T) {
		assert.True(t, (&UserShare{LinkUID: link.LinkUID}).IssuedBy(link))
	})
	t.Run("OtherLink", func(t *testing.T) {
		assert.False(t, (&UserShare{LinkUID: "ss62xpryd1ob8gtf"}).IssuedBy(link))
	})
	t.Run("NoLink", func(t *testing.T) {
		assert.False(t, (&UserShare{}).IssuedBy(link))
	})
	t.Run("Nil", func(t *testing.T) {
		var m *UserShare
		assert.False(t, m.IssuedBy(link))
	})
	t.Run("Lapsed", func(t *testing.T) {
		expires := Now().Add(-time.Hour)
		assert.False(t, (&UserShare{LinkUID: link.LinkUID, ExpiresAt: &expires}).IssuedBy(link))
	})
}

func TestUserShares_ExpiredExcluded(t *testing.T) {
	past := Now().Add(-time.Hour)
	future := Now().Add(time.Hour)
	m := UserShares{
		{UserUID: "uqxetse3cy5eo9z2", ShareUID: "as6sg6bxpogaaba9", ExpiresAt: &past},
		{UserUID: "uqxetse3cy5eo9z2", ShareUID: "as6sg6bxpogaaba8", ExpiresAt: &future},
		{UserUID: "uqxetse3cy5eo9z2", ShareUID: "as6sg6bxpogaaba7"},
	}

	t.Run("ContainsSkipsLapsed", func(t *testing.T) {
		assert.False(t, m.Contains("as6sg6bxpogaaba9"))
		assert.True(t, m.Contains("as6sg6bxpogaaba8"))
		assert.True(t, m.Contains("as6sg6bxpogaaba7"))
	})
	t.Run("UIDsSkipsLapsed", func(t *testing.T) {
		assert.Equal(t, UIDs{"as6sg6bxpogaaba8", "as6sg6bxpogaaba7"}, m.UIDs())
	})
}
