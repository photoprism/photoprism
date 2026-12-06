package form

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSearchUsers_GetQuery(t *testing.T) {
	form := &SearchUsers{Query: "John Doe"}

	assert.Equal(t, "John Doe", form.GetQuery())
}

func TestSearchUsers_SetQuery(t *testing.T) {
	form := &SearchUsers{Query: "John Doe"}
	form.SetQuery("Jane")

	assert.Equal(t, "Jane", form.GetQuery())
}

func TestSearchUsers_ParseQueryString(t *testing.T) {
	form := &SearchUsers{Query: "John Doe", Email: "john@test.com", Name: "John"}

	err := form.ParseQueryString()

	if err != nil {
		t.Fatal("err should be nil")
	}

	assert.Equal(t, "john@test.com", form.Email)
	assert.Equal(t, "john doe", form.Query)
	assert.Equal(t, "John", form.Name)
}

func TestSearchUsers_Auth(t *testing.T) {
	t.Run("Sanitized", func(t *testing.T) {
		assert.Equal(t, "us9k2lqd8m3n7abc", (&SearchUsers{AuthID: " us9k2lqd8m3n7abc\x00"}).Auth())
	})
	t.Run("Empty", func(t *testing.T) {
		assert.Equal(t, "", (&SearchUsers{}).Auth())
	})
}

func TestSearchUsers_Issuer(t *testing.T) {
	t.Run("Sanitized", func(t *testing.T) {
		assert.Equal(t, "https://portal.example.com/", (&SearchUsers{AuthIssuer: " https://portal.example.com/ "}).Issuer())
	})
	t.Run("Invalid", func(t *testing.T) {
		assert.Equal(t, "", (&SearchUsers{AuthIssuer: "https://portal.example.com/../x"}).Issuer())
	})
	t.Run("TrailingSlashKept", func(t *testing.T) {
		for _, issuer := range []string{"https://keycloak.localssl.dev/realms/master", "https://accounts.google.com", "https://portal.photoprism.berlin/"} {
			assert.Equal(t, issuer, (&SearchUsers{AuthIssuer: issuer}).Issuer())
		}
	})
}
