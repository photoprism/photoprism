package entity

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func TestNewPassword(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "passwd", false)
		assert.Len(t, p.Hash, 60)
	})
	t.Run("EmptyPassword", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "", false)
		assert.Equal(t, "", p.Hash)
	})
}

func TestPassword_SetPassword(t *testing.T) {
	t.Run("Text", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "passwd", false)
		assert.Len(t, p.Hash, 60)
		assert.True(t, p.Valid("passwd"))
		assert.False(t, p.Valid("other"))

		if err := p.SetPassword("abcd", false); err != nil {
			t.Fatal(err)
		}

		assert.Len(t, p.Hash, 60)
		assert.True(t, p.Valid("abcd"))
		assert.False(t, p.Valid("other"))
	})
	t.Run("TooLong", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "hgfttrgkncgdhfkbvuvygvbekdjbrtugbnljbtruhogtgbotuhblenbhoyuhntyyhngytohrpnehotyihniy", false)

		err := p.SetPassword("hgfttrgkncgdhfkbvuvygvbekdjbrtugbnljbtruhogtgbotuhblenbhoyuhntyyhngytohrpnehotyihniy", false)

		assert.Error(t, err)
	})
	t.Run("TooShort", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "", false)

		err := p.SetPassword("", false)

		assert.Error(t, err)
	})
	t.Run("Hash", func(t *testing.T) {
		// A stored hash is accepted as is; the minimum cost keeps the comparisons below fast.
		p := NewPassword("urrwaxd19ldtz68x", "$2a$04$VPVNtdVM1FtICW/4/vf9kOACPvqZa0t9sHstnccPXR14.N.Dh/I1G", true)
		assert.Len(t, p.Hash, 60)
		assert.Equal(t, "$2a$04$VPVNtdVM1FtICW/4/vf9kOACPvqZa0t9sHstnccPXR14.N.Dh/I1G", p.Hash)
		assert.True(t, p.Valid("photoprism"))
		assert.False(t, p.Valid("$2a$04$VPVNtdVM1FtICW/4/vf9kOACPvqZa0t9sHstnccPXR14.N.Dh/I1G"))
		assert.False(t, p.Valid("other"))
	})
}

func TestPassword_Valid(t *testing.T) {
	t.Run("EmptyHash", func(t *testing.T) {
		p := Password{Hash: ""}
		assert.True(t, p.Empty())
		assert.False(t, p.Valid(""))
	})
	t.Run("EmptyPassword", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "", false)
		assert.True(t, p.Empty())
		assert.False(t, p.Valid(""))
	})
	t.Run("ShortPassword", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "passwd", false)
		assert.True(t, p.Valid("passwd"))
		assert.False(t, p.Valid("$2a$14$p3HKuLvrTuePG/pjXLJQseUnSeAVeVO2cy4b0.34KXsLPK8lkI92G"))
	})
	t.Run("LongPassword", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "photoprism", false)
		assert.True(t, p.Valid("photoprism"))
		assert.False(t, p.Valid("$2a$14$p3HKuLvrTuePG/pjXLJQseUnSeAVeVO2cy4b0.34KXsLPK8lkI92G"))
	})
}

func TestPassword_Invalid(t *testing.T) {
	t.Run("EmptyHash", func(t *testing.T) {
		p := Password{Hash: ""}
		assert.True(t, p.Empty())
		assert.True(t, p.Invalid(""))
	})
	t.Run("EmptyPassword", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "", false)
		assert.True(t, p.Empty())
		assert.True(t, p.Invalid(""))
	})
	t.Run("ShortPassword", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "passwd", false)
		assert.True(t, p.Invalid("$2a$14$p3HKuLvrTuePG/pjXLJQseUnSeAVeVO2cy4b0.34KXsLPK8lkI92G"))
		assert.False(t, p.Invalid("passwd"))
	})
	t.Run("LongPassword", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "photoprism", false)
		assert.True(t, p.Invalid("$2a$14$p3HKuLvrTuePG/pjXLJQseUnSeAVeVO2cy4b0.34KXsLPK8lkI92G"))
		assert.False(t, p.Invalid("photoprism"))
	})
}

func TestPassword_Create(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		p := Password{UID: "uriku0138hqql4bz"}

		err := p.Create()

		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(&p).Error) })
	})
}

func TestFindPassword(t *testing.T) {
	t.Run("NotFound", func(t *testing.T) {
		r := FindPassword("xxx")
		assert.Nil(t, r)
	})
	t.Run("Exists", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "passwd", false)
		if err := p.Save(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { require.NoError(t, UnscopedDb().Delete(&p).Error) })
		r := FindPassword("urrwaxd19ldtz68x")
		assert.NotEmpty(t, r)
	})
	t.Run("Alice", func(t *testing.T) {
		if p := FindPassword("uqxetse3cy5eo9z2"); p == nil {
			t.Fatal("password not found")
		} else {
			assert.False(t, p.Invalid("Alice123!"))
		}
	})
	t.Run("Bob", func(t *testing.T) {
		if p := FindPassword("uqxc08w3d0ej2283"); p == nil {
			t.Fatal("password not found")
		} else {
			assert.False(t, p.Invalid("Bobbob123!"))
		}
	})
}

// passwordCostAtInit is DefaultPasswordCost as initialized, before init lowers it for tests.
var passwordCostAtInit = DefaultPasswordCost

func TestPasswordCost(t *testing.T) {
	t.Run("Production", func(t *testing.T) {
		assert.Equal(t, PasswordCost, passwordCost(false))
	})
	t.Run("Test", func(t *testing.T) {
		assert.Equal(t, bcrypt.MinCost, passwordCost(true))
	})
}

func TestPassword_Cost(t *testing.T) {
	t.Run("ProductionCost", func(t *testing.T) {
		assert.Equal(t, 12, PasswordCost)
		assert.Equal(t, PasswordCost, passwordCostAtInit)
	})
	t.Run("DefaultPasswordCost", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "photoprism", false)
		if cost, err := p.Cost(); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, DefaultPasswordCost, cost)
		}
	})
	t.Run("PasswordCost14", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "$2a$14$qCcNjxupSJV1gjhgdYxz8e9l0e0fTZosX0s0qhMK54IkI9YOyWLt2", true)
		if cost, err := p.Cost(); err != nil {
			t.Fatal(err)
		} else {
			assert.Equal(t, 14, cost)
		}
	})
	t.Run("EmptyPassword", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "", false)
		_, err := p.Cost()
		assert.Error(t, err)
	})
}

func TestPassword_String(t *testing.T) {
	t.Run("BCrypt", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "lkjhgtyu", false)
		assert.Len(t, p.String(), 60)
	})
}

func TestPassword_IsEmpty(t *testing.T) {
	t.Run("False", func(t *testing.T) {
		p := NewPassword("urrwaxd19ldtz68x", "lkjhgtyu", false)
		assert.False(t, p.Empty())
	})
	t.Run("True", func(t *testing.T) {
		p := Password{}
		assert.True(t, p.Empty())
	})
}
