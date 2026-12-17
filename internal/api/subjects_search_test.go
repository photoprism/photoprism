package api

import (
	"net/http"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/entity"
	"github.com/photoprism/photoprism/internal/testextras/testconfig"
	"github.com/photoprism/photoprism/pkg/authn"
)

func TestSearchSubjects(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		app, router, _ := NewApiTest()
		SearchSubjects(router)
		r := PerformRequest(app, "GET", "/api/v1/subjects?count=10")
		count := gjson.Get(r.Body.String(), "#")
		assert.LessOrEqual(t, int64(3), count.Int())
		assert.Equal(t, http.StatusOK, r.Code)
	})
	t.Run("InvalidRequest", func(t *testing.T) {
		app, router, _ := NewApiTest()
		SearchSubjects(router)
		r := PerformRequest(app, "GET", "/api/v1/subjects?xxx=10")
		assert.Equal(t, http.StatusBadRequest, r.Code)
	})
	t.Run("Forbidden", func(t *testing.T) {
		app, router, conf := NewApiTest()
		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		SearchSubjects(router)

		// A session scoped to photos has no ResourcePeople grant, and subject search requires
		// one, so the request is denied.
		sess, err := entity.AddClientSession("subjects-no-people", conf.SessionMaxAge(), "photos", authn.GrantClientCredentials, nil)
		require.NoError(t, err)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&sess).Error)
		})

		r := AuthenticatedRequest(app, "GET", "/api/v1/subjects?count=10", sess.AuthToken())
		assert.Equal(t, http.StatusForbidden, r.Code)
	})
	t.Run("ClientKeepsPrivateAccess", func(t *testing.T) {
		// A client session carries no user, so reading the user role to scope the results resolves
		// to RoleNone and refuses what the client role was authorized with. The role the search
		// scopes on has to be the one the handler admitted the request on.
		app, router, conf := NewApiTest()

		testconfig.CleanupTestResetOptionAuthMode(t, conf)
		conf.SetAuthMode(config.AuthModePasswd)

		SearchSubjects(router)
		GetSubject(router)

		m := entity.NewSubject("Private Client Subject", entity.SubjPerson, entity.SrcManual)
		require.NotNil(t, m)
		m.SubjPrivate = true
		require.NoError(t, m.Create())

		t.Cleanup(func() { entity.UnscopedDb().Delete(&entity.Subject{}, "subj_uid = ?", m.SubjUID) })

		sess, err := entity.AddClientSession("subjects-people", conf.SessionMaxAge(), "people", authn.GrantClientCredentials, nil)
		require.NoError(t, err)
		t.Cleanup(func() {
			require.NoError(t, entity.UnscopedDb().Delete(&sess).Error)
		})

		r := AuthenticatedRequest(app, "GET", "/api/v1/subjects?count=1000&uid="+m.SubjUID, sess.AuthToken())
		assert.Equal(t, http.StatusOK, r.Code)
		assert.Equal(t, m.SubjUID, gjson.Get(r.Body.String(), "0.UID").String(),
			"the client role holds full access to people, so a private person stays reachable")

		r = AuthenticatedRequest(app, "GET", "/api/v1/subjects/"+m.SubjUID, sess.AuthToken())
		assert.Equal(t, http.StatusOK, r.Code)
	})
}
