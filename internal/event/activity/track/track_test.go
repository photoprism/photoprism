package track

import (
	"os"
	"testing"

	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/event/activity/activitytest"
)

func TestMain(m *testing.M) {
	closeDb := activitytest.OpenDb(&entity.User{}, &entity.UserDetails{}, &entity.UserSettings{}, &entity.UserShare{}, &entity.Password{},
		&entity.Passcode{}, &entity.Session{}, &entity.Grant{}, &entity.Client{})
	code := m.Run()
	closeDb()
	os.Exit(code)
}
